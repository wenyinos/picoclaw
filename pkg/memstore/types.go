// Package memstore implements PicoClaw's long-term memory store.
//
// It is intentionally independent from the session JSONL store: sessions hold
// raw conversation history, while this package holds deduplicated, classified
// long-term memories backed by SQLite.
package memstore

import (
	"strings"
	"sync"
)

// Realm separates what is true about the user from role-play material.
const (
	RealmReal      = "real"
	RealmFictional = "fictional"
	RealmWork      = "work"
	RealmUnknown   = "unknown"
)

// Layer is the memory's role in the prompt.
const (
	LayerPersona      = "persona"
	LayerProfile      = "profile"
	LayerRelationship = "relationship"
	LayerEpisodic     = "episodic"
	LayerProcedural   = "procedural"
	LayerBoundary     = "boundary"
)

// Status is the lifecycle of a memory entry.
const (
	StatusActive     = "active"
	StatusSuperseded = "superseded"
	StatusArchived   = "archived"
	StatusPending    = "pending_review"
)

// Time precision describes how exact an event timestamp is.
const (
	PrecisionExact       = "exact"
	PrecisionDate        = "date"
	PrecisionApproximate = "approximate"
	PrecisionRange       = "range"
	PrecisionNarrative   = "narrative"
	PrecisionPlanned     = "planned"
	PrecisionUnknown     = "unknown"
)

// Source types grade how a memory was obtained.
const (
	SourceExplicit     = "explicit"
	SourceInferred     = "inferred"
	SourceLLMInferred  = "llm_inferred"
	SourceConfirmed    = "confirmed"
	SourceManual       = "manual"
	SourceTaskRecord   = "task_record"
	SourceImported     = "imported"
	SourceReclassified = "reclassified"
)

// Relation types describe edges between memories.
const (
	RelSupersedes   = "supersedes"
	RelContradicts  = "contradicts"
	RelRelatedTo    = "related_to"
	RelCausedBy     = "caused_by"
	RelInfluencedBy = "influenced_by"
	RelPartOf       = "part_of"
	RelFulfilledBy  = "fulfilled_by"
	RelRevisitedBy  = "revisited_by"
	RelNextScene    = "next_scene"
)

// Domain and governance constants added in schema v4.
const (
	// DomainLegacyUnassigned isolates data whose owner was never claimed.
	// Migration never guesses ownership from scope, session or text.
	DomainLegacyUnassigned = "legacy_unassigned"

	// EvidenceStatus is separate from entry status: it describes whether the
	// collected evidence currently supports the fact.
	EvidenceSupported   = "supported"
	EvidenceConflicted  = "conflicted"
	EvidenceUnsupported = "unsupported"

	// Freshness is a usage hint, not a new lifecycle state.
	FreshnessCurrent = "current"
	FreshnessStale   = "stale"
	FreshnessUnknown = "unknown"

	// Sensitivity grades how carefully an entry may be used and shared.
	SensitivityNormal    = "normal"
	SensitivitySensitive = "sensitive"
	SensitivitySecret    = "secret"
)

// Config controls the memory subsystem. It is copied from config.MemoryConfig.
type Config struct {
	Enabled                  bool
	DBPath                   string
	BudgetTokens             int
	AutoExtract              bool
	ExtractModel             string
	PrivateChannelExclusions []string
	InjectFictional          bool
	ReviewRequired           bool
	EpisodicRetentionDays    int
	// Retrieval guardrails. Zero falls back to the memstore defaults.
	SemanticMinSimilarity float64
	RetrievalMinScore     float64
	// Companion state stays opt-in. Zero values keep the 0.9.21 behaviour:
	// no mood writes, no stage gate, no milestone block.
	CompanionMoodEnabled       bool
	CompanionMoodHalfLifeHours int
	RelationshipStageEnabled   bool
	NarrativeEnabled           bool
	// BackupRetention is the number of memory archives to keep. Zero uses 2.
	BackupRetention int
	// BoundaryProposalChannels is the trusted allow-list of web chat channel
	// names that may create model-originated boundary change proposals.
	BoundaryProposalChannels []string
	// SummaryEnabled controls whether LLM-backed cluster summarization is used
	// instead of the local rule-based summarizer.
	SummaryEnabled bool
	// AllowToolForwarding permits forwarding private memory content to
	// external tools when true. Default false blocks matching arguments.
	AllowToolForwarding bool
}

const (
	DefaultSemanticMinSimilarity = 0.50
	DefaultRetrievalMinScore     = 0.12
)

// EffectiveSemanticMinSimilarity clamps the configured semantic floor.
func (c Config) EffectiveSemanticMinSimilarity() float64 {
	if c.SemanticMinSimilarity <= 0 {
		return DefaultSemanticMinSimilarity
	}
	if c.SemanticMinSimilarity > 1 {
		return 1
	}
	return c.SemanticMinSimilarity
}

// EffectiveRetrievalMinScore clamps the final-score floor.
func (c Config) EffectiveRetrievalMinScore() float64 {
	if c.RetrievalMinScore <= 0 {
		return DefaultRetrievalMinScore
	}
	if c.RetrievalMinScore > 1 {
		return 1
	}
	return c.RetrievalMinScore
}

// AllowsBoundaryProposalChannel reports whether the trusted channel context is
// a web chat channel explicitly admitted by the owner's allow-list.
func (c Config) AllowsBoundaryProposalChannel(channel, channelType string) bool {
	if !strings.EqualFold(strings.TrimSpace(channelType), WebChatChannelType) {
		return false
	}
	channel = strings.TrimSpace(channel)
	if channel == "" {
		return false
	}
	for _, allowed := range c.BoundaryProposalChannels {
		if strings.EqualFold(strings.TrimSpace(allowed), channel) {
			return true
		}
	}
	return false
}

// DefaultConfig mirrors config defaults for callers without a config file.
func DefaultConfig(workspace string) Config {
	return Config{
		Enabled:                    true,
		DBPath:                     "memory/memory.db",
		BudgetTokens:               1200,
		AutoExtract:                true,
		InjectFictional:            false,
		ReviewRequired:             true,
		EpisodicRetentionDays:      365,
		SemanticMinSimilarity:      DefaultSemanticMinSimilarity,
		RetrievalMinScore:          DefaultRetrievalMinScore,
		CompanionMoodHalfLifeHours: 12,
		BackupRetention:            2,
		BoundaryProposalChannels:   []string{WebChatChannelType},
	}
}

// Entry is one long-term memory.
type Entry struct {
	ID              string         `json:"id"`
	Realm           string         `json:"realm"`
	Layer           string         `json:"layer"`
	Scope           string         `json:"scope"`
	Audience        string         `json:"audience"`
	Subject         string         `json:"subject,omitempty"`
	Predicate       string         `json:"predicate,omitempty"`
	Facet           string         `json:"facet,omitempty"`
	Value           string         `json:"value,omitempty"`
	Text            string         `json:"text"`
	Normalized      string         `json:"normalized,omitempty"`
	ContentHash     string         `json:"content_hash,omitempty"`
	Simhash         int64          `json:"simhash,omitempty"`
	TemplateKey     string         `json:"template_key,omitempty"`
	ClusterID       string         `json:"cluster_id,omitempty"`
	Occurrences     int            `json:"occurrences"`
	Importance      float64        `json:"importance"`
	EmotionalWeight float64        `json:"emotional_weight"`
	Valence         float64        `json:"valence"`
	Confidence      float64        `json:"confidence"`
	Status          string         `json:"status"`
	EventAt         *int64         `json:"event_at,omitempty"`
	ExpiresAt       *int64         `json:"expires_at,omitempty"`
	CreatedAt       int64          `json:"created_at"`
	UpdatedAt       int64          `json:"updated_at"`
	LastUsedAt      *int64         `json:"last_used_at,omitempty"`
	UseCount        int            `json:"use_count"`
	Attributes      map[string]any `json:"attributes,omitempty"`
	Sources         []Source       `json:"sources,omitempty"`

	EventTimePrecision string `json:"event_time_precision,omitempty"`
	EventTimezone      string `json:"event_timezone,omitempty"`
	EventTimeSource    string `json:"event_time_source,omitempty"`
	ValidFrom          *int64 `json:"valid_from,omitempty"`
	ValidTo            *int64 `json:"valid_to,omitempty"`
	PinnedCore         bool   `json:"pinned_core,omitempty"`

	// Schema v4 governance fields.
	DomainID       string `json:"domain_id,omitempty"`
	RowRevision    int64  `json:"row_revision,omitempty"`
	ArchivedFrom   string `json:"archived_from,omitempty"`
	EventStart     *int64 `json:"event_start,omitempty"`
	EventEnd       *int64 `json:"event_end,omitempty"`
	Sensitivity    string `json:"sensitivity,omitempty"`
	Qualifiers     string `json:"qualifiers,omitempty"`
	QualifiersHash string `json:"qualifiers_hash,omitempty"`
	EvidenceStatus string `json:"evidence_status,omitempty"`
	Freshness      string `json:"freshness,omitempty"`

	// MatchedChunk is a transient retrieval-only snippet. It is never persisted
	// or serialized; API/tool callers may prefer it over the full entry text.
	MatchedChunk      string `json:"-"`
	MatchedChunkIndex int    `json:"-"`
}

// Source records where a memory came from. It is an evidence record, not just
// a pointer: evidence_text keeps the sentence the memory was extracted from.
type Source struct {
	ID              int64   `json:"id,omitempty"`
	EntryID         string  `json:"entry_id"`
	ConversationID  string  `json:"conversation_id,omitempty"`
	SessionKey      string  `json:"session_key,omitempty"`
	MessageID       *int64  `json:"message_id,omitempty"`
	SourceID        string  `json:"source_id,omitempty"`
	SourceType      string  `json:"source_type"`
	EvidenceText    string  `json:"evidence_text,omitempty"`
	ExtractionModel string  `json:"extraction_model,omitempty"`
	PromptVersion   string  `json:"prompt_version,omitempty"`
	Confidence      float64 `json:"confidence"`
	UserConfirmed   bool    `json:"user_confirmed"`
	CreatedAt       int64   `json:"created_at"`

	// Schema v4 origin identity.
	OriginEventID       string `json:"origin_event_id,omitempty"`
	OriginRevision      int64  `json:"origin_revision,omitempty"`
	ConfirmationEventID string `json:"confirmation_event_id,omitempty"`
	EvidenceRoot        string `json:"evidence_root,omitempty"`
}

// Relation is a typed edge between two memories.
type Relation struct {
	ID           int64   `json:"id,omitempty"`
	SourceID     string  `json:"source_id"`
	TargetID     string  `json:"target_id"`
	RelationType string  `json:"relation_type"`
	Confidence   float64 `json:"confidence"`
	SourceType   string  `json:"source_type"`
	CreatedAt    int64   `json:"created_at"`
}

// Cluster groups memories into a scene capsule or a stage cluster.
type Cluster struct {
	ID         string `json:"id"`
	Realm      string `json:"realm"`
	Title      string `json:"title"`
	Topic      string `json:"topic"`
	Status     string `json:"status"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
	DomainID   string `json:"domain_id,omitempty"`
	Generation int    `json:"generation,omitempty"`
	StageStart *int64 `json:"stage_start,omitempty"`
	StageEnd   *int64 `json:"stage_end,omitempty"`
}

// CapsuleItem is one memory rendered inside a scene capsule.
type CapsuleItem struct {
	EntryID string `json:"entry_id"`
	Ordinal int    `json:"ordinal"`
	Layer   string `json:"layer"`
	Realm   string `json:"realm"`
	Text    string `json:"text"`
	Tokens  int    `json:"tokens"`
}

// CapsuleResult is the rendered scene capsule.
type CapsuleResult struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Items       []CapsuleItem `json:"items"`
	TotalTokens int           `json:"total_tokens"`
	Truncated   bool          `json:"truncated"`
}

// OperationLog is one governance action. It never stores memory text.
type OperationLog struct {
	ID                 int64  `json:"id,omitempty"`
	Operation          string `json:"operation"`
	TargetEntryID      string `json:"target_entry_id,omitempty"`
	ReplacementEntryID string `json:"replacement_entry_id,omitempty"`
	ContentHash        string `json:"content_hash,omitempty"`
	Reason             string `json:"reason,omitempty"`
	AffectedCount      int    `json:"affected_count"`
	CreatedAt          int64  `json:"created_at"`
	RequestID          string `json:"request_id,omitempty"`
	ActorRef           string `json:"actor_ref,omitempty"`
	ReasonCode         string `json:"reason_code,omitempty"`
	PolicyRevision     int64  `json:"policy_revision,omitempty"`
}

// InspectResult is the evidence chain for one memory.
type InspectResult struct {
	Entry      Entry          `json:"entry"`
	Sources    []Source       `json:"sources"`
	Supersedes []Relation     `json:"supersedes"`
	Relations  []Relation     `json:"relations"`
	Operations []OperationLog `json:"operations"`
	Clusters   []string       `json:"clusters"`
}

// ForgetPreview reports what a hard delete would remove.
type ForgetPreview struct {
	EntryID          string   `json:"entry_id"`
	ContentHash      string   `json:"content_hash"`
	Sources          int      `json:"sources"`
	Relations        int      `json:"relations"`
	ClusterIDs       []string `json:"cluster_ids"`
	Summaries        int      `json:"summaries"`
	AlreadyGone      bool     `json:"already_gone"`
	RelationshipKeys []string `json:"relationship_keys,omitempty"`
	LedgerSeq        int64    `json:"ledger_seq,omitempty"`
	RequestID        string   `json:"request_id,omitempty"`
}

// FixedUsage accounts for the fixed prompt block and the boundary block.
type FixedUsage struct {
	BaseTokens     int  `json:"base_tokens"`
	BoundaryTokens int  `json:"boundary_tokens"`
	TotalTokens    int  `json:"total_tokens"`
	BoundaryBudget int  `json:"boundary_budget"`
	BoundaryCut    int  `json:"boundary_cut"`
	OverflowTokens int  `json:"overflow_tokens"`
	CoreOverflow   bool `json:"core_overflow"`
	// MilestoneTokens is a breakdown of BaseTokens, not an extra block.
	MilestoneTokens int `json:"milestone_tokens,omitempty"`
	MilestoneCut    int `json:"milestone_cut,omitempty"`
}

// AddInput is the input to Store.Add.
type AddInput struct {
	Text            string         `json:"Text"`
	Realm           string         `json:"Realm"`
	Layer           string         `json:"Layer"`
	Scope           string         `json:"Scope"`
	Audience        string         `json:"Audience"`
	Subject         string         `json:"Subject"`
	Predicate       string         `json:"Predicate"`
	Facet           string         `json:"Facet"`
	Value           string         `json:"Value"`
	Importance      float64        `json:"Importance"`
	EmotionalWeight float64        `json:"EmotionalWeight"`
	Valence         float64        `json:"Valence"`
	Confidence      float64        `json:"Confidence"`
	ExpiresAt       *int64         `json:"ExpiresAt"`
	EventAt         *int64         `json:"EventAt"`
	TemplateKey     string         `json:"TemplateKey"`
	ForceStatus     string         `json:"ForceStatus"`
	SupersedesID    string         `json:"SupersedesID"`
	SourceType      string         `json:"SourceType"`
	SourceID        string         `json:"SourceID"`
	SessionKey      string         `json:"SessionKey"`
	Attributes      map[string]any `json:"Attributes"`

	EventTimePrecision    string `json:"EventTimePrecision"`
	EventTimezone         string `json:"EventTimezone"`
	EventTimeSource       string `json:"EventTimeSource"`
	ValidFrom             *int64 `json:"ValidFrom"`
	ValidTo               *int64 `json:"ValidTo"`
	PinnedCore            bool   `json:"PinnedCore"`
	EvidenceText          string `json:"EvidenceText"`
	ModelID               string `json:"ModelID"`
	PromptVersion         string `json:"PromptVersion"`
	ConversationID        string `json:"ConversationID"`
	MessageID             *int64 `json:"MessageID"`
	SourceConfirmed       bool   `json:"SourceConfirmed"`
	BypassForgetTombstone bool   `json:"BypassForgetTombstone"`
	// Force allows Correct to replace a pinned_core entry. Automatic
	// extraction never sets it.
	Force bool `json:"Force"`

	// Schema v4 fields. DomainID is the permission partition; an empty value
	// falls back to DomainLegacyUnassigned so unclaimed data stays isolated.
	DomainID            string `json:"DomainID"`
	EventStart          *int64 `json:"EventStart"`
	EventEnd            *int64 `json:"EventEnd"`
	Sensitivity         string `json:"Sensitivity"`
	Qualifiers          string `json:"Qualifiers"`
	EvidenceStatus      string `json:"EvidenceStatus"`
	Freshness           string `json:"Freshness"`
	OriginEventID       string `json:"OriginEventID"`
	OriginRevision      int64  `json:"OriginRevision"`
	ConfirmationEventID string `json:"ConfirmationEventID"`
	EvidenceRoot        string `json:"EvidenceRoot"`
	// EvidenceRootType is an internal host-derived locator kind
	// (jsonl.content, jsonl.reasoning, jsonl.tool_text, seahorse.text...).
	// Public DTOs never accept it.
	EvidenceRootType string `json:"EvidenceRootType"`
}

// AddResult reports how a write was resolved.
type AddResult struct {
	Action     string `json:"action"` // added|merged|duplicate|superseded
	Entry      *Entry `json:"entry,omitempty"`
	ExistingID string `json:"existing_id,omitempty"`
}

// SearchOptions filters entry listing and retrieval.
type SearchOptions struct {
	Query                    string
	Realm                    string
	Layer                    string
	Predicate                string
	Facet                    string
	Status                   string
	Audience                 string
	Scope                    string
	Channel                  string
	PrivateChannelExclusions []string
	Limit                    int
	Offset                   int
	IncludeFic               bool
	// DomainID restricts reads to one permission partition. Empty means the
	// caller has no domain binding and reads fall back to the isolated legacy
	// domain instead of the whole database.
	DomainID string
	// AllowFictional lets an internal maintenance call include fictional rows.
	AllowFictional bool
	// AllLayers lets the memory tool search every layer (profile, boundary,
	// persona) while keeping domain/audience restrictions. Prompt retrieval
	// leaves it false so injection stays focused.
	AllLayers bool
	// ChatKindHint lets a caller declare a shared chat (group/public) without
	// a channel name; private memory is then filtered in SQL.
	ChatKindHint string
	// ExcludeExpired applies TTL visibility in SQL. Request/prompt paths set
	// it; explicit admin and history views may include expired rows.
	ExcludeExpired bool
	// QueryVector enables the optional semantic retrieval channel. It is
	// computed by the caller (agent layer) and never persisted here; an empty
	// vector or model leaves the four lexical/temporal channels unchanged.
	QueryVector []float32
	// EmbeddingModel selects which stored vectors participate in the semantic
	// channel. Vectors for other models are ignored.
	EmbeddingModel string
	// SemanticMinSimilarity filters weak semantic hits before scoring.
	SemanticMinSimilarity float64
	// RetrievalMinScore drops weak final candidates so no-answer queries can
	// return an empty result.
	RetrievalMinScore float64
}

// Overview is the dashboard payload.
type Overview struct {
	Total          int   `json:"total"`
	Active         int   `json:"active"`
	Pending        int   `json:"pending"`
	Superseded     int   `json:"superseded"`
	Archived       int   `json:"archived"`
	InjectedTokens int   `json:"injected_tokens"`
	Revision       int64 `json:"revision"`
	DBSize         int64 `json:"db_size"`
}

// RelationshipState is a current relationship attribute.
type RelationshipState struct {
	Key           string  `json:"key"`
	Value         string  `json:"value"`
	ValidFrom     int64   `json:"valid_from"`
	Confidence    float64 `json:"confidence"`
	ExpiresAt     *int64  `json:"expires_at,omitempty"`
	DomainID      string  `json:"domain_id,omitempty"`
	Realm         string  `json:"realm,omitempty"`
	Audience      string  `json:"audience,omitempty"`
	SourceEventID string  `json:"source_event_id,omitempty"`
}

// RelationshipHistory is one archived version of a relationship attribute.
type RelationshipHistory struct {
	Key           string  `json:"key"`
	Value         string  `json:"value"`
	ValidFrom     int64   `json:"valid_from"`
	ValidTo       int64   `json:"valid_to"`
	Confidence    float64 `json:"confidence"`
	UpdatedAt     int64   `json:"updated_at"`
	DomainID      string  `json:"domain_id,omitempty"`
	Realm         string  `json:"realm,omitempty"`
	Audience      string  `json:"audience,omitempty"`
	SourceEventID string  `json:"source_event_id,omitempty"`
}

// Persona is a versioned character definition.
type Persona struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Version   int    `json:"version"`
	Content   string `json:"content"`
	Active    bool   `json:"active"`
	Realm     string `json:"realm"`
	Audience  string `json:"audience"`
	Scope     string `json:"scope"`
	DomainID  string `json:"domain_id,omitempty"`
	CreatedAt int64  `json:"created_at"`
}

// ImportReport describes a one-shot legacy import.
type ImportReport struct {
	TaskRows          int `json:"task_rows"`
	TaskUnique        int `json:"task_unique"`
	TaskImported      int `json:"task_imported"`
	TaskMerged        int `json:"task_merged"`
	TemplateFolded    int `json:"template_folded"`
	ChitchatSkipped   int `json:"chitchat_skipped"`
	FailuresArchived  int `json:"failures_archived"`
	SummariesImported int `json:"summaries_imported"`
	SummariesMerged   int `json:"summaries_merged"`
	LegacyNotes       int `json:"legacy_notes"`
}

var stores sync.Map // db path -> *Store

// OpenForWorkspace returns a cached store for workspace.
func OpenForWorkspace(workspace string, cfg Config) (*Store, error) {
	path := ResolveDBPath(workspace, cfg.DBPath)
	if v, ok := stores.Load(path); ok {
		st := v.(*Store)
		applyCompanionConfig(st, cfg)
		return st, nil
	}
	s, err := Open(path)
	if err != nil {
		return nil, err
	}
	actual, loaded := stores.LoadOrStore(path, s)
	if loaded {
		_ = s.Close()
	}
	st := actual.(*Store)
	applyCompanionConfig(st, cfg)
	return st, nil
}

// CloseCachedStore closes and evicts the store for one resolved database path.
// It is used only by the launcher immediately before applying a queued restore,
// when the gateway is already stopped. A concurrent API request may observe a
// closed store and should retry after the restart completes.
func CloseCachedStore(resolvedPath string) {
	if value, ok := stores.LoadAndDelete(resolvedPath); ok {
		if st, ok := value.(*Store); ok {
			_ = st.Close()
		}
	}
}

func applyCompanionConfig(st *Store, cfg Config) {
	st.companionMoodHalfLife.Store(int64(normalizeHalfLifeHours(cfg.CompanionMoodHalfLifeHours)))
	st.companionMoodEnabled.Store(cfg.CompanionMoodEnabled)
	st.relationshipStageEnabled.Store(cfg.RelationshipStageEnabled)
	st.narrativeEnabled.Store(cfg.NarrativeEnabled)
	st.backupRetention.Store(int64(normalizeBackupRetention(cfg.BackupRetention)))
}

func normalizeHalfLifeHours(hours int) int {
	if hours < 1 || hours > 72 {
		return 12
	}
	return hours
}
