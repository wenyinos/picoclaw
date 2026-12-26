package memstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrOwnerApprovalRequired is returned when chat-originated model actions try
// to perform owner-only governance work.
var ErrOwnerApprovalRequired = errors.New("memstore: owner approval is required for this action")

// ErrBoundaryProposalChannel is returned when a model tries to change a
// boundary rule from a channel that is not in the owner's web-chat allow-list.
var ErrBoundaryProposalChannel = errors.New(
	"memstore: boundary changes can only be proposed from an allowed web chat channel",
)

// ErrBoundaryProposalRequired is returned when a caller tries to change a
// boundary rule through the direct chat write path instead of a proposal.
var ErrBoundaryProposalRequired = errors.New(
	"memstore: boundary changes require a web-chat proposal approved in the dashboard",
)

// ErrRealmNotAllowed is returned when a caller asks for a realm that the
// trusted chat context cannot read. The realm argument may narrow visibility,
// never widen it.
var ErrRealmNotAllowed = errors.New("memstore: requested realm is not allowed in this chat context")

const maxRelationshipValueRunes = 256

// MemoryService is the single governed write/read entry point. Every channel,
// tool, CLI command and dashboard handler should go through it instead of
// calling Store methods directly; Store remains the repository layer.
type MemoryService struct {
	store *Store
	cfg   Config
}

// NewMemoryService wraps a store with policy enforcement.
func NewMemoryService(store *Store, cfg Config) *MemoryService {
	return &MemoryService{store: store, cfg: cfg}
}

// Store exposes the repository for maintenance paths that need raw access.
// Normal request handling must not call it to bypass policy.
func (svc *MemoryService) Store() *Store { return svc.store }

// authorizeRead rejects contexts that carry no identity at all for sensitive
// material. Ordinary reads are constrained by domain/audience in SQL.
func (svc *MemoryService) authorizeRead(ctx context.Context, mc MemoryContext) (MemoryContext, error) {
	if err := svc.store.RequireOperational(ctx); err != nil {
		return mc, err
	}
	mc = mc.Normalize()
	if strings.TrimSpace(mc.DomainID) == "" {
		return mc, fmt.Errorf("memstore: no domain binding for this request")
	}
	return mc, nil
}

// authorizeWrite blocks personal long-term writes from shared chats and
// secrets from every chat (FR-12).
func (svc *MemoryService) authorizeWrite(
	ctx context.Context,
	mc MemoryContext,
	sensitivity string,
) (MemoryContext, error) {
	if err := svc.store.RequireOperational(ctx); err != nil {
		return mc, err
	}
	mc = mc.Normalize()
	if mc.ChatKind == ChatKindGroup || mc.ChatKind == ChatKindPublic {
		return mc, fmt.Errorf("memstore: shared chats cannot write personal long-term memory")
	}
	switch sensitivity {
	case SensitivitySecret:
		return mc, fmt.Errorf("memstore: credentials and secrets are never stored in long-term memory")
	case SensitivitySensitive:
		if mc.ChatKind != ChatKindPrivate && mc.ChatKind != ChatKindAdmin {
			return mc, fmt.Errorf("memstore: sensitive memory needs a private chat or explicit approval")
		}
	}
	return mc, nil
}

// requireOwner rejects chat-originated model actions that change approval,
// lifecycle, trust, relationship or core-rule state. The model may only use
// the controlled actions allowlisted by the memory tool.
func (svc *MemoryService) auditContext(ctx context.Context, mc MemoryContext) context.Context {
	mc = mc.Normalize()
	actor := strings.TrimSpace(mc.ActorID)
	if actor == "" {
		actor = svc.store.installationActor(mc.Purpose)
	}
	return WithAudit(ctx, actor, "")
}

func requireOwner(mc MemoryContext) error {
	if mc.Normalize().Purpose == PurposeChat && mc.ChatKind != ChatKindAdmin {
		return ErrOwnerApprovalRequired
	}
	return nil
}

// Add applies capture policy and writes through the store.
func (svc *MemoryService) Add(ctx context.Context, mc MemoryContext, in AddInput) (*AddResult, error) {
	mc = mc.Normalize()
	if mc.Purpose == PurposeChat && normalizeLayer(in.Layer) == LayerBoundary {
		return &AddResult{Action: "blocked_policy"}, ErrOwnerApprovalRequired
	}
	in.DomainID = mc.DomainID
	if strings.TrimSpace(in.Sensitivity) == "" {
		in.Sensitivity = SensitivityForText(in.Text)
	}
	mc, err := svc.authorizeWrite(ctx, mc, in.Sensitivity)
	if err != nil {
		return &AddResult{Action: "blocked_policy"}, err
	}
	// A model can otherwise remove a boundary rule indirectly by superseding
	// it with an ordinary memory. Boundary replacements must go through the
	// proposal path even when the new row's layer is not boundary.
	if mc.Purpose == PurposeChat && strings.TrimSpace(in.SupersedesID) != "" {
		target, err := svc.store.Get(ctx, in.SupersedesID)
		if err != nil {
			return &AddResult{Action: "blocked_policy"},
				fmt.Errorf("memstore: supersedes target cannot be verified: %w", err)
		}
		if target.Layer == LayerBoundary &&
			(target.DomainID == "" || target.DomainID == mc.DomainID) {
			return &AddResult{Action: "blocked_policy"}, ErrBoundaryProposalRequired
		}
	}
	return svc.store.Add(svc.auditContext(ctx, mc), in)
}

// RecordOriginEvent lets a trusted host tool record the source unit before a
// model-driven memory write. It enforces the same recovery and shared-chat
// gates as the write it supports.
func (svc *MemoryService) RecordOriginEvent(ctx context.Context, mc MemoryContext, event OriginEvent) error {
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return err
	}
	event.DomainID = mc.DomainID
	return svc.store.RecordOriginEvent(svc.auditContext(ctx, mc), event)
}

// Search applies the visibility predicate.
func (svc *MemoryService) Search(ctx context.Context, mc MemoryContext, opts SearchOptions) ([]Entry, error) {
	mc, err := svc.authorizeRead(ctx, mc)
	if err != nil {
		return nil, err
	}
	opts.DomainID = mc.DomainID
	opts.Channel = firstNonEmpty(opts.Channel, mc.Channel)
	opts.ChatKindHint = mc.ChatKind
	opts.ExcludeExpired = true
	if opts.SemanticMinSimilarity <= 0 {
		opts.SemanticMinSimilarity = svc.cfg.EffectiveSemanticMinSimilarity()
	}
	if opts.RetrievalMinScore <= 0 {
		opts.RetrievalMinScore = svc.cfg.EffectiveRetrievalMinScore()
	}
	if len(opts.PrivateChannelExclusions) == 0 {
		opts.PrivateChannelExclusions = svc.cfg.PrivateChannelExclusions
	}
	if mc.ChatKind == ChatKindGroup || mc.ChatKind == ChatKindPublic {
		opts.IncludeFic = false
		if realm := strings.TrimSpace(opts.Realm); realm != "" && realm != RealmReal {
			return nil, fmt.Errorf("%w: %s", ErrRealmNotAllowed, realm)
		}
		opts.Realm = RealmReal
	}
	return svc.store.Search(ctx, opts)
}

// Get returns one entry after the visibility check.
func (svc *MemoryService) Get(ctx context.Context, mc MemoryContext, id string) (*Entry, error) {
	mc, err := svc.authorizeRead(ctx, mc)
	if err != nil {
		return nil, err
	}
	e, err := svc.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if e.DomainID != "" && e.DomainID != mc.DomainID {
		return nil, fmt.Errorf("memstore: memory not found")
	}
	if !EntryVisible(*e, mc.Channel, svc.cfg.PrivateChannelExclusions) {
		return nil, fmt.Errorf("memstore: memory not found")
	}
	if !audienceAllowedForChat(e.Audience, mc.ChatKind, mc.Channel, svc.cfg.PrivateChannelExclusions) {
		return nil, fmt.Errorf("memstore: memory not found")
	}
	if isSharedChatKind(mc.ChatKind) && e.Realm != RealmReal {
		return nil, fmt.Errorf("memstore: memory not found")
	}
	return e, nil
}

// Confirm records a user confirmation event.
func (svc *MemoryService) Confirm(ctx context.Context, mc MemoryContext, id, evidence string) error {
	if err := requireOwner(mc); err != nil {
		return err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return err
	}
	if err := svc.requireTarget(ctx, mc, id); err != nil {
		return err
	}
	return svc.store.Confirm(svc.auditContext(ctx, mc), id, evidence)
}

// Correct creates a new version.
func (svc *MemoryService) Correct(ctx context.Context, mc MemoryContext, id string, in AddInput) (*AddResult, error) {
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return nil, err
	}
	old, err := svc.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if old.DomainID != "" && old.DomainID != mc.DomainID {
		return nil, fmt.Errorf("memstore: memory not found")
	}
	if mc.Purpose == PurposeChat {
		if in.Force || old.PinnedCore {
			return nil, ErrOwnerApprovalRequired
		}
		if old.Layer == LayerBoundary || normalizeLayer(in.Layer) == LayerBoundary {
			return nil, ErrOwnerApprovalRequired
		}
		if in.Layer != "" && normalizeLayer(in.Layer) != old.Layer {
			return nil, fmt.Errorf("memstore: chat-originated corrections cannot change layer")
		}
		if in.Audience != "" && in.Audience != old.Audience {
			return nil, fmt.Errorf("memstore: chat-originated corrections cannot change audience")
		}
		if in.Scope != "" && in.Scope != old.Scope {
			return nil, fmt.Errorf("memstore: chat-originated corrections cannot change scope")
		}
	}
	in.DomainID = mc.DomainID
	return svc.store.Correct(svc.auditContext(ctx, mc), id, in)
}

// UpdateMetadata applies non-content, non-status metadata through the governed
// write path. Text changes must use Correct.
func (svc *MemoryService) UpdateMetadata(
	ctx context.Context,
	mc MemoryContext,
	id string,
	in AddInput,
) (*Entry, error) {
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return nil, err
	}
	if err := svc.requireTarget(ctx, mc, id); err != nil {
		return nil, err
	}
	in.DomainID = mc.DomainID
	in.Force = false
	in.ForceStatus = ""
	in.PinnedCore = false
	return svc.store.Update(svc.auditContext(ctx, mc), id, in)
}

// SetStatus changes a memory's lifecycle status through the governed write
// path. Shared chats cannot archive or restore personal memories.
func (svc *MemoryService) SetStatus(ctx context.Context, mc MemoryContext, id, status string) error {
	if err := requireOwner(mc); err != nil {
		return err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return err
	}
	if err := svc.requireTarget(ctx, mc, id); err != nil {
		return err
	}
	return svc.store.SetStatus(svc.auditContext(ctx, mc), id, status)
}

// ResolveReview applies an owner review decision through the governed path.
func (svc *MemoryService) ResolveReview(ctx context.Context, mc MemoryContext, id, action, targetID string) error {
	if err := requireOwner(mc); err != nil {
		return err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return err
	}
	if err := svc.requireTarget(ctx, mc, id); err != nil {
		return err
	}
	if strings.TrimSpace(targetID) != "" {
		if err := svc.requireTarget(ctx, mc, targetID); err != nil {
			return err
		}
	}
	return svc.store.ResolveReview(svc.auditContext(ctx, mc), id, action, targetID)
}

// UpsertPersona creates a persona version through the owner-only governed path.
func (svc *MemoryService) UpsertPersona(ctx context.Context, mc MemoryContext,
	id, name, content string, activate bool, realm, audience, scope string,
) (*Persona, error) {
	if err := requireOwner(mc); err != nil {
		return nil, err
	}
	if SensitivityForText(content) == SensitivitySecret {
		return nil, fmt.Errorf("memstore: credentials and secrets are never stored in personas")
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return nil, err
	}
	return svc.store.UpsertPersonaScopedDomain(svc.auditContext(ctx, mc),
		id, name, content, activate, realm, audience, scope, mc.DomainID)
}

// SetRelationshipState updates one derived relationship attribute. It is a
// write: group/public chats are rejected before the store is touched.
func (svc *MemoryService) SetRelationshipState(ctx context.Context, mc MemoryContext, update RelationshipUpdate) error {
	if err := requireOwner(mc); err != nil {
		return err
	}
	if utf8.RuneCountInString(update.Value) > maxRelationshipValueRunes {
		return fmt.Errorf("memstore: relationship value exceeds %d characters", maxRelationshipValueRunes)
	}
	sensitivity := SensitivityForText(update.Value)
	mc, err := svc.authorizeWrite(ctx, mc, sensitivity)
	if err != nil {
		return err
	}
	if strings.TrimSpace(update.DomainID) == "" {
		update.DomainID = mc.DomainID
	}
	return svc.store.SetRelationshipFull(svc.auditContext(ctx, mc), update)
}

// ConfirmRelationshipStage performs an owner-only stage action. The store
// owns the single transaction; this wrapper enforces recovery, private/admin
// context and the owner boundary before touching it.
func (svc *MemoryService) ConfirmRelationshipStage(
	ctx context.Context, mc MemoryContext,
	expectedEvaluatedAt int64, action, targetStage string,
) (RelationshipStage, error) {
	if err := requireOwner(mc); err != nil {
		return RelationshipStage{}, err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return RelationshipStage{}, err
	}
	return svc.store.ConfirmRelationshipStage(
		svc.auditContext(ctx, mc), mc.DomainID, expectedEvaluatedAt, action, targetStage, time.Now())
}

// EvaluateRelationshipStage recomputes and persists one stage proposal. It is
// owner-triggered from the dashboard, never a model action.
func (svc *MemoryService) EvaluateRelationshipStage(
	ctx context.Context, mc MemoryContext,
) (*RelationshipStageCandidate, error) {
	if err := requireOwner(mc); err != nil {
		return nil, err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return nil, err
	}
	return svc.store.EvaluateRelationshipStage(
		svc.auditContext(ctx, mc), mc.DomainID, time.Now())
}

// RemoveCompanionKey deletes one derived companion key after the owner check.
func (svc *MemoryService) RemoveCompanionKey(
	ctx context.Context, mc MemoryContext, key string,
) error {
	if err := requireOwner(mc); err != nil {
		return err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return err
	}
	return svc.store.RemoveCompanionKey(
		svc.auditContext(ctx, mc), mc.DomainID, key, time.Now())
}

// Forget executes or previews a permanent erase. Owner approval is the
// caller's responsibility (dashboard auth or CLI maintenance mode).
func (svc *MemoryService) Forget(
	ctx context.Context,
	mc MemoryContext,
	id string,
	dryRun bool,
) (*ForgetPreview, error) {
	return svc.ForgetAtRevision(ctx, mc, id, dryRun, 0)
}

// ForgetAtRevision binds a permanent delete to the expected entry revision.
func (svc *MemoryService) ForgetAtRevision(
	ctx context.Context,
	mc MemoryContext,
	id string,
	dryRun bool,
	expectedRevision int64,
) (*ForgetPreview, error) {
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return nil, err
	}
	if err := svc.requireTarget(ctx, mc, id); err != nil {
		return nil, err
	}
	return svc.store.ForgetAtRevision(svc.auditContext(ctx, mc), id, dryRun, expectedRevision)
}

func (svc *MemoryService) requireTarget(ctx context.Context, mc MemoryContext, id string) error {
	e, err := svc.store.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("memstore: memory not found")
	}
	if e.DomainID != "" && e.DomainID != mc.DomainID {
		return fmt.Errorf("memstore: memory not found")
	}
	return nil
}

// boundaryProposalPayload is the persisted representation of a model-originated
// boundary change. It intentionally carries no governance fields such as Force,
// PinnedCore, status or source confirmations; those are supplied only by the
// owner approval path.
type boundaryProposalPayload struct {
	DomainID        string  `json:"domain_id"`
	Channel         string  `json:"channel"`
	SessionKey      string  `json:"session_key,omitempty"`
	OriginEventID   string  `json:"origin_event_id,omitempty"`
	TargetText      string  `json:"target_text,omitempty"`
	Text            string  `json:"text"`
	Realm           string  `json:"realm,omitempty"`
	Layer           string  `json:"layer,omitempty"`
	Subject         string  `json:"subject,omitempty"`
	Predicate       string  `json:"predicate,omitempty"`
	Facet           string  `json:"facet,omitempty"`
	Value           string  `json:"value,omitempty"`
	Audience        string  `json:"audience,omitempty"`
	Importance      float64 `json:"importance,omitempty"`
	EmotionalWeight float64 `json:"emotional_weight,omitempty"`
	Valence         float64 `json:"valence,omitempty"`
	SupersedesID    string  `json:"supersedes_id,omitempty"`
}

func (p boundaryProposalPayload) addInput() AddInput {
	return AddInput{
		Text: p.Text, Realm: p.Realm, Layer: p.Layer, Scope: "",
		Audience: p.Audience, Subject: p.Subject, Predicate: p.Predicate,
		Facet: p.Facet, Value: p.Value, Importance: p.Importance,
		EmotionalWeight: p.EmotionalWeight, Valence: p.Valence,
		SupersedesID: p.SupersedesID,
		SessionKey:   p.SessionKey, EvidenceText: p.Text,
		EvidenceRootType: "jsonl.tool_text",
		OriginEventID:    p.OriginEventID, OriginRevision: 1,
		Sensitivity: SensitivityForText(p.Text),
	}
}

// ProposeBoundaryChange records a model-originated boundary add or correction
// as a pending change plan. The actual write happens only after dashboard
// approval; direct chat writes remain blocked in Add/Correct.
func (svc *MemoryService) ProposeBoundaryChange(
	ctx context.Context,
	mc MemoryContext,
	targetID string,
	in AddInput,
) (*ChangePlan, error) {
	mc = mc.Normalize()
	if mc.Purpose != PurposeChat || mc.ChatKind != ChatKindPrivate {
		return nil, ErrBoundaryProposalChannel
	}
	if !svc.cfg.AllowsBoundaryProposalChannel(mc.Channel, mc.ChannelType) {
		return nil, ErrBoundaryProposalChannel
	}
	if strings.TrimSpace(in.Text) == "" {
		return nil, fmt.Errorf("memstore: empty text")
	}
	if SensitivityForText(in.Text) == SensitivitySecret {
		return nil, fmt.Errorf("memstore: credentials and secrets are never stored in long-term memory")
	}
	if _, err := svc.authorizeWrite(ctx, mc, SensitivityForText(in.Text)); err != nil {
		return nil, err
	}

	in.DomainID = mc.DomainID
	in.Layer = LayerBoundary
	in.Force = false
	in.ForceStatus = ""
	in.PinnedCore = false
	in.SourceConfirmed = false
	in.BypassForgetTombstone = false
	in.ConfirmationEventID = ""
	in.EvidenceRoot = ""
	in.EvidenceRootType = ""

	targetText := ""
	expectedRevision := int64(0)
	targetKind := "entry_new"
	action := "boundary_add"
	if strings.TrimSpace(targetID) != "" {
		target, err := svc.store.Get(ctx, targetID)
		if err != nil {
			return nil, fmt.Errorf("memstore: target not found")
		}
		if target.DomainID != "" && target.DomainID != mc.DomainID {
			return nil, fmt.Errorf("memstore: target not found")
		}
		targetText = target.Text
		expectedRevision = target.RowRevision
		targetKind = "entry"
		action = "boundary_correct"
		in.SupersedesID = targetID
		// A correction inherits the target's audience; the model cannot widen
		// or narrow an existing boundary through a proposal.
		in.Audience = target.Audience
	} else {
		// New boundary rules are private until the owner explicitly changes
		// their audience through the dashboard.
		in.Audience = "private"
	}

	prop := boundaryProposalPayload{
		DomainID:        mc.DomainID,
		Channel:         mc.Channel,
		SessionKey:      mc.SessionKey,
		OriginEventID:   in.OriginEventID,
		TargetText:      targetText,
		Text:            in.Text,
		Realm:           in.Realm,
		Layer:           LayerBoundary,
		Subject:         in.Subject,
		Predicate:       in.Predicate,
		Facet:           in.Facet,
		Value:           in.Value,
		Audience:        in.Audience,
		Importance:      in.Importance,
		EmotionalWeight: in.EmotionalWeight,
		Valence:         in.Valence,
		SupersedesID:    in.SupersedesID,
	}
	raw, err := json.Marshal(prop)
	if err != nil {
		return nil, err
	}
	return svc.insertChangePlan(ctx, action, targetKind, targetID, expectedRevision, raw, 24*time.Hour)
}

// preferenceProposalPayload is the persisted representation of a model-originated
// communication preference change. It intentionally carries no governance fields
// such as Force, PinnedCore, status or source confirmations.
type preferenceProposalPayload struct {
	DomainID        string  `json:"domain_id"`
	Channel         string  `json:"channel"`
	SessionKey      string  `json:"session_key,omitempty"`
	OriginEventID   string  `json:"origin_event_id,omitempty"`
	TargetText      string  `json:"target_text,omitempty"`
	Text            string  `json:"text"`
	Realm           string  `json:"realm,omitempty"`
	Layer           string  `json:"layer,omitempty"`
	Subject         string  `json:"subject,omitempty"`
	Predicate       string  `json:"predicate,omitempty"`
	Facet           string  `json:"facet,omitempty"`
	Value           string  `json:"value,omitempty"`
	Audience        string  `json:"audience,omitempty"`
	Importance      float64 `json:"importance,omitempty"`
	EmotionalWeight float64 `json:"emotional_weight,omitempty"`
	Valence         float64 `json:"valence,omitempty"`
	SupersedesID    string  `json:"supersedes_id,omitempty"`
}

func (p preferenceProposalPayload) addInput() AddInput {
	return AddInput{
		Text: p.Text, Realm: p.Realm, Layer: p.Layer, Scope: "",
		Audience: p.Audience, Subject: p.Subject, Predicate: p.Predicate,
		Facet: p.Facet, Value: p.Value, Importance: p.Importance,
		EmotionalWeight: p.EmotionalWeight, Valence: p.Valence,
		SupersedesID: p.SupersedesID,
		SessionKey:   p.SessionKey, EvidenceText: p.Text,
		EvidenceRootType: "jsonl.tool_text",
		OriginEventID:    p.OriginEventID, OriginRevision: 1,
		Sensitivity: SensitivityForText(p.Text),
	}
}

var communicationPreferenceFacets = map[string]struct{}{
	"沟通风格":                {},
	"语气":                  {},
	"称呼":                  {},
	"回复风格":                {},
	"互动风格":                {},
	"communication":       {},
	"communication_style": {},
	"tone":                {},
	"style":               {},
}

// IsCommunicationPreference reports whether a memory tuple represents a
// communication-style preference that should go through owner approval rather
// than being written directly by the model. Regular hobbies/interests are not
// matched.
func IsCommunicationPreference(layer, predicate, facet string) bool {
	_ = layer
	if NormalizePredicate(predicate) != "偏好" {
		return false
	}
	f := strings.ToLower(strings.TrimSpace(facet))
	_, ok := communicationPreferenceFacets[f]
	return ok
}

// ProposePreferenceChange records a model-originated communication preference
// add or correction as a pending change plan in memory_change_plans. Only
// private chat contexts are allowed, and no Evolution path is touched.
func (svc *MemoryService) ProposePreferenceChange(
	ctx context.Context,
	mc MemoryContext,
	targetID string,
	in AddInput,
) (*ChangePlan, error) {
	mc = mc.Normalize()
	if mc.Purpose != PurposeChat || mc.ChatKind != ChatKindPrivate {
		return nil, fmt.Errorf("memstore: communication preference proposals require a private chat context")
	}
	if strings.TrimSpace(in.Text) == "" {
		return nil, fmt.Errorf("memstore: empty text")
	}
	if SensitivityForText(in.Text) == SensitivitySecret {
		return nil, fmt.Errorf("memstore: credentials and secrets are never stored in long-term memory")
	}
	if _, err := svc.authorizeWrite(ctx, mc, SensitivityForText(in.Text)); err != nil {
		return nil, err
	}

	layer := normalizeLayer(in.Layer)
	if layer != LayerProfile && layer != LayerRelationship {
		layer = LayerProfile
	}
	targetText := ""
	expectedRevision := int64(0)
	targetKind := "entry_new"
	action := "preference_add"
	supersedesID := in.SupersedesID
	audience := "private"
	if strings.TrimSpace(targetID) != "" {
		target, err := svc.store.Get(ctx, targetID)
		if err != nil {
			return nil, fmt.Errorf("memstore: target not found")
		}
		if target.DomainID != "" && target.DomainID != mc.DomainID {
			return nil, fmt.Errorf("memstore: target not found")
		}
		targetText = target.Text
		expectedRevision = target.RowRevision
		targetKind = "entry"
		action = "preference_correct"
		supersedesID = targetID
		audience = target.Audience
	}

	prop := preferenceProposalPayload{
		DomainID:        mc.DomainID,
		Channel:         mc.Channel,
		SessionKey:      mc.SessionKey,
		OriginEventID:   in.OriginEventID,
		TargetText:      targetText,
		Text:            in.Text,
		Realm:           in.Realm,
		Layer:           layer,
		Subject:         in.Subject,
		Predicate:       "偏好",
		Facet:           in.Facet,
		Value:           in.Value,
		Audience:        audience,
		Importance:      in.Importance,
		EmotionalWeight: in.EmotionalWeight,
		Valence:         in.Valence,
		SupersedesID:    supersedesID,
	}
	raw, err := json.Marshal(prop)
	if err != nil {
		return nil, err
	}
	return svc.insertChangePlan(ctx, action, targetKind, targetID, expectedRevision, raw, 24*time.Hour)
}

// insertChangePlan persists one pending plan. Callers must have validated the
// action-specific policy and authorization.
func (svc *MemoryService) insertChangePlan(
	ctx context.Context,
	action, targetKind, targetID string,
	expectedRevision int64,
	raw []byte,
	ttl time.Duration,
) (*ChangePlan, error) {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	now := svc.store.now()
	plan := &ChangePlan{
		PlanID:           "plan_" + randomUUID()[:12],
		Action:           action,
		TargetKind:       targetKind,
		TargetID:         targetID,
		ExpectedRevision: expectedRevision,
		ParamsDigest:     ContentHash(Normalize(string(raw))),
		Payload:          string(raw),
		Status:           "pending",
		ExpiresAt:        now + ttl.Milliseconds(),
		CreatedAt:        now,
	}
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()
	_, err := svc.store.db.ExecContext(ctx,
		`INSERT INTO memory_change_plans
		 (plan_id,action,target_kind,target_id,expected_revision,params_digest,payload,
		  status,expires_at,created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?)`,
		plan.PlanID, plan.Action, plan.TargetKind, plan.TargetID, plan.ExpectedRevision,
		plan.ParamsDigest, plan.Payload, plan.Status, plan.ExpiresAt, plan.CreatedAt)
	if err != nil {
		return nil, err
	}
	if err := svc.store.bumpRevisionLocked(ctx); err != nil {
		return nil, err
	}
	return plan, nil
}

func changePlanDomain(payload string) string {
	var meta struct {
		DomainID string `json:"domain_id"`
	}
	if err := json.Unmarshal([]byte(payload), &meta); err != nil {
		return ""
	}
	return strings.TrimSpace(meta.DomainID)
}

// ChangePlan is a one-shot previewed governance action. Owner plans are
// created through CreateChangePlan; model-originated boundary changes are
// created through ProposeBoundaryChange. Only an owner-approved plan executes
// (FR-05).
type ChangePlan struct {
	PlanID           string `json:"plan_id"`
	Action           string `json:"action"`
	TargetKind       string `json:"target_kind"`
	TargetID         string `json:"target_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	ParamsDigest     string `json:"params_digest"`
	Payload          string `json:"payload,omitempty"`
	Status           string `json:"status"`
	ApprovedBy       string `json:"approved_by,omitempty"`
	ExpiresAt        int64  `json:"expires_at"`
	CreatedAt        int64  `json:"created_at"`
	ExecutedAt       *int64 `json:"executed_at,omitempty"`
}

// CreateChangePlan previews an action and stores it as a pending plan.
func (svc *MemoryService) CreateChangePlan(
	ctx context.Context,
	mc MemoryContext,
	action, targetID string,
	payload any,
) (*ChangePlan, error) {
	if err := requireOwner(mc); err != nil {
		return nil, err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return nil, err
	}
	switch action {
	case "correct", "confirm", "forget", "reassign_audience", "set_relationship":
	default:
		return nil, fmt.Errorf("memstore: unsupported plan action %q", action)
	}
	var expectedRevision int64
	targetKind := "entry"
	if action == "set_relationship" {
		if strings.TrimSpace(targetID) == "" {
			return nil, fmt.Errorf("memstore: relationship plans need a key")
		}
		targetKind = "relationship"
	} else {
		target, err := svc.store.Get(ctx, targetID)
		if err != nil {
			return nil, fmt.Errorf("memstore: target not found")
		}
		if target.DomainID != "" && target.DomainID != mc.DomainID {
			return nil, fmt.Errorf("memstore: target not found")
		}
		expectedRevision = target.RowRevision
	}
	var raw []byte
	if action == "correct" || action == "reassign_audience" {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		var in AddInput
		if err := json.Unmarshal(encoded, &in); err != nil {
			return nil, err
		}
		// Internal governance fields never enter a persisted plan.
		in.Force = false
		in.BypassForgetTombstone = false
		in.ForceStatus = ""
		in.PinnedCore = false
		in.SourceConfirmed = false
		in.DomainID = ""
		in.OriginEventID = ""
		in.EvidenceRoot = ""
		in.EvidenceRootType = ""
		in.ConfirmationEventID = ""
		in.SessionKey = ""
		in.MessageID = nil
		in.ConversationID = ""
		in.SourceType = SourceManual
		raw, err = json.Marshal(in)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		raw, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	}
	return svc.insertChangePlan(ctx, action, targetKind, targetID, expectedRevision, raw, 10*time.Minute)
}

// GetChangePlan loads one plan.
func (svc *MemoryService) GetChangePlan(ctx context.Context, planID string) (*ChangePlan, error) {
	var p ChangePlan
	var executed sql.NullInt64
	err := svc.store.db.QueryRowContext(ctx,
		`SELECT plan_id,action,target_kind,target_id,expected_revision,params_digest,payload,
		        status,approved_by,expires_at,created_at,executed_at
		 FROM memory_change_plans WHERE plan_id=?`, planID).
		Scan(&p.PlanID, &p.Action, &p.TargetKind, &p.TargetID, &p.ExpectedRevision,
			&p.ParamsDigest, &p.Payload, &p.Status, &p.ApprovedBy, &p.ExpiresAt,
			&p.CreatedAt, &executed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("memstore: plan %q not found", planID)
	}
	if err != nil {
		return nil, err
	}
	if executed.Valid {
		v := executed.Int64
		p.ExecutedAt = &v
	}
	return &p, nil
}

// ApproveChangePlan executes a pending plan after re-validating the target
// revision. Stale plans return a conflict instead of overwriting newer data.
func (svc *MemoryService) ApproveChangePlan(
	ctx context.Context,
	mc MemoryContext,
	planID, approver string,
) (*ChangePlan, error) {
	mc = mc.Normalize()
	if mc.ChatKind != ChatKindAdmin {
		return nil, fmt.Errorf("memstore: plan approval requires the dashboard/admin context")
	}
	if err := svc.store.RequireOperational(ctx); err != nil {
		return nil, err
	}
	p, err := svc.GetChangePlan(ctx, planID)
	if err != nil {
		return nil, err
	}
	now := svc.store.now()
	if p.Status != "pending" {
		return nil, fmt.Errorf("memstore: plan %q is %s, not pending", planID, p.Status)
	}
	if got := ContentHash(Normalize(p.Payload)); got != p.ParamsDigest {
		return nil, fmt.Errorf("memstore: plan payload digest mismatch")
	}
	if now > p.ExpiresAt {
		svc.store.mu.Lock()
		if _, uerr := svc.store.db.ExecContext(ctx,
			`UPDATE memory_change_plans SET status='expired', payload='' WHERE plan_id=?`, planID); uerr == nil {
			_ = svc.store.bumpRevisionLocked(ctx)
		}
		svc.store.mu.Unlock()
		return nil, fmt.Errorf("memstore: plan %q expired; create a new preview", planID)
	}
	if p.Action == "boundary_add" || p.Action == "boundary_correct" ||
		p.Action == "preference_add" || p.Action == "preference_correct" {
		if domainID := changePlanDomain(p.Payload); domainID != "" {
			mc.DomainID = domainID
		}
	}
	if p.Action != "set_relationship" && p.Action != "boundary_add" && p.Action != "preference_add" {
		target, err := svc.store.Get(ctx, p.TargetID)
		if err != nil {
			return nil, fmt.Errorf("memstore: target no longer exists")
		}
		if target.DomainID != mc.DomainID {
			return nil, fmt.Errorf("memstore: plan target belongs to another domain")
		}
		if target.RowRevision != p.ExpectedRevision {
			svc.store.mu.Lock()
			if res, uerr := svc.store.db.ExecContext(
				ctx,
				`UPDATE memory_change_plans SET status='blocked' WHERE plan_id=? AND status='pending'`,
				planID,
			); uerr == nil {
				if n, _ := res.RowsAffected(); n > 0 {
					_ = svc.store.bumpRevisionLocked(ctx)
				}
			}
			svc.store.mu.Unlock()
			return nil, fmt.Errorf("memstore: target changed since preview (revision %d != %d)",
				target.RowRevision, p.ExpectedRevision)
		}
	}

	// Claim the plan atomically before any side effect, persisting the approver
	// now so a crash after this point can still be audited and recovered.
	res, err := svc.store.db.ExecContext(ctx,
		`UPDATE memory_change_plans SET status='executing', approved_by=?
		 WHERE plan_id=? AND status='pending'`, approver, planID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, fmt.Errorf("memstore: plan %q was already claimed", planID)
	}
	ctx = WithAudit(ctx, "dashboard@"+approver, p.PlanID)

	switch p.Action {
	case "forget":
		if _, err := svc.store.ForgetAtRevision(ctx, p.TargetID, false, p.ExpectedRevision); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
	case "confirm":
		if err := svc.store.Confirm(ctx, p.TargetID, "plan approval"); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
	case "boundary_add":
		var prop boundaryProposalPayload
		if err := json.Unmarshal([]byte(p.Payload), &prop); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		in := prop.addInput()
		if in.DomainID == "" {
			in.DomainID = mc.DomainID
		}
		in.Layer = LayerBoundary
		in.SourceType = SourceManual
		in.SourceConfirmed = true
		res, err := svc.store.Add(ctx, in)
		if err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		if res.Action == "blocked_forget" {
			err := fmt.Errorf("memstore: boundary proposal targets forgotten content")
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
	case "boundary_correct":
		var prop boundaryProposalPayload
		if err := json.Unmarshal([]byte(p.Payload), &prop); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		in := prop.addInput()
		in.Layer = LayerBoundary
		in.SourceType = SourceManual
		in.SourceConfirmed = true
		in.Force = true
		res, err := svc.store.CorrectAtRevision(ctx, p.TargetID, in, p.ExpectedRevision)
		if err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		if res.Action == "blocked_forget" {
			err := fmt.Errorf("memstore: boundary proposal targets forgotten content")
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
	case "preference_add":
		var prop preferenceProposalPayload
		if err := json.Unmarshal([]byte(p.Payload), &prop); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		in := prop.addInput()
		if in.DomainID == "" {
			in.DomainID = mc.DomainID
		}
		in.Predicate = "偏好"
		in.SourceType = SourceManual
		in.SourceConfirmed = true
		res, err := svc.store.Add(ctx, in)
		if err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		if res.Action == "blocked_forget" {
			err := fmt.Errorf("memstore: preference proposal targets forgotten content")
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
	case "preference_correct":
		var prop preferenceProposalPayload
		if err := json.Unmarshal([]byte(p.Payload), &prop); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		in := prop.addInput()
		in.Predicate = "偏好"
		in.SourceType = SourceManual
		in.SourceConfirmed = true
		res, err := svc.store.CorrectAtRevision(ctx, p.TargetID, in, p.ExpectedRevision)
		if err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		if res.Action == "blocked_forget" {
			err := fmt.Errorf("memstore: preference proposal targets forgotten content")
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
	case "correct":
		var in AddInput
		if err := json.Unmarshal([]byte(p.Payload), &in); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		if _, err := svc.store.CorrectAtRevision(ctx, p.TargetID, in, p.ExpectedRevision); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
	case "reassign_audience":
		var in AddInput
		if err := json.Unmarshal([]byte(p.Payload), &in); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		target, err := svc.store.Get(ctx, p.TargetID)
		if err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		in.Force = in.Force || target.PinnedCore
		if _, err := svc.store.Update(ctx, p.TargetID, in); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
	case "set_relationship":
		var rawUpdate struct {
			Key           string  `json:"Key"`
			Value         string  `json:"Value"`
			Confidence    float64 `json:"Confidence"`
			ExpiresAt     *int64  `json:"ExpiresAt"`
			DomainID      string  `json:"DomainID"`
			Realm         string  `json:"Realm"`
			Audience      string  `json:"Audience"`
			SourceEventID string  `json:"SourceEventID"`
			ClearExpiry   bool    `json:"ClearExpiry"`
		}
		if err := json.Unmarshal([]byte(p.Payload), &rawUpdate); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
		u := RelationshipUpdate(rawUpdate)
		if strings.TrimSpace(u.Key) == "" {
			u.Key = p.TargetID
		}
		u.DomainID = mc.DomainID
		if err := svc.store.SetRelationshipFull(ctx, u); err != nil {
			svc.markPlanFailed(ctx, planID, err)
			return nil, err
		}
	}
	svc.store.mu.Lock()
	_, err = svc.store.db.ExecContext(ctx,
		`UPDATE memory_change_plans SET status='executed', approved_by=?, executed_at=?,
		 payload='' WHERE plan_id=?`, approver, now, planID)
	if err == nil {
		err = svc.store.bumpRevisionLocked(ctx)
	}
	svc.store.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return svc.GetChangePlan(ctx, planID)
}

// RejectChangePlan discards a pending plan without executing it.
func (svc *MemoryService) RejectChangePlan(
	ctx context.Context,
	mc MemoryContext,
	planID, approver string,
) (*ChangePlan, error) {
	mc = mc.Normalize()
	if mc.ChatKind != ChatKindAdmin {
		return nil, fmt.Errorf("memstore: plan rejection requires the dashboard/admin context")
	}
	p, err := svc.GetChangePlan(ctx, planID)
	if err != nil {
		return nil, err
	}
	if p.Status != "pending" {
		return nil, fmt.Errorf("memstore: plan %q is %s, not pending", planID, p.Status)
	}
	svc.store.mu.Lock()
	res, execErr := svc.store.db.ExecContext(ctx,
		`UPDATE memory_change_plans SET status='rejected', approved_by=?, payload=''
		 WHERE plan_id=? AND status='pending'`, approver, planID)
	err = execErr
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			err = svc.store.bumpRevisionLocked(ctx)
		}
	}
	svc.store.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return svc.GetChangePlan(ctx, planID)
}

func (svc *MemoryService) markPlanFailed(ctx context.Context, planID string, cause error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()
	if res, err := svc.store.db.ExecContext(ctx,
		`UPDATE memory_change_plans SET status='failed' WHERE plan_id=? AND status='executing'`, planID); err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			_ = svc.store.bumpRevisionLocked(ctx)
		}
	}
}

// ListChangePlans lists plans by status for the dashboard inbox.
func (svc *MemoryService) ListChangePlans(ctx context.Context, status string, limit int) ([]ChangePlan, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT plan_id,action,target_kind,target_id,expected_revision,params_digest,payload,
	             status,approved_by,expires_at,created_at,executed_at
	      FROM memory_change_plans`
	args := []any{}
	if strings.TrimSpace(status) != "" {
		q += ` WHERE status=?`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := svc.store.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChangePlan{}
	for rows.Next() {
		var p ChangePlan
		var executed sql.NullInt64
		if err := rows.Scan(&p.PlanID, &p.Action, &p.TargetKind, &p.TargetID,
			&p.ExpectedRevision, &p.ParamsDigest, &p.Payload, &p.Status, &p.ApprovedBy,
			&p.ExpiresAt, &p.CreatedAt, &executed); err != nil {
			return nil, err
		}
		if executed.Valid {
			v := executed.Int64
			p.ExecutedAt = &v
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// EnsureDomain creates or updates a permission domain through the owner-only governed path.
func (svc *MemoryService) EnsureDomain(ctx context.Context, mc MemoryContext, d Domain) error {
	if err := requireOwner(mc); err != nil {
		return err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return err
	}
	return svc.store.EnsureDomain(svc.auditContext(ctx, mc), d)
}

// CreateCluster creates a memory cluster through the owner-only governed path.
func (svc *MemoryService) CreateCluster(ctx context.Context, mc MemoryContext, c Cluster) (*Cluster, error) {
	if err := requireOwner(mc); err != nil {
		return nil, err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return nil, err
	}
	return svc.store.CreateCluster(svc.auditContext(ctx, mc), c)
}

// AddClusterMembers adds entries to a memory cluster through the owner-only governed path.
func (svc *MemoryService) AddClusterMembers(
	ctx context.Context,
	mc MemoryContext,
	clusterID string,
	entryIDs []string,
) error {
	if err := requireOwner(mc); err != nil {
		return err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return err
	}
	return svc.store.AddClusterMembers(svc.auditContext(ctx, mc), clusterID, entryIDs)
}

// LoadCapsule renders a scene capsule scoped to the caller's trusted domain,
// channel and chat kind.
func (svc *MemoryService) LoadCapsule(
	ctx context.Context,
	mc MemoryContext,
	clusterID string,
	budget int,
) (CapsuleResult, error) {
	mc, err := svc.authorizeRead(ctx, mc)
	if err != nil {
		return CapsuleResult{}, err
	}
	return svc.store.LoadCapsuleForDomain(
		ctx,
		clusterID,
		mc.DomainID,
		mc.Channel,
		mc.ChatKind,
		svc.cfg.PrivateChannelExclusions,
		svc.cfg.InjectFictional,
		budget,
	)
}

// GenerateSummary builds a summary version for a cluster through the owner-only governed path.
func (svc *MemoryService) GenerateSummary(
	ctx context.Context,
	mc MemoryContext,
	clusterID string,
	summarizer Summarizer,
) (*SummaryVersion, error) {
	if err := requireOwner(mc); err != nil {
		return nil, err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return nil, err
	}
	return svc.store.GenerateSummary(svc.auditContext(ctx, mc), clusterID, summarizer)
}

// CreateCommitment records a commitment through the owner-only governed path.
func (svc *MemoryService) CreateCommitment(ctx context.Context, mc MemoryContext, c Commitment) (*Commitment, error) {
	if err := requireOwner(mc); err != nil {
		return nil, err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return nil, err
	}
	return svc.store.CreateCommitment(svc.auditContext(ctx, mc), c)
}

// ProposeCommitment lets a private chat turn propose a commitment for owner
// review. The status is always forced to CommitmentProposed and scoped to the
// caller's domain so a model cannot self-confirm or close a promise.
func (svc *MemoryService) ProposeCommitment(ctx context.Context, mc MemoryContext, c Commitment) (*Commitment, error) {
	if strings.TrimSpace(c.Text) == "" {
		return nil, fmt.Errorf("memstore: commitment text is required")
	}
	sensitivity := SensitivityForText(c.Text)
	if sensitivity == SensitivitySecret {
		return nil, fmt.Errorf("memstore: credentials and secrets are never stored in long-term memory")
	}
	mc, err := svc.authorizeWrite(ctx, mc, sensitivity)
	if err != nil {
		return nil, err
	}
	c.DomainID = mc.DomainID
	c.Status = CommitmentProposed
	c.FulfilledBy = ""
	return svc.store.CreateCommitment(svc.auditContext(ctx, mc), c)
}

// ListCommitments returns commitments visible within the caller's domain.
func (svc *MemoryService) ListCommitments(
	ctx context.Context,
	mc MemoryContext,
	includeClosed bool,
) ([]Commitment, error) {
	mc, err := svc.authorizeRead(ctx, mc)
	if err != nil {
		return nil, err
	}
	return svc.store.ListCommitments(ctx, mc.DomainID, includeClosed)
}

// UpdateCommitmentStatus transitions a commitment status through the owner-only governed path.
func (svc *MemoryService) UpdateCommitmentStatus(
	ctx context.Context,
	mc MemoryContext,
	id, status, evidence string,
) (*Commitment, error) {
	if err := requireOwner(mc); err != nil {
		return nil, err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return nil, err
	}
	return svc.store.UpdateCommitmentStatus(svc.auditContext(ctx, mc), id, status, evidence)
}

// RecordRecallFeedback records owner feedback on a recall through the governed path.
func (svc *MemoryService) RecordRecallFeedback(ctx context.Context, mc MemoryContext, recallID, feedback string) error {
	if err := requireOwner(mc); err != nil {
		return err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return err
	}
	return svc.store.RecordRecallFeedback(svc.auditContext(ctx, mc), recallID, feedback)
}

// Compact archives expired and low-value memories through the owner-only governed path.
func (svc *MemoryService) Compact(ctx context.Context, mc MemoryContext, retentionDays int) (int, error) {
	if err := requireOwner(mc); err != nil {
		return 0, err
	}
	mc, err := svc.authorizeWrite(ctx, mc, "")
	if err != nil {
		return 0, err
	}
	return svc.store.Compact(svc.auditContext(ctx, mc), retentionDays)
}

// RequeueJob requeues a blocked/failed/canceled cleanup job without requiring operational readiness.
func (svc *MemoryService) RequeueJob(ctx context.Context, mc MemoryContext, jobID string) (*Job, error) {
	if err := requireOwner(mc); err != nil {
		return nil, err
	}
	return svc.store.RequeueJob(svc.auditContext(ctx, mc), jobID)
}

// MarkOriginUnavailable marks an origin event unavailable without requiring operational readiness.
func (svc *MemoryService) MarkOriginUnavailable(ctx context.Context, mc MemoryContext, eventID string) error {
	if err := requireOwner(mc); err != nil {
		return err
	}
	return svc.store.MarkOriginUnavailable(svc.auditContext(ctx, mc), eventID)
}

// ApplyRepairGuarded applies a guarded reclassification repair without requiring operational readiness.
func (svc *MemoryService) ApplyRepairGuarded(
	ctx context.Context,
	mc MemoryContext,
	filter RepairFilter,
	target RepairTarget,
	guard *RepairGuard,
) (int, string, error) {
	if err := requireOwner(mc); err != nil {
		return 0, "", err
	}
	return svc.store.ApplyRepairGuarded(svc.auditContext(ctx, mc), filter, target, guard)
}

// ApplyMigration runs explicit schema migration from the admin/dashboard context.
func (svc *MemoryService) ApplyMigration(ctx context.Context, mc MemoryContext) (MigrationReport, error) {
	if err := requireOwner(mc); err != nil {
		return MigrationReport{}, err
	}
	if mc.Normalize().ChatKind != ChatKindAdmin {
		return MigrationReport{}, fmt.Errorf("memstore: migration requires the dashboard/admin context")
	}
	return svc.store.ApplyMigration(svc.auditContext(ctx, mc))
}

// ApplyUpgrade runs the explicit upgrade wizard from the admin/dashboard context.
func (svc *MemoryService) ApplyUpgrade(ctx context.Context, mc MemoryContext) (UpgradeReport, error) {
	if err := requireOwner(mc); err != nil {
		return UpgradeReport{}, err
	}
	if mc.Normalize().ChatKind != ChatKindAdmin {
		return UpgradeReport{}, fmt.Errorf("memstore: upgrade requires the dashboard/admin context")
	}
	return svc.store.ApplyUpgrade(svc.auditContext(ctx, mc))
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
