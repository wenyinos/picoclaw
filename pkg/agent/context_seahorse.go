//go:build !mipsle && !netbsd && !(freebsd && arm)

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/providers/protocoltypes"
	"github.com/sipeed/picoclaw/pkg/seahorse"
	"github.com/sipeed/picoclaw/pkg/session"
	"github.com/sipeed/picoclaw/pkg/tokenizer"
	toolshared "github.com/sipeed/picoclaw/pkg/tools/shared"
)

type seahorseSessionKeyCtxKey struct{}

type seahorseMemoryManifestCtxKey struct{}

func withSeahorseMemoryManifest(ctx context.Context, m memstore.MemoryUseManifest) context.Context {
	return context.WithValue(ctx, seahorseMemoryManifestCtxKey{}, m.Clone())
}

func seahorseMemoryManifestFromContext(ctx context.Context) (memstore.MemoryUseManifest, bool) {
	if ctx == nil {
		return memstore.MemoryUseManifest{}, false
	}
	m, ok := ctx.Value(seahorseMemoryManifestCtxKey{}).(memstore.MemoryUseManifest)
	if !ok || m.IsEmpty() {
		return memstore.MemoryUseManifest{}, false
	}
	return m.Clone(), true
}

// seahorseManagerConfig holds optional configuration parsed from
// agents.defaults.context_manager_config.
type seahorseManagerConfig struct {
	DBPath                   string   `json:"db_path,omitempty"`
	PerAgentDB               bool     `json:"per_agent_db,omitempty"`
	SummaryModel             string   `json:"summary_model,omitempty"`
	SummaryPromptTemplate    string   `json:"summary_prompt_template,omitempty"`
	IgnoreSessionPatterns    []string `json:"ignore_session_patterns,omitempty"`
	StatelessSessionPatterns []string `json:"stateless_session_patterns,omitempty"`
}

func parseSeahorseManagerConfig(raw json.RawMessage) (seahorseManagerConfig, error) {
	var cfg seahorseManagerConfig
	if len(strings.TrimSpace(string(raw))) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("seahorse: parse context_manager_config: %w", err)
	}
	cfg.DBPath = strings.TrimSpace(cfg.DBPath)
	cfg.SummaryModel = strings.TrimSpace(cfg.SummaryModel)
	cfg.SummaryPromptTemplate = strings.TrimSpace(cfg.SummaryPromptTemplate)
	return cfg, nil
}

func withSeahorseSessionKey(ctx context.Context, sessionKey string) context.Context {
	return seahorse.WithSessionKey(ctx, sessionKey)
}

func seahorseSessionKeyFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if value := seahorse.SessionKeyFromContext(ctx); value != "" {
		return value
	}
	value, _ := ctx.Value(seahorseSessionKeyCtxKey{}).(string)
	return value
}

// seahorseContextManager adapts seahorse.Engine to agent.ContextManager.
type seahorseContextManager struct {
	engine           *seahorse.Engine
	sessions         session.SessionStore // for startup bootstrap
	al               *AgentLoop           // for resolving the agent that owns a session
	cfg              seahorseManagerConfig
	defaultAgentID   string
	defaultWorkspace string
	defaultDBPath    string
	completeFn       seahorse.CompleteFn

	mu      sync.RWMutex
	engines map[string]*seahorse.Engine
}

// newSeahorseContextManager creates a seahorse-backed ContextManager.
func newSeahorseContextManager(rawCfg json.RawMessage, al *AgentLoop) (ContextManager, error) {
	if al == nil {
		return nil, fmt.Errorf("seahorse: AgentLoop is required")
	}

	parsedCfg, err := parseSeahorseManagerConfig(rawCfg)
	if err != nil {
		return nil, err
	}

	// Resolve workspace for DB path. DB stores session data, so it defaults to sessions/.
	agent := al.registry.GetDefaultAgent()
	dbPath := parsedCfg.DBPath
	if dbPath == "" {
		dbPath = filepath.Join(agent.Workspace, "sessions", "seahorse.db")
	}

	// Create CompleteFn from provider
	completeFn := providerToCompleteFnWithModel(al, parsedCfg.SummaryModel)

	// Create engine
	engine, err := seahorse.NewEngine(seahorse.Config{
		DBPath:                   dbPath,
		IgnoreSessionPatterns:    parsedCfg.IgnoreSessionPatterns,
		StatelessSessionPatterns: parsedCfg.StatelessSessionPatterns,
		SummaryPromptTemplate:    parsedCfg.SummaryPromptTemplate,
	}, completeFn)
	if err != nil {
		return nil, fmt.Errorf("seahorse: create engine: %w", err)
	}

	mgr := &seahorseContextManager{
		engine:           engine,
		sessions:         agent.Sessions,
		al:               al,
		cfg:              parsedCfg,
		defaultAgentID:   agent.ID,
		defaultWorkspace: filepath.Clean(agent.Workspace),
		defaultDBPath:    filepath.Clean(dbPath),
		completeFn:       completeFn,
		engines:          map[string]*seahorse.Engine{filepath.Clean(dbPath): engine},
	}

	// Register seahorse tools with the agent's tool registry
	retrieval := mgr.engine.GetRetrieval()
	al.RegisterTool(seahorse.NewGrepTool(retrieval, mgr.resolveTrustedConversation))
	al.RegisterTool(seahorse.NewExpandTool(retrieval, mgr.resolveTrustedConversation))

	// Bootstrap all existing sessions at startup
	if agent.Sessions != nil {
		ctx := context.Background()
		for _, sessionKey := range agent.Sessions.ListSessions() {
			mgr.bootstrapSession(ctx, sessionKey)
		}
	}

	return mgr, nil
}

// providerToCompleteFn wraps the owning agent's provider as a
// seahorse.CompleteFn. The provider is resolved per call from the trusted
// session context so a background summary never reuses another agent's (or a
// stale default agent's) recipient identity.
func providerToCompleteFn(al *AgentLoop) seahorse.CompleteFn {
	return providerToCompleteFnWithModel(al, "")
}

func providerToCompleteFnWithModel(al *AgentLoop, summaryModel string) seahorse.CompleteFn {
	overrideModel := strings.TrimSpace(summaryModel)
	return func(ctx context.Context, prompt string, opts seahorse.CompleteOptions) (string, error) {
		agent := al.seahorseSummaryAgent(ctx)
		if agent == nil || agent.Provider == nil {
			return "", fmt.Errorf("seahorse: summary provider is unavailable")
		}
		providerName, model := agentPrimaryRecipient(agent)
		if overrideModel != "" {
			providerName, model = resolveSeahorseSummaryRecipient(al, providerName, overrideModel)
		}
		if err := checkMemoryEgressFor(al.GetConfig(), providerName, model, true); err != nil {
			return "", err
		}
		if err := al.checkDailyTokenBudget(); err != nil {
			return "", err
		}
		resp, err := agent.Provider.Chat(
			ctx,
			[]providers.Message{{Role: "user", Content: prompt}},
			nil, // no tools for summarization
			model,
			map[string]any{
				"max_tokens":       opts.MaxTokens,
				"temperature":      opts.Temperature,
				"prompt_cache_key": "seahorse",
			},
		)
		if err != nil {
			return "", err
		}
		al.recordTokenUsage(providerName, model, agent.ID, "", "", "summary", resp)
		return resp.Content, nil
	}
}

func resolveSeahorseSummaryRecipient(al *AgentLoop, fallbackProvider, summaryModel string) (string, string) {
	providerName := fallbackProvider
	model := summaryModel
	if cfg := al.GetConfig(); cfg != nil {
		if mc, err := cfg.GetModelConfig(summaryModel); err == nil && mc != nil {
			if strings.TrimSpace(mc.Provider) != "" {
				providerName = strings.TrimSpace(mc.Provider)
			}
			if strings.TrimSpace(mc.Model) != "" {
				model = strings.TrimSpace(mc.Model)
			}
			return providerName, model
		}
	}
	if p, m, ok := strings.Cut(summaryModel, "/"); ok && strings.TrimSpace(p) != "" && strings.TrimSpace(m) != "" {
		return strings.TrimSpace(p), strings.TrimSpace(m)
	}
	return providerName, model
}

func (m *seahorseContextManager) dbPathForAgent(agent *AgentInstance) string {
	if agent == nil {
		return m.defaultDBPath
	}
	agentWS := filepath.Clean(agent.Workspace)
	if m.cfg.PerAgentDB {
		if m.cfg.DBPath != "" && strings.EqualFold(agent.ID, m.defaultAgentID) {
			return m.defaultDBPath
		}
		return filepath.Join(agentWS, "sessions", fmt.Sprintf("seahorse-%s.db", agent.ID))
	}
	if m.cfg.DBPath != "" {
		return m.defaultDBPath
	}
	if agentWS != "" && agentWS != m.defaultWorkspace {
		return filepath.Join(agentWS, "sessions", "seahorse.db")
	}
	return m.defaultDBPath
}

func (m *seahorseContextManager) engineForAgent(agent *AgentInstance) (*seahorse.Engine, error) {
	if m == nil {
		return nil, fmt.Errorf("seahorse: context manager is nil")
	}
	dbPath := filepath.Clean(m.dbPathForAgent(agent))
	if dbPath == "" || dbPath == m.defaultDBPath {
		return m.engine, nil
	}
	m.mu.RLock()
	existing, ok := m.engines[dbPath]
	m.mu.RUnlock()
	if ok && existing != nil {
		return existing, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.engines[dbPath]; ok && existing != nil {
		return existing, nil
	}
	engine, err := seahorse.NewEngine(seahorse.Config{
		DBPath:                   dbPath,
		IgnoreSessionPatterns:    m.cfg.IgnoreSessionPatterns,
		StatelessSessionPatterns: m.cfg.StatelessSessionPatterns,
		SummaryPromptTemplate:    m.cfg.SummaryPromptTemplate,
	}, m.completeFn)
	if err != nil {
		return nil, fmt.Errorf("seahorse: create agent engine (%s): %w", dbPath, err)
	}
	if m.engines == nil {
		m.engines = make(map[string]*seahorse.Engine)
	}
	m.engines[dbPath] = engine
	return engine, nil
}

func (m *seahorseContextManager) engineForSession(sessionKey string) (*seahorse.Engine, error) {
	if m.al == nil || m.al.registry == nil {
		return m.engine, nil
	}
	agent := m.al.agentForSession(sessionKey)
	return m.engineForAgent(agent)
}

func (m *seahorseContextManager) isIncognito(ctx context.Context, sessionKey string) bool {
	if toolshared.ToolIncognito(ctx) {
		return true
	}
	if m != nil && m.al != nil && m.al.isIncognitoSession(sessionKey) {
		return true
	}
	return false
}

// Close closes the default engine and all lazily created per-agent engines.
func (m *seahorseContextManager) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	engines := make([]*seahorse.Engine, 0, len(m.engines)+1)
	seen := make(map[*seahorse.Engine]struct{}, len(m.engines)+1)
	if m.engine != nil {
		seen[m.engine] = struct{}{}
		engines = append(engines, m.engine)
	}
	for _, eng := range m.engines {
		if eng == nil {
			continue
		}
		if _, ok := seen[eng]; ok {
			continue
		}
		seen[eng] = struct{}{}
		engines = append(engines, eng)
	}
	m.mu.Unlock()

	var firstErr error
	for _, eng := range engines {
		if err := eng.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// seahorseSummaryAgent resolves the agent that owns the conversation being
// summarized. Without a trusted session key it fails closed rather than routing
// derived memory through the current default agent.
func (al *AgentLoop) seahorseSummaryAgent(ctx context.Context) *AgentInstance {
	if al == nil || al.registry == nil {
		return nil
	}
	sessionKey := seahorseSessionKeyFromContext(ctx)
	if sessionKey == "" {
		return nil
	}
	return al.agentForSession(sessionKey)
}

// resolveTrustedConversation is the seahorse tool-side authorization boundary.
// It proves that the session belongs to the tool context's agent and maps it
// to exactly one conversation. Missing or conflicting ownership fails closed.
func (m *seahorseContextManager) resolveTrustedConversation(
	ctx context.Context,
	agentID, sessionKey string,
) (int64, error) {
	agentID = strings.TrimSpace(agentID)
	sessionKey = strings.TrimSpace(sessionKey)
	if agentID == "" || sessionKey == "" {
		return 0, fmt.Errorf("trusted agent and session identity are required")
	}
	if m == nil || m.al == nil || m.al.registry == nil {
		return 0, fmt.Errorf("agent registry is unavailable")
	}

	owners := 0
	for _, candidateID := range m.al.registry.ListAgentIDs() {
		agent, ok := m.al.registry.GetAgent(candidateID)
		if !ok || agent == nil || agent.Sessions == nil {
			continue
		}
		resolved := session.ResolveAgentID(agent.Sessions, sessionKey)
		if resolved == "" {
			continue
		}
		if !strings.EqualFold(resolved, agentID) {
			return 0, fmt.Errorf("session belongs to a different agent")
		}
		if !strings.EqualFold(agent.ID, resolved) {
			continue
		}
		owners++
	}
	if owners != 1 {
		return 0, fmt.Errorf("cannot prove exactly one owner for this session")
	}

	engine := m.engine
	if owner, ok := m.al.registry.GetAgent(agentID); ok && owner != nil {
		if resolvedEngine, engErr := m.engineForAgent(owner); engErr == nil && resolvedEngine != nil {
			engine = resolvedEngine
		}
	}
	conversation, err := engine.GetRetrieval().Store().GetConversationBySessionKey(ctx, sessionKey)
	if err != nil {
		return 0, err
	}
	if conversation == nil {
		return 0, fmt.Errorf("conversation not found for this session")
	}
	return conversation.ConversationID, nil
}

// Assemble builds budget-aware context from seahorse SQLite.
func (m *seahorseContextManager) Assemble(ctx context.Context, req *AssembleRequest) (*AssembleResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("seahorse assemble: nil request")
	}
	if m.isIncognito(ctx, req.SessionKey) {
		return &AssembleResponse{}, nil
	}

	budget := req.Budget
	if budget <= 0 {
		budget = 100000
	}

	// Reserve space for model response (spec lines 1400-1410)
	effectiveBudget := budget - req.MaxTokens
	if effectiveBudget <= 0 {
		// MaxTokens >= budget is a configuration problem
		// Use 50% as minimum to avoid guaranteed overflow
		logger.WarnCF("agent", "MaxTokens >= budget, using 50% fallback",
			map[string]any{"budget": budget, "max_tokens": req.MaxTokens})
		effectiveBudget = budget / 2
	}

	engine, err := m.engineForSession(req.SessionKey)
	if err != nil {
		return nil, fmt.Errorf("seahorse assemble: %w", err)
	}
	result, err := engine.Assemble(withSeahorseSessionKey(ctx, req.SessionKey), req.SessionKey, seahorse.AssembleInput{
		Budget: effectiveBudget,
	})
	if err != nil {
		return nil, fmt.Errorf("seahorse assemble: %w", err)
	}
	if result == nil {
		return &AssembleResponse{}, nil
	}

	history := seahorseToProviderMessages(result)

	// Summary is already formatted as XML with system prompt addition by assembler
	return &AssembleResponse{
		History: history,
		Summary: result.Summary,
	}, nil
}

// Compact compresses conversation history via seahorse summarization.
func (m *seahorseContextManager) Compact(ctx context.Context, req *CompactRequest) error {
	if req == nil {
		return nil
	}
	if m.isIncognito(ctx, req.SessionKey) {
		return nil
	}

	engine, err := m.engineForSession(req.SessionKey)
	if err != nil {
		return err
	}

	// For retry (LLM overflow), use aggressive CompactUntilUnder to guarantee
	// context shrinks below budget (spec lines ~1410).
	if req.Reason == ContextCompressReasonRetry && req.Budget > 0 {
		_, err := engine.CompactUntilUnder(withSeahorseSessionKey(ctx, req.SessionKey), req.SessionKey, req.Budget)
		if err == nil {
			m.recordSummaryManifest(ctx, req.SessionKey, string(req.Reason))
		}
		return err
	}

	_, err = engine.Compact(withSeahorseSessionKey(ctx, req.SessionKey), req.SessionKey, seahorse.CompactInput{
		Force:  req.Reason == ContextCompressReasonRetry,
		Budget: &req.Budget,
	})
	if err == nil {
		m.recordSummaryManifest(ctx, req.SessionKey, string(req.Reason))
	}
	return err
}

func (m *seahorseContextManager) recordSummaryManifest(ctx context.Context, sessionKey, reason string) {
	manifest, ok := seahorseMemoryManifestFromContext(ctx)
	if !ok || m == nil || m.al == nil {
		return
	}
	agent := m.al.agentForSession(sessionKey)
	if agent == nil || agent.ContextBuilder == nil || agent.ContextBuilder.longTerm == nil {
		return
	}
	childID := sessionKey
	if reason = strings.TrimSpace(reason); reason != "" {
		childID = sessionKey + ":" + reason
	}
	if err := agent.ContextBuilder.longTerm.RecordUseManifest(
		ctx, memstore.ChildKindSeahorseSummary, childID, manifest,
	); err != nil {
		logger.WarnCF("memory", "failed to record seahorse summary memory use manifest", map[string]any{
			"session_key": sessionKey,
			"child_id":    childID,
			"error":       err.Error(),
		})
	}
}

// Ingest records a message into seahorse SQLite.
// All existing sessions are bootstrapped at startup, so this only ingests new messages.
func (m *seahorseContextManager) Ingest(ctx context.Context, req *IngestRequest) error {
	if req == nil {
		return nil
	}
	if m.isIncognito(ctx, req.SessionKey) {
		return nil
	}

	engine, err := m.engineForSession(req.SessionKey)
	if err != nil {
		return err
	}
	msg := providerToSeahorseMessage(req.Message)
	_, err = engine.Ingest(ctx, req.SessionKey, []seahorse.Message{msg})
	return err
}

// Clear removes all stored context for a session (seahorse DB + JSONL).
func (m *seahorseContextManager) Clear(ctx context.Context, sessionKey string) error {
	engine, err := m.engineForSession(sessionKey)
	if err != nil {
		return err
	}
	if err := engine.ClearSession(ctx, sessionKey); err != nil {
		return err
	}
	// The session may belong to a routed (non-default) agent whose JSONL
	// store differs from the bootstrap store, so clear the owner's store.
	sessions := m.sessions
	if m.al != nil {
		if agent := m.al.agentForSession(sessionKey); agent != nil && agent.Sessions != nil {
			sessions = agent.Sessions
		}
	}
	if sessions != nil {
		sessions.SetHistory(sessionKey, []providers.Message{})
		sessions.SetSummary(sessionKey, "")
		return sessions.Save(sessionKey)
	}
	return nil
}

// bootstrapSession reconciles JSONL session history into seahorse SQLite.
func (m *seahorseContextManager) bootstrapSession(ctx context.Context, sessionKey string) {
	if m.sessions == nil {
		return
	}

	history := m.sessions.GetHistory(sessionKey)
	if len(history) == 0 {
		return
	}

	// Convert provider messages to seahorse messages
	msgs := make([]seahorse.Message, len(history))
	for i, h := range history {
		msgs[i] = providerToSeahorseMessage(h)
	}

	if err := m.engine.Bootstrap(ctx, sessionKey, msgs); err != nil {
		logger.WarnCF("seahorse", "bootstrap", map[string]any{
			"session": sessionKey,
			"error":   err.Error(),
		})
	}
}

// providerToSeahorseMessage converts a providers.Message to a seahorse.Message.
func providerToSeahorseMessage(msg protocoltypes.Message) seahorse.Message {
	result := seahorse.Message{
		Role:             msg.Role,
		Content:          msg.Content,
		ModelName:        msg.ModelName,
		ReasoningContent: msg.ReasoningContent,
		TokenCount:       tokenizer.EstimateMessageTokens(msg),
		CreatedAt:        normalizeSeahorseMessageCreatedAt(msg.CreatedAt),
	}

	// Convert ToolCalls → MessageParts
	for _, tc := range msg.ToolCalls {
		part := seahorse.MessagePart{
			Type:       "tool_use",
			Name:       tc.Function.Name,
			Arguments:  tc.Function.Arguments,
			ToolCallID: tc.ID,
		}
		result.Parts = append(result.Parts, part)
	}

	// Convert tool result
	if msg.ToolCallID != "" {
		part := seahorse.MessagePart{
			Type:       "tool_result",
			ToolCallID: msg.ToolCallID,
			Text:       msg.Content,
		}
		result.Parts = append(result.Parts, part)
	}

	// Convert media attachments
	for _, mediaURI := range msg.Media {
		part := seahorse.MessagePart{
			Type:     "media",
			MediaURI: mediaURI,
		}
		result.Parts = append(result.Parts, part)
	}

	return result
}

func normalizeSeahorseMessageCreatedAt(createdAt *time.Time) time.Time {
	if createdAt == nil || createdAt.IsZero() {
		return time.Time{}
	}
	return createdAt.UTC().Truncate(time.Second)
}

// seahorseToProviderMessages converts a seahorse.AssembleResult to []providers.Message.
func seahorseToProviderMessages(result *seahorse.AssembleResult) []protocoltypes.Message {
	messages := make([]protocoltypes.Message, 0, len(result.Messages))

	// Convert assembled messages (which already include summary XML messages)
	for _, msg := range result.Messages {
		pm := protocoltypes.Message{
			Role:             msg.Role,
			Content:          msg.Content,
			ModelName:        msg.ModelName,
			ReasoningContent: msg.ReasoningContent,
		}

		// Reconstruct ToolCalls from parts
		for _, part := range msg.Parts {
			if part.Type == "tool_use" {
				pm.ToolCalls = append(pm.ToolCalls, protocoltypes.ToolCall{
					ID:   part.ToolCallID,
					Type: "function", // Required by OpenAI-compatible APIs (GLM, etc.)
					Function: &protocoltypes.FunctionCall{
						Name:      part.Name,
						Arguments: part.Arguments,
					},
				})
			}
			if part.Type == "tool_result" {
				pm.ToolCallID = part.ToolCallID
				if pm.Content == "" && part.Text != "" {
					pm.Content = part.Text
				}
			}
			if part.Type == "media" && part.MediaURI != "" {
				pm.Media = append(pm.Media, part.MediaURI)
			}
		}

		messages = append(messages, pm)
	}

	return messages
}

func init() {
	if err := RegisterContextManager("seahorse", newSeahorseContextManager); err != nil {
		panic(fmt.Sprintf("register seahorse context manager: %v", err))
	}
}
