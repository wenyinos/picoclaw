// PicoClaw - Ultra-lightweight personal AI agent

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bottext"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/commands"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/providers"
)

func (al *AgentLoop) handleCommand(
	ctx context.Context,
	msg bus.InboundMessage,
	agent *AgentInstance,
	opts *processOptions,
) (string, bool) {
	normalizeProcessOptionsInPlace(opts)

	if !commands.HasCommandPrefix(msg.Content) {
		return "", false
	}

	chatType := strings.TrimSpace(msg.Context.ChatType)
	if chatType == "" && opts != nil && opts.Dispatch.InboundContext != nil {
		chatType = strings.TrimSpace(opts.Dispatch.InboundContext.ChatType)
	}

	if cmdName, ok := commands.CommandName(msg.Content); ok && cmdName == "use" {
		if !bus.IsPrivateChatType(chatType) {
			return bottext.T(al.botLanguage(), "command.direct_only"), true
		}
	}

	if matched, handled, reply := al.applyExplicitSkillCommand(msg.Content, agent, opts); matched {
		return reply, handled
	}

	if al.cmdRegistry == nil {
		return "", false
	}

	rt := al.buildCommandsRuntime(ctx, agent, opts)
	executor := commands.NewExecutor(al.cmdRegistry, rt)

	var commandReply string
	result := executor.Execute(ctx, commands.Request{
		Channel:  msg.Channel,
		ChatID:   msg.ChatID,
		ChatType: chatType,
		SenderID: msg.SenderID,
		Text:     msg.Content,
		Reply: func(text string) error {
			commandReply = text
			return nil
		},
	})

	switch result.Outcome {
	case commands.OutcomeHandled:
		if result.Err != nil {
			return mapCommandError(result, al.botLanguage()), true
		}
		if commandReply != "" && !isSilentStopRequest(msg) {
			return commandReply, true
		}
		return "", true
	default: // OutcomePassthrough — let the message fall through to LLM
		return "", false
	}
}

func (al *AgentLoop) applyExplicitSkillCommand(
	raw string,
	agent *AgentInstance,
	opts *processOptions,
) (matched bool, handled bool, reply string) {
	normalizeProcessOptionsInPlace(opts)

	cmdName, ok := commands.CommandName(raw)
	if !ok || cmdName != "use" {
		return false, false, ""
	}

	language := al.botLanguage()
	if opts != nil && opts.Dispatch.InboundContext != nil &&
		!bus.IsPrivateChatType(opts.Dispatch.InboundContext.ChatType) {
		return true, true, bottext.T(language, "command.direct_only")
	}
	if agent == nil || agent.ContextBuilder == nil {
		return true, true, commandsUnavailableSkillMessage(language)
	}

	parts := strings.Fields(strings.TrimSpace(raw))
	if len(parts) < 2 {
		return true, true, buildUseCommandHelp(agent, language)
	}

	arg := strings.TrimSpace(parts[1])
	if strings.EqualFold(arg, "clear") || strings.EqualFold(arg, "off") {
		if opts != nil {
			al.clearPendingSkills(opts.Dispatch.SessionKey)
		}
		return true, true, bottext.T(language, "use.cleared")
	}

	skillName, ok := agent.ContextBuilder.ResolveSkillName(arg)
	if !ok {
		return true, true, bottext.T(language, "use.unknown", arg)
	}

	if len(parts) < 3 {
		if opts == nil || strings.TrimSpace(opts.Dispatch.SessionKey) == "" {
			return true, true, commandsUnavailableSkillMessage(language)
		}
		al.setPendingSkills(opts.Dispatch.SessionKey, []string{skillName})
		return true, true, bottext.T(language, "use.armed", skillName)
	}

	message := strings.TrimSpace(strings.Join(parts[2:], " "))
	if message == "" {
		return true, true, buildUseCommandHelp(agent, language)
	}

	if opts != nil {
		opts.ForcedSkills = append(opts.ForcedSkills, skillName)
		opts.Dispatch.UserMessage = message
		opts.UserMessage = message
	}

	return true, false, ""
}

func (al *AgentLoop) buildCommandsRuntime(
	ctx context.Context,
	agent *AgentInstance,
	opts *processOptions,
) *commands.Runtime {
	normalizeProcessOptionsInPlace(opts)

	registry := al.GetRegistry()
	cfg := al.GetConfig()
	language := bottext.DefaultLanguage
	if cfg != nil {
		language = bottext.Normalize(cfg.Agents.Defaults.BotLanguage)
	}
	rt := &commands.Runtime{
		Config:          cfg,
		Language:        language,
		ListAgentIDs:    registry.ListAgentIDs,
		ListDefinitions: al.cmdRegistry.Definitions,
		ListMCPServers: func(ctx context.Context) []commands.MCPServerInfo {
			if cfg == nil {
				return nil
			}

			if len(cfg.Tools.MCP.Servers) == 0 {
				return nil
			}

			if err := al.ensureMCPInitialized(ctx); err != nil {
				logger.WarnCF("agent", "Failed to refresh MCP status for command",
					map[string]any{
						"error": err.Error(),
					})
			}

			connected := make(map[string]int)
			if manager := al.mcp.getManager(); manager != nil {
				for serverName, conn := range manager.GetServers() {
					connected[serverName] = len(conn.Tools)
				}
			}

			servers := make([]commands.MCPServerInfo, 0, len(cfg.Tools.MCP.Servers))
			for serverName, serverCfg := range cfg.Tools.MCP.Servers {
				toolCount, isConnected := connected[serverName]
				servers = append(servers, commands.MCPServerInfo{
					Name:      serverName,
					Enabled:   serverCfg.Enabled,
					Deferred:  serverIsDeferred(cfg.Tools.MCP.Discovery.Enabled, serverCfg),
					Connected: isConnected,
					ToolCount: toolCount,
				})
			}

			sort.Slice(servers, func(i, j int) bool {
				return strings.ToLower(servers[i].Name) < strings.ToLower(servers[j].Name)
			})

			return servers
		},
		ListMCPTools: func(ctx context.Context, serverName string) ([]commands.MCPToolInfo, error) {
			if cfg == nil {
				return nil, fmt.Errorf("command unavailable: config not loaded")
			}

			serverName = strings.TrimSpace(serverName)
			if serverName == "" {
				return nil, fmt.Errorf("server name is required")
			}

			resolvedName := ""
			var serverCfg config.MCPServerConfig
			for name, candidate := range cfg.Tools.MCP.Servers {
				if strings.EqualFold(name, serverName) {
					resolvedName = name
					serverCfg = candidate
					break
				}
			}
			if resolvedName == "" {
				return nil, fmt.Errorf("MCP server '%s' is not configured", serverName)
			}
			if !serverCfg.Enabled {
				return nil, fmt.Errorf("MCP server '%s' is configured but disabled", resolvedName)
			}
			if !cfg.Tools.IsToolEnabled("mcp") {
				return nil, fmt.Errorf("MCP integration is disabled")
			}

			if err := al.ensureMCPInitialized(ctx); err != nil {
				logger.WarnCF("agent", "Failed to initialize MCP runtime for command",
					map[string]any{
						"server": resolvedName,
						"error":  err.Error(),
					})
			}

			manager := al.mcp.getManager()
			if manager == nil {
				return nil, fmt.Errorf("MCP server '%s' is configured but not connected", resolvedName)
			}

			conn, ok := manager.GetServer(resolvedName)
			if !ok {
				return nil, fmt.Errorf("MCP server '%s' is configured but not connected", resolvedName)
			}

			toolInfos := make([]commands.MCPToolInfo, 0, len(conn.Tools))
			for _, tool := range conn.Tools {
				if tool == nil {
					continue
				}
				name := strings.TrimSpace(tool.Name)
				if name == "" {
					continue
				}

				description := strings.TrimSpace(tool.Description)
				if description == "" {
					description = fmt.Sprintf("MCP tool from %s server", resolvedName)
				}

				toolInfos = append(toolInfos, commands.MCPToolInfo{
					Name:        name,
					Description: description,
					Parameters:  summarizeMCPToolParameters(tool.InputSchema),
				})
			}
			sort.Slice(toolInfos, func(i, j int) bool {
				return toolInfos[i].Name < toolInfos[j].Name
			})
			return toolInfos, nil
		},
		GetEnabledChannels: func() []string {
			if al.channelManager == nil {
				return nil
			}
			return al.channelManager.GetEnabledChannels()
		},
		GetActiveTurn: func() any {
			info := al.GetActiveTurn()
			if info == nil {
				return nil
			}
			return info
		},
		SwitchChannel: func(value string) error {
			if al.channelManager == nil {
				return fmt.Errorf("channel manager not initialized")
			}
			if _, exists := al.channelManager.GetChannel(value); !exists && value != "cli" {
				return fmt.Errorf("channel '%s' not found or not enabled", value)
			}
			return nil
		},
	}
	rt.StopActiveTurn = func() (commands.StopResult, error) {
		if opts == nil {
			return commands.StopResult{}, fmt.Errorf("process options not available")
		}
		return al.stopActiveTurnForSession(opts.Dispatch.SessionKey)
	}
	if agent != nil && agent.ContextBuilder != nil {
		rt.ListSkillNames = agent.ContextBuilder.ListSkillNames
	}
	rt.ReloadConfig = func() error {
		if al.reloadFunc == nil {
			return fmt.Errorf("reload not configured")
		}
		return al.reloadFunc()
	}
	if agent != nil {
		if agent.ContextBuilder != nil {
			rt.ListSkillNames = agent.ContextBuilder.ListSkillNames
		}
		rt.GetModelInfo = func() (string, string) {
			modelMu := agent.modelStateMutex()
			modelMu.RLock()
			defer modelMu.RUnlock()
			return agent.Model, resolvedCandidateProvider(agent.Candidates, cfg.Agents.Defaults.Provider)
		}
		rt.SwitchModel = func(value string) (string, error) {
			value = strings.TrimSpace(value)
			modelMu := agent.modelStateMutex()
			modelMu.Lock()
			defer modelMu.Unlock()
			modelFound := false
			for _, modelCfg := range cfg.ModelList {
				if modelCfg != nil && modelCfg.ModelName == value {
					modelFound = true
					break
				}
			}
			if !modelFound {
				return "", fmt.Errorf("model %q not found in model_list or providers", value)
			}

			nextCandidates := resolveModelCandidates(cfg, cfg.Agents.Defaults.Provider, value, agent.Fallbacks)
			if len(nextCandidates) == 0 {
				return "", fmt.Errorf("model %q did not resolve to any provider candidates", value)
			}
			modelCfg, err := resolvedCandidateModelConfig(cfg, nextCandidates[0], agent.Workspace)
			if err != nil {
				return "", err
			}
			nextProvider, _, err := providers.CreateProviderFromConfig(modelCfg)
			if err != nil {
				return "", fmt.Errorf("failed to initialize model %q: %w", value, err)
			}
			nextCandidateProviders := make(map[string]providers.LLMProvider)
			copyInitializedCandidateProviders(
				agent.CandidateProviders,
				nextCandidateProviders,
				agent.ImageCandidates,
			)
			copyInitializedCandidateProviders(
				agent.CandidateProviders,
				nextCandidateProviders,
				agent.LightCandidates,
			)
			inheritPrimaryProviderForCandidates(
				cfg,
				agent.Workspace,
				nextCandidates[0],
				nextCandidates[1:],
				nextProvider,
				nextCandidateProviders,
			)
			populateCandidateProvidersFromCandidates(
				cfg,
				agent.Workspace,
				nextCandidates[1:],
				nextCandidateProviders,
			)

			oldModel := agent.Model
			oldProvider := agent.Provider
			oldCandidateProviders := agent.CandidateProviders
			previousProviders := make(map[string]providers.LLMProvider, len(oldCandidateProviders)+1)
			for key, provider := range oldCandidateProviders {
				previousProviders[key] = provider
			}
			previousProviders["previous-primary"] = oldProvider
			agent.Model = value
			agent.Provider = nextProvider
			agent.Candidates = nextCandidates
			agent.CandidateProviders = nextCandidateProviders
			agent.ThinkingLevel = parseThinkingLevel(modelCfg.ThinkingLevel)
			agent.ThinkingLevelConfigured = isConfiguredThinkingLevel(modelCfg.ThinkingLevel)

			closeUnreferencedStatefulProviders(
				previousProviders,
				nextCandidateProviders,
				nextProvider,
				agent.LightProvider,
			)
			return oldModel, nil
		}

		rt.ClearHistory = func() error {
			if opts == nil {
				return fmt.Errorf("process options not available")
			}
			// /clear can arrive before any turn has persisted session scope
			// metadata (runAgentLoop records it per turn), so record it here to
			// let the ContextManager resolve which agent owns the session.
			ensureSessionMetadata(
				agent.Sessions,
				opts.Dispatch.SessionKey,
				opts.Dispatch.SessionScope,
				opts.Dispatch.SessionAliases,
			)
			cm := al.getContextManager()
			if cm == nil {
				return fmt.Errorf("context manager not initialized")
			}
			return cm.Clear(ctx, opts.SessionKey)
		}

		rt.AskSideQuestion = func(ctx context.Context, question string) (string, error) {
			return al.askSideQuestion(ctx, agent, opts, question)
		}

		rt.GetIncognito = func() bool {
			if opts == nil {
				return false
			}
			return al.isIncognitoSession(opts.Dispatch.SessionKey)
		}

		rt.SetIncognito = func(enabled bool) error {
			if opts == nil {
				return fmt.Errorf("process options not available")
			}
			sessionKey := strings.TrimSpace(opts.Dispatch.SessionKey)
			if sessionKey == "" {
				return fmt.Errorf("session key is unavailable")
			}
			al.setIncognitoSession(sessionKey, enabled)
			return nil
		}

		rt.GetContextStats = func() *commands.ContextStats {
			if opts == nil || agent.Sessions == nil {
				return nil
			}
			usage := computeContextUsage(agent, opts.SessionKey)
			if usage == nil {
				return nil
			}
			history := agent.Sessions.GetHistory(opts.SessionKey)
			return &commands.ContextStats{
				UsedTokens:        usage.UsedTokens,
				TotalTokens:       usage.TotalTokens,
				HistoryTokens:     usage.HistoryTokens,
				CompressAtTokens:  usage.CompressAtTokens,
				SummarizeAtTokens: usage.SummarizeAtTokens,
				UsedPercent:       usage.UsedPercent,
				MessageCount:      len(history),
			}
		}

		bindingMsg := bus.InboundMessage{Channel: opts.Channel, ChatID: opts.ChatID}

		rt.GetVersion = func() string {
			if cfg != nil && cfg.BuildInfo.Version != "" {
				return cfg.BuildInfo.Version
			}
			return config.Version
		}

		sessionInfo := func(key string) commands.SessionInfo {
			info := commands.SessionInfo{Key: key, Current: key == opts.SessionKey}
			if agent.Sessions == nil {
				return info
			}
			history := agent.Sessions.GetHistory(key)
			info.Messages = len(history)
			for _, msg := range history {
				if msg.Role == "user" && strings.TrimSpace(msg.Content) != "" {
					info.Title = truncateRunes(strings.TrimSpace(msg.Content), 60)
					break
				}
			}
			return info
		}

		rt.GetSessionInfo = func() commands.SessionInfo {
			return sessionInfo(opts.SessionKey)
		}

		rt.ListSessions = func() []commands.SessionInfo {
			if agent.Sessions == nil {
				return nil
			}
			keys := agent.Sessions.ListSessions()
			out := make([]commands.SessionInfo, 0, len(keys))
			for _, key := range keys {
				out = append(out, sessionInfo(key))
			}
			return out
		}

		rt.BindSession = func(id string) error {
			if err := validateSessionKey(id); err != nil {
				return err
			}
			al.setChatSession(bindingMsg, strings.TrimSpace(id))
			return nil
		}

		rt.NewSession = func(title string) (string, error) {
			key := al.newChatSession(bindingMsg, opts.BaseSessionKey)
			if agent.Sessions != nil && strings.TrimSpace(title) != "" {
				ensureSessionMetadata(agent.Sessions, key, opts.Dispatch.SessionScope, nil)
			}
			return key, nil
		}

		rt.Steer = func(text string) error {
			text = strings.TrimSpace(text)
			if text == "" {
				return fmt.Errorf("instruction is required")
			}
			return al.enqueueSteeringMessage(opts.SessionKey, agent.ID, providers.Message{
				Role:    "user",
				Content: text,
			})
		}

		rt.Compact = func() error {
			cm := al.getContextManager()
			if cm == nil {
				return fmt.Errorf("context manager not initialized")
			}
			budget := 0
			if usage := computeContextUsage(agent, opts.SessionKey); usage != nil {
				budget = usage.CompressAtTokens
			}
			return cm.Compact(ctx, &CompactRequest{
				SessionKey: opts.SessionKey,
				Reason:     ContextCompressReasonSummarize,
				Budget:     budget,
			})
		}

		rt.GetHistory = func(limit int) (string, error) {
			if agent.Sessions == nil {
				return "", fmt.Errorf("session store not initialized")
			}
			history := agent.Sessions.GetHistory(opts.SessionKey)
			if len(history) == 0 {
				return "", nil
			}
			if limit <= 0 || limit > len(history) {
				limit = len(history)
			}
			start := len(history) - limit
			var b strings.Builder
			for _, msg := range history[start:] {
				content := strings.TrimSpace(msg.Content)
				if content == "" {
					continue
				}
				b.WriteString(msg.Role)
				b.WriteString(": ")
				b.WriteString(truncateRunes(content, 500))
				b.WriteByte('\n')
			}
			return strings.TrimRight(b.String(), "\n"), nil
		}

		rt.ListModels = func() []commands.ModelInfo {
			if cfg == nil {
				return nil
			}
			current := agent.Model
			out := make([]commands.ModelInfo, 0, len(cfg.ModelList))
			for _, modelCfg := range cfg.ModelList {
				if modelCfg == nil || strings.TrimSpace(modelCfg.ModelName) == "" {
					continue
				}
				out = append(out, commands.ModelInfo{
					Name:     modelCfg.ModelName,
					Provider: modelCfg.Provider,
					Current:  strings.EqualFold(modelCfg.ModelName, current),
				})
			}
			return out
		}

		rt.GetWorkspace = func() (string, []string) {
			current := agent.Workspace
			ids := registry.ListAgentIDs()
			available := make([]string, 0, len(ids))
			for _, id := range ids {
				if a, ok := registry.GetAgent(id); ok && a != nil {
					name := filepath.Base(strings.TrimRight(a.Workspace, "/\\"))
					if name == "" || name == "." {
						name = id
					}
					available = append(available, name)
				}
			}
			return filepath.Base(strings.TrimRight(current, "/\\")), available
		}

		rt.SwitchWorkspace = func(name string) error {
			name = strings.TrimSpace(name)
			if name == "" {
				return fmt.Errorf("workspace name is required")
			}
			for _, id := range registry.ListAgentIDs() {
				a, ok := registry.GetAgent(id)
				if !ok || a == nil {
					continue
				}
				base := filepath.Base(strings.TrimRight(a.Workspace, "/\\"))
				if strings.EqualFold(id, name) || strings.EqualFold(base, name) {
					al.setChatAgent(bindingMsg, a.ID)
					return nil
				}
			}
			return fmt.Errorf("workspace %q not found", name)
		}

		rt.BindProactive = func(botID, targetID string) error {
			if opts == nil {
				return proactiveSyncUnavailableError{}
			}
			return al.bindProactiveTarget(opts.SessionKey, botID, targetID)
		}
		rt.UnbindProactive = func() {
			if opts != nil {
				al.unbindProactiveTarget(opts.SessionKey)
			}
		}
		rt.ListOutbox = func() []commands.OutboxEntry {
			if al.outboundOutbox == nil {
				return nil
			}
			entries := al.outboundOutbox.List()
			out := make([]commands.OutboxEntry, 0, len(entries))
			for _, e := range entries {
				out = append(out, commands.OutboxEntry{
					ID:          e.ID,
					Channel:     e.Channel,
					ChatID:      e.ChatID,
					Attempts:    e.Attempts,
					Outcome:     e.Outcome,
					CreatedAt:   e.CreatedAt,
					NextRetryAt: e.NextRetryAt,
					Preview:     truncateRunes(strings.Join(strings.Fields(e.Content), " "), 40),
				})
			}
			return out
		}
		rt.RetryOutbox = func(retryCtx context.Context, id string) error {
			if al.outboundOutbox == nil || al.channelManager == nil {
				return fmt.Errorf("outbox unavailable")
			}
			return al.outboundOutbox.RetryID(retryCtx, id, al.sendOutboxMessage)
		}
		rt.DropOutbox = func(id string) error {
			if al.outboundOutbox == nil {
				return fmt.Errorf("outbox unavailable")
			}
			return al.outboundOutbox.DropID(id)
		}
		rt.GetWhoami = func(req commands.Request) commands.WhoamiInfo {
			channel := strings.TrimSpace(req.Channel)
			senderID := strings.TrimSpace(req.SenderID)
			var links map[string][]string
			if cfg != nil {
				links = cfg.Session.IdentityLinks
			}
			info := commands.WhoamiInfo{
				Channel:        channel,
				ChatID:         strings.TrimSpace(req.ChatID),
				ChatType:       strings.TrimSpace(req.ChatType),
				SenderID:       senderID,
				CanonicalID:    identity.BuildCanonicalID(channel, senderID),
				LinkedIdentity: identity.ResolveLinkedID(channel, senderID, links),
			}
			if opts != nil {
				info.SessionKey = opts.SessionKey
				info.DomainID = opts.DomainID
			}
			return info
		}
	}
	return rt
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit-1]) + "…"
}

func summarizeMCPToolParameters(schema any) []commands.MCPToolParameterInfo {
	schemaMap := normalizeMCPSchema(schema)
	properties, ok := schemaMap["properties"].(map[string]any)
	if !ok || len(properties) == 0 {
		return nil
	}

	required := make(map[string]struct{})
	switch raw := schemaMap["required"].(type) {
	case []string:
		for _, name := range raw {
			required[name] = struct{}{}
		}
	case []any:
		for _, value := range raw {
			name, ok := value.(string)
			if ok {
				required[name] = struct{}{}
			}
		}
	}

	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}
	sort.Strings(names)

	params := make([]commands.MCPToolParameterInfo, 0, len(names))
	for _, name := range names {
		param := commands.MCPToolParameterInfo{Name: name}
		if propMap, ok := properties[name].(map[string]any); ok {
			if typeName, ok := propMap["type"].(string); ok {
				param.Type = strings.TrimSpace(typeName)
			}
			if desc, ok := propMap["description"].(string); ok {
				param.Description = strings.TrimSpace(desc)
			}
		}
		_, param.Required = required[name]
		params = append(params, param)
	}
	return params
}

func normalizeMCPSchema(schema any) map[string]any {
	if schema == nil {
		return map[string]any{
			"type":       "object",
			"properties": map[string]any{},
			"required":   []string{},
		}
	}

	if schemaMap, ok := schema.(map[string]any); ok {
		return schemaMap
	}

	var jsonData []byte
	switch raw := schema.(type) {
	case json.RawMessage:
		jsonData = raw
	case []byte:
		jsonData = raw
	}

	if jsonData == nil {
		var err error
		jsonData, err = json.Marshal(schema)
		if err != nil {
			return map[string]any{
				"type":       "object",
				"properties": map[string]any{},
				"required":   []string{},
			}
		}
	}

	var result map[string]any
	if err := json.Unmarshal(jsonData, &result); err != nil {
		return map[string]any{
			"type":       "object",
			"properties": map[string]any{},
			"required":   []string{},
		}
	}

	return result
}

func (al *AgentLoop) setPendingSkills(sessionKey string, skillNames []string) {
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" || len(skillNames) == 0 {
		return
	}

	filtered := make([]string, 0, len(skillNames))
	for _, name := range skillNames {
		name = strings.TrimSpace(name)
		if name != "" {
			filtered = append(filtered, name)
		}
	}
	if len(filtered) == 0 {
		return
	}

	al.pendingSkills.Store(sessionKey, filtered)
}

func (al *AgentLoop) takePendingSkills(sessionKey string) []string {
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" {
		return nil
	}

	value, ok := al.pendingSkills.LoadAndDelete(sessionKey)
	if !ok {
		return nil
	}

	skills, ok := value.([]string)
	if !ok {
		return nil
	}

	return append([]string(nil), skills...)
}

func (al *AgentLoop) clearPendingSkills(sessionKey string) {
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" {
		return
	}
	al.pendingSkills.Delete(sessionKey)
}
