package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/caarlos0/env/v11"

	"github.com/sipeed/picoclaw/pkg"
	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/logger"
	providercommon "github.com/sipeed/picoclaw/pkg/providers/common"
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
	// ProactiveDelivery exposes a stable botId+targetId outbound API and the
	// optional web-session mirror. Disabled by default.
	ProactiveDelivery ProactiveDeliveryConfig `json:"proactive_delivery,omitempty" yaml:"-"`
	// BuildInfo contains build-time version information
	BuildInfo BuildInfo `json:"build_info,omitempty" yaml:"-"`

	// cache for sensitive values and compiled regex (computed once, lock-free reads)
	sensitiveCache atomic.Pointer[strings.Replacer]
}

// configPersistView is a shallow serialization projection of Config without
// non-serializable runtime fields (such as atomic caches) so SaveConfig can
// filter virtual models without mutating cfg.ModelList in place.
type configPersistView struct {
	Version           int                     `json:"version"             yaml:"-"`
	Isolation         IsolationConfig         `json:"isolation,omitempty" yaml:"-"`
	Agents            AgentsConfig            `json:"agents"              yaml:"-"`
	Session           SessionConfig           `json:"session,omitempty"   yaml:"-"`
	Evolution         EvolutionConfig         `json:"evolution,omitempty" yaml:"-"`
	Channels          ChannelsConfig          `json:"channel_list"        yaml:"channel_list"`
	ModelList         SecureModelList         `json:"model_list"          yaml:"model_list"`
	Gateway           GatewayConfig           `json:"gateway"             yaml:"-"`
	Events            EventsConfig            `json:"events,omitempty"    yaml:"-"`
	Hooks             HooksConfig             `json:"hooks,omitempty"     yaml:"-"`
	Tools             ToolsConfig             `json:"tools"               yaml:",inline"`
	Heartbeat         HeartbeatConfig         `json:"heartbeat"           yaml:"-"`
	Devices           DevicesConfig           `json:"devices"             yaml:"-"`
	Voice             VoiceConfig             `json:"voice"               yaml:"voice"`
	Memory            MemoryConfig            `json:"memory,omitempty"    yaml:"-"`
	ProactiveDelivery ProactiveDeliveryConfig `json:"proactive_delivery,omitempty" yaml:"-"`
	BuildInfo         BuildInfo               `json:"build_info,omitempty" yaml:"-"`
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
		ProactiveDelivery: cfg.ProactiveDelivery,
		BuildInfo:         cfg.BuildInfo,
	}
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
	SensitivityCapture         string `json:"sensitivity_capture,omitempty"` // off|explicit_only|on
	LedgerPath                 string `json:"ledger_path,omitempty"`
	SummaryEnabled             bool   `json:"summary_enabled,omitempty"`
	LLMExtractionEnabled       bool   `json:"llm_extraction_enabled,omitempty"`
	SemanticRetrievalEnabled   bool   `json:"semantic_retrieval_enabled,omitempty"`
	ProactiveRecallEnabled     bool   `json:"proactive_recall_enabled,omitempty"`
	ProactiveDailyLimit        int    `json:"proactive_daily_limit,omitempty"`
	ProactiveTopicCooldownDays int    `json:"proactive_topic_cooldown_days,omitempty"`
	ProactiveSilenceHours      int    `json:"proactive_silence_hours,omitempty"`
	EmbeddingModel             string `json:"embedding_model,omitempty"`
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
	Enabled    bool    `json:"enabled"`
	LightModel string  `json:"light_model"` // model_name from model_list to use for simple tasks
	Threshold  float64 `json:"threshold"`   // complexity score in [0,1]; score >= threshold → primary model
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

type WhatsAppSettings struct {
	BridgeURL        string `json:"bridge_url"         yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_BRIDGE_URL"`
	UseNative        bool   `json:"use_native"         yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_USE_NATIVE"`
	SessionStorePath string `json:"session_store_path" yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_SESSION_STORE_PATH"`
	// Mode is self|contacts|open for the native implementation. The bridge
	// implementation keeps its existing behavior.
	Mode                string              `json:"mode,omitempty"                yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_MODE"`
	Contacts            FlexibleStringSlice `json:"contacts,omitempty"            yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_CONTACTS"`
	EditStreaming       bool                `json:"edit_streaming,omitempty"      yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_EDIT_STREAMING"`
	RememberBotMessages bool                `json:"remember_bot_messages,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_REMEMBER_BOT_MESSAGES"`
	MaxAttachmentBytes  int64               `json:"max_attachment_bytes,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_MAX_ATTACHMENT_BYTES"`
}

type TelegramSettings struct {
	Token             SecureString    `json:"token,omitzero"       yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_TELEGRAM_TOKEN"`
	BaseURL           string          `json:"base_url"             yaml:"-"               env:"PICOCLAW_CHANNELS_TELEGRAM_BASE_URL"`
	Proxy             string          `json:"proxy"                yaml:"-"               env:"PICOCLAW_CHANNELS_TELEGRAM_PROXY"`
	Streaming         StreamingConfig `json:"streaming,omitzero"   yaml:"-"`
	UseMarkdownV2     bool            `json:"use_markdown_v2"      yaml:"-"               env:"PICOCLAW_CHANNELS_TELEGRAM_USE_MARKDOWN_V2"`
	UseRichMessages   bool            `json:"use_rich_messages"    yaml:"-"               env:"PICOCLAW_CHANNELS_TELEGRAM_USE_RICH_MESSAGES"`
	MediaGroupDelayMS int             `json:"media_group_delay_ms" yaml:"-"               env:"PICOCLAW_CHANNELS_TELEGRAM_MEDIA_GROUP_DELAY_MS"`
	// DMAllowFrom / GroupAllowFrom restrict direct and group messages
	// separately. When either is empty, the channel-level allow_from list
	// applies to that chat type.
	DMAllowFrom    FlexibleStringSlice `json:"dm_allow_from,omitempty"    yaml:"-" env:"PICOCLAW_CHANNELS_TELEGRAM_DM_ALLOW_FROM"`
	GroupAllowFrom FlexibleStringSlice `json:"group_allow_from,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_TELEGRAM_GROUP_ALLOW_FROM"`
	// CommandAllowFrom restricts who may run bot commands. Empty keeps the
	// historical behaviour where every allowed sender may run commands.
	CommandAllowFrom FlexibleStringSlice `json:"command_allow_from,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_TELEGRAM_COMMAND_ALLOW_FROM"`
}

type FeishuSettings struct {
	AppID               string              `json:"app_id"                      yaml:"-"                            env:"PICOCLAW_CHANNELS_FEISHU_APP_ID"`
	AppSecret           SecureString        `json:"app_secret,omitzero"         yaml:"app_secret,omitempty"         env:"PICOCLAW_CHANNELS_FEISHU_APP_SECRET"`
	EncryptKey          SecureString        `json:"encrypt_key,omitzero"        yaml:"encrypt_key,omitempty"        env:"PICOCLAW_CHANNELS_FEISHU_ENCRYPT_KEY"`
	VerificationToken   SecureString        `json:"verification_token,omitzero" yaml:"verification_token,omitempty" env:"PICOCLAW_CHANNELS_FEISHU_VERIFICATION_TOKEN"`
	RandomReactionEmoji FlexibleStringSlice `json:"random_reaction_emoji"       yaml:"-"                            env:"PICOCLAW_CHANNELS_FEISHU_RANDOM_REACTION_EMOJI"`
	IsLark              bool                `json:"is_lark"                     yaml:"-"                            env:"PICOCLAW_CHANNELS_FEISHU_IS_LARK"`
	Streaming           StreamingConfig     `json:"streaming,omitzero"          yaml:"-"`
	// StepPushMode selects how task progress is shown: messages, card, live.
	StepPushMode  string `json:"step_push_mode,omitempty"   yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_STEP_PUSH_MODE"`
	ReplyInThread bool   `json:"reply_in_thread,omitempty"  yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_REPLY_IN_THREAD"`
	CardMenu      bool   `json:"card_menu,omitempty"        yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_CARD_MENU"`
	// AutoTopicOnMention opens a thread when a group message mentions the bot
	// and treats later messages in that thread as mentions.
	AutoTopicOnMention bool `json:"auto_topic_on_mention,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_AUTO_TOPIC_ON_MENTION"`
	// NativeCommandPanel wires /menu card buttons to command callbacks.
	NativeCommandPanel bool `json:"native_command_panel,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_NATIVE_COMMAND_PANEL"`
	// AssistantCenterCard sends the menu card after /new.
	AssistantCenterCard bool `json:"assistant_center_card,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_ASSISTANT_CENTER_CARD"`
	// VoiceEnabled is kept for backwards compatibility; the dashboard and
	// runtime use the channel-level voice_enabled switch.
	VoiceEnabled  bool   `json:"voice_enabled,omitempty"    yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_VOICE_ENABLED"`
	VoiceModel    string `json:"voice_model,omitempty"      yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_VOICE_MODEL"`
	VoiceTTSModel string `json:"voice_tts_model,omitempty"  yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_VOICE_TTS_MODEL"`
}

type DiscordSettings struct {
	Token       SecureString    `json:"token,omitzero" yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_DISCORD_TOKEN"`
	Proxy       string          `json:"proxy"          yaml:"-"               env:"PICOCLAW_CHANNELS_DISCORD_PROXY"`
	MentionOnly bool            `json:"mention_only"   yaml:"-"               env:"PICOCLAW_CHANNELS_DISCORD_MENTION_ONLY"`
	AutoThread  bool            `json:"auto_thread,omitempty" yaml:"-"         env:"PICOCLAW_CHANNELS_DISCORD_AUTO_THREAD"`
	Streaming   StreamingConfig `json:"streaming,omitzero"    yaml:"-"`
}

type MaixCamSettings struct {
	Host string `json:"host" yaml:"-" env:"PICOCLAW_CHANNELS_MAIXCAM_HOST"`
	Port int    `json:"port" yaml:"-" env:"PICOCLAW_CHANNELS_MAIXCAM_PORT"`
	// Devices lists optional per-device authentication entries. Each entry
	// pairs a unique device ID with a pre-shared secret used for the HMAC
	// challenge handshake. Connections from unknown or unauthenticated devices
	// are closed before they can send messages or receive replies.
	Devices []MaixCamDeviceSettings `json:"devices,omitempty" yaml:"-"`
}

// MaixCamDeviceSettings is one authenticated MaixCam device. Secret is the
// pre-shared HMAC-SHA256 key for the connection challenge.
type MaixCamDeviceSettings struct {
	DeviceID string       `json:"device_id"      yaml:"-"`
	Secret   SecureString `json:"secret,omitzero" yaml:"secret,omitempty"`
}

type QQSettings struct {
	AppID                   string              `json:"app_id"                      yaml:"-"                      env:"PICOCLAW_CHANNELS_QQ_APP_ID"`
	AppSecret               SecureString        `json:"app_secret,omitzero"         yaml:"app_secret,omitempty"   env:"PICOCLAW_CHANNELS_QQ_APP_SECRET"`
	MaxMessageLength        int                 `json:"max_message_length"          yaml:"-"                      env:"PICOCLAW_CHANNELS_QQ_MAX_MESSAGE_LENGTH"`
	MaxBase64FileSizeMiB    int64               `json:"max_base64_file_size_mib"    yaml:"-"                      env:"PICOCLAW_CHANNELS_QQ_MAX_BASE64_FILE_SIZE_MIB"`
	SendMarkdown            bool                `json:"send_markdown"               yaml:"-"                      env:"PICOCLAW_CHANNELS_QQ_SEND_MARKDOWN"`
	MenuKeyboard            bool                `json:"menu_keyboard"               yaml:"-"                      env:"PICOCLAW_CHANNELS_QQ_MENU_KEYBOARD"`
	ReceiveAllGroupMessages bool                `json:"receive_all_group_messages"  yaml:"-"                      env:"PICOCLAW_CHANNELS_QQ_RECEIVE_ALL_GROUP_MESSAGES"`
	NotifyGroupEvents       bool                `json:"notify_group_events"         yaml:"-"                      env:"PICOCLAW_CHANNELS_QQ_NOTIFY_GROUP_EVENTS"`
	AllowedGroups           FlexibleStringSlice `json:"allowed_groups,omitempty" yaml:"-"                 env:"PICOCLAW_CHANNELS_QQ_ALLOWED_GROUPS"`
	Transport               string              `json:"transport,omitempty"         yaml:"-"                      env:"PICOCLAW_CHANNELS_QQ_TRANSPORT"`
	WebhookPath             string              `json:"webhook_path,omitempty"      yaml:"-"                      env:"PICOCLAW_CHANNELS_QQ_WEBHOOK_PATH"`
	// Deprecated: SILK outbound was removed in 1.1.2. The fields remain so
	// existing config.json files still load; their values are ignored.
	VoiceSilkEnabled bool `json:"voice_silk_enabled,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_QQ_VOICE_SILK_ENABLED"`
	VoiceMaxSeconds  int  `json:"voice_max_seconds,omitempty"  yaml:"-" env:"PICOCLAW_CHANNELS_QQ_VOICE_MAX_SECONDS"`
}

// QQWebhookMode reports whether the QQ channel should receive events over HTTP
// webhooks instead of the WebSocket gateway.
func (c *QQSettings) QQWebhookMode() bool {
	return c != nil && strings.EqualFold(strings.TrimSpace(c.Transport), "webhook")
}

// QQWebhookPath returns the configured webhook path, falling back to the
// default shared-gateway path.
func (c *QQSettings) QQWebhookPath() string {
	if c != nil {
		if path := strings.TrimSpace(c.WebhookPath); path != "" {
			if !strings.HasPrefix(path, "/") {
				path = "/" + path
			}
			return path
		}
	}
	return "/webhook/qq"
}

// IsGroupAllowed reports whether a QQ group OpenID may interact with the bot.
// An empty allowlist keeps the historical allow-all behavior; entries may use
// the raw OpenID or the session-scoped "group:<id>" form.
func (c *QQSettings) IsGroupAllowed(groupID string) bool {
	if c == nil || len(c.AllowedGroups) == 0 {
		return true
	}
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return false
	}
	if lower := strings.ToLower(groupID); strings.HasPrefix(lower, "group:") {
		groupID = strings.TrimSpace(groupID[len("group:"):])
	}
	for _, entry := range c.AllowedGroups {
		entry = strings.TrimSpace(entry)
		if lower := strings.ToLower(entry); strings.HasPrefix(lower, "group:") {
			entry = strings.TrimSpace(entry[len("group:"):])
		}
		if entry != "" && strings.EqualFold(entry, groupID) {
			return true
		}
	}
	return false
}

type DingTalkSettings struct {
	ClientID     string       `json:"client_id"              yaml:"-"                       env:"PICOCLAW_CHANNELS_DINGTALK_CLIENT_ID"`
	ClientSecret SecureString `json:"client_secret,omitzero" yaml:"client_secret,omitempty" env:"PICOCLAW_CHANNELS_DINGTALK_CLIENT_SECRET"`
	RobotCode    string       `json:"robot_code,omitempty"   yaml:"-"                       env:"PICOCLAW_CHANNELS_DINGTALK_ROBOT_CODE"`
	// CardTemplateID enables AI Card streaming. Empty falls back to markdown /
	// plain text messages.
	CardTemplateID string          `json:"card_template_id,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_DINGTALK_CARD_TEMPLATE_ID"`
	Streaming      StreamingConfig `json:"streaming,omitzero"         yaml:"-"`
	// ReplyFormat selects how final answers are delivered: "card" sends
	// markdown, "text" sends plain text. Empty behaves like "card".
	ReplyFormat string `json:"reply_format,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_DINGTALK_REPLY_FORMAT"`
	// CardMenu renders /menu as an AI Card when card_template_id and
	// robot_code are configured. Failures fall back to the text menu.
	CardMenu bool `json:"card_menu,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_DINGTALK_CARD_MENU"`
}

type SlackSettings struct {
	BotToken SecureString `json:"bot_token,omitzero" yaml:"bot_token,omitempty" env:"PICOCLAW_CHANNELS_SLACK_BOT_TOKEN"`
	AppToken SecureString `json:"app_token,omitzero" yaml:"app_token,omitempty" env:"PICOCLAW_CHANNELS_SLACK_APP_TOKEN"`
	// BotMessageChannels and BotMessageSenders form a two-key allowlist for
	// bot/app messages. Both must match; empty keeps the default filter.
	BotMessageChannels FlexibleStringSlice `json:"bot_message_channels,omitempty" yaml:"-"`
	BotMessageSenders  FlexibleStringSlice `json:"bot_message_senders,omitempty"  yaml:"-"`
	Streaming          StreamingConfig     `json:"streaming,omitzero"             yaml:"-"`
}

// MatrixSettings configures the Matrix CS API channel. Older PicoClaw
// releases temporarily removed the channel; the fields are kept stable so a
// pre-removal config.json still loads unchanged.
type MatrixSettings struct {
	Homeserver         string       `json:"homeserver"                     yaml:"-"`
	UserID             string       `json:"user_id"                        yaml:"-"`
	AccessToken        SecureString `json:"access_token,omitzero"          yaml:"access_token,omitempty"`
	Password           SecureString `json:"password,omitzero"              yaml:"password,omitempty"`
	DeviceID           string       `json:"device_id,omitempty"            yaml:"-"`
	JoinOnInvite       bool         `json:"join_on_invite"                 yaml:"-"`
	MessageFormat      string       `json:"message_format,omitempty"       yaml:"-"`
	CryptoDatabasePath string       `json:"crypto_database_path,omitempty" yaml:"-"`
	CryptoPassphrase   SecureString `json:"crypto_passphrase,omitzero"    yaml:"crypto_passphrase,omitempty"`
	// E2EEMode is off|optional|required. Optional tries to start the crypto
	// engine and skips encrypted events when unavailable; required refuses to
	// connect without it.
	E2EEMode           string `json:"e2ee_mode,omitempty"          yaml:"-"`
	ThreadsMode        string `json:"threads_mode,omitempty"       yaml:"-"`
	TriggerOnReply     string `json:"trigger_on_reply,omitempty"   yaml:"-"`
	SyncStorePath      string `json:"sync_store_path,omitempty"    yaml:"-"`
	MaxAttachmentBytes int64  `json:"max_attachment_bytes,omitempty" yaml:"-"`
}

// WeComAppSettings configures a WeCom self-built application. Messages arrive
// over an HTTP callback and replies use the WeCom message API.
type WeComAppSettings struct {
	CorpID              string          `json:"corp_id"                        yaml:"-"                            env:"PICOCLAW_CHANNELS_WECOM_APP_CORP_ID"`
	AgentID             string          `json:"agent_id"                       yaml:"-"                            env:"PICOCLAW_CHANNELS_WECOM_APP_AGENT_ID"`
	Secret              SecureString    `json:"secret,omitzero"                yaml:"secret,omitempty"             env:"PICOCLAW_CHANNELS_WECOM_APP_SECRET"`
	Token               SecureString    `json:"token,omitzero"                 yaml:"token,omitempty"              env:"PICOCLAW_CHANNELS_WECOM_APP_TOKEN"`
	EncodingAESKey      SecureString    `json:"encoding_aes_key,omitzero"      yaml:"encoding_aes_key,omitempty"   env:"PICOCLAW_CHANNELS_WECOM_APP_ENCODING_AES_KEY"`
	Proxy               string          `json:"proxy,omitempty"                yaml:"-"                            env:"PICOCLAW_CHANNELS_WECOM_APP_PROXY"`
	WebhookPath         string          `json:"webhook_path,omitempty"         yaml:"-"                            env:"PICOCLAW_CHANNELS_WECOM_APP_WEBHOOK_PATH"`
	APIBaseURL          string          `json:"api_base_url,omitempty"         yaml:"-"                            env:"PICOCLAW_CHANNELS_WECOM_APP_API_BASE_URL"`
	Streaming           StreamingConfig `json:"streaming,omitzero"             yaml:"-"`
	SendThinkingMessage bool            `json:"send_thinking_message"          yaml:"-"                            env:"PICOCLAW_CHANNELS_WECOM_APP_SEND_THINKING_MESSAGE"`
	MaxAttachmentBytes  int64           `json:"max_attachment_bytes,omitempty" yaml:"-"`
}

// EmailSettings configures the IMAP/SMTP email channel.
type EmailSettings struct {
	IMAPHost           string       `json:"imap_host"                     yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_IMAP_HOST"`
	IMAPPort           int          `json:"imap_port"                     yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_IMAP_PORT"`
	IMAPTLS            bool         `json:"imap_tls"                      yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_IMAP_TLS"`
	IMAPStartTLS       bool         `json:"imap_starttls"                 yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_IMAP_STARTTLS"`
	SMTPHost           string       `json:"smtp_host"                     yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_SMTP_HOST"`
	SMTPPort           int          `json:"smtp_port"                     yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_SMTP_PORT"`
	SMTPSsl            bool         `json:"smtp_ssl"                      yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_SMTP_SSL"`
	SMTPStartTLS       bool         `json:"smtp_starttls"                 yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_SMTP_STARTTLS"`
	Username           string       `json:"username"                      yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_USERNAME"`
	Password           SecureString `json:"password,omitzero"            yaml:"password,omitempty" env:"PICOCLAW_CHANNELS_EMAIL_PASSWORD"`
	From               string       `json:"from,omitempty"                yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_FROM"`
	Folder             string       `json:"folder,omitempty"              yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_FOLDER"`
	PollIntervalSecs   int          `json:"poll_interval_secs,omitempty"  yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_POLL_INTERVAL_SECS"`
	SubjectPrefix      string       `json:"subject_prefix,omitempty"      yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_SUBJECT_PREFIX"`
	MaxAttachmentBytes int64        `json:"max_attachment_bytes,omitempty" yaml:"-"                 env:"PICOCLAW_CHANNELS_EMAIL_MAX_ATTACHMENT_BYTES"`
	// AuthservID is the Authentication-Results authserv-id trusted as the
	// local mail gateway. Inbound mail is only accepted when its
	// Authentication-Results were added by this service.
	AuthservID string `json:"authserv_id,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_EMAIL_AUTHSERV_ID"`
	// AllowedAuthResults lists the authentication methods that must pass and
	// align with the From domain. Empty defaults to dmarc, dkim, spf.
	AllowedAuthResults FlexibleStringSlice `json:"allowed_auth_results,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_EMAIL_ALLOWED_AUTH_RESULTS"`
}

// IMessageSettings configures the Messages.app channel. The channel is built
// into every platform; macOS talks to Messages.app directly, while other
// platforms can point BridgeCommand at a compatible local bridge executable.
type IMessageSettings struct {
	Service            string `json:"service,omitempty"              yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_SERVICE"`
	PollIntervalSecs   int    `json:"poll_interval_secs,omitempty"   yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_POLL_INTERVAL_SECS"`
	DatabasePath       string `json:"database_path,omitempty"        yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_DATABASE_PATH"`
	FromAddress        string `json:"from_address,omitempty"         yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_FROM_ADDRESS"`
	BridgeCommand      string `json:"bridge_command,omitempty"       yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_BRIDGE_COMMAND"`
	MaxAttachmentBytes int64  `json:"max_attachment_bytes,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_MAX_ATTACHMENT_BYTES"`
}

// DeltaChatSettings configures the Delta Chat channel. Delta Chat is an
// email-based, end-to-end encrypted messenger; PicoClaw talks to a local
// `deltachat-rpc-server` process over JSON-RPC (stdio).
//
// Email is the only required setting. A full address selects an already
// configured account in DataDir; a first-run marker such as "@nine.testrun.org"
// creates a chatmail account and tells the user which full email to save.
// Mailbox credentials stay in the Delta Chat account store. DisplayName and
// AvatarImage are optional profile settings applied on startup. Password remains
// only for legacy PicoClaw-managed email configuration.
type DeltaChatSettings struct {
	Email          string       `json:"email"                     yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_EMAIL"`
	Password       SecureString `json:"password,omitzero"         yaml:"password,omitempty" env:"PICOCLAW_CHANNELS_DELTACHAT_PASSWORD"`
	DisplayName    string       `json:"display_name,omitempty"    yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_DISPLAY_NAME"`
	AvatarImage    string       `json:"avatar_image,omitempty"    yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_AVATAR_IMAGE"`
	DataDir        string       `json:"data_dir,omitempty"        yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_DATA_DIR"`
	RPCServerPath  string       `json:"rpc_server_path,omitempty" yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_RPC_SERVER_PATH"`
	InviteLink     string       `json:"invite_link,omitempty"     yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_INVITE_LINK"`
	AllowCrosspost bool         `json:"allow_crosspost,omitempty" yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_ALLOW_CROSSPOST"`
	IMAPServer     string       `json:"imap_server,omitempty"     yaml:"-"`
	IMAPPort       int          `json:"imap_port,omitempty"       yaml:"-"`
	SMTPServer     string       `json:"smtp_server,omitempty"     yaml:"-"`
	SMTPPort       int          `json:"smtp_port,omitempty"       yaml:"-"`
}

type LINESettings struct {
	ChannelSecret      SecureString `json:"channel_secret,omitzero"       yaml:"channel_secret,omitempty"       env:"PICOCLAW_CHANNELS_LINE_CHANNEL_SECRET"`
	ChannelAccessToken SecureString `json:"channel_access_token,omitzero" yaml:"channel_access_token,omitempty" env:"PICOCLAW_CHANNELS_LINE_CHANNEL_ACCESS_TOKEN"`
	WebhookHost        string       `json:"webhook_host"                  yaml:"-"                              env:"PICOCLAW_CHANNELS_LINE_WEBHOOK_HOST"`
	WebhookPort        int          `json:"webhook_port"                  yaml:"-"                              env:"PICOCLAW_CHANNELS_LINE_WEBHOOK_PORT"`
	WebhookPath        string       `json:"webhook_path"                  yaml:"-"                              env:"PICOCLAW_CHANNELS_LINE_WEBHOOK_PATH"`
}

type OneBotSettings struct {
	WSUrl              string       `json:"ws_url"                yaml:"-"                      env:"PICOCLAW_CHANNELS_ONEBOT_WS_URL"`
	AccessToken        SecureString `json:"access_token,omitzero" yaml:"access_token,omitempty" env:"PICOCLAW_CHANNELS_ONEBOT_ACCESS_TOKEN"`
	ReconnectInterval  int          `json:"reconnect_interval"    yaml:"-"                      env:"PICOCLAW_CHANNELS_ONEBOT_RECONNECT_INTERVAL"`
	GroupTriggerPrefix []string     `json:"group_trigger_prefix"  yaml:"-"                      env:"PICOCLAW_CHANNELS_ONEBOT_GROUP_TRIGGER_PREFIX"`
}

type WeComGroupConfig struct {
	AllowFrom FlexibleStringSlice `json:"allow_from,omitempty"`
}

type WeComSettings struct {
	BotID               string          `json:"bot_id"                  yaml:"-"                env:"BOT_ID"`
	Secret              SecureString    `json:"secret,omitzero"         yaml:"secret,omitempty" env:"SECRET"`
	WebSocketURL        string          `json:"websocket_url,omitempty" yaml:"-"                env:"WEBSOCKET_URL"`
	SendThinkingMessage bool            `json:"send_thinking_message"   yaml:"-"                env:"SEND_THINKING_MESSAGE"`
	Streaming           StreamingConfig `json:"streaming,omitzero"      yaml:"-"`
}

func (c *WeComSettings) SetSecret(secret string) {
	c.Secret = *NewSecureString(secret)
}

type WeixinSettings struct {
	Token      SecureString `json:"token,omitzero"       yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_WEIXIN_TOKEN"`
	AccountID  string       `json:"account_id,omitempty" yaml:"-"               env:"PICOCLAW_CHANNELS_WEIXIN_ACCOUNT_ID"`
	BaseURL    string       `json:"base_url"             yaml:"-"               env:"PICOCLAW_CHANNELS_WEIXIN_BASE_URL"`
	CDNBaseURL string       `json:"cdn_base_url"         yaml:"-"               env:"PICOCLAW_CHANNELS_WEIXIN_CDN_BASE_URL"`
	Proxy      string       `json:"proxy"                yaml:"-"               env:"PICOCLAW_CHANNELS_WEIXIN_PROXY"`
	// Deprecated: SILK outbound was removed in 1.1.2. The fields remain so
	// existing config.json files still load; their values are ignored.
	VoiceSilkEnabled bool `json:"voice_silk_enabled,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_WEIXIN_VOICE_SILK_ENABLED"`
	VoiceMaxSeconds  int  `json:"voice_max_seconds,omitempty"  yaml:"-" env:"PICOCLAW_CHANNELS_WEIXIN_VOICE_MAX_SECONDS"`
}

// SetToken sets the Weixin token and marks it as dirty for security saving
func (c *WeixinSettings) SetToken(token string) {
	c.Token = *NewSecureString(token)
}

type PicoSettings struct {
	Token           SecureString    `json:"token,omitzero"              yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_PICO_TOKEN"`
	AllowTokenQuery bool            `json:"allow_token_query,omitempty" yaml:"-"`
	AllowOrigins    []string        `json:"allow_origins,omitempty"     yaml:"-"`
	Streaming       StreamingConfig `json:"streaming,omitzero"          yaml:"-"`
	PingInterval    int             `json:"ping_interval,omitempty"     yaml:"-"`
	ReadTimeout     int             `json:"read_timeout,omitempty"      yaml:"-"`
	WriteTimeout    int             `json:"write_timeout,omitempty"     yaml:"-"`
	MaxConnections  int             `json:"max_connections,omitempty"   yaml:"-"`
}

// SetToken sets the Pico token and marks it as dirty for security saving
func (c *PicoSettings) SetToken(token string) {
	c.Token = *NewSecureString(token)
}

type PicoClientSettings struct {
	URL          string       `json:"url"                     yaml:"-"               env:"PICOCLAW_CHANNELS_PICO_CLIENT_URL"`
	Token        SecureString `json:"token,omitzero"          yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_PICO_CLIENT_TOKEN"`
	SessionID    string       `json:"session_id,omitempty"    yaml:"-"`
	PingInterval int          `json:"ping_interval,omitempty" yaml:"-"`
	ReadTimeout  int          `json:"read_timeout,omitempty"  yaml:"-"`
}

type IRCSettings struct {
	Server           string              `json:"server"                     yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_SERVER"`
	TLS              bool                `json:"tls"                        yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_TLS"`
	Nick             string              `json:"nick"                       yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_NICK"`
	User             string              `json:"user,omitempty"             yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_USER"`
	RealName         string              `json:"real_name,omitempty"        yaml:"-"`
	Password         SecureString        `json:"password,omitzero"          yaml:"password,omitempty"          env:"PICOCLAW_CHANNELS_IRC_PASSWORD"`
	NickServPassword SecureString        `json:"nickserv_password,omitzero" yaml:"nickserv_password,omitempty" env:"PICOCLAW_CHANNELS_IRC_NICKSERV_PASSWORD"`
	SASLUser         string              `json:"sasl_user"                  yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_SASL_USER"`
	SASLPassword     SecureString        `json:"sasl_password,omitzero"     yaml:"sasl_password,omitempty"     env:"PICOCLAW_CHANNELS_IRC_SASL_PASSWORD"`
	Channels         FlexibleStringSlice `json:"channels"                   yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_CHANNELS"`
	RequestCaps      FlexibleStringSlice `json:"request_caps,omitempty"     yaml:"-"`
}

type VKSettings struct {
	Token   SecureString `json:"token,omitzero" yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_VK_TOKEN"`
	GroupID int          `json:"group_id"       yaml:"-"               env:"PICOCLAW_CHANNELS_VK_GROUP_ID"`
}

func (c *VKSettings) SetToken(token string) {
	c.Token = *NewSecureString(token)
}

// TeamsWebhookSettings configures the output-only Microsoft Teams webhook channel.
// Multiple webhook targets can be configured and selected via ChatID at send time.
type TeamsWebhookSettings struct {
	Webhooks map[string]TeamsWebhookTarget `json:"webhooks" yaml:"webhooks,omitempty"`
}

// TeamsWebhookTarget represents a single Teams webhook destination.
type TeamsWebhookTarget struct {
	WebhookURL SecureString `json:"webhook_url,omitzero" yaml:"webhook_url,omitempty"`
	Title      string       `json:"title,omitempty"      yaml:"-"`
}

type MQTTSettings struct {
	Broker      string       `json:"broker"                 yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_BROKER"`
	AgentID     string       `json:"agent_id"               yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_AGENT_ID"`
	TopicPrefix string       `json:"topic_prefix,omitempty" yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_TOPIC_PREFIX"`
	Username    SecureString `json:"username,omitzero"      yaml:"username,omitempty" env:"PICOCLAW_CHANNELS_MQTT_USERNAME"`
	Password    SecureString `json:"password,omitzero"      yaml:"password,omitempty" env:"PICOCLAW_CHANNELS_MQTT_PASSWORD"`
	ClientID    string       `json:"client_id,omitempty"    yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_CLIENT_ID"`
	KeepAlive   int          `json:"keep_alive,omitempty"   yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_KEEP_ALIVE"`
	QoS         int          `json:"qos,omitempty"          yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_QOS"`
	// TLSCAFile optionally overrides the trust roots for TLS brokers. When
	// empty, the system roots are used. Certificate verification is always on.
	TLSCAFile string `json:"tls_ca_file,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_MQTT_TLS_CA_FILE"`
	// TLSClientCertFile and TLSClientKeyFile configure an optional client
	// certificate for mutually authenticated TLS brokers.
	TLSClientCertFile string `json:"tls_client_cert_file,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_MQTT_TLS_CLIENT_CERT_FILE"`
	TLSClientKeyFile  string `json:"tls_client_key_file,omitempty"  yaml:"-" env:"PICOCLAW_CHANNELS_MQTT_TLS_CLIENT_KEY_FILE"`
}

// SlackWebhookSettings configures the output-only Slack webhook channel.
type SlackWebhookSettings struct {
	Webhooks map[string]SlackWebhookTarget `json:"webhooks" yaml:"webhooks,omitempty"`
}

// SlackWebhookTarget represents a single Slack Incoming Webhook destination.
type SlackWebhookTarget struct {
	WebhookURL SecureString `json:"webhook_url,omitzero" yaml:"webhook_url,omitempty"`
	Username   string       `json:"username,omitempty"   yaml:"-"`
	IconEmoji  string       `json:"icon_emoji,omitempty" yaml:"-"`
}

type HeartbeatConfig struct {
	Enabled  bool `json:"enabled"  env:"PICOCLAW_HEARTBEAT_ENABLED"`
	Interval int  `json:"interval" env:"PICOCLAW_HEARTBEAT_INTERVAL"` // minutes, min 5
}

type DevicesConfig struct {
	Enabled       bool   `json:"enabled"        env:"PICOCLAW_DEVICES_ENABLED"`
	MonitorUSB    bool   `json:"monitor_usb"    env:"PICOCLAW_DEVICES_MONITOR_USB"`
	NotifyChannel string `json:"notify_channel" env:"PICOCLAW_DEVICES_NOTIFY_CHANNEL"`
	NotifyChatID  string `json:"notify_chat_id" env:"PICOCLAW_DEVICES_NOTIFY_CHAT_ID"`
	RevealSerial  bool   `json:"reveal_serial"  env:"PICOCLAW_DEVICES_REVEAL_SERIAL"`
}

type VoiceConfig struct {
	ModelName         string         `json:"model_name,omitempty"         env:"PICOCLAW_VOICE_MODEL_NAME"`
	TTSModelName      string         `json:"tts_model_name,omitempty"     env:"PICOCLAW_VOICE_TTS_MODEL_NAME"`
	EchoTranscription bool           `json:"echo_transcription"           env:"PICOCLAW_VOICE_ECHO_TRANSCRIPTION"`
	ElevenLabsAPIKey  SecureString   `json:"elevenlabs_api_key,omitzero"  yaml:"elevenlabs_api_key,omitempty" env:"PICOCLAW_VOICE_ELEVENLABS_API_KEY"`
	TTS               VoiceTTSConfig `json:"tts,omitempty" yaml:"tts,omitempty"`
}

// MarshalYAML exports only sensitive voice credentials to .security.yml.
// Non-sensitive voice settings remain in config.json.
func (v VoiceConfig) MarshalYAML() (any, error) {
	type secureProvider struct {
		APIKey SecureString `yaml:"api_key,omitempty"`
	}
	type secureTTS struct {
		Providers map[string]secureProvider `yaml:"providers,omitempty"`
	}
	providers := make(map[string]secureProvider)
	for id, profile := range v.TTS.Providers {
		if profile.APIKey.String() != "" {
			providers[id] = secureProvider{APIKey: profile.APIKey}
		}
	}
	hasElevenLabs := v.ElevenLabsAPIKey.String() != ""
	if len(providers) == 0 && !hasElevenLabs {
		return nil, nil
	}
	out := struct {
		ElevenLabsAPIKey SecureString `yaml:"elevenlabs_api_key,omitempty"`
		TTS              secureTTS    `yaml:"tts,omitempty"`
	}{}
	if hasElevenLabs {
		out.ElevenLabsAPIKey = v.ElevenLabsAPIKey
	}
	if len(providers) > 0 {
		out.TTS = secureTTS{Providers: providers}
	}
	return out, nil
}

type VoiceTTSConfig struct {
	ActiveProvider string                            `json:"active_provider,omitempty"`
	Providers      map[string]VoiceTTSProviderConfig `json:"providers,omitempty"`
}

type VoiceTTSProviderConfig struct {
	BaseURL             string `json:"base_url,omitempty"`
	Model               string `json:"model,omitempty"`
	DesignModel         string `json:"design_model,omitempty"`
	DefaultMode         string `json:"default_mode,omitempty"`
	DefaultVoice        string `json:"default_voice,omitempty"`
	DefaultStyle        string `json:"default_style,omitempty"`
	VoiceDesign         string `json:"voice_design,omitempty"`
	VoiceDesignMode     string `json:"voice_design_mode,omitempty"`
	DefaultInstruction  string `json:"default_instruction,omitempty"`
	InstructionMode     string `json:"instruction_mode,omitempty"`
	OptimizeTextPreview bool   `json:"optimize_text_preview,omitempty"`
	SampleRate          int    `json:"sample_rate,omitempty"`
	// PrivateHostWhitelist explicitly permits private/loopback download
	// destinations (IP or CIDR) for provider-returned TTS audio URLs. It is
	// empty by default so the download guard blocks private networks.
	PrivateHostWhitelist FlexibleStringSlice `json:"private_host_whitelist,omitempty"`
	// AllowPrivateHosts explicitly authorizes any private destination for
	// self-hosted TTS audio URLs. Defaults to false.
	AllowPrivateHosts bool         `json:"allow_private_hosts,omitempty"`
	APIKey            SecureString `json:"api_key,omitzero" yaml:"api_key,omitempty"`
}

type ModelStreamingConfig struct {
	Enabled bool `json:"enabled,omitempty"`
}

func (c ModelStreamingConfig) IsZero() bool {
	return !c.Enabled
}

// ModelConfig represents a model-centric provider configuration.
// It allows adding new providers (especially OpenAI-compatible ones) via configuration only.
// The Model field may be either a plain model identifier or a provider-prefixed
// identifier such as "openai/gpt-5.4" or "nvidia/z-ai/glm-5.1".
// Supported providers include openai, anthropic, antigravity, claude-cli,
// codex-cli, and named OpenAI-compatible protocols such as
// groq, deepseek, modelscope, and novita.
type ModelConfig struct {
	// Required fields
	ModelName string `json:"model_name"` // User-facing alias for the model
	Provider  string `json:"provider"`   // Provider name for routing and selection. When empty, provider resolution infers it from Model.
	Model     string `json:"model"`      // Model identifier, optionally provider-prefixed.

	// HTTP-based providers
	APIBase   string   `json:"api_base,omitempty"`  // API endpoint URL
	Proxy     string   `json:"proxy,omitempty"`     // HTTP proxy URL
	Fallbacks []string `json:"fallbacks,omitempty"` // Fallback model names for failover

	// Special providers (CLI-based, OAuth, etc.)
	AuthMethod  string `json:"auth_method,omitempty"`  // Deprecated: retained for legacy config loading; OAuth/token login is removed.
	ConnectMode string `json:"connect_mode,omitempty"` // Connection mode: stdio, grpc
	Workspace   string `json:"workspace,omitempty"`    // Workspace path for CLI-based providers

	// Optional optimizations
	RPM                 int                  `json:"rpm,omitempty"`              // Requests per minute limit
	MaxTokensField      string               `json:"max_tokens_field,omitempty"` // Field name for max tokens (e.g., "max_completion_tokens")
	RequestTimeout      int                  `json:"request_timeout,omitempty"`
	ThinkingLevel       string               `json:"thinking_level,omitempty"`        // Extended thinking: off|low|medium|high|xhigh|adaptive
	ToolSchemaTransform string               `json:"tool_schema_transform,omitempty"` // Optional tool schema compatibility transform (e.g. "simple")
	Streaming           ModelStreamingConfig `json:"streaming,omitzero"`              // Opt-in for provider streaming on this model entry
	ExtraBody           map[string]any       `json:"extra_body,omitempty"`            // Additional fields to inject into request body
	CustomHeaders       map[string]string    `json:"custom_headers,omitempty"`        // Additional headers to inject into every HTTP request

	APIKeys SecureStrings `json:"api_keys,omitzero" yaml:"api_keys,omitempty"` // API authentication keys (multiple keys for failover)

	// Enabled indicates whether this model entry is active. When omitted in
	// existing configs, the field is inferred during load: models with API keys
	// or the reserved "local-model" name are auto-enabled.
	Enabled bool `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	// UserAgent is the user agent string to use for HTTP requests.
	UserAgent string `json:"user_agent,omitempty" yaml:"-"`

	// isVirtual marks this model as a virtual model generated from multi-key expansion.
	// Virtual models should not be persisted to config files.
	isVirtual bool
}

// APIKey returns the first API key from apiKeys
func (c *ModelConfig) APIKey() string {
	if len(c.APIKeys) > 0 {
		return c.APIKeys[0].String()
	}
	return ""
}

// IsVirtual returns true if this model was generated from multi-key expansion.
func (c *ModelConfig) IsVirtual() bool {
	return c.isVirtual
}

// Validate checks if the ModelConfig has all required fields.
func (c *ModelConfig) Validate() error {
	if c.ModelName == "" {
		return fmt.Errorf("model_name is required")
	}
	if c.Model == "" {
		return fmt.Errorf("model is required")
	}
	if _, err := providercommon.NormalizeToolSchemaTransform(c.ToolSchemaTransform); err != nil {
		return err
	}

	// Reject whitespace in model identifier
	if strings.ContainsAny(c.Model, " \t\n\r") {
		return fmt.Errorf("model identifier contains whitespace")
	}

	// Reject leading slash
	if strings.HasPrefix(c.Model, "/") {
		return fmt.Errorf("model identifier must not start with /")
	}

	// Reject consecutive slashes
	if strings.Contains(c.Model, "//") {
		return fmt.Errorf("model identifier must not contain //")
	}
	return nil
}

func (c *ModelConfig) SetAPIKey(value string) {
	if len(c.APIKeys) > 0 {
		c.APIKeys[0].Set(value)
	} else {
		c.APIKeys = append(c.APIKeys, NewSecureString(value))
	}
}

type ToolDiscoveryConfig struct {
	Enabled          bool `json:"enabled"            env:"PICOCLAW_TOOLS_DISCOVERY_ENABLED"`
	TTL              int  `json:"ttl"                env:"PICOCLAW_TOOLS_DISCOVERY_TTL"`
	MaxSearchResults int  `json:"max_search_results" env:"PICOCLAW_MAX_SEARCH_RESULTS"`
	UseBM25          bool `json:"use_bm25"           env:"PICOCLAW_TOOLS_DISCOVERY_USE_BM25"`
	UseRegex         bool `json:"use_regex"          env:"PICOCLAW_TOOLS_DISCOVERY_USE_REGEX"`
}

// ToolChatScope controls which conversation kinds may execute one tool. Group
// also covers public/channel-style chats. A nil scope keeps legacy behaviour:
// an enabled tool is available in both private and group chats.
type ToolChatScope struct {
	Private bool `json:"private"`
	Group   bool `json:"group"`
}

type ToolConfig struct {
	Enabled   bool           `json:"enabled" yaml:"-" env:"ENABLED"`
	ChatScope *ToolChatScope `json:"chat_scope,omitempty" yaml:"-"`
}

// NewToolConfig builds a tool config with explicit private/group scope.
func NewToolConfig(enabled, private, group bool) ToolConfig {
	return ToolConfig{
		Enabled:   enabled,
		ChatScope: &ToolChatScope{Private: private, Group: group},
	}
}

// EffectiveChatScope returns the private/group switches. Missing scope is
// interpreted as both kinds for enabled legacy tools.
func (t ToolConfig) EffectiveChatScope() (private, group bool) {
	if t.ChatScope == nil || (t.Enabled && !t.ChatScope.Private && !t.ChatScope.Group) {
		return t.Enabled, t.Enabled
	}
	return t.ChatScope.Private, t.ChatScope.Group
}

type MessageToolsConfig struct {
	ToolConfig `yaml:"-" envPrefix:"PICOCLAW_TOOLS_MESSAGE_"`

	MediaEnabled bool `json:"media_enabled" yaml:"-" env:"PICOCLAW_TOOLS_MESSAGE_MEDIA_ENABLED"`
}

type BraveConfig struct {
	Enabled    bool          `json:"enabled"           yaml:"-"                  env:"PICOCLAW_TOOLS_WEB_BRAVE_ENABLED"`
	APIKeys    SecureStrings `json:"api_keys,omitzero" yaml:"api_keys,omitempty" env:"PICOCLAW_TOOLS_WEB_BRAVE_API_KEYS"`
	MaxResults int           `json:"max_results"       yaml:"-"                  env:"PICOCLAW_TOOLS_WEB_BRAVE_MAX_RESULTS"`
}

// APIKey returns the Brave API key
func (c *BraveConfig) APIKey() string {
	if len(c.APIKeys) == 0 {
		return ""
	}
	return c.APIKeys[0].String()
}

// SetAPIKey sets the Brave API key
func (c *BraveConfig) SetAPIKey(key string) {
	c.APIKeys = SimpleSecureStrings(key)
}

func (c *BraveConfig) SetAPIKeys(keys []string) {
	c.APIKeys = SimpleSecureStrings(keys...)
}

type TavilyConfig struct {
	Enabled    bool          `json:"enabled"           yaml:"-"                  env:"PICOCLAW_TOOLS_WEB_TAVILY_ENABLED"`
	APIKeys    SecureStrings `json:"api_keys,omitzero" yaml:"api_keys,omitempty" env:"PICOCLAW_TOOLS_WEB_TAVILY_API_KEYS"`
	BaseURL    string        `json:"base_url"          yaml:"-"                  env:"PICOCLAW_TOOLS_WEB_TAVILY_BASE_URL"`
	MaxResults int           `json:"max_results"       yaml:"-"                  env:"PICOCLAW_TOOLS_WEB_TAVILY_MAX_RESULTS"`
}

type SerpAPIConfig struct {
	Enabled    bool         `json:"enabled"    yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_SERPAPI_ENABLED"`
	APIKey     SecureString `json:"api_key,omitzero" yaml:"api_key,omitempty" env:"PICOCLAW_TOOLS_WEB_SERPAPI_API_KEY"`
	BaseURL    string       `json:"base_url"   yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_SERPAPI_BASE_URL"`
	MaxResults int          `json:"max_results" yaml:"-"                env:"PICOCLAW_TOOLS_WEB_SERPAPI_MAX_RESULTS"`
}

// APIKey returns the Tavily API key
func (c *TavilyConfig) APIKey() string {
	if len(c.APIKeys) == 0 {
		return ""
	}
	return c.APIKeys[0].String()
}

// SetAPIKey sets the Tavily API key
func (c *TavilyConfig) SetAPIKey(key string) {
	c.APIKeys = SimpleSecureStrings(key)
}

// SetAPIKeys sets the Tavily API keys
func (c *TavilyConfig) SetAPIKeys(keys []string) {
	c.APIKeys = make(SecureStrings, len(keys))
	for i, k := range keys {
		c.APIKeys[i] = NewSecureString(k)
	}
}

type KagiConfig struct {
	Enabled    bool          `json:"enabled"           yaml:"-"                  env:"PICOCLAW_TOOLS_WEB_KAGI_ENABLED"`
	APIKeys    SecureStrings `json:"api_keys,omitzero" yaml:"api_keys,omitempty" env:"PICOCLAW_TOOLS_WEB_KAGI_API_KEYS"`
	BaseURL    string        `json:"base_url"          yaml:"-"                  env:"PICOCLAW_TOOLS_WEB_KAGI_BASE_URL"`
	MaxResults int           `json:"max_results"       yaml:"-"                  env:"PICOCLAW_TOOLS_WEB_KAGI_MAX_RESULTS"`
}

// APIKey returns the Kagi API key
func (c *KagiConfig) APIKey() string {
	if len(c.APIKeys) == 0 {
		return ""
	}
	return c.APIKeys[0].String()
}

// SetAPIKey sets the Kagi API key
func (c *KagiConfig) SetAPIKey(key string) {
	c.APIKeys = SimpleSecureStrings(key)
}

// SetAPIKeys sets the Kagi API keys
func (c *KagiConfig) SetAPIKeys(keys []string) {
	c.APIKeys = SimpleSecureStrings(keys...)
}

type DuckDuckGoConfig struct {
	Enabled    bool `json:"enabled"     env:"PICOCLAW_TOOLS_WEB_DUCKDUCKGO_ENABLED"`
	MaxResults int  `json:"max_results" env:"PICOCLAW_TOOLS_WEB_DUCKDUCKGO_MAX_RESULTS"`
}

// Deprecated: Sogou search was removed from runtime because its endpoints are
// commonly blocked by anti-bot controls. The field remains only so previously
// published config.json files still pass strict unknown-field validation.
type SogouConfig struct {
	Enabled    bool `json:"enabled"     env:"PICOCLAW_TOOLS_WEB_SOGOU_ENABLED"`
	MaxResults int  `json:"max_results" env:"PICOCLAW_TOOLS_WEB_SOGOU_MAX_RESULTS"`
}

type GeminiSearchConfig struct {
	Enabled    bool         `json:"enabled"          yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_GEMINI_ENABLED"`
	APIKey     SecureString `json:"api_key,omitzero" yaml:"api_key,omitempty" env:"PICOCLAW_TOOLS_WEB_GEMINI_API_KEY"`
	Model      string       `json:"model"            yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_GEMINI_MODEL"`
	MaxResults int          `json:"max_results"      yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_GEMINI_MAX_RESULTS"`
}

type PerplexityConfig struct {
	Enabled    bool          `json:"enabled"           yaml:"-"                  env:"PICOCLAW_TOOLS_WEB_PERPLEXITY_ENABLED"`
	APIKeys    SecureStrings `json:"api_keys,omitzero" yaml:"api_keys,omitempty" env:"PICOCLAW_TOOLS_WEB_PERPLEXITY_API_KEYS"`
	MaxResults int           `json:"max_results"       yaml:"-"                  env:"PICOCLAW_TOOLS_WEB_PERPLEXITY_MAX_RESULTS"`
}

// APIKey returns the Perplexity API key
func (c *PerplexityConfig) APIKey() string {
	if len(c.APIKeys) == 0 {
		return ""
	}
	return c.APIKeys[0].String()
}

// SetAPIKey sets the Perplexity API key
func (c *PerplexityConfig) SetAPIKey(key string) {
	c.APIKeys = SimpleSecureStrings(key)
}

type SearXNGConfig struct {
	Enabled    bool   `json:"enabled"     env:"PICOCLAW_TOOLS_WEB_SEARXNG_ENABLED"`
	BaseURL    string `json:"base_url"    env:"PICOCLAW_TOOLS_WEB_SEARXNG_BASE_URL"`
	MaxResults int    `json:"max_results" env:"PICOCLAW_TOOLS_WEB_SEARXNG_MAX_RESULTS"`
}

type GLMSearchConfig struct {
	Enabled bool         `json:"enabled"          yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_GLM_ENABLED"`
	APIKey  SecureString `json:"api_key,omitzero" yaml:"api_key,omitempty" env:"PICOCLAW_TOOLS_WEB_GLM_API_KEY"`
	BaseURL string       `json:"base_url"         yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_GLM_BASE_URL"`
	// SearchEngine specifies the search backend: "search_std" (default),
	// "search_pro", "search_pro_sogou", or "search_pro_quark".
	SearchEngine string `json:"search_engine" yaml:"-" env:"PICOCLAW_TOOLS_WEB_GLM_SEARCH_ENGINE"`
	MaxResults   int    `json:"max_results"   yaml:"-" env:"PICOCLAW_TOOLS_WEB_GLM_MAX_RESULTS"`
}

type BaiduSearchConfig struct {
	Enabled    bool         `json:"enabled"          yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_BAIDU_ENABLED"`
	APIKey     SecureString `json:"api_key,omitzero" yaml:"api_key,omitempty" env:"PICOCLAW_TOOLS_WEB_BAIDU_API_KEY"`
	BaseURL    string       `json:"base_url"         yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_BAIDU_BASE_URL"`
	MaxResults int          `json:"max_results"      yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_BAIDU_MAX_RESULTS"`
}

type DeepSeekSearchConfig struct {
	Enabled    bool         `json:"enabled"          yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_DEEPSEEK_ENABLED"`
	APIKey     SecureString `json:"api_key,omitzero" yaml:"api_key,omitempty" env:"PICOCLAW_TOOLS_WEB_DEEPSEEK_API_KEY"`
	BaseURL    string       `json:"base_url"         yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_DEEPSEEK_BASE_URL"`
	MaxResults int          `json:"max_results"      yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_DEEPSEEK_MAX_RESULTS"`
}

// ZhihuSearchConfig configures Zhihu's global search API
// (https://developer.zhihu.com/docs?key=global_search). Authentication uses an
// Access Secret sent as a Bearer token, not an API key.
type ZhihuSearchConfig struct {
	Enabled      bool         `json:"enabled"                yaml:"-"                        env:"PICOCLAW_TOOLS_WEB_ZHIHU_ENABLED"`
	AccessSecret SecureString `json:"access_secret,omitzero" yaml:"access_secret,omitempty" env:"PICOCLAW_TOOLS_WEB_ZHIHU_ACCESS_SECRET"`
	BaseURL      string       `json:"base_url"               yaml:"-"                        env:"PICOCLAW_TOOLS_WEB_ZHIHU_BASE_URL"`
	MaxResults   int          `json:"max_results"            yaml:"-"                        env:"PICOCLAW_TOOLS_WEB_ZHIHU_MAX_RESULTS"`
}

// ZhihuAPIConfig holds the shared endpoint origin for the Zhihu knowledge-base
// and small-tools APIs. They reuse the same Access Secret as Zhihu web search.
//
// BaseURL is an origin (scheme + host), not the full search endpoint. For
// convenience a full URL such as the global-search endpoint is accepted, but
// only its origin is used; paths are appended per API.
type ZhihuAPIConfig struct {
	BaseURL string `json:"base_url" yaml:"-" env:"PICOCLAW_TOOLS_ZHIHU_API_BASE_URL"`
}

func (c ZhihuAPIConfig) EffectiveBaseURL() string {
	raw := strings.TrimSpace(c.BaseURL)
	if raw == "" {
		return "https://developer.zhihu.com"
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		return parsed.Scheme + "://" + parsed.Host
	}
	return strings.TrimRight(raw, "/")
}

type WebToolsConfig struct {
	ToolConfig     `                   yaml:"-"                      envPrefix:"PICOCLAW_TOOLS_WEB_"`
	Brave          BraveConfig          `yaml:"brave,omitempty"                                        json:"brave"`
	Tavily         TavilyConfig         `yaml:"tavily,omitempty"                                       json:"tavily"`
	SerpAPI        SerpAPIConfig        `yaml:"serpapi,omitempty"                                      json:"serpapi"`
	Kagi           KagiConfig           `yaml:"kagi,omitempty"                                         json:"kagi"`
	Sogou          SogouConfig          `yaml:"-"                                                      json:"sogou"`
	DuckDuckGo     DuckDuckGoConfig     `yaml:"-"                                                      json:"duckduckgo"`
	Gemini         GeminiSearchConfig   `yaml:"gemini,omitempty"                                       json:"gemini"`
	Perplexity     PerplexityConfig     `yaml:"perplexity,omitempty"                                   json:"perplexity"`
	SearXNG        SearXNGConfig        `yaml:"-"                                                      json:"searxng"`
	GLMSearch      GLMSearchConfig      `yaml:"glm_search,omitempty"                                   json:"glm_search"`
	BaiduSearch    BaiduSearchConfig    `yaml:"baidu_search,omitempty"                                    json:"baidu_search"`
	DeepSeekSearch DeepSeekSearchConfig `yaml:"deepseek_search,omitempty"                                json:"deepseek_search"`
	ZhihuSearch    ZhihuSearchConfig    `yaml:"zhihu_search,omitempty"                                   json:"zhihu_search"`
	Provider       string               `yaml:"-"                                                      json:"provider,omitempty" env:"PICOCLAW_TOOLS_WEB_PROVIDER"`
	// PreferNative controls whether to use provider-native web search when
	// the active LLM supports it (e.g. OpenAI web_search_preview). When true,
	// the client-side web_search tool is hidden to avoid duplicate search surfaces,
	// and the provider's built-in search is used instead. Falls back to client-side
	// search when the provider does not support native search.
	PreferNative bool `yaml:"-" json:"prefer_native" env:"PICOCLAW_TOOLS_WEB_PREFER_NATIVE"`
	// Proxy is an optional proxy URL for web tools (http/https/socks5/socks5h).
	// For authenticated proxies, prefer HTTP_PROXY/HTTPS_PROXY env vars instead of embedding credentials in config.
	Proxy                string              `yaml:"-" json:"proxy,omitempty"                  env:"PICOCLAW_TOOLS_WEB_PROXY"`
	FetchLimitBytes      int64               `yaml:"-" json:"fetch_limit_bytes,omitempty"      env:"PICOCLAW_TOOLS_WEB_FETCH_LIMIT_BYTES"`
	Format               string              `yaml:"-" json:"format,omitempty"                 env:"PICOCLAW_TOOLS_WEB_FORMAT"`
	PrivateHostWhitelist FlexibleStringSlice `yaml:"-" json:"private_host_whitelist,omitempty" env:"PICOCLAW_TOOLS_WEB_PRIVATE_HOST_WHITELIST"`
}

type CronToolsConfig struct {
	ToolConfig `envPrefix:"PICOCLAW_TOOLS_CRON_"`
	// 0 means no timeout.
	ExecTimeoutMinutes    int      `json:"exec_timeout_minutes"    env:"PICOCLAW_TOOLS_CRON_EXEC_TIMEOUT_MINUTES"`
	AllowCommand          bool     `json:"allow_command"           env:"PICOCLAW_TOOLS_CRON_ALLOW_COMMAND"`
	CommandAllowedRemotes []string `json:"command_allowed_remotes" env:"PICOCLAW_TOOLS_CRON_COMMAND_ALLOWED_REMOTES"`
}

type ExecConfig struct {
	ToolConfig          `         envPrefix:"PICOCLAW_TOOLS_EXEC_"`
	EnableDenyPatterns  bool                `                                 json:"enable_deny_patterns"  env:"PICOCLAW_TOOLS_EXEC_ENABLE_DENY_PATTERNS"`
	AllowRemote         bool                `                                 json:"allow_remote"          env:"PICOCLAW_TOOLS_EXEC_ALLOW_REMOTE"`
	AllowedChatKinds    FlexibleStringSlice `                                 json:"allowed_chat_kinds"    env:"PICOCLAW_TOOLS_EXEC_ALLOWED_CHAT_KINDS"`
	AllowNetwork        bool                `                                 json:"allow_network"         env:"PICOCLAW_TOOLS_EXEC_ALLOW_NETWORK"`
	Isolation           string              `                                 json:"isolation"             env:"PICOCLAW_TOOLS_EXEC_ISOLATION"`
	MaintenancePaths    []string            `                                 json:"maintenance_paths"     env:"PICOCLAW_TOOLS_EXEC_MAINTENANCE_PATHS"`
	CustomDenyPatterns  []string            `                                 json:"custom_deny_patterns"  env:"PICOCLAW_TOOLS_EXEC_CUSTOM_DENY_PATTERNS"`
	CustomAllowPatterns []string            `                                 json:"custom_allow_patterns" env:"PICOCLAW_TOOLS_EXEC_CUSTOM_ALLOW_PATTERNS"`
	TimeoutSeconds      int                 `                                 json:"timeout_seconds"       env:"PICOCLAW_TOOLS_EXEC_TIMEOUT_SECONDS"` // 0 means use default (60s)
}

// ValidateExecSecurity validates the exec policy fields. Group and public
// chat kinds are permanently denied, so they are not valid allow-list values.
func (c *Config) ValidateExecSecurity() error {
	if c == nil {
		return nil
	}
	execCfg := &c.Tools.Exec
	if execCfg.AllowedChatKinds == nil {
		execCfg.AllowedChatKinds = FlexibleStringSlice{"private"}
	}
	for _, kind := range execCfg.AllowedChatKinds {
		switch strings.ToLower(strings.TrimSpace(kind)) {
		case "private":
		case "group", "public":
			return fmt.Errorf("tools.exec.allowed_chat_kinds: %q is permanently disabled", kind)
		default:
			return fmt.Errorf("tools.exec.allowed_chat_kinds: unknown chat kind %q", kind)
		}
	}
	switch strings.ToLower(strings.TrimSpace(execCfg.Isolation)) {
	case "":
		execCfg.Isolation = "preferred"
	case "off", "preferred", "required":
	default:
		return fmt.Errorf("tools.exec.isolation: unknown mode %q", execCfg.Isolation)
	}
	runProgram := &c.Tools.RunProgram
	if runProgram.AllowedChatKinds == nil {
		runProgram.AllowedChatKinds = FlexibleStringSlice{"private"}
	}
	for _, kind := range runProgram.AllowedChatKinds {
		switch strings.ToLower(strings.TrimSpace(kind)) {
		case "private":
		case "group", "public":
			return fmt.Errorf("tools.run_program.allowed_chat_kinds: %q is permanently disabled", kind)
		default:
			return fmt.Errorf("tools.run_program.allowed_chat_kinds: unknown chat kind %q", kind)
		}
	}
	switch strings.ToLower(strings.TrimSpace(runProgram.Isolation)) {
	case "":
		runProgram.Isolation = "preferred"
	case "off", "preferred", "required":
	default:
		return fmt.Errorf("tools.run_program.isolation: unknown mode %q", runProgram.Isolation)
	}
	if runProgram.TimeoutSeconds <= 0 {
		runProgram.TimeoutSeconds = 60
	}
	for program := range runProgram.AllowedPrograms {
		if strings.TrimSpace(program) == "" {
			return fmt.Errorf("tools.run_program.allowed_programs: empty program name")
		}
	}

	home := filepath.Clean(GetHome())
	for _, raw := range execCfg.MaintenancePaths {
		path := filepath.Clean(strings.TrimSpace(raw))
		if path == "" || !filepath.IsAbs(path) {
			return fmt.Errorf("tools.exec.maintenance_paths: %q must be an absolute path", raw)
		}
		if path == string(filepath.Separator) || path == home {
			return fmt.Errorf("tools.exec.maintenance_paths: %q is too broad", raw)
		}
	}
	return nil
}

type RunProgramConfig struct {
	ToolConfig       `         envPrefix:"PICOCLAW_TOOLS_RUN_PROGRAM_"`
	AllowRemote      bool                `                                 json:"allow_remote"      env:"PICOCLAW_TOOLS_RUN_PROGRAM_ALLOW_REMOTE"`
	AllowedChatKinds FlexibleStringSlice `                                 json:"allowed_chat_kinds" env:"PICOCLAW_TOOLS_RUN_PROGRAM_ALLOWED_CHAT_KINDS"`
	AllowNetwork     bool                `                                 json:"allow_network"     env:"PICOCLAW_TOOLS_RUN_PROGRAM_ALLOW_NETWORK"`
	Isolation        string              `                                 json:"isolation"         env:"PICOCLAW_TOOLS_RUN_PROGRAM_ISOLATION"`
	TimeoutSeconds   int                 `                                 json:"timeout_seconds"   env:"PICOCLAW_TOOLS_RUN_PROGRAM_TIMEOUT_SECONDS"`
	AllowedPrograms  map[string][]string `                                 json:"allowed_programs"  env:"PICOCLAW_TOOLS_RUN_PROGRAM_ALLOWED_PROGRAMS"`
}

type SkillsToolsConfig struct {
	ToolConfig `                       yaml:"-"                    envPrefix:"PICOCLAW_TOOLS_SKILLS_"`
	Registries SkillsRegistriesConfig `yaml:"registries,omitempty"                                    json:"registries"`
	// Deprecated: use registries.github instead.
	Github                SkillsGithubConfig `yaml:"github,omitempty" json:"github"`
	MaxConcurrentSearches int                `yaml:"-"                json:"max_concurrent_searches" env:"PICOCLAW_TOOLS_SKILLS_MAX_CONCURRENT_SEARCHES"`
	SearchCache           SearchCacheConfig  `yaml:"-"                json:"search_cache"`
}

type MediaCleanupConfig struct {
	ToolConfig `    envPrefix:"PICOCLAW_MEDIA_CLEANUP_"`
	MaxAge     int `                                    json:"max_age_minutes"  env:"PICOCLAW_MEDIA_CLEANUP_MAX_AGE"`
	Interval   int `                                    json:"interval_minutes" env:"PICOCLAW_MEDIA_CLEANUP_INTERVAL"`
}

type ReadFileToolConfig struct {
	Enabled         bool           `json:"enabled"`
	Mode            string         `json:"mode"`
	MaxReadFileSize int            `json:"max_read_file_size"`
	ChatScope       *ToolChatScope `json:"chat_scope,omitempty" yaml:"-"`
}

func (c ReadFileToolConfig) EffectiveChatScope() (private, group bool) {
	if c.ChatScope == nil || (c.Enabled && !c.ChatScope.Private && !c.ChatScope.Group) {
		return c.Enabled, c.Enabled
	}
	return c.ChatScope.Private, c.ChatScope.Group
}

const (
	ReadFileModeBytes = "bytes"
	ReadFileModeLines = "lines"
)

func (c ReadFileToolConfig) EffectiveMode() string {
	switch strings.ToLower(strings.TrimSpace(c.Mode)) {
	case ReadFileModeLines:
		return ReadFileModeLines
	case "", ReadFileModeBytes:
		return ReadFileModeBytes
	default:
		return ReadFileModeBytes
	}
}

type ToolsConfig struct {
	AllowReadPaths  []string `json:"allow_read_paths"  yaml:"-" env:"PICOCLAW_TOOLS_ALLOW_READ_PATHS"`
	AllowWritePaths []string `json:"allow_write_paths" yaml:"-" env:"PICOCLAW_TOOLS_ALLOW_WRITE_PATHS"`
	// FilterSensitiveData controls whether to filter sensitive values (API keys,
	// tokens, secrets) from tool results before sending to the LLM.
	// Default: true (enabled)
	FilterSensitiveData bool `json:"filter_sensitive_data" yaml:"-" env:"PICOCLAW_TOOLS_FILTER_SENSITIVE_DATA"`
	// FilterMinLength is the minimum content length required for filtering.
	// Content shorter than this will be returned unchanged for performance.
	// Default: 8
	FilterMinLength int                `json:"filter_min_length" yaml:"-"                env:"PICOCLAW_TOOLS_FILTER_MIN_LENGTH"`
	Web             WebToolsConfig     `json:"web"               yaml:"web,omitempty"`
	Cron            CronToolsConfig    `json:"cron"              yaml:"-"`
	Exec            ExecConfig         `json:"exec"              yaml:"-"`
	RunProgram      RunProgramConfig   `json:"run_program"       yaml:"-"`
	Skills          SkillsToolsConfig  `json:"skills"            yaml:"skills,omitempty"`
	MediaCleanup    MediaCleanupConfig `json:"media_cleanup"     yaml:"-"`
	MCP             MCPConfig          `json:"mcp"               yaml:"-"`
	AppendFile      ToolConfig         `json:"append_file"       yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_APPEND_FILE_"`
	DownloadFile    ToolConfig         `json:"download_file"     yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_DOWNLOAD_FILE_"`
	EditFile        ToolConfig         `json:"edit_file"         yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_EDIT_FILE_"`
	FindSkills      ToolConfig         `json:"find_skills"       yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_FIND_SKILLS_"`
	GroupHistory    GroupHistoryConfig `json:"group_history"     yaml:"-"`
	GroupFile       ToolConfig         `json:"group_file"        yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_GROUP_FILE_"`
	Approval        ApprovalConfig     `json:"approval"          yaml:"-"`
	ImageInput      ImageInputConfig   `json:"image_input"       yaml:"-"`
	I2C             ToolConfig         `json:"i2c"               yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_I2C_"`
	InstallSkill    ToolConfig         `json:"install_skill"     yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_INSTALL_SKILL_"`
	ListDir         ToolConfig         `json:"list_dir"          yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_LIST_DIR_"`
	LoadImage       ToolConfig         `json:"load_image"        yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_LOAD_IMAGE_"`
	Message         MessageToolsConfig `json:"message"           yaml:"-"`
	Question        ToolConfig         `json:"question"          yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_QUESTION_"`
	ReadFile        ReadFileToolConfig `json:"read_file"         yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_READ_FILE_"`
	SearchFiles     ToolConfig         `json:"search_files"      yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_SEARCH_FILES_"`
	Serial          ToolConfig         `json:"serial"            yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_SERIAL_"`
	SendFile        ToolConfig         `json:"send_file"         yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_SEND_FILE_"`
	SendImage       ToolConfig         `json:"send_image"        yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_SEND_IMAGE_"`
	SendTTS         ToolConfig         `json:"send_tts"          yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_SEND_TTS_"`
	ZhihuKnowledge  ToolConfig         `json:"zhihu_knowledge"   yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_ZHIHU_KNOWLEDGE_"`
	ZhihuTools      ToolConfig         `json:"zhihu_tools"       yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_ZHIHU_TOOLS_"`
	ZhihuSiteSearch ToolConfig         `json:"zhihu_site_search" yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_ZHIHU_SITE_SEARCH_"`
	ZhihuHotlist    ToolConfig         `json:"zhihu_hotlist"     yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_ZHIHU_HOTLIST_"`
	ZhihuZhida      ToolConfig         `json:"zhihu_zhida"       yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_ZHIHU_ZHIDA_"`
	ZhihuAPI        ZhihuAPIConfig     `json:"zhihu_api"         yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_ZHIHU_API_"`
	Spawn           ToolConfig         `json:"spawn"             yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_SPAWN_"`
	SpawnStatus     ToolConfig         `json:"spawn_status"      yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_SPAWN_STATUS_"`
	SPI             ToolConfig         `json:"spi"               yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_SPI_"`
	Subagent        ToolConfig         `json:"subagent"          yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_SUBAGENT_"`
	Todo            ToolConfig         `json:"todo"              yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_TODO_"`
	WebFetch        ToolConfig         `json:"web_fetch"         yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_WEB_FETCH_"`
	WriteFile       ToolConfig         `json:"write_file"        yaml:"-"                                                       envPrefix:"PICOCLAW_TOOLS_WRITE_FILE_"`
}

// ApprovalConfig routes approval prompts for selected tools to the active IM
// chat. It is opt-in and defaults to disabled.
type ApprovalConfig struct {
	Enabled        bool     `json:"enabled"                   yaml:"-"`
	Tools          []string `json:"tools,omitempty"           yaml:"-"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty" yaml:"-"`
}

// EffectiveTimeoutSeconds returns a bounded approval timeout.
func (c ApprovalConfig) EffectiveTimeoutSeconds() int {
	if c.TimeoutSeconds <= 0 {
		return 60
	}
	if c.TimeoutSeconds > 600 {
		return 600
	}
	return c.TimeoutSeconds
}

// Requires returns true when the tool is configured for IM approval.
func (c ApprovalConfig) Requires(tool string) bool {
	if !c.Enabled {
		return false
	}
	tool = strings.ToLower(strings.TrimSpace(tool))
	if len(c.Tools) == 0 {
		return false
	}
	for _, candidate := range c.Tools {
		if strings.EqualFold(strings.TrimSpace(candidate), tool) {
			return true
		}
	}
	return false
}

// GroupHistoryConfig controls the local IM group archive. The archive keeps
// messages and attachment metadata in a dedicated SQLite database and copies
// files under the workspace; it never touches the long-term memory schema.
type GroupHistoryConfig struct {
	ToolConfig
	RetentionDays int    `json:"retention_days,omitempty" yaml:"-"`
	MaxFileBytes  int64  `json:"max_file_bytes,omitempty"  yaml:"-"`
	DBPath        string `json:"db_path,omitempty"         yaml:"-"`
	// InjectIntoContext optionally prepends a bounded recent-message block to
	// group prompts. It is off by default; enabling it is independent from the
	// archive and query tools.
	InjectIntoContext    bool `json:"inject_into_context,omitempty"    yaml:"-"`
	InjectRecentMessages int  `json:"inject_recent_messages,omitempty" yaml:"-"`
	InjectMaxChars       int  `json:"inject_max_chars,omitempty"       yaml:"-"`
}

// DefaultGroupHistoryRetentionDays is the rolling retention window.
const DefaultGroupHistoryRetentionDays = 14

// DefaultGroupHistoryMaxFileBytes is the per-file archive cap (100 MiB).
const DefaultGroupHistoryMaxFileBytes int64 = 100 << 20

// EffectiveRetentionDays returns a positive retention window.
func (c GroupHistoryConfig) EffectiveRetentionDays() int {
	if c.RetentionDays <= 0 {
		return DefaultGroupHistoryRetentionDays
	}
	return c.RetentionDays
}

// EffectiveMaxFileBytes returns the per-file archive cap.
func (c GroupHistoryConfig) EffectiveMaxFileBytes() int64 {
	if c.MaxFileBytes <= 0 {
		return DefaultGroupHistoryMaxFileBytes
	}
	return c.MaxFileBytes
}

// EffectiveInjectRecentMessages returns the bounded context window size.
func (c GroupHistoryConfig) EffectiveInjectRecentMessages() int {
	if c.InjectRecentMessages <= 0 {
		return 20
	}
	if c.InjectRecentMessages > 100 {
		return 100
	}
	return c.InjectRecentMessages
}

// EffectiveInjectMaxChars returns the context block character budget.
func (c GroupHistoryConfig) EffectiveInjectMaxChars() int {
	if c.InjectMaxChars <= 0 {
		return 4000
	}
	if c.InjectMaxChars > 20000 {
		return 20000
	}
	return c.InjectMaxChars
}

// ImageInputConfig limits and downscales inbound images before they reach the
// model. The original files stay in the media store; only the model copy is
// compressed. A nil Enabled keeps the feature on for upgraded configs.
type ImageInputConfig struct {
	Enabled             *bool `json:"enabled,omitempty"               yaml:"-"`
	MaxSourceBytes      int64 `json:"max_source_bytes,omitempty"      yaml:"-"`
	MaxImagesPerMessage int   `json:"max_images_per_message,omitempty" yaml:"-"`
	MaxModelImageBytes  int64 `json:"max_model_image_bytes,omitempty" yaml:"-"`
	MaxTotalModelBytes  int64 `json:"max_total_model_bytes,omitempty" yaml:"-"`
}

const (
	DefaultImageMaxSourceBytes     int64 = 30 << 20
	DefaultImageMaxPerMessage            = 20
	DefaultImageMaxModelBytes      int64 = 5 << 20
	DefaultImageMaxTotalModelBytes int64 = 20 << 20
)

// IsEnabled reports whether the model-side image policy is active.
func (c ImageInputConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

func (c ImageInputConfig) EffectiveMaxSourceBytes() int64 {
	if c.MaxSourceBytes <= 0 {
		return DefaultImageMaxSourceBytes
	}
	return c.MaxSourceBytes
}

func (c ImageInputConfig) EffectiveMaxImagesPerMessage() int {
	if c.MaxImagesPerMessage <= 0 {
		return DefaultImageMaxPerMessage
	}
	return c.MaxImagesPerMessage
}

func (c ImageInputConfig) EffectiveMaxModelImageBytes() int64 {
	if c.MaxModelImageBytes <= 0 {
		return DefaultImageMaxModelBytes
	}
	return c.MaxModelImageBytes
}

func (c ImageInputConfig) EffectiveMaxTotalModelBytes() int64 {
	if c.MaxTotalModelBytes <= 0 {
		return DefaultImageMaxTotalModelBytes
	}
	return c.MaxTotalModelBytes
}

// ProactiveDeliveryConfig controls the stable botId+targetId outbound API and
// optional mirroring of web/CLI session text back to a bound private chat.
type ProactiveDeliveryConfig struct {
	Enabled             bool   `json:"enabled"                        yaml:"-"`
	TargetsPath         string `json:"targets_path,omitempty"         yaml:"-"`
	AllowHTTP           bool   `json:"allow_http"                     yaml:"-"`
	MirrorUserInput     bool   `json:"mirror_user_input"              yaml:"-"`
	DeliverModelAnswers bool   `json:"deliver_model_answers"          yaml:"-"`
	MaxTargets          int    `json:"max_targets,omitempty"          yaml:"-"`
}

// EffectiveMaxTargets returns the target registry cap.
func (c ProactiveDeliveryConfig) EffectiveMaxTargets() int {
	if c.MaxTargets <= 0 {
		return 200
	}
	return c.MaxTargets
}

// IsFilterSensitiveDataEnabled returns true if sensitive data filtering is enabled
func (c *ToolsConfig) IsFilterSensitiveDataEnabled() bool {
	return c.FilterSensitiveData
}

// GetFilterMinLength returns the minimum content length for filtering (default: 8)
func (c *ToolsConfig) GetFilterMinLength() int {
	if c.FilterMinLength <= 0 {
		return 8
	}
	return c.FilterMinLength
}

type SearchCacheConfig struct {
	MaxSize    int `json:"max_size"    env:"PICOCLAW_SKILLS_SEARCH_CACHE_MAX_SIZE"`
	TTLSeconds int `json:"ttl_seconds" env:"PICOCLAW_SKILLS_SEARCH_CACHE_TTL_SECONDS"`
}

type SkillsRegistriesConfig []*SkillRegistryConfig

func (c *SkillsRegistriesConfig) Get(name string) (SkillRegistryConfig, bool) {
	if c == nil {
		return SkillRegistryConfig{}, false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return SkillRegistryConfig{}, false
	}
	for _, registry := range *c {
		if registry == nil || registry.Name != name {
			continue
		}
		return *registry, true
	}
	return SkillRegistryConfig{}, false
}

func (c *SkillsRegistriesConfig) Set(name string, cfg SkillRegistryConfig) {
	if c == nil {
		return
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	cfg.Name = name
	for i, registry := range *c {
		if registry == nil || registry.Name != name {
			continue
		}
		(*c)[i] = &cfg
		return
	}
	*c = append(*c, &cfg)
}

type SkillsGithubConfig struct {
	BaseURL string       `json:"base_url,omitempty" yaml:"-"               env:"PICOCLAW_TOOLS_SKILLS_GITHUB_BASE_URL"`
	Token   SecureString `json:"token,omitzero"     yaml:"token,omitempty" env:"PICOCLAW_TOOLS_SKILLS_GITHUB_TOKEN"`
	Proxy   string       `json:"proxy,omitempty"    yaml:"-"               env:"PICOCLAW_TOOLS_SKILLS_GITHUB_PROXY"`
}

type SkillRegistryConfig struct {
	Name      string         `json:"name,omitempty"      yaml:"-"                    env:"-"`
	Enabled   bool           `json:"enabled"             yaml:"-"                    env:"-"`
	BaseURL   string         `json:"base_url"            yaml:"-"                    env:"-"`
	AuthToken SecureString   `json:"auth_token,omitzero" yaml:"auth_token,omitempty" env:"-"`
	Param     map[string]any `json:"-"                   yaml:"-"                    env:"-"`
}

const (
	envSkillsClawHubEnabled         = "PICOCLAW_SKILLS_REGISTRIES_CLAWHUB_ENABLED"
	envSkillsClawHubBaseURL         = "PICOCLAW_SKILLS_REGISTRIES_CLAWHUB_BASE_URL"
	envSkillsClawHubAuthToken       = "PICOCLAW_SKILLS_REGISTRIES_CLAWHUB_AUTH_TOKEN"
	envSkillsClawHubSearchPath      = "PICOCLAW_SKILLS_REGISTRIES_CLAWHUB_SEARCH_PATH"
	envSkillsClawHubSkillsPath      = "PICOCLAW_SKILLS_REGISTRIES_CLAWHUB_SKILLS_PATH"
	envSkillsClawHubDownloadPath    = "PICOCLAW_SKILLS_REGISTRIES_CLAWHUB_DOWNLOAD_PATH"
	envSkillsClawHubTimeout         = "PICOCLAW_SKILLS_REGISTRIES_CLAWHUB_TIMEOUT"
	envSkillsClawHubMaxZipSize      = "PICOCLAW_SKILLS_REGISTRIES_CLAWHUB_MAX_ZIP_SIZE"
	envSkillsClawHubMaxResponseSize = "PICOCLAW_SKILLS_REGISTRIES_CLAWHUB_MAX_RESPONSE_SIZE"
	envSkillsGitHubEnabled          = "PICOCLAW_SKILLS_REGISTRIES_GITHUB_ENABLED"
	envSkillsGitHubBaseURL          = "PICOCLAW_SKILLS_REGISTRIES_GITHUB_BASE_URL"
	envSkillsGitHubAuthToken        = "PICOCLAW_SKILLS_REGISTRIES_GITHUB_AUTH_TOKEN"
	envSkillsGitHubProxy            = "PICOCLAW_SKILLS_REGISTRIES_GITHUB_PROXY"
)

func (c *SkillRegistryConfig) DecodeParam(target any) error {
	if c == nil {
		return nil
	}
	if len(c.Param) == 0 {
		return nil
	}
	data, err := json.Marshal(c.Param)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

// MCPServerConfig defines configuration for a single MCP server
type MCPServerConfig struct {
	// Enabled indicates whether this MCP server is active
	Enabled bool `json:"enabled"`
	// Deferred controls whether this server's tools are registered as hidden (deferred/discovery mode).
	// When nil, the global Discovery.Enabled setting applies.
	// When explicitly set to true or false, it overrides the global setting for this server only.
	Deferred *bool `json:"deferred,omitempty"`
	// Command is the executable to run (e.g., "npx", "python", "/path/to/server")
	Command string `json:"command"`
	// Args are the arguments to pass to the command
	Args []string `json:"args,omitempty"`
	// Env are environment variables to set for the server process (stdio only)
	Env map[string]string `json:"env,omitempty"`
	// EnvFile is the path to a file containing environment variables (stdio only)
	EnvFile string `json:"env_file,omitempty"`
	// Type is "stdio", "sse", "http", or "streamable-http".
	// "http" and "streamable-http" both select streamable HTTP request-response
	// mode, while "sse" keeps the standalone SSE listener enabled for
	// server-initiated notifications. Defaults: stdio if command is set, sse if
	// url is set.
	Type string `json:"type,omitempty"`
	// URL is used for SSE/HTTP transport
	URL string `json:"url,omitempty"`
	// Headers are HTTP headers to send with requests (sse/http only)
	Headers map[string]string `json:"headers,omitempty"`
}

// MCPConfig defines configuration for all MCP servers
type MCPConfig struct {
	ToolConfig `                    envPrefix:"PICOCLAW_TOOLS_MCP_"`
	Discovery  ToolDiscoveryConfig `                                json:"discovery"`
	// MaxInlineTextChars controls how much MCP text stays inline before it is saved as an artifact.
	MaxInlineTextChars int `json:"max_inline_text_chars,omitempty" env:"PICOCLAW_TOOLS_MCP_MAX_INLINE_TEXT_CHARS"`
	// Servers is a map of server name to server configuration
	Servers map[string]MCPServerConfig `json:"servers,omitempty"`
}

const DefaultMCPMaxInlineTextChars = 16 * 1024

func (c *MCPConfig) GetMaxInlineTextChars() int {
	if c.MaxInlineTextChars > 0 {
		return c.MaxInlineTextChars
	}
	return DefaultMCPMaxInlineTextChars
}

func LoadConfig(path string) (*Config, error) {
	var migratedCfg *Config
	cfg, err := loadConfigWithLock(path, &migratedCfg, true)
	if err != nil {
		return nil, err
	}
	if migratedCfg != nil {
		_ = SaveConfig(path, migratedCfg)
	}
	return cfg, nil
}

// LoadConfigUnlocked is for callers that already hold the exclusive config
// write lock (for example full-install restore validation). It must not be
// used by general readers.
func LoadConfigUnlocked(path string) (*Config, error) {
	var migratedCfg *Config
	cfg, err := loadConfigWithLock(path, &migratedCfg, false)
	if err != nil {
		return nil, err
	}
	if migratedCfg != nil {
		_ = saveConfigWithoutLock(path, migratedCfg)
	}
	return cfg, nil
}

func loadConfigWithLock(path string, migratedCfg **Config, takeReadLock bool) (*Config, error) {
	if takeReadLock {
		takeLock := false
		if _, statErr := os.Stat(path); statErr == nil {
			takeLock = true
		} else if os.IsNotExist(statErr) {
			// The config file may be temporarily absent during a full restore
			// publish; if its directory exists, still coordinate with writers.
			if _, dirErr := os.Stat(filepath.Dir(path)); dirErr == nil {
				takeLock = true
			}
		}
		if takeLock {
			handle, lockErr := AcquireConfigReadLock(context.Background(), path, 5*time.Second)
			if lockErr != nil {
				return nil, lockErr
			}
			defer handle.Release()
		}
	}
	secResolverLoadMu.Lock()
	defer secResolverLoadMu.Unlock()
	updateResolver(filepath.Dir(path))

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			logger.WarnF(
				"config file not found, using default config",
				map[string]any{"path": path},
			)
			return DefaultConfig(), nil
		}
		return nil, err
	}

	// Parse top-level JSON once and reuse it for version detection, unknown-field
	// diagnostics, and evolution/model_list pre-checks.
	var raw any
	if e := json.Unmarshal(data, &raw); e != nil {
		e = wrapJSONError(data, e, "config.json")
		logger.ErrorCF("config", formatDiagnosticLogMessage("Malformed config file", e), map[string]any{"path": path})
		return nil, e
	}
	if len(data) <= 10 {
		logger.Warn(fmt.Sprintf("content is [%s]", string(data)))
		return DefaultConfig(), nil
	}

	version := 0
	if rawObj, ok := raw.(map[string]any); ok {
		if v, exists := rawObj["version"]; exists {
			switch tv := v.(type) {
			case float64:
				version = int(tv)
			case json.Number:
				if parsed, convErr := tv.Int64(); convErr == nil {
					version = int(parsed)
				}
			}
		}
	}

	// Load config based on detected version
	var cfg *Config
	switch version {
	case 0:
		logger.InfoF(
			"config migrate start",
			map[string]any{"from": version, "to": CurrentVersion},
		)
		if err = validateLegacyConfigDiagnostics(data); err != nil {
			logger.ErrorCF(
				"config",
				formatDiagnosticLogMessage("Failed to load config", err),
				map[string]any{"path": path},
			)
			return nil, err
		}

		var m map[string]any
		m, err = loadConfigMap(path)
		if err != nil {
			logger.ErrorCF(
				"config",
				formatDiagnosticLogMessage("Failed to load config", err),
				map[string]any{"path": path},
			)
			return nil, err
		}

		migrateErr := migrateV0ToV1(m)
		if migrateErr != nil {
			return nil, fmt.Errorf("V0→V1 migration failed: %w", migrateErr)
		}
		migrateErr = migrateV1ToV2(m)
		if migrateErr != nil {
			return nil, fmt.Errorf("V1→V2 migration failed: %w", migrateErr)
		}
		migrateErr = migrateV2ToV3(m)
		if migrateErr != nil {
			return nil, fmt.Errorf("V2→V3 migration failed: %w", migrateErr)
		}

		var migrated []byte
		migrated, err = json.Marshal(m)
		if err != nil {
			return nil, err
		}

		cfg, err = loadConfig(migrated)
		if err != nil {
			return nil, err
		}

		err = MakeBackup(path)
		if err != nil {
			return nil, err
		}

		*migratedCfg = cfg
	case 1:
		// V1→V3 migration: rename channels→channel_list, infer Enabled, migrate channel configs
		logger.InfoF(
			"config migrate start",
			map[string]any{"from": version, "to": CurrentVersion},
		)
		if err = validateLegacyConfigDiagnostics(data); err != nil {
			logger.ErrorCF(
				"config",
				formatDiagnosticLogMessage("Failed to load config", err),
				map[string]any{"path": path},
			)
			return nil, err
		}

		var m map[string]any
		m, err = loadConfigMap(path)
		if err != nil {
			logger.ErrorCF(
				"config",
				formatDiagnosticLogMessage("Failed to load config", err),
				map[string]any{"path": path},
			)
			return nil, err
		}

		migrateErr := migrateV1ToV2(m)
		if migrateErr != nil {
			return nil, fmt.Errorf("V1→V2 migration failed: %w", migrateErr)
		}
		migrateErr = migrateV2ToV3(m)
		if migrateErr != nil {
			return nil, fmt.Errorf("V2→V3 migration failed: %w", migrateErr)
		}

		var migrated []byte
		migrated, err = json.Marshal(m)
		if err != nil {
			return nil, err
		}

		cfg, err = loadConfig(migrated)
		if err != nil {
			return nil, err
		}

		err = MakeBackup(path)
		if err != nil {
			return nil, err
		}

		*migratedCfg = cfg
		logger.InfoF(
			"config migrate success",
			map[string]any{"from": version, "to": CurrentVersion},
		)
	case 2:
		// V2→V3 migration: rename channels→channel_list, convert flat→nested
		logger.InfoF(
			"config migrate start",
			map[string]any{"from": version, "to": CurrentVersion},
		)
		if err = validateLegacyConfigDiagnostics(data); err != nil {
			logger.ErrorCF(
				"config",
				formatDiagnosticLogMessage("Failed to load config", err),
				map[string]any{"path": path},
			)
			return nil, err
		}
		var m map[string]any
		m, err = loadConfigMap(path)
		if err != nil {
			logger.ErrorCF(
				"config",
				formatDiagnosticLogMessage("Failed to load config", err),
				map[string]any{"path": path},
			)
			return nil, err
		}
		migrateErr := migrateV2ToV3(m)
		if migrateErr != nil {
			return nil, fmt.Errorf("V2→V3 migration failed: %w", migrateErr)
		}

		var migrated []byte
		migrated, err = json.Marshal(m)
		if err != nil {
			return nil, err
		}

		cfg, err = loadConfig(migrated)
		if err != nil {
			return nil, err
		}

		err = MakeBackup(path)
		if err != nil {
			return nil, err
		}

		*migratedCfg = cfg
		logger.InfoF(
			"config migrate success",
			map[string]any{"from": version, "to": CurrentVersion},
		)
	case CurrentVersion:
		return loadCurrentConfigWithRaw(path, data, raw)

	default:
		return nil, fmt.Errorf("unsupported config version: %d", version)
	}

	return finalizeLoadedConfigWithRaw(cfg, data, raw)
}

// loadCurrentConfig loads a v3 config and its paired security file without
// running legacy migrations (which may write while the caller holds a lock).
func loadCurrentConfig(path string, data []byte) (*Config, error) {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		err = wrapJSONError(data, err, "config.json")
		logger.ErrorCF("config", formatDiagnosticLogMessage("Failed to load config", err), map[string]any{"path": path})
		return nil, err
	}
	return loadCurrentConfigWithRaw(path, data, raw)
}

func loadCurrentConfigWithRaw(path string, data []byte, raw any) (*Config, error) {
	cfg, err := loadConfigWithRaw(data, raw)
	if err != nil {
		logger.ErrorCF(
			"config",
			formatDiagnosticLogMessage("Failed to load config", err),
			map[string]any{"path": path},
		)
		return nil, err
	}
	secPath := securityPath(path)
	err = loadSecurityConfig(cfg, secPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("failed to load security config: %w", err)
	}
	return finalizeLoadedConfigWithRaw(cfg, data, raw)
}

func finalizeLoadedConfig(cfg *Config, data []byte) (*Config, error) {
	return finalizeLoadedConfigWithRaw(cfg, data, nil)
}

func finalizeLoadedConfigWithRaw(cfg *Config, data []byte, raw any) (*Config, error) {
	if rawObj, ok := raw.(map[string]any); ok {
		if _, hasBindings := rawObj["bindings"]; hasBindings {
			applyLegacyBindingsMigration(data, cfg)
		}
	} else {
		applyLegacyBindingsMigration(data, cfg)
	}

	gatewayHostBeforeEnv := cfg.Gateway.Host

	if err := env.Parse(cfg); err != nil {
		return nil, err
	}
	applySkillsRegistryEnvCompat(cfg)

	if err := cfg.ValidateExecSecurity(); err != nil {
		return nil, err
	}
	if err := InitChannelList(cfg.Channels); err != nil {
		return nil, err
	}
	if err := cfg.ValidateTurnProfile(); err != nil {
		return nil, err
	}
	host, err := resolveGatewayHostFromEnv(gatewayHostBeforeEnv)
	if err != nil {
		return nil, fmt.Errorf("invalid gateway host: %w", err)
	}
	cfg.Gateway.Host = host

	// Expand multi-key configs into separate entries for key-level failover
	cfg.ModelList = expandMultiKeyModels(cfg.ModelList)

	// Validate model_list for uniqueness and required fields
	if err := cfg.ValidateModelList(); err != nil {
		return nil, err
	}

	// Resolve a relative workspace against PICOCLAW_HOME so config files and
	// workspaces stay portable across machines and users.
	if ws := strings.TrimSpace(cfg.Agents.Defaults.Workspace); ws != "" &&
		!filepath.IsAbs(ws) && !strings.HasPrefix(ws, "~") {
		cfg.Agents.Defaults.Workspace = filepath.Join(GetHome(), ws)
	}
	// Ensure Workspace has a default if not set
	if cfg.Agents.Defaults.Workspace == "" {
		homePath := GetHome()
		cfg.Agents.Defaults.Workspace = filepath.Join(homePath, pkg.WorkspaceName)
	}

	cfg.Session.ApplyDmScope()
	cfg.Session.DeriveDmScope()
	// 0.3.x configs have no memory section. Turn the SQLite memory subsystem on
	// with defaults so a workspace can be copied to a server and used directly.
	var memoryPresence struct {
		Memory json.RawMessage `json:"memory"`
	}
	_ = json.Unmarshal(data, &memoryPresence)
	enabledConfigured := false
	if len(memoryPresence.Memory) > 0 && string(memoryPresence.Memory) != "null" {
		var fields map[string]json.RawMessage
		if json.Unmarshal(memoryPresence.Memory, &fields) == nil {
			_, enabledConfigured = fields["enabled"]
		}
	}
	applyMemoryDefaults(cfg, enabledConfigured)
	applyRemovedSearchProviderDefaults(cfg)

	return cfg, nil
}

func applyRemovedSearchProviderDefaults(cfg *Config) {
	if cfg == nil {
		return
	}
	if cfg.Tools.Web.Sogou.Enabled {
		logger.WarnCF("config",
			"tools.web.sogou has been removed and is ignored; configure Tavily or SerpAPI instead",
			nil)
		cfg.Tools.Web.Sogou.Enabled = false
	}
}

func applyMemoryDefaults(cfg *Config, enabledConfigured bool) {
	if cfg == nil {
		return
	}
	// Missing/null memory section or a partial object without an explicit
	// "enabled" field keeps the safe default. Explicit false is respected.
	if !enabledConfigured {
		cfg.Memory.Enabled = true
	}
	if strings.TrimSpace(cfg.Memory.DBPath) == "" {
		cfg.Memory.DBPath = "memory/memory.db"
	}
	if cfg.Memory.BudgetTokens <= 0 {
		cfg.Memory.BudgetTokens = 1200
	}
	// PrivateChannelExclusions intentionally defaults to empty: every channel
	// is private by default (0.7.3), and owners opt out per channel.
	if len(cfg.Memory.PrivateChannels) > 0 {
		logger.WarnCF("config",
			"memory.private_channels is deprecated and ignored; private memories are visible to every channel by default, use private_channel_exclusions to opt out",
			map[string]any{"deprecated_value": cfg.Memory.PrivateChannels})
		cfg.Memory.PrivateChannels = nil
	}
	if cfg.Memory.EpisodicRetentionDays <= 0 {
		cfg.Memory.EpisodicRetentionDays = 365
	}
	if cfg.Memory.CompanionMoodHalfLifeHours < 1 || cfg.Memory.CompanionMoodHalfLifeHours > 72 {
		cfg.Memory.CompanionMoodHalfLifeHours = 12
	}
}

func applySkillsRegistryEnvCompat(cfg *Config) {
	if cfg == nil {
		return
	}

	registryCfg, foundClawHub := cfg.Tools.Skills.Registries.Get("clawhub")
	if !foundClawHub {
		registryCfg = SkillRegistryConfig{
			Name:  "clawhub",
			Param: map[string]any{},
		}
	}
	if registryCfg.Param == nil {
		registryCfg.Param = map[string]any{}
	}

	if raw, envSet := os.LookupEnv(envSkillsClawHubEnabled); envSet {
		if value, err := strconv.ParseBool(strings.TrimSpace(raw)); err == nil {
			registryCfg.Enabled = value
		}
	}
	if value, envSet := os.LookupEnv(envSkillsClawHubBaseURL); envSet {
		registryCfg.BaseURL = value
	}
	if value, envSet := os.LookupEnv(envSkillsClawHubAuthToken); envSet {
		registryCfg.AuthToken = *NewSecureString(value)
	}
	if value, envSet := os.LookupEnv(envSkillsClawHubSearchPath); envSet {
		registryCfg.Param["search_path"] = value
	}
	if value, envSet := os.LookupEnv(envSkillsClawHubSkillsPath); envSet {
		registryCfg.Param["skills_path"] = value
	}
	if value, envSet := os.LookupEnv(envSkillsClawHubDownloadPath); envSet {
		registryCfg.Param["download_path"] = value
	}
	if raw, envSet := os.LookupEnv(envSkillsClawHubTimeout); envSet {
		if value, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			registryCfg.Param["timeout"] = value
		}
	}
	if raw, envSet := os.LookupEnv(envSkillsClawHubMaxZipSize); envSet {
		if value, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			registryCfg.Param["max_zip_size"] = value
		}
	}
	if raw, envSet := os.LookupEnv(envSkillsClawHubMaxResponseSize); envSet {
		if value, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			registryCfg.Param["max_response_size"] = value
		}
	}

	cfg.Tools.Skills.Registries.Set("clawhub", registryCfg)

	githubCfg, foundGitHub := cfg.Tools.Skills.Registries.Get("github")
	if !foundGitHub {
		githubCfg = SkillRegistryConfig{
			Name:  "github",
			Param: map[string]any{},
		}
	}
	if githubCfg.Param == nil {
		githubCfg.Param = map[string]any{}
	}

	if raw, envSet := os.LookupEnv(envSkillsGitHubEnabled); envSet {
		if value, err := strconv.ParseBool(strings.TrimSpace(raw)); err == nil {
			githubCfg.Enabled = value
		}
	}
	if value, envSet := os.LookupEnv(envSkillsGitHubBaseURL); envSet {
		githubCfg.BaseURL = value
	}
	if value, envSet := os.LookupEnv(envSkillsGitHubAuthToken); envSet {
		githubCfg.AuthToken = *NewSecureString(value)
	}
	if value, envSet := os.LookupEnv(envSkillsGitHubProxy); envSet {
		githubCfg.Param["proxy"] = value
	}

	cfg.Tools.Skills.Registries.Set("github", githubCfg)
}

func MakeBackup(path string) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	dateSuffix := time.Now().Format(".20060102.bak")
	// Backup config file
	bakPath := path + dateSuffix
	if err := fileutil.CopyFile(path, bakPath, 0o600); err != nil {
		logger.ErrorF("failed to create config backup", map[string]any{"error": err})
		return fmt.Errorf("failed to create config backup: %w", err)
	}
	// Backup security config file
	secPath := securityPath(path)
	if _, err := os.Stat(secPath); err == nil {
		secBakPath := secPath + dateSuffix
		if secErr := fileutil.CopyFile(secPath, secBakPath, 0o600); secErr != nil {
			logger.ErrorF("failed to create security backup", map[string]any{"error": secErr})
			return fmt.Errorf("failed to create security backup: %w", secErr)
		}
	}
	return nil
}

func toNameIndex(list []*ModelConfig) []string {
	nameList := make([]string, 0, len(list))
	countMap := make(map[string]int)
	for _, model := range list {
		name := model.ModelName
		index := countMap[name]
		nameList = append(nameList, fmt.Sprintf("%s:%d", name, index))
		countMap[name]++
	}
	return nameList
}

func SaveConfig(path string, cfg *Config) error {
	return WithConfigWriteLock(context.Background(), path, func() error {
		return saveConfigWithoutLock(path, cfg)
	})
}

func saveConfigWithoutLock(path string, cfg *Config) error {
	version := cfg.Version
	if version < CurrentVersion {
		version = CurrentVersion
		cfg.Version = CurrentVersion
	}
	// Filter out virtual models into a shallow view so concurrent readers of
	// cfg.ModelList never observe an in-place slice swap.
	nonVirtualModels := make(SecureModelList, 0, len(cfg.ModelList))
	for _, m := range cfg.ModelList {
		if !m.isVirtual {
			nonVirtualModels = append(nonVirtualModels, m)
		}
	}
	view := newConfigPersistView(cfg, version, nonVirtualModels)

	securityData, err := encodeSecurityYAML(&view)
	if err != nil {
		logger.ErrorCF("config", "cannot save .security.yml", map[string]any{"error": err})
		return err
	}
	rawJSON, err := json.Marshal(&view)
	if err != nil {
		return err
	}
	cleanedJSON, err := stripSentinelFields(rawJSON)
	if err != nil {
		return err
	}
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, cleanedJSON, "", "  "); err != nil {
		return err
	}
	return writeConfigPair(path, securityData, formatted.Bytes())
}

func (c *Config) WorkspacePath() string {
	return expandHome(c.Agents.Defaults.Workspace)
}

func expandHome(path string) string {
	if path == "" {
		return path
	}
	if path[0] == '~' {
		home, _ := os.UserHomeDir()
		if len(path) > 1 && path[1] == '/' {
			return home + path[1:]
		}
		return home
	}
	return path
}

// GetModelConfig returns the ModelConfig for the given model name.
// If multiple configs exist with the same model_name, it uses round-robin
// selection for load balancing. Returns an error if the model is not found.
func (c *Config) GetModelConfig(modelName string) (*ModelConfig, error) {
	matches := c.findMatches(modelName)
	if len(matches) == 0 {
		return nil, fmt.Errorf("model %q not found in model_list or providers", modelName)
	}
	if len(matches) == 1 {
		return matches[0], nil
	}

	// Multiple configs - use round-robin for load balancing
	idx := (rrCounter.Add(1) - 1) % uint64(len(matches))
	return matches[idx], nil
}

// findMatches finds all ModelConfig entries with the given model_name.
func (c *Config) findMatches(modelName string) []*ModelConfig {
	var matches []*ModelConfig
	for i := range c.ModelList {
		if c.ModelList[i].ModelName == modelName {
			matches = append(matches, c.ModelList[i])
		}
	}
	return matches
}

// ValidateModelList validates all ModelConfig entries in the model_list.
// It checks that each model config is valid.
// Note: Multiple entries with the same model_name are allowed for load balancing.
func (c *Config) ValidateModelList() error {
	for i := range c.ModelList {
		if err := c.ModelList[i].Validate(); err != nil {
			return fmt.Errorf("model_list[%d]: %w", i, err)
		}
	}
	return nil
}

func (c *Config) SecurityCopyFrom(path string) error {
	return loadSecurityConfig(c, securityPath(path))
}

// ResetToDefaults backs up the current config, creates a default config,
// preserves security credentials from the existing config, and saves it.
func ResetToDefaults(configPath string) error {
	return WithConfigWriteLock(context.Background(), configPath, func() error {
		var previousModelName string
		if data, err := os.ReadFile(configPath); err == nil {
			var prev struct {
				Agents struct {
					Defaults struct {
						ModelName string `json:"model_name"`
					} `json:"defaults"`
				} `json:"agents"`
			}
			if err := json.Unmarshal(data, &prev); err == nil {
				previousModelName = strings.TrimSpace(prev.Agents.Defaults.ModelName)
			}
		}
		if err := MakeBackup(configPath); err != nil {
			return fmt.Errorf("backup before reset: %w", err)
		}
		cfg := DefaultConfig()
		cfg.Session.ApplyDmScope()
		cfg.Session.DeriveDmScope()
		if err := cfg.SecurityCopyFrom(configPath); err != nil {
			logger.WarnF("could not preserve security config", map[string]any{"error": err})
		}
		restoredModel := ""
		if previousModelName != "" {
			for _, m := range cfg.ModelList {
				if m != nil && m.ModelName == previousModelName {
					restoredModel = previousModelName
					break
				}
			}
		}
		if restoredModel == "" {
			for _, m := range cfg.ModelList {
				if m == nil || len(m.APIKeys) == 0 {
					continue
				}
				for _, k := range m.APIKeys {
					if k != nil && strings.TrimSpace(k.String()) != "" {
						restoredModel = m.ModelName
						break
					}
				}
				if restoredModel != "" {
					break
				}
			}
		}
		cfg.Agents.Defaults.ModelName = restoredModel
		return saveConfigWithoutLock(configPath, cfg)
	})
}

func expandMultiKeyModels(models []*ModelConfig) []*ModelConfig {
	var expanded []*ModelConfig

	for _, m := range models {
		keys := m.APIKeys.Values()

		// Single key or no keys: keep as-is
		if len(keys) <= 1 {
			expanded = append(expanded, m)
			continue
		}

		// Multiple keys: expand
		originalName := m.ModelName

		// Create entries for additional keys (key_1, key_2, ...)
		var fallbackNames []string
		for i := 1; i < len(keys); i++ {
			suffix := fmt.Sprintf("__key_%d", i)
			expandedName := originalName + suffix

			// Create a copy for the additional key
			additionalEntry := &ModelConfig{
				ModelName:           expandedName,
				Provider:            m.Provider,
				Model:               m.Model,
				APIBase:             m.APIBase,
				APIKeys:             SimpleSecureStrings(keys[i]),
				Proxy:               m.Proxy,
				AuthMethod:          m.AuthMethod,
				ConnectMode:         m.ConnectMode,
				Workspace:           m.Workspace,
				RPM:                 m.RPM,
				MaxTokensField:      m.MaxTokensField,
				RequestTimeout:      m.RequestTimeout,
				ThinkingLevel:       m.ThinkingLevel,
				ToolSchemaTransform: m.ToolSchemaTransform,
				Streaming:           m.Streaming,
				ExtraBody:           m.ExtraBody,
				CustomHeaders:       m.CustomHeaders,
				UserAgent:           m.UserAgent,
				isVirtual:           true,
			}
			expanded = append(expanded, additionalEntry)
			fallbackNames = append(fallbackNames, expandedName)
		}

		// Create the primary entry with first key and fallbacks
		primaryEntry := &ModelConfig{
			ModelName:           originalName,
			Provider:            m.Provider,
			Model:               m.Model,
			APIBase:             m.APIBase,
			Proxy:               m.Proxy,
			AuthMethod:          m.AuthMethod,
			ConnectMode:         m.ConnectMode,
			Workspace:           m.Workspace,
			RPM:                 m.RPM,
			MaxTokensField:      m.MaxTokensField,
			RequestTimeout:      m.RequestTimeout,
			ThinkingLevel:       m.ThinkingLevel,
			ToolSchemaTransform: m.ToolSchemaTransform,
			Streaming:           m.Streaming,
			ExtraBody:           m.ExtraBody,
			CustomHeaders:       m.CustomHeaders,
			UserAgent:           m.UserAgent,
			APIKeys:             SimpleSecureStrings(keys[0]),
		}

		// Prepend new fallbacks to existing ones
		if len(fallbackNames) > 0 {
			primaryEntry.Fallbacks = append(fallbackNames, m.Fallbacks...)
		} else if len(m.Fallbacks) > 0 {
			primaryEntry.Fallbacks = m.Fallbacks
		}

		expanded = append(expanded, primaryEntry)
	}

	return expanded
}

// ZhihuAccessSecret returns the Zhihu Access Secret. Knowledge base and small
// tools intentionally share the existing web-search credential.
func (c *Config) ZhihuAccessSecret() string {
	if c == nil {
		return ""
	}
	return strings.TrimSpace(c.Tools.Web.ZhihuSearch.AccessSecret.String())
}

// ChatScopeForTool returns the effective private/group switches and whether
// the group switch is locked off by a hard private-only policy.
func (t *ToolsConfig) ChatScopeForTool(name string) (private, group, groupLocked bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "read_file" {
		p, g := t.ReadFile.EffectiveChatScope()
		return p, g, false
	}
	tc, ok := t.toolConfigFor(name)
	if !ok {
		// Tools without a card/config (reaction, delegate, memory, dynamic MCP)
		// keep their existing availability; MCP tools enforce private-only in
		// their own Execute path.
		return true, true, false
	}
	private, group = tc.EffectiveChatScope()
	switch name {
	case "exec", "run_program", "find_skills", "install_skill", "mcp",
		"tool_search_tool_regex", "tool_search_tool_bm25",
		"zhihu_knowledge", "zhihu_tools":
		groupLocked = true
		group = false
	}
	return private, group, groupLocked
}

// ToolAllowsChat reports whether one tool may execute in the given trusted
// chat kind. Missing kind is treated as private (CLI/local).
func (t *ToolsConfig) ToolAllowsChat(name, chatKind string) bool {
	if !t.IsToolEnabled(name) {
		return false
	}
	private, group, _ := t.ChatScopeForTool(name)
	switch strings.ToLower(strings.TrimSpace(chatKind)) {
	case "", "private", "direct", "admin":
		return private
	case "group", "public", "guild", "channel", "channel_group", "room":
		return group
	default:
		return private
	}
}

// SetToolChatScope updates one tool card's private/group switches. The master
// Enabled flag is derived from the two scopes.
func (t *ToolsConfig) SetToolChatScope(name string, private, group bool) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "read_file" {
		t.ReadFile.ChatScope = &ToolChatScope{Private: private, Group: group}
		t.ReadFile.Enabled = private || group
		return nil
	}
	tc, ok := t.toolConfigFor(name)
	if !ok {
		return fmt.Errorf("tool %q cannot be updated", name)
	}
	tc.ChatScope = &ToolChatScope{Private: private, Group: group}
	tc.Enabled = private || group
	return nil
}

func (t *ToolsConfig) toolConfigFor(name string) (*ToolConfig, bool) {
	switch name {
	case "write_file":
		return &t.WriteFile, true
	case "edit_file":
		return &t.EditFile, true
	case "append_file":
		return &t.AppendFile, true
	case "list_dir":
		return &t.ListDir, true
	case "search_files":
		return &t.SearchFiles, true
	case "download_file":
		return &t.DownloadFile, true
	case "send_file":
		return &t.SendFile, true
	case "send_image":
		return &t.SendImage, true
	case "send_tts":
		return &t.SendTTS, true
	case "group_history":
		return &t.GroupHistory.ToolConfig, true
	case "group_file":
		return &t.GroupFile, true
	case "message":
		return &t.Message.ToolConfig, true
	case "question":
		return &t.Question, true
	case "todo":
		return &t.Todo, true
	case "web_search":
		return &t.Web.ToolConfig, true
	case "web_fetch":
		return &t.WebFetch, true
	case "cron":
		return &t.Cron.ToolConfig, true
	case "load_image":
		return &t.LoadImage, true
	case "spawn":
		return &t.Spawn, true
	case "spawn_status":
		return &t.SpawnStatus, true
	case "subagent":
		return &t.Subagent, true
	case "find_skills":
		return &t.FindSkills, true
	case "install_skill":
		return &t.InstallSkill, true
	case "i2c":
		return &t.I2C, true
	case "spi":
		return &t.SPI, true
	case "serial":
		return &t.Serial, true
	case "exec":
		return &t.Exec.ToolConfig, true
	case "run_program":
		return &t.RunProgram.ToolConfig, true
	case "mcp", "tool_search_tool_regex", "tool_search_tool_bm25":
		return &t.MCP.ToolConfig, true
	case "zhihu_knowledge":
		return &t.ZhihuKnowledge, true
	case "zhihu_tools":
		return &t.ZhihuTools, true
	case "zhihu_site_search":
		return &t.ZhihuSiteSearch, true
	case "zhihu_hotlist":
		return &t.ZhihuHotlist, true
	case "zhihu_zhida":
		return &t.ZhihuZhida, true
	}
	return nil, false
}

func (t *ToolsConfig) IsToolEnabled(name string) bool {
	switch name {
	case "web", "web_search":
		return t.Web.Enabled
	case "cron":
		return t.Cron.Enabled
	case "exec":
		return t.Exec.Enabled
	case "run_program":
		return t.RunProgram.Enabled
	case "skills":
		return t.Skills.Enabled
	case "media_cleanup":
		return t.MediaCleanup.Enabled
	case "append_file":
		return t.AppendFile.Enabled
	case "download_file":
		return t.DownloadFile.Enabled
	case "edit_file":
		return t.EditFile.Enabled
	case "find_skills":
		return t.FindSkills.Enabled
	case "i2c":
		return t.I2C.Enabled
	case "install_skill":
		return t.InstallSkill.Enabled
	case "list_dir":
		return t.ListDir.Enabled
	case "load_image":
		return t.LoadImage.Enabled
	case "message":
		return t.Message.Enabled
	case "question":
		return t.Question.Enabled
	case "read_file":
		return t.ReadFile.Enabled
	case "search_files":
		return t.SearchFiles.Enabled
	case "serial":
		return t.Serial.Enabled
	case "spawn":
		return t.Spawn.Enabled
	case "spawn_status":
		return t.SpawnStatus.Enabled
	case "spi":
		return t.SPI.Enabled
	case "subagent":
		return t.Subagent.Enabled
	case "todo":
		return t.Todo.Enabled
	case "web_fetch":
		return t.WebFetch.Enabled
	case "send_file":
		return t.SendFile.Enabled
	case "send_image":
		return t.SendImage.Enabled
	case "send_tts":
		return t.SendTTS.Enabled
	case "group_history":
		return t.GroupHistory.Enabled
	case "group_file":
		return t.GroupFile.Enabled
	case "zhihu_knowledge":
		return t.ZhihuKnowledge.Enabled
	case "zhihu_tools":
		return t.ZhihuTools.Enabled
	case "zhihu_site_search":
		return t.ZhihuSiteSearch.Enabled
	case "zhihu_hotlist":
		return t.ZhihuHotlist.Enabled
	case "zhihu_zhida":
		return t.ZhihuZhida.Enabled
	case "write_file":
		return t.WriteFile.Enabled
	case "mcp":
		return t.MCP.Enabled
	default:
		return true
	}
}
