package config

import (
	"encoding/json"
	"math/rand"
	"slices"
	"strings"
	"sync/atomic"
)

// rrCounter is a global counter for round-robin load balancing across models.
var rrCounter atomic.Uint64

// CurrentVersion is the latest config schema version
const CurrentVersion = 3

func init() {
	initChannel()
}

// Config is the current config structure with version support.
type Config struct {
	// Config schema version for migration.
	Version   int             `json:"version"             yaml:"-"`
	Isolation IsolationConfig `json:"isolation,omitempty" yaml:"-"`
	Agents    AgentsConfig    `json:"agents"              yaml:"-"`
	Session   SessionConfig   `json:"session,omitempty"   yaml:"-"`
	Evolution EvolutionConfig `json:"evolution,omitempty" yaml:"-"`
	Channels  ChannelsConfig  `json:"channel_list"        yaml:"channel_list"`
	ModelList SecureModelList `json:"model_list"          yaml:"model_list"` // New model-centric provider configuration
	Gateway   GatewayConfig   `json:"gateway"             yaml:"-"`
	Events    EventsConfig    `json:"events,omitempty"    yaml:"-"`
	Hooks     HooksConfig     `json:"hooks,omitempty"     yaml:"-"`
	Tools     ToolsConfig     `json:"tools"               yaml:",inline"`
	Heartbeat HeartbeatConfig `json:"heartbeat"           yaml:"-"`
	Devices   DevicesConfig   `json:"devices"             yaml:"-"`
	Voice     VoiceConfig     `json:"voice"               yaml:"voice"`
	Memory    MemoryConfig    `json:"memory,omitempty"    yaml:"-"`
	// UsageBudget configures optional token budget circuit breakers.
	UsageBudget UsageBudgetConfig `json:"usage_budget,omitempty" yaml:"-"`
	// ProactiveDelivery exposes a stable botId+targetId outbound API and the
	// optional web-session mirror. Disabled by default.
	ProactiveDelivery ProactiveDeliveryConfig `json:"proactive_delivery,omitempty" yaml:"-"`
	// BuildInfo contains build-time version information
	BuildInfo BuildInfo `json:"build_info,omitempty" yaml:"-"`
}

// configPersistView is a shallow serialization projection of Config without
// non-serializable runtime fields (such as atomic caches) so SaveConfig can
// filter virtual models without mutating cfg.ModelList in place.
type configPersistView struct {
	Version           int                     `json:"version"                      yaml:"-"`
	Isolation         IsolationConfig         `json:"isolation,omitempty"          yaml:"-"`
	Agents            AgentsConfig            `json:"agents"                       yaml:"-"`
	Session           SessionConfig           `json:"session,omitempty"            yaml:"-"`
	Evolution         EvolutionConfig         `json:"evolution,omitempty"          yaml:"-"`
	Channels          ChannelsConfig          `json:"channel_list"                 yaml:"channel_list"`
	ModelList         SecureModelList         `json:"model_list"                   yaml:"model_list"`
	Gateway           GatewayConfig           `json:"gateway"                      yaml:"-"`
	Events            EventsConfig            `json:"events,omitempty"             yaml:"-"`
	Hooks             HooksConfig             `json:"hooks,omitempty"              yaml:"-"`
	Tools             ToolsConfig             `json:"tools"                        yaml:",inline"`
	Heartbeat         HeartbeatConfig         `json:"heartbeat"                    yaml:"-"`
	Devices           DevicesConfig           `json:"devices"                      yaml:"-"`
	Voice             VoiceConfig             `json:"voice"                        yaml:"voice"`
	Memory            MemoryConfig            `json:"memory,omitempty"             yaml:"-"`
	UsageBudget       UsageBudgetConfig       `json:"usage_budget,omitempty"       yaml:"-"`
	ProactiveDelivery ProactiveDeliveryConfig `json:"proactive_delivery,omitempty" yaml:"-"`
	BuildInfo         BuildInfo               `json:"build_info,omitempty"         yaml:"-"`
}

func newConfigPersistView(cfg *Config, version int, models SecureModelList) configPersistView {
	return configPersistView{
		Version:           version,
		Isolation:         cfg.Isolation,
		Agents:            cfg.Agents,
		Session:           cfg.Session,
		Evolution:         cfg.Evolution,
		Channels:          cfg.Channels,
		ModelList:         models,
		Gateway:           cfg.Gateway,
		Events:            cfg.Events,
		Hooks:             cfg.Hooks,
		Tools:             cfg.Tools,
		Heartbeat:         cfg.Heartbeat,
		Devices:           cfg.Devices,
		Voice:             cfg.Voice,
		Memory:            cfg.Memory,
		UsageBudget:       cfg.UsageBudget,
		ProactiveDelivery: cfg.ProactiveDelivery,
		BuildInfo:         cfg.BuildInfo,
	}
}

// UsageBudgetConfig configures optional token budget circuit breakers.
// Zero values leave budget enforcement disabled for backward compatibility.
type UsageBudgetConfig struct {
	Enabled           bool  `json:"enabled,omitempty"`
	DailyTokenLimit   int64 `json:"daily_token_limit,omitempty"`
	PerTurnTokenLimit int64 `json:"per_turn_token_limit,omitempty"`
}

// MemoryConfig controls the SQLite-backed long-term memory subsystem.
type MemoryConfig struct {
	Enabled                  bool     `json:"enabled"`
	DBPath                   string   `json:"db_path,omitempty"`
	BudgetTokens             int      `json:"budget_tokens,omitempty"`
	AutoExtract              bool     `json:"auto_extract"`
	ExtractModel             string   `json:"extract_model,omitempty"`
	PrivateChannelExclusions []string `json:"private_channel_exclusions,omitempty"`
	// Deprecated since 0.7.3: the value is ignored and every channel reads
	// private memories by default (opt out via PrivateChannelExclusions). The
	// field must stay defined so config files written by 0.7.2 and earlier
	// still pass strict unknown-field validation.
	PrivateChannels       []string `json:"private_channels,omitempty"`
	InjectFictional       bool     `json:"inject_fictional"`
	ReviewRequired        bool     `json:"review_required"`
	EpisodicRetentionDays int      `json:"episodic_retention_days,omitempty"`

	// V4 (schema 4) policy switches. All are opt-in: a missing field keeps the
	// safe default, so an old config file never silently enables external
	// processing or proactive delivery.
	SensitivityCapture              string `json:"sensitivity_capture,omitempty"` // off|explicit_only|on
	LedgerPath                      string `json:"ledger_path,omitempty"`
	SummaryEnabled                  bool   `json:"summary_enabled,omitempty"`
	LLMExtractionEnabled            bool   `json:"llm_extraction_enabled,omitempty"`
	SemanticRetrievalEnabled        bool   `json:"semantic_retrieval_enabled,omitempty"`
	ProactiveRecallEnabled          bool   `json:"proactive_recall_enabled,omitempty"`
	ProactiveDailyLimit             int    `json:"proactive_daily_limit,omitempty"`
	ProactiveTopicCooldownDays      int    `json:"proactive_topic_cooldown_days,omitempty"`
	ProactiveSilenceHours           int    `json:"proactive_silence_hours,omitempty"`
	ProactiveAnniversaryAdvanceDays int    `json:"proactive_anniversary_advance_days,omitempty"`
	EmbeddingModel                  string `json:"embedding_model,omitempty"`
	// Retrieval guardrails for the optional hybrid. Values are clamped to
	// [0,1]; zero keeps the built-in defaults.
	SemanticMinSimilarity float64       `json:"semantic_min_similarity,omitempty"`
	RetrievalMinScore     float64       `json:"retrieval_min_score,omitempty"`
	DomainRoutes          []DomainRoute `json:"domain_routes,omitempty"`
	AllowedChatRecipients []string      `json:"allowed_chat_recipients,omitempty"`
	AllowToolForwarding   bool          `json:"allow_tool_forwarding,omitempty"`

	// BoundaryProposalChannels is the allow-list of web chat channel names
	// whose model-originated boundary changes are recorded as pending plans.
	// Only channels whose configured type is pico can be proposed from. A nil
	// value keeps the default ["pico"]; an explicit empty list disables the
	// proposal path.
	BoundaryProposalChannels []string `json:"boundary_proposal_channels"`

	// Companion state (0.9.22+). All opt-in and off by default: an old config
	// file keeps the previous behaviour, with no extra writes or prompt blocks.
	CompanionMoodEnabled       bool `json:"companion_mood_enabled,omitempty"`
	CompanionMoodHalfLifeHours int  `json:"companion_mood_half_life_hours,omitempty"`
	RelationshipStageEnabled   bool `json:"relationship_stage_enabled,omitempty"`
	NarrativeEnabled           bool `json:"narrative_enabled,omitempty"`

	// Backup policy (1.1.3+). Retention defaults to 2 and automatic backups
	// stay off, so an old config file never starts writing archives.
	BackupRetention     int  `json:"backup_retention,omitempty"`
	BackupAutoEnabled   bool `json:"backup_auto_enabled,omitempty"`
	BackupIntervalHours int  `json:"backup_interval_hours,omitempty"`
}

// EffectiveCompanionMoodHalfLifeHours returns the mood decay half-life,
// defaulting to 12 hours when unset or outside the supported 1-72h range.
// EffectiveBackupRetention returns the number of memory/full archives to keep.
func (c MemoryConfig) EffectiveBackupRetention() int {
	if c.BackupRetention < 1 || c.BackupRetention > 20 {
		return 2
	}
	return c.BackupRetention
}

// EffectiveBackupIntervalHours returns the automatic backup interval.
func (c MemoryConfig) EffectiveBackupIntervalHours() int {
	if c.BackupIntervalHours < 1 || c.BackupIntervalHours > 720 {
		return 24
	}
	return c.BackupIntervalHours
}

func (c MemoryConfig) EffectiveCompanionMoodHalfLifeHours() int {
	if c.CompanionMoodHalfLifeHours < 1 || c.CompanionMoodHalfLifeHours > 72 {
		return 12
	}
	return c.CompanionMoodHalfLifeHours
}

const (
	// DefaultSemanticMinSimilarity is the minimum cosine required for a
	// semantic candidate. Embedding models differ, so deployments can override
	// it; this value is the conservative built-in default.
	DefaultSemanticMinSimilarity = 0.50
	// DefaultRetrievalMinScore filters weak final candidates so a query with no
	// real answer returns an empty result instead of a fabricated top-k.
	DefaultRetrievalMinScore = 0.12
)

// EffectiveSemanticMinSimilarity returns the configured semantic floor,
// clamped to [0,1], or the built-in default when unset.
func (c MemoryConfig) EffectiveSemanticMinSimilarity() float64 {
	if c.SemanticMinSimilarity <= 0 {
		return DefaultSemanticMinSimilarity
	}
	if c.SemanticMinSimilarity > 1 {
		return 1
	}
	return c.SemanticMinSimilarity
}

// EffectiveRetrievalMinScore returns the configured final-score floor,
// clamped to [0,1], or the built-in default when unset.
func (c MemoryConfig) EffectiveRetrievalMinScore() float64 {
	if c.RetrievalMinScore <= 0 {
		return DefaultRetrievalMinScore
	}
	if c.RetrievalMinScore > 1 {
		return 1
	}
	return c.RetrievalMinScore
}

// EffectiveProactiveSilenceHours returns the configured silence threshold for
// proactive greetings, defaulting to 72 hours when unset.
func (c MemoryConfig) EffectiveProactiveSilenceHours() int {
	if c.ProactiveSilenceHours <= 0 {
		return 72
	}
	return c.ProactiveSilenceHours
}

// EffectiveProactiveAnniversaryAdvanceDays returns the reminder window in days
// before a birthday or anniversary. Zero means unset (default 3 days), negative
// values disable advance warning (0), and values above 30 are capped at 30.
func (c MemoryConfig) EffectiveProactiveAnniversaryAdvanceDays() int {
	if c.ProactiveAnniversaryAdvanceDays == 0 {
		return 3
	}
	if c.ProactiveAnniversaryAdvanceDays < 0 {
		return 0
	}
	if c.ProactiveAnniversaryAdvanceDays > 30 {
		return 30
	}
	return c.ProactiveAnniversaryAdvanceDays
}

// EffectiveBoundaryProposalChannels resolves the configured web-chat allow-list.
// A nil value keeps the historical default of the built-in pico channel; an
// explicit empty slice disables boundary proposals. Only channel instances
// whose configured type is pico are returned, so an IM adapter cannot be
// admitted merely by naming it "pico".
func (c *Config) EffectiveBoundaryProposalChannels() []string {
	if c == nil {
		return nil
	}
	names := c.Memory.BoundaryProposalChannels
	if names == nil {
		names = []string{ChannelPico}
	}
	out := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		bc := c.Channels.Get(name)
		if bc == nil {
			// The built-in pico channel may be created lazily by the launcher.
			if strings.EqualFold(name, ChannelPico) {
				out = append(out, name)
			}
			continue
		}
		if strings.EqualFold(strings.TrimSpace(bc.Type), ChannelPico) {
			out = append(out, name)
		}
	}
	return out
}

// DomainRoute maps one channel (optionally one chat) to a memory domain.
// Routes are owner configuration: the model cannot select a domain, and an
// unrouted request keeps the isolated legacy_unassigned partition. An exact
// channel+chat_id route wins over a channel-wide route.
type DomainRoute struct {
	Channel  string `json:"channel,omitempty"`
	ChatID   string `json:"chat_id,omitempty"`
	DomainID string `json:"domain_id"`
}

type EvolutionConfig struct {
	Enabled         bool     `json:"enabled,omitempty"`
	Mode            string   `json:"mode,omitempty"`
	StateDir        string   `json:"state_dir,omitempty"`
	MinTaskCount    int      `json:"min_task_count,omitempty"`
	MinSuccessRatio float64  `json:"min_success_ratio,omitempty"`
	ColdPathTrigger string   `json:"cold_path_trigger,omitempty"`
	ColdPathTimes   []string `json:"cold_path_times,omitempty"`
	// LLMEnabled is a separate opt-in switch for sending evolution evidence to
	// a model. It defaults to false (local heuristics only).
	LLMEnabled bool `json:"llm_enabled,omitempty"`
	// LLMAllowedReceivers lists authorized receiver identities in provider or
	// provider/model form. Empty means no external model calls.
	LLMAllowedReceivers FlexibleStringSlice `json:"llm_allowed_receivers,omitempty"`
	// Deprecated: use MinTaskCount.
	MinCaseCount int `json:"min_case_count,omitempty"`
	// Deprecated: use MinSuccessRatio.
	MinSuccessRate float64 `json:"min_success_rate,omitempty"`
}

func (c EvolutionConfig) MarshalJSON() ([]byte, error) {
	out := struct {
		Enabled             bool     `json:"enabled,omitempty"`
		Mode                string   `json:"mode,omitempty"`
		StateDir            string   `json:"state_dir,omitempty"`
		MinTaskCount        int      `json:"min_task_count,omitempty"`
		MinSuccessRatio     float64  `json:"min_success_ratio,omitempty"`
		ColdPathTrigger     string   `json:"cold_path_trigger,omitempty"`
		ColdPathTimes       []string `json:"cold_path_times,omitempty"`
		LLMEnabled          bool     `json:"llm_enabled,omitempty"`
		LLMAllowedReceivers []string `json:"llm_allowed_receivers,omitempty"`
	}{
		Enabled:             c.Enabled,
		Mode:                c.Mode,
		StateDir:            c.StateDir,
		MinTaskCount:        c.EffectiveMinTaskCount(),
		MinSuccessRatio:     c.EffectiveMinSuccessRatio(),
		ColdPathTrigger:     strings.TrimSpace(c.ColdPathTrigger),
		ColdPathTimes:       c.EffectiveColdPathTimes(),
		LLMEnabled:          c.LLMEnabled,
		LLMAllowedReceivers: []string(c.LLMAllowedReceivers),
	}
	if !out.Enabled {
		out.Mode = ""
		out.ColdPathTrigger = ""
		out.ColdPathTimes = nil
	}
	return json.Marshal(out)
}

func (c EvolutionConfig) EffectiveMode() string {
	if !c.Enabled {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(c.Mode)) {
	case "draft":
		return "draft"
	case "apply":
		return "apply"
	case "", "observe":
		return "observe"
	default:
		return "observe"
	}
}

func (c EvolutionConfig) RunsColdPathAutomatically() bool {
	return c.RunsColdPathAfterTurn() || c.RunsColdPathScheduled()
}

func (c EvolutionConfig) ColdPathTriggerMode() string {
	if c.EffectiveMode() != "draft" && c.EffectiveMode() != "apply" {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(c.ColdPathTrigger)) {
	case "", "after_turn":
		return "after_turn"
	case "scheduled":
		return "scheduled"
	case "manual", "none", "off":
		return "manual"
	default:
		return "after_turn"
	}
}

func (c EvolutionConfig) RunsColdPathAfterTurn() bool {
	return c.ColdPathTriggerMode() == "after_turn"
}

func (c EvolutionConfig) RunsColdPathScheduled() bool {
	return c.ColdPathTriggerMode() == "scheduled"
}

func (c EvolutionConfig) EffectiveMinTaskCount() int {
	if c.MinTaskCount > 0 {
		return c.MinTaskCount
	}
	if c.MinCaseCount > 0 {
		return c.MinCaseCount
	}
	return 2
}

func (c EvolutionConfig) EffectiveMinSuccessRatio() float64 {
	if c.MinSuccessRatio > 0 {
		return c.MinSuccessRatio
	}
	if c.MinSuccessRate > 0 {
		return c.MinSuccessRate
	}
	return 0.7
}

func (c EvolutionConfig) EffectiveColdPathTimes() []string {
	out := make([]string, 0, len(c.ColdPathTimes))
	for _, value := range c.ColdPathTimes {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		out = append(out, value)
	}
	return out
}

func (c EvolutionConfig) AutoAppliesDrafts() bool {
	return c.EffectiveMode() == "apply"
}

// IsolationConfig controls subprocess isolation for commands started by PicoClaw.
// It is applied by the isolation package rather than by sandboxing the main process.
type IsolationConfig struct {
	Enabled     bool         `json:"enabled,omitempty"`
	ExposePaths []ExposePath `json:"expose_paths,omitempty"`
}

// ExposePath describes a host path that should remain visible inside the isolated
// child-process environment. This is currently implemented on Linux only.
type ExposePath struct {
	Source string `json:"source"`
	Target string `json:"target,omitempty"`
	Mode   string `json:"mode"`
}

// FilterSensitiveData filters sensitive values from content before sending to LLM.
// This prevents the LLM from seeing its own credentials.
// Uses strings.Replacer for O(n+m) performance (computed once per SecurityConfig).
// Short content (below FilterMinLength) is returned unchanged for performance.
func (c *Config) FilterSensitiveData(content string) string {
	if c == nil {
		return content
	}
	// Check if filtering is enabled (default: true)
	if !c.Tools.IsFilterSensitiveDataEnabled() {
		return content
	}
	// Fast path: skip filtering for short content
	if len(content) < c.Tools.GetFilterMinLength() {
		return content
	}
	return c.SensitiveDataReplacer().Replace(content)
}

type HooksConfig struct {
	Enabled   bool                         `json:"enabled"`
	Defaults  HookDefaultsConfig           `json:"defaults,omitempty"`
	Builtins  map[string]BuiltinHookConfig `json:"builtins,omitempty"`
	Processes map[string]ProcessHookConfig `json:"processes,omitempty"`
}

type HookDefaultsConfig struct {
	ObserverTimeoutMS    int `json:"observer_timeout_ms,omitempty"`
	InterceptorTimeoutMS int `json:"interceptor_timeout_ms,omitempty"`
	ApprovalTimeoutMS    int `json:"approval_timeout_ms,omitempty"`
}

type BuiltinHookConfig struct {
	Enabled  bool            `json:"enabled"`
	Priority int             `json:"priority,omitempty"`
	Config   json.RawMessage `json:"config,omitempty"`
}

type ProcessHookConfig struct {
	Enabled   bool              `json:"enabled"`
	Priority  int               `json:"priority,omitempty"`
	Transport string            `json:"transport,omitempty"`
	Command   []string          `json:"command,omitempty"`
	Dir       string            `json:"dir,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Observe   []string          `json:"observe,omitempty"`
	Intercept []string          `json:"intercept,omitempty"`
}

// BuildInfo contains build-time version information
type BuildInfo struct {
	Version   string `json:"version"`
	GitCommit string `json:"git_commit"`
	BuildTime string `json:"build_time"`
	GoVersion string `json:"go_version"`
}

// MarshalJSON implements custom JSON marshaling for Config
// to omit providers section when empty and session when empty.
func (c *Config) MarshalJSON() ([]byte, error) {
	type Alias Config
	aux := &struct {
		Session *SessionConfig `json:"session,omitempty"`
		*Alias
	}{
		Alias: (*Alias)(c),
	}

	if len(c.Session.Dimensions) > 0 || len(c.Session.IdentityLinks) > 0 || c.Session.DmScope != "" {
		sessionCfg := c.Session
		aux.Session = &sessionCfg
	}

	return json.Marshal(aux)
}

type AgentsConfig struct {
	Defaults AgentDefaults   `json:"defaults"`
	List     []AgentConfig   `json:"list,omitempty"`
	Dispatch *DispatchConfig `json:"dispatch,omitempty"`
}

// AgentModelConfig supports both string and structured model config.
// String format: "gpt-4" (just primary, no fallbacks)
// Object format: {"primary": "gpt-4", "fallbacks": ["claude-haiku"]}
type AgentModelConfig struct {
	Primary   string   `json:"primary,omitempty"`
	Fallbacks []string `json:"fallbacks,omitempty"`
}

func (m *AgentModelConfig) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		m.Primary = s
		m.Fallbacks = nil
		return nil
	}
	type raw struct {
		Primary   string   `json:"primary"`
		Fallbacks []string `json:"fallbacks"`
	}
	var r raw
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	m.Primary = r.Primary
	m.Fallbacks = r.Fallbacks
	return nil
}

func (m AgentModelConfig) MarshalJSON() ([]byte, error) {
	if len(m.Fallbacks) == 0 && m.Primary != "" {
		return json.Marshal(m.Primary)
	}
	type raw struct {
		Primary   string   `json:"primary,omitempty"`
		Fallbacks []string `json:"fallbacks,omitempty"`
	}
	return json.Marshal(raw{Primary: m.Primary, Fallbacks: m.Fallbacks})
}

type AgentConfig struct {
	ID        string            `json:"id"`
	Default   bool              `json:"default,omitempty"`
	Name      string            `json:"name,omitempty"`
	Workspace string            `json:"workspace,omitempty"`
	Model     *AgentModelConfig `json:"model,omitempty"`
	Skills    []string          `json:"skills,omitempty"`
	Subagents *SubagentsConfig  `json:"subagents,omitempty"`
}

type SubagentsConfig struct {
	AllowAgents []string          `json:"allow_agents,omitempty"`
	Model       *AgentModelConfig `json:"model,omitempty"`
}

type DispatchConfig struct {
	Rules []DispatchRule `json:"rules,omitempty"`
}

type DispatchRule struct {
	Name              string           `json:"name,omitempty"`
	Agent             string           `json:"agent"`
	When              DispatchSelector `json:"when"`
	SessionDimensions []string         `json:"session_dimensions,omitempty"`
}

type DispatchSelector struct {
	Channel   string `json:"channel,omitempty"`
	Account   string `json:"account,omitempty"`
	Space     string `json:"space,omitempty"`
	Chat      string `json:"chat,omitempty"`
	Topic     string `json:"topic,omitempty"`
	Sender    string `json:"sender,omitempty"`
	Mentioned *bool  `json:"mentioned,omitempty"`
}

type SessionConfig struct {
	Dimensions    []string            `json:"dimensions,omitempty"`
	IdentityLinks map[string][]string `json:"identity_links,omitempty"`
	DmScope       string              `json:"dm_scope,omitempty"`
}

// ApplyDmScope translates the user-facing dm_scope value into the internal
// dimensions array that the routing layer consumes. It is a no-op when
// DmScope is empty or when Dimensions is already set (explicit Dimensions
// take precedence over the derived value).
func (s *SessionConfig) ApplyDmScope() {
	if s.DmScope == "" || len(s.Dimensions) > 0 {
		return
	}
	switch s.DmScope {
	case "per-channel-peer":
		s.Dimensions = []string{"chat", "sender"}
	case "per-channel":
		s.Dimensions = []string{"chat"}
	case "per-peer":
		s.Dimensions = []string{"sender"}
	case "global":
		s.Dimensions = nil
	}
}

// DeriveDmScope sets DmScope based on Dimensions when DmScope is empty.
// This handles legacy/fresh configs that only have explicit Dimensions
// without a corresponding DmScope value, ensuring the API response always
// includes a dm_scope that matches the actual runtime dimensions.
func (s *SessionConfig) DeriveDmScope() {
	if s.DmScope != "" || len(s.Dimensions) == 0 {
		return
	}
	switch {
	case slices.Equal(s.Dimensions, []string{"chat", "sender"}):
		s.DmScope = "per-channel-peer"
	case slices.Equal(s.Dimensions, []string{"chat"}):
		s.DmScope = "per-channel"
	case slices.Equal(s.Dimensions, []string{"sender"}):
		s.DmScope = "per-peer"
	}
	// Dimensions not matching any known scope mapping (custom array)
	// is fine — DmScope stays empty and the UI can handle it.
}

// RoutingConfig controls the intelligent model routing feature.
// When enabled, each incoming message is scored against structural features
// (message length, code blocks, tool call history, conversation depth, attachments).
// Messages scoring below Threshold are sent to LightModel; all others use the
// agent's primary model. This reduces cost and latency for simple tasks without
// requiring any keyword matching — all scoring is language-agnostic.
type RoutingConfig struct {
	Enabled              bool    `json:"enabled"`
	LightModel           string  `json:"light_model"` // model_name from model_list to use for simple tasks
	Threshold            float64 `json:"threshold"`   // complexity score in [0,1]; score >= threshold → primary model
	IntentRoutingEnabled bool    `json:"intent_routing_enabled,omitempty"`
	EmotionalWeight      float64 `json:"emotional_weight,omitempty"`
	ComplexIntentWeight  float64 `json:"complex_intent_weight,omitempty"`
}

// SubTurnConfig configures the SubTurn execution system.
type SubTurnConfig struct {
	MaxDepth              int `json:"max_depth"               env:"PICOCLAW_AGENTS_DEFAULTS_SUBTURN_MAX_DEPTH"`
	MaxConcurrent         int `json:"max_concurrent"          env:"PICOCLAW_AGENTS_DEFAULTS_SUBTURN_MAX_CONCURRENT"`
	DefaultTimeoutMinutes int `json:"default_timeout_minutes" env:"PICOCLAW_AGENTS_DEFAULTS_SUBTURN_DEFAULT_TIMEOUT_MINUTES"`
	DefaultTokenBudget    int `json:"default_token_budget"    env:"PICOCLAW_AGENTS_DEFAULTS_SUBTURN_DEFAULT_TOKEN_BUDGET"`
	ConcurrencyTimeoutSec int `json:"concurrency_timeout_sec" env:"PICOCLAW_AGENTS_DEFAULTS_SUBTURN_CONCURRENCY_TIMEOUT_SEC"`
}

type ToolFeedbackConfig struct {
	Enabled          bool `json:"enabled"           env:"PICOCLAW_AGENTS_DEFAULTS_TOOL_FEEDBACK_ENABLED"`
	MaxArgsLength    int  `json:"max_args_length"   env:"PICOCLAW_AGENTS_DEFAULTS_TOOL_FEEDBACK_MAX_ARGS_LENGTH"`
	SeparateMessages bool `json:"separate_messages" env:"PICOCLAW_AGENTS_DEFAULTS_TOOL_FEEDBACK_SEPARATE_MESSAGES"`
}

type AgentDefaults struct {
	Workspace                 string             `json:"workspace"                        env:"PICOCLAW_AGENTS_DEFAULTS_WORKSPACE"`
	RestrictToWorkspace       bool               `json:"restrict_to_workspace"            env:"PICOCLAW_AGENTS_DEFAULTS_RESTRICT_TO_WORKSPACE"`
	AllowReadOutsideWorkspace bool               `json:"allow_read_outside_workspace"     env:"PICOCLAW_AGENTS_DEFAULTS_ALLOW_READ_OUTSIDE_WORKSPACE"`
	Provider                  string             `json:"provider"                         env:"PICOCLAW_AGENTS_DEFAULTS_PROVIDER"`
	ModelName                 string             `json:"model_name"                       env:"PICOCLAW_AGENTS_DEFAULTS_MODEL_NAME"`
	ModelFallbacks            []string           `json:"model_fallbacks,omitempty"`
	ImageModel                string             `json:"image_model,omitempty"            env:"PICOCLAW_AGENTS_DEFAULTS_IMAGE_MODEL"`
	ImageModelFallbacks       []string           `json:"image_model_fallbacks,omitempty"`
	MaxTokens                 int                `json:"max_tokens"                       env:"PICOCLAW_AGENTS_DEFAULTS_MAX_TOKENS"`
	ContextWindow             int                `json:"context_window,omitempty"         env:"PICOCLAW_AGENTS_DEFAULTS_CONTEXT_WINDOW"`
	Temperature               *float64           `json:"temperature,omitempty"            env:"PICOCLAW_AGENTS_DEFAULTS_TEMPERATURE"`
	MaxToolIterations         int                `json:"max_tool_iterations"              env:"PICOCLAW_AGENTS_DEFAULTS_MAX_TOOL_ITERATIONS"`
	SummarizeMessageThreshold int                `json:"summarize_message_threshold"      env:"PICOCLAW_AGENTS_DEFAULTS_SUMMARIZE_MESSAGE_THRESHOLD"`
	SummarizeTokenPercent     int                `json:"summarize_token_percent"          env:"PICOCLAW_AGENTS_DEFAULTS_SUMMARIZE_TOKEN_PERCENT"`
	MaxMediaSize              int                `json:"max_media_size,omitempty"         env:"PICOCLAW_AGENTS_DEFAULTS_MAX_MEDIA_SIZE"`
	Routing                   *RoutingConfig     `json:"routing,omitempty"`
	SteeringMode              string             `json:"steering_mode,omitempty"          env:"PICOCLAW_AGENTS_DEFAULTS_STEERING_MODE"`      // "one-at-a-time" (default) or "all"
	MaxParallelTurns          int                `json:"max_parallel_turns,omitempty"     env:"PICOCLAW_AGENTS_DEFAULTS_MAX_PARALLEL_TURNS"` // Max concurrent turns (0 or 1 = sequential)
	BotLanguage               string             `json:"bot_language,omitempty"           env:"PICOCLAW_AGENTS_DEFAULTS_BOT_LANGUAGE"`
	SubTurn                   SubTurnConfig      `json:"subturn"                                                                                      envPrefix:"PICOCLAW_AGENTS_DEFAULTS_SUBTURN_"`
	ToolFeedback              ToolFeedbackConfig `json:"tool_feedback,omitempty"`
	SplitOnMarker             bool               `json:"split_on_marker"                  env:"PICOCLAW_AGENTS_DEFAULTS_SPLIT_ON_MARKER"` // split messages on <|[SPLIT]|> marker
	ContextManager            string             `json:"context_manager,omitempty"        env:"PICOCLAW_AGENTS_DEFAULTS_CONTEXT_MANAGER"`
	ContextManagerConfig      json.RawMessage    `json:"context_manager_config,omitempty" env:"PICOCLAW_AGENTS_DEFAULTS_CONTEXT_MANAGER_CONFIG"`
	TurnProfile               TurnProfileConfig  `json:"turn_profile,omitempty"`
	MaxLLMRetries             int                `json:"max_llm_retries,omitempty"        env:"PICOCLAW_AGENTS_DEFAULTS_MAX_LLM_RETRIES"`
	LLMRetryBackoffSecs       int                `json:"llm_retry_backoff_secs,omitempty" env:"PICOCLAW_AGENTS_DEFAULTS_LLM_RETRY_BACKOFF_SECS"`
}

const DefaultMaxMediaSize = 20 * 1024 * 1024 // 20 MB

func (d *AgentDefaults) GetMaxMediaSize() int {
	if d.MaxMediaSize > 0 {
		return d.MaxMediaSize
	}
	return DefaultMaxMediaSize
}

// GetToolFeedbackMaxArgsLength returns the max visible text length for tool argument previews.
func (d *AgentDefaults) GetToolFeedbackMaxArgsLength() int {
	if d.ToolFeedback.MaxArgsLength > 0 {
		return d.ToolFeedback.MaxArgsLength
	}
	return 300
}

// IsToolFeedbackEnabled returns true when tool feedback messages should be sent to the chat.
func (d *AgentDefaults) IsToolFeedbackEnabled() bool {
	return d.ToolFeedback.Enabled
}

// IsToolFeedbackSeparateMessagesEnabled returns true when each tool feedback
// update should be sent as its own chat message instead of editing a single
// in-place progress message.
func (d *AgentDefaults) IsToolFeedbackSeparateMessagesEnabled() bool {
	return d.ToolFeedback.SeparateMessages
}

// GetModelName returns the effective model name for the agent defaults.
// It prefers the new "model_name" field but falls back to "model" for backward compatibility.
func (d *AgentDefaults) GetModelName() string {
	return d.ModelName
}

// GroupTriggerConfig controls when the bot responds in group chats.
type GroupTriggerConfig struct {
	MentionOnly bool     `json:"mention_only,omitempty"`
	Prefixes    []string `json:"prefixes,omitempty"`
}

// TypingConfig controls typing indicator behavior (Phase 10).
type TypingConfig struct {
	Enabled bool `json:"enabled,omitempty"`
}

// PlaceholderConfig controls placeholder message behavior (Phase 10).
type PlaceholderConfig struct {
	Enabled bool                `json:"enabled"`
	Text    FlexibleStringSlice `json:"text,omitempty"`
}

// GetRandomText returns a random placeholder text, or default if none set.
func (p *PlaceholderConfig) GetRandomText() string {
	if len(p.Text) == 0 {
		return "Thinking..."
	}
	if len(p.Text) == 1 {
		return p.Text[0]
	}
	idx := rand.Intn(len(p.Text))
	return p.Text[idx]
}

type StreamingConfig struct {
	Enabled         bool `json:"enabled,omitempty"`
	ThrottleSeconds int  `json:"throttle_seconds,omitempty"`
	MinGrowthChars  int  `json:"min_growth_chars,omitempty"`
}

func (c StreamingConfig) IsZero() bool {
	return !c.Enabled && c.ThrottleSeconds == 0 && c.MinGrowthChars == 0
}

func (c StreamingConfig) WithDefaults(throttleSeconds, minGrowthChars int) StreamingConfig {
	if c.Enabled {
		if c.ThrottleSeconds == 0 {
			c.ThrottleSeconds = throttleSeconds
		}
		if c.MinGrowthChars == 0 {
			c.MinGrowthChars = minGrowthChars
		}
	}
	return c
}
