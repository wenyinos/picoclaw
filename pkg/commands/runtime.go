package commands

import (
	"context"

	"github.com/sipeed/picoclaw/pkg/config"
)

type MCPServerInfo struct {
	Name      string
	Enabled   bool
	Deferred  bool
	Connected bool
	ToolCount int
}

type MCPToolParameterInfo struct {
	Name        string
	Type        string
	Description string
	Required    bool
}

type MCPToolInfo struct {
	Name        string
	Description string
	Parameters  []MCPToolParameterInfo
}

// ContextStats describes current session context window usage.
type ContextStats struct {
	UsedTokens        int
	TotalTokens       int // model context window
	HistoryTokens     int // history-only tokens (what maybeSummarize checks)
	CompressAtTokens  int // hard budget compression threshold
	SummarizeAtTokens int // soft summarization trigger
	UsedPercent       int // 0-100
	MessageCount      int
}

// StopResult describes the outcome of a stop request for the current session.
type StopResult struct {
	Stopped  bool
	TaskName string
}

// SessionInfo describes one session for /session and /status.
type SessionInfo struct {
	Key      string
	Title    string
	Current  bool
	Messages int
}

// ModelInfo describes one configured model for /model.
type ModelInfo struct {
	Name     string
	Provider string
	Current  bool
}

// OutboxEntry describes one persisted outbound outbox item for /outbox.
type OutboxEntry struct {
	ID          string
	Channel     string
	ChatID      string
	Attempts    int
	Outcome     string
	CreatedAt   int64
	NextRetryAt int64
	Preview     string
}

// WhoamiInfo describes the caller's resolved identity and routing metadata for /whoami.
type WhoamiInfo struct {
	Channel        string
	ChatID         string
	ChatType       string
	SenderID       string
	CanonicalID    string
	LinkedIdentity string
	SessionKey     string
	DomainID       string
}

// Runtime provides runtime dependencies to command handlers. It is constructed
// per-request by the agent loop so that per-request state (like session scope)
// can coexist with long-lived callbacks (like GetModelInfo).
type Runtime struct {
	Config             *config.Config
	Language           string
	GetModelInfo       func() (name, provider string)
	AskSideQuestion    func(ctx context.Context, question string) (string, error)
	ListAgentIDs       func() []string
	ListDefinitions    func() []Definition
	ListSkillNames     func() []string
	ListMCPServers     func(ctx context.Context) []MCPServerInfo
	ListMCPTools       func(ctx context.Context, serverName string) ([]MCPToolInfo, error)
	GetEnabledChannels func() []string
	GetActiveTurn      func() any // Returning any to avoid circular dependency with agent package
	GetContextStats    func() *ContextStats
	SwitchModel        func(value string) (oldModel string, err error)
	SwitchChannel      func(value string) error
	ClearHistory       func() error
	ReloadConfig       func() error
	StopActiveTurn     func() (StopResult, error)
	GetVersion         func() string
	GetSessionInfo     func() SessionInfo
	ListSessions       func() []SessionInfo
	BindSession        func(id string) error
	NewSession         func(title string) (string, error)
	Steer              func(text string) error
	Compact            func() error
	GetHistory         func(limit int) (string, error)
	ListModels         func() []ModelInfo
	GetWorkspace       func() (current string, available []string)
	SwitchWorkspace    func(name string) error
	BindProactive      func(botID, targetID string) error
	UnbindProactive    func()
	SetIncognito       func(enabled bool) error
	GetIncognito       func() bool
	ListOutbox         func() []OutboxEntry
	RetryOutbox        func(ctx context.Context, id string) error
	DropOutbox         func(id string) error
	GetWhoami          func(req Request) WhoamiInfo
}
