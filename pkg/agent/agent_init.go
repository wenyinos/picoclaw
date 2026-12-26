// PicoClaw - Ultra-lightweight personal AI agent

package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/agent/interfaces"
	"github.com/sipeed/picoclaw/pkg/audio/asr"
	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/commands"
	"github.com/sipeed/picoclaw/pkg/config"
	runtimeevents "github.com/sipeed/picoclaw/pkg/events"
	"github.com/sipeed/picoclaw/pkg/imagegen"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/skills"
	"github.com/sipeed/picoclaw/pkg/state"
	"github.com/sipeed/picoclaw/pkg/tools"
	"github.com/sipeed/picoclaw/pkg/usage"
)

func NewAgentLoop(
	cfg *config.Config,
	msgBus *bus.MessageBus,
	provider providers.LLMProvider,
	opts ...AgentLoopOption,
) *AgentLoop {
	registry := NewAgentRegistry(cfg, provider)

	// Create state manager using default agent's workspace for channel recording
	defaultAgent := registry.GetDefaultAgent()
	var stateManager *state.Manager
	var cooldownPath string
	if defaultAgent != nil {
		stateManager = state.NewManager(defaultAgent.Workspace)
		if defaultAgent.Workspace != "" {
			cooldownPath = filepath.Join(defaultAgent.Workspace, "state", "provider-cooldown.json")
		}
	}

	// Set up shared fallback chain with persisted billing cooldown and rate limiting.
	cooldown := providers.NewCooldownTrackerWithStore(cooldownPath)
	rl := providers.NewRateLimiterRegistry()
	// Register rate limiters for all agents' candidates so that RPM limits
	// configured in ModelConfig are enforced before each LLM call.
	for _, agentID := range registry.ListAgentIDs() {
		if agent, ok := registry.GetAgent(agentID); ok {
			rl.RegisterCandidates(agent.Candidates)
			rl.RegisterCandidates(agent.LightCandidates)
			if len(agent.ImageCandidates) > 0 {
				rl.RegisterCandidates(agent.ImageCandidates)
			}
		}
	}
	fallbackChain := providers.NewFallbackChain(cooldown, rl)

	bridge, err := newEvolutionBridge(registry, cfg, provider)
	if err != nil {
		logger.WarnCF("agent", "Failed to initialize evolution bridge", map[string]any{
			"error": err.Error(),
		})
	}

	// Determine worker pool size from config (default: 1 = sequential)
	workerPoolSize := cfg.Agents.Defaults.MaxParallelTurns
	if workerPoolSize <= 0 {
		workerPoolSize = 1
	}

	queuePath := ""
	journalPath := ""
	outboxPath := ""
	if defaultAgent != nil && defaultAgent.Workspace != "" {
		queuePath = filepath.Join(defaultAgent.Workspace, "state", "pending-inbound.json")
		journalPath = filepath.Join(defaultAgent.Workspace, "state", "inflight-turns.json")
		outboxPath = filepath.Join(defaultAgent.Workspace, "state", "outbound-failed.json")
	}

	al := &AgentLoop{
		bus:               msgBus,
		cfg:               cfg,
		registry:          registry,
		state:             stateManager,
		fallback:          fallbackChain,
		cmdRegistry:       commands.NewRegistry(commands.BuiltinDefinitions()),
		evolution:         bridge,
		steering:          newSteeringQueue(parseSteeringMode(cfg.Agents.Defaults.SteeringMode)),
		pendingInbound:    newBusyQueue(queuePath),
		outboundOutbox:    newOutboundOutbox(outboxPath),
		turnJournal:       newTurnJournal(journalPath),
		chatBindings:      newChatBindingStore(),
		batchInput:        newBatchInputStore(),
		pendingApprovals:  newApprovalStore(),
		workerSem:         make(chan struct{}, workerPoolSize),
		ownsRuntimeEvents: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(al)
		}
	}
	if al.runtimeEvents == nil {
		al.runtimeEvents = runtimeevents.NewBus()
		al.ownsRuntimeEvents = true
	}
	if al.usageLedger == nil {
		if home := config.GetHome(); home != "" {
			if ledger, err := usage.Open(usage.DefaultDBPath(home)); err != nil {
				logger.WarnCF("agent", "Failed to open token usage ledger", map[string]any{
					"error": err.Error(),
				})
			} else {
				al.usageLedger = ledger
			}
		}
	}
	if bridge != nil {
		bridge.setCurrentCheck(al.isCurrentEvolutionBridge)
		bridge.setUsageRecorder(func(providerName, model string, usageInfo *providers.UsageInfo) {
			al.recordUsageInfo(providerName, model, "", "", "", "evolution", usageInfo)
		})
		if err := bridge.subscribeRuntimeEvents(al.runtimeEvents.Channel()); err != nil {
			logger.WarnCF("agent", "Failed to subscribe evolution bridge to runtime events", map[string]any{
				"error": err.Error(),
			})
		}
	}
	al.activeReqCond = sync.NewCond(&al.activeReqMu)
	al.refreshRuntimeEventLogger(cfg)
	al.providerFactory = providers.CreateProviderFromConfig
	al.hooks = NewHookManager(al.runtimeEvents.Channel())
	configureHookManagerFromConfig(al.hooks, cfg)
	al.contextManager = al.resolveContextManager()

	// Register shared tools to all agents (now that al is created)
	registerSharedTools(al, cfg, msgBus, registry, provider)

	return al
}

func registerSharedTools(
	al *AgentLoop,
	cfg *config.Config,
	msgBus interfaces.MessageBus,
	registry *AgentRegistry,
	provider providers.LLMProvider,
) {
	allowReadPaths := buildAllowReadPatterns(cfg)
	allowWritePaths := compilePatterns(cfg.Tools.AllowWritePaths)
	var ttsProvider tts.TTSProvider
	if cfg.Tools.IsToolEnabled("send_tts") {
		var err error
		ttsProvider, err = tts.ResolveTTS(cfg)
		if err != nil {
			logger.WarnCF("voice-tts", "send_tts enabled but TTS provider configuration is invalid", map[string]any{
				"error": err.Error(),
			})
		} else if ttsProvider == nil {
			logger.WarnCF("voice-tts", "send_tts enabled but no TTS provider configured", nil)
		}
	}

	for _, agentID := range registry.ListAgentIDs() {
		agent, ok := registry.GetAgent(agentID)
		if !ok {
			continue
		}

		if cfg.Tools.IsToolEnabled("web") {
			searchTool, err := tools.NewWebSearchTool(tools.WebSearchToolOptionsFromConfig(cfg))
			if err != nil {
				logger.ErrorCF("agent", "Failed to create web search tool", map[string]any{"error": err.Error()})
			} else if searchTool != nil {
				agent.Tools.Register(searchTool)
			}
		}
		if cfg.Tools.IsToolEnabled("web_fetch") {
			fetchTool, err := tools.NewWebFetchToolWithProxy(
				50000,
				cfg.Tools.Web.Proxy,
				cfg.Tools.Web.Format,
				cfg.Tools.Web.FetchLimitBytes,
				cfg.Tools.Web.PrivateHostWhitelist)
			if err != nil {
				logger.ErrorCF("agent", "Failed to create web fetch tool", map[string]any{"error": err.Error()})
			} else {
				agent.Tools.Register(fetchTool)
			}
		}

		// Hardware tools (I2C, SPI) - Linux only, returns error on other platforms
		if cfg.Tools.IsToolEnabled("i2c") {
			agent.Tools.Register(tools.NewI2CTool())
		}
		if cfg.Tools.IsToolEnabled("spi") {
			agent.Tools.Register(tools.NewSPITool())
		}
		if cfg.Tools.IsToolEnabled("serial") {
			agent.Tools.Register(tools.NewSerialTool())
		}

		// Message tool
		if cfg.Tools.IsToolEnabled("message") {
			messageTool := tools.NewMessageTool()
			if cfg.Tools.Message.MediaEnabled {
				messageTool.ConfigureLocalMedia(
					agent.Workspace,
					cfg.Agents.Defaults.RestrictToWorkspace,
					cfg.Agents.Defaults.GetMaxMediaSize(),
					allowReadPaths,
				)
			}
			messageTool.SetSendCallback(func(
				ctx context.Context,
				channel, chatID, content, replyToMessageID string,
				mediaParts []bus.MediaPart,
			) error {
				content = GuardAssistantText(content, al.botLanguage())
				outboundCtx := bus.NewOutboundContext(channel, chatID, replyToMessageID)
				if chatKind := tools.ToolChatKind(ctx); chatKind != "" {
					outboundCtx.ChatType = normalizeDirectChatType(chatKind)
				}
				outboundAgentID, outboundSessionKey, outboundScope := outboundTurnMetadata(
					tools.ToolAgentID(ctx),
					tools.ToolSessionKey(ctx),
					tools.ToolSessionScope(ctx),
				)
				if len(mediaParts) > 0 {
					outboundMedia := bus.OutboundMediaMessage{
						Channel:    channel,
						ChatID:     chatID,
						Context:    outboundCtx,
						AgentID:    outboundAgentID,
						SessionKey: outboundSessionKey,
						Scope:      outboundScope,
						Parts:      mediaParts,
					}
					if al.channelManager != nil && channel != "" {
						return al.channelManager.SendMedia(ctx, outboundMedia)
					}
					pubCtx, pubCancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer pubCancel()
					return msgBus.PublishOutboundMedia(pubCtx, outboundMedia)
				}
				outboundMessage := bus.OutboundMessage{
					Channel:          channel,
					ChatID:           chatID,
					Context:          outboundCtx,
					AgentID:          outboundAgentID,
					SessionKey:       outboundSessionKey,
					Scope:            outboundScope,
					Content:          content,
					ReplyToMessageID: replyToMessageID,
				}
				if al.channelManager != nil && channel != "" {
					return al.channelManager.SendMessage(ctx, outboundMessage)
				}
				pubCtx, pubCancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer pubCancel()
				return msgBus.PublishOutbound(pubCtx, outboundMessage)
			})
			agent.Tools.Register(messageTool)
		}
		if cfg.Tools.IsToolEnabled("reaction") {
			reactionTool := tools.NewReactionTool()
			reactionTool.SetReactionCallback(func(ctx context.Context, channel, chatID, messageID string) error {
				if al.channelManager == nil {
					return fmt.Errorf("channel manager not configured")
				}
				ch, ok := al.channelManager.GetChannel(channel)
				if !ok {
					return fmt.Errorf("channel %s not found", channel)
				}
				rc, ok := ch.(channels.ReactionCapable)
				if !ok {
					return fmt.Errorf("channel %s does not support reactions", channel)
				}
				_, err := rc.ReactToMessage(ctx, chatID, messageID)
				return err
			})
			agent.Tools.Register(reactionTool)
		}
		if cfg.Tools.IsToolEnabled("question") {
			questionTool := tools.NewQuestionTool()
			questionTool.SetAskCallback(al.storePendingQuestion)
			agent.Tools.Register(questionTool)
		}
		if cfg.Tools.IsToolEnabled("todo") {
			agent.Tools.Register(tools.NewTodoToolWithStorePath(filepath.Join(agent.Workspace, "state", "todos.json")))
		}

		// Send file tool (outbound media via MediaStore — store injected later by SetMediaStore)
		if cfg.Tools.IsToolEnabled("send_file") {
			sendFileTool := tools.NewSendFileTool(
				agent.Workspace,
				cfg.Agents.Defaults.RestrictToWorkspace,
				cfg.Agents.Defaults.GetMaxMediaSize(),
				nil,
				allowReadPaths,
			)
			agent.Tools.Register(sendFileTool)
		}

		if al.groupHistory != nil {
			if cfg.Tools.IsToolEnabled("group_history") {
				agent.Tools.Register(tools.NewGroupHistoryTool(al.groupHistory))
			}
			if cfg.Tools.IsToolEnabled("group_file") {
				agent.Tools.Register(tools.NewGroupFileTool(al.groupHistory, agent.Workspace))
			}
		}

		if cfg.Tools.IsToolEnabled("download_file") {
			downloadTool, err := tools.NewDownloadFileTool(
				agent.Workspace,
				cfg.Agents.Defaults.RestrictToWorkspace,
				cfg.Agents.Defaults.GetMaxMediaSize(),
				cfg.Tools.Web.Proxy,
				allowWritePaths,
			)
			if err != nil {
				logger.ErrorCF("agent", "Failed to create download_file tool", map[string]any{
					"error": err.Error(),
				})
			} else {
				agent.Tools.Register(downloadTool)
			}
		}

		if cfg.Tools.IsToolEnabled("send_image") {
			sendImageTool, err := tools.NewSendImageTool(
				agent.Workspace,
				cfg.Agents.Defaults.GetMaxMediaSize(),
				nil,
				cfg.Tools.Web.Proxy,
			)
			if err != nil {
				logger.ErrorCF("agent", "Failed to create send_image tool", map[string]any{
					"error": err.Error(),
				})
			} else {
				sendImageTool.SetTavilySearch(
					cfg.Tools.Web.Tavily.APIKeys.Values(),
					cfg.Tools.Web.Tavily.BaseURL,
					cfg.Tools.Web.Enabled && cfg.Tools.Web.Tavily.Enabled,
				)
				sendImageTool.SetSerpAPISearch(
					cfg.Tools.Web.SerpAPI.APIKey.String(),
					cfg.Tools.Web.SerpAPI.BaseURL,
					cfg.Tools.Web.SerpAPI.MaxResults,
					cfg.Tools.Web.Enabled && cfg.Tools.Web.SerpAPI.Enabled,
				)
				sendImageTool.SetDeepSeekSearch(
					cfg.Tools.Web.DeepSeekSearch.APIKey.String(),
					cfg.Tools.Web.DeepSeekSearch.BaseURL,
					cfg.Tools.Web.DeepSeekSearch.MaxResults,
					cfg.Tools.Web.Enabled && cfg.Tools.Web.DeepSeekSearch.Enabled,
				)
				sendImageTool.SetReadPathPolicy(
					cfg.Agents.Defaults.RestrictToWorkspace,
					allowReadPaths,
				)
				sendImageTool.SetChannelGate(al.imageChannelGate)
				agent.Tools.Register(sendImageTool)
			}
		}

		// Zhihu content, knowledge and small tools share the web-search Access
		// Secret. They are separate cards so the owner can enable each surface.
		if cfg.Tools.IsToolEnabled("zhihu_knowledge") || cfg.Tools.IsToolEnabled("zhihu_tools") ||
			cfg.Tools.IsToolEnabled("zhihu_site_search") || cfg.Tools.IsToolEnabled("zhihu_hotlist") ||
			cfg.Tools.IsToolEnabled("zhihu_zhida") {
			secret := cfg.ZhihuAccessSecret()
			if secret == "" {
				logger.WarnCF("agent", "Zhihu tools enabled but Access Secret is not configured", map[string]any{
					"hint": "tools.web.zhihu_search.access_secret",
				})
			} else {
				baseURL := cfg.Tools.ZhihuAPI.EffectiveBaseURL()
				if cfg.Tools.IsToolEnabled("zhihu_knowledge") {
					knowledgeTool, err := tools.NewZhihuKnowledgeTool(
						agent.Workspace, secret, baseURL, cfg.Tools.Web.Proxy, 0,
					)
					if err != nil {
						logger.ErrorCF("agent", "Failed to create zhihu_knowledge tool", map[string]any{
							"error": err.Error(),
						})
					} else {
						agent.Tools.Register(knowledgeTool)
					}
				}
				if cfg.Tools.IsToolEnabled("zhihu_tools") {
					smallTools, err := tools.NewZhihuToolsTool(
						agent.Workspace, secret, baseURL, cfg.Tools.Web.Proxy,
						int64(cfg.Agents.Defaults.GetMaxMediaSize()),
					)
					if err != nil {
						logger.ErrorCF("agent", "Failed to create zhihu_tools tool", map[string]any{
							"error": err.Error(),
						})
					} else {
						smallTools.SetChannelGate(al.zhihuFileChannelGate)
						agent.Tools.Register(smallTools)
					}
				}
				if cfg.Tools.IsToolEnabled("zhihu_site_search") {
					searchTool, err := tools.NewZhihuSiteSearchTool(secret, baseURL, cfg.Tools.Web.Proxy)
					if err != nil {
						logger.ErrorCF("agent", "Failed to create zhihu_site_search tool", map[string]any{
							"error": err.Error(),
						})
					} else {
						agent.Tools.Register(searchTool)
					}
				}
				if cfg.Tools.IsToolEnabled("zhihu_hotlist") {
					hotlistTool, err := tools.NewZhihuHotlistTool(secret, baseURL, cfg.Tools.Web.Proxy)
					if err != nil {
						logger.ErrorCF("agent", "Failed to create zhihu_hotlist tool", map[string]any{
							"error": err.Error(),
						})
					} else {
						agent.Tools.Register(hotlistTool)
					}
				}
				if cfg.Tools.IsToolEnabled("zhihu_zhida") {
					zhidaTool, err := tools.NewZhihuZhidaTool(secret, baseURL, cfg.Tools.Web.Proxy)
					if err != nil {
						logger.ErrorCF("agent", "Failed to create zhihu_zhida tool", map[string]any{
							"error": err.Error(),
						})
					} else {
						agent.Tools.Register(zhidaTool)
					}
				}
			}
		}

		if cfg.Tools.IsToolEnabled("bilibili") {
			bilibiliTool := tools.NewBilibiliTool(agent.Workspace)
			bilibiliTool.SetNotifyCallback(func(ctx context.Context, channel, chatID, content string) error {
				return al.sendLoginNotification(ctx, channel, chatID, content)
			})
			agent.Tools.Register(bilibiliTool)
		}
		if cfg.Tools.IsToolEnabled("xiaohongshu") {
			xiaohongshuTool := tools.NewXiaohongshuTool(agent.Workspace)
			xiaohongshuTool.SetNotifyCallback(func(ctx context.Context, channel, chatID, content string) error {
				return al.sendLoginNotification(ctx, channel, chatID, content)
			})
			agent.Tools.Register(xiaohongshuTool)
		}

		if ttsProvider != nil {
			sendTTSTool := tools.NewSendTTSTool(ttsProvider, nil)
			sendTTSTool.SetChannelGate(al.voiceChannelGate)
			sendTTSTool.SetDescriptionGenerator(func(ctx context.Context, request string) (string, error) {
				providerName, model := agentPrimaryRecipient(agent)
				desc, usageInfo, err := generateVoiceDesignDescriptionWithUsage(
					ctx,
					agent.Provider,
					agent.Model,
					request,
				)
				al.recordUsageInfo(providerName, model, agent.ID, "", "", "voice_design", usageInfo)
				return desc, err
			})
			sendTTSTool.SetStyleGenerator(func(ctx context.Context, request string) (string, error) {
				providerName, model := agentPrimaryRecipient(agent)
				style, usageInfo, err := generateVoiceStyleInstructionWithUsage(
					ctx,
					agent.Provider,
					agent.Model,
					request,
				)
				al.recordUsageInfo(providerName, model, agent.ID, "", "", "voice_style", usageInfo)
				return style, err
			})
			agent.Tools.Register(sendTTSTool)
		}

		if cfg.Tools.IsToolEnabled("generate_image") {
			imageProvider, _, err := imagegen.ResolveProvider(cfg)
			if err != nil {
				logger.WarnCF(
					"agent",
					"generate_image enabled but image provider configuration is invalid",
					map[string]any{
						"error": err.Error(),
					},
				)
			} else if imageProvider != nil {
				generateImageTool, toolErr := tools.NewGenerateImageTool(
					agent.Workspace,
					cfg.Agents.Defaults.GetMaxMediaSize(),
					nil,
					cfg.Tools.Web.Proxy,
					imageProvider,
				)
				if toolErr != nil {
					logger.ErrorCF("agent", "Failed to create generate_image tool", map[string]any{
						"error": toolErr.Error(),
					})
				} else {
					generateImageTool.SetChannelGate(al.imageGenerationChannelGate)
					generateImageTool.SetPromptRefiner(func(ctx context.Context, prompt string) (string, error) {
						providerName, model := agentPrimaryRecipient(agent)
						refined, usageInfo, err := generateImagePromptWithUsage(
							ctx,
							agent.Provider,
							agent.Model,
							prompt,
						)
						al.recordUsageInfo(providerName, model, agent.ID, "", "", "image_prompt", usageInfo)
						return refined, err
					})
					generateImageTool.SetPromptNotifier(al.sendImagePromptNotice)
					agent.Tools.Register(generateImageTool)
				}
			}
		}

		if cfg.Tools.IsToolEnabled("transcribe_audio") {
			active := cfg.Tools.TranscribeAudio.ActiveProvider
			profile, ok := cfg.Tools.TranscribeAudio.Providers[active]
			if !ok {
				logger.WarnCF("agent", "transcribe_audio enabled but speech provider is not configured", map[string]any{
					"provider": active,
				})
			} else if speechProvider, err := asr.NewProviderFromConfig(active, profile); err != nil {
				logger.WarnCF(
					"agent",
					"transcribe_audio enabled but speech provider configuration is invalid",
					map[string]any{
						"error": err.Error(),
					},
				)
			} else {
				transcribeTool := tools.NewTranscribeAudioTool(agent.Workspace, speechProvider)
				transcribeTool.SetChannelGate(al.transcribeAudioChannelGate)
				agent.Tools.Register(transcribeTool)
			}
		}

		if cfg.Tools.IsToolEnabled("load_image") {
			loadImageTool := tools.NewLoadImageTool(
				agent.Workspace,
				cfg.Agents.Defaults.RestrictToWorkspace,
				cfg.Agents.Defaults.GetMaxMediaSize(),
				nil,
				allowReadPaths,
			)
			agent.Tools.Register(loadImageTool)
		}

		if cfg.Tools.IsToolEnabled("read_office") {
			readOfficeTool := tools.NewReadOfficeTool(
				agent.Workspace,
				cfg.Agents.Defaults.RestrictToWorkspace,
				allowReadPaths,
			)
			agent.Tools.Register(readOfficeTool)
		}

		// Skill discovery and installation tools
		skills_enabled := cfg.Tools.IsToolEnabled("skills")
		find_skills_enable := cfg.Tools.IsToolEnabled("find_skills")
		install_skills_enable := cfg.Tools.IsToolEnabled("install_skill")
		if skills_enabled && (find_skills_enable || install_skills_enable) {
			registryMgr := skills.NewRegistryManagerFromToolsConfig(cfg.Tools.Skills)

			if find_skills_enable {
				searchCache := skills.NewSearchCache(
					cfg.Tools.Skills.SearchCache.MaxSize,
					time.Duration(cfg.Tools.Skills.SearchCache.TTLSeconds)*time.Second,
				)
				agent.Tools.Register(tools.NewFindSkillsTool(registryMgr, searchCache))
			}

			if install_skills_enable {
				agent.Tools.Register(tools.NewInstallSkillTool(registryMgr, agent.Workspace))
			}
		}

		// Spawn and spawn_status tools share a SubagentManager.
		// Construct it when either tool is enabled (both require subagent).
		spawnEnabled := cfg.Tools.IsToolEnabled("spawn")
		spawnStatusEnabled := cfg.Tools.IsToolEnabled("spawn_status")
		if (spawnEnabled || spawnStatusEnabled) && cfg.Tools.IsToolEnabled("subagent") {
			subagentManager := tools.NewSubagentManager(provider, agent.Model, agent.Workspace)
			subagentManager.SetLLMOptions(agent.MaxTokens, agent.Temperature)

			// Inject a media resolver so the legacy RunToolLoop fallback path can
			// resolve media:// refs in the same way the main AgentLoop does.
			// This keeps subagent vision support working even when the optimized
			// sub-turn spawner path is unavailable.
			subagentManager.SetMediaResolver(func(msgs []providers.Message) []providers.Message {
				return resolveMediaRefs(
					msgs,
					al.mediaStore,
					cfg.Agents.Defaults.GetMaxMediaSize(),
					0,
					imagePolicyFromConfig(cfg),
				)
			})

			// Set the spawner that links into AgentLoop's turnState
			subagentManager.SetSpawner(func(
				ctx context.Context,
				task, label, targetAgentID string,
				tls *tools.ToolRegistry,
				maxTokens int,
				temperature float64,
				hasMaxTokens, hasTemperature bool,
			) (*tools.ToolResult, error) {
				// 1. Recover parent Turn State from Context
				parentTS := turnStateFromContext(ctx)
				if parentTS == nil {
					// Fallback: If no turnState exists in context, create an isolated ad-hoc root turn state
					// so that the tool can still function outside of an agent loop (e.g. tests, raw invocations).
					parentTS = &turnState{
						ctx:            ctx,
						turnID:         "adhoc-root",
						depth:          0,
						session:        nil, // Ephemeral session not needed for adhoc spawn
						pendingResults: make(chan *tools.ToolResult, 16),
						concurrencySem: make(chan struct{}, 5),
					}
				}

				// 2. Build Tools slice from registry
				var tlSlice []tools.Tool
				for _, name := range tls.List() {
					if t, ok := tls.Get(name); ok {
						tlSlice = append(tlSlice, t)
					}
				}

				// 3. System Prompt
				systemPrompt := "You are a subagent. Complete the given task independently and report the result.\n" +
					"You have access to tools - use them as needed to complete your task.\n" +
					"After completing the task, provide a clear summary of what was done.\n\n" +
					"Task: " + task

				// 4. Resolve Model
				modelToUse := agent.Model
				if targetAgentID != "" {
					if targetAgent, ok := al.GetRegistry().GetAgent(targetAgentID); ok {
						modelToUse = targetAgent.Model
					}
				}

				// 5. Build SubTurnConfig
				cfg := SubTurnConfig{
					Model:        modelToUse,
					Tools:        tlSlice,
					SystemPrompt: systemPrompt,
				}
				if hasMaxTokens {
					cfg.MaxTokens = maxTokens
				}

				// 6. Spawn SubTurn
				return spawnSubTurn(ctx, al, parentTS, cfg)
			})

			// Clone the parent's tool registry so subagents can use all
			// tools registered so far (file, web, etc.) but NOT spawn/
			// spawn_status which are added below — preventing recursive
			// subagent spawning.
			subagentManager.SetTools(agent.Tools.Clone())
			if spawnEnabled {
				spawnTool := tools.NewSpawnTool(subagentManager)
				spawnTool.SetSpawner(NewSubTurnSpawner(al))
				currentAgentID := agentID
				spawnTool.SetAllowlistChecker(func(targetAgentID string) bool {
					return registry.CanSpawnSubagent(currentAgentID, targetAgentID)
				})

				agent.Tools.Register(spawnTool)

				// Also register the synchronous subagent tool
				subagentTool := tools.NewSubagentTool(subagentManager)
				subagentTool.SetSpawner(NewSubTurnSpawner(al))
				agent.Tools.Register(subagentTool)
			}
			if spawnStatusEnabled {
				agent.Tools.Register(tools.NewSpawnStatusTool(subagentManager))
			}
		} else if (spawnEnabled || spawnStatusEnabled) && !cfg.Tools.IsToolEnabled("subagent") {
			logger.WarnCF("agent", "spawn/spawn_status tools require subagent to be enabled", nil)
		}

		// Register delegate tool for multi-agent setups.
		// Auto-enabled when multiple agents exist. Delegation uses the SubTurn
		// mechanism directly (not SubagentManager) and is independent of the
		// subagent tool.
		if len(registry.ListAgentIDs()) > 1 {
			delegateTool := tools.NewDelegateTool()
			delegateTool.SetSpawner(NewSubTurnSpawner(al))
			currentAgentID := agentID
			delegateTool.SetSelfAgentID(currentAgentID)
			delegateTool.SetAllowlistChecker(func(targetAgentID string) bool {
				return registry.CanSpawnSubagent(currentAgentID, targetAgentID)
			})
			agent.Tools.Register(delegateTool)
		}

		warnOnUnknownAgentToolDeclarations(agentID, agent.Workspace, agent.Definition, agent.Tools)
	}
}

// sendLoginNotification delivers a fixed CLI login result notice to the
// originating chat without waking the model.
func (al *AgentLoop) sendLoginNotification(ctx context.Context, channel, chatID, content string) error {
	if al == nil || strings.TrimSpace(channel) == "" || strings.TrimSpace(chatID) == "" ||
		strings.TrimSpace(content) == "" {
		return fmt.Errorf("login notification target is incomplete")
	}
	msg := bus.OutboundMessage{
		Channel: channel,
		ChatID:  chatID,
		Context: bus.NewOutboundContext(channel, chatID, ""),
		Content: content,
	}
	if al.channelManager != nil {
		return al.channelManager.SendMessage(ctx, msg)
	}
	return al.bus.PublishOutbound(ctx, msg)
}

// sendImagePromptNotice delivers the image prompt back to the originating chat
// before the image generation provider runs so the user does not wait blindly.
func (al *AgentLoop) sendImagePromptNotice(
	ctx context.Context,
	channel, chatID, content string,
) error {
	if al == nil || strings.TrimSpace(channel) == "" || strings.TrimSpace(chatID) == "" ||
		strings.TrimSpace(content) == "" {
		return fmt.Errorf("image prompt notice target is incomplete")
	}
	content = GuardAssistantText(content, al.botLanguage())
	if strings.TrimSpace(content) == "" {
		return nil
	}
	replyToMessageID := tools.ToolReplyToMessageID(ctx)
	outboundCtx := bus.NewOutboundContext(channel, chatID, replyToMessageID)
	if chatKind := tools.ToolChatKind(ctx); chatKind != "" {
		outboundCtx.ChatType = normalizeDirectChatType(chatKind)
	}
	outboundAgentID, outboundSessionKey, outboundScope := outboundTurnMetadata(
		tools.ToolAgentID(ctx),
		tools.ToolSessionKey(ctx),
		tools.ToolSessionScope(ctx),
	)
	msg := bus.OutboundMessage{
		Channel:          channel,
		ChatID:           chatID,
		Context:          outboundCtx,
		AgentID:          outboundAgentID,
		SessionKey:       outboundSessionKey,
		Scope:            outboundScope,
		Content:          content,
		ReplyToMessageID: replyToMessageID,
	}
	if al.channelManager != nil {
		return al.channelManager.SendMessage(ctx, msg)
	}
	if al.bus != nil {
		return al.bus.PublishOutbound(ctx, msg)
	}
	return fmt.Errorf("outbound delivery is not configured")
}

// voiceChannelGate applies the trusted channel-level checks for voice output.
// It is evaluated for every send_tts call so stale or hand-edited config cannot
// bypass the current channel capability.
func (al *AgentLoop) voiceChannelGate(channelName string) error {
	cfg := al.GetConfig()
	if cfg == nil {
		return fmt.Errorf("voice is unavailable: config is not loaded")
	}
	if !cfg.Tools.IsToolEnabled("send_tts") {
		return fmt.Errorf("voice synthesis is disabled")
	}

	channelCfg := cfg.Channels.Get(channelName)
	if channelCfg == nil {
		return fmt.Errorf("voice is not enabled for channel %q", channelName)
	}
	if !channelCfg.VoiceEnabled {
		return fmt.Errorf("voice is disabled for channel %q", channelName)
	}
	if al.channelManager == nil {
		return fmt.Errorf("voice is unavailable: channel manager is not configured")
	}
	runtimeChannel, ok := al.channelManager.GetChannel(channelName)
	if !ok {
		return fmt.Errorf("voice is unavailable: channel %q is not running", channelName)
	}
	if _, ok := runtimeChannel.(channels.MediaSender); !ok {
		return fmt.Errorf("channel %q does not support audio delivery", channelName)
	}
	if !channels.SupportsCapability(runtimeChannel, channels.CapabilityVoice) {
		return fmt.Errorf("channel %q does not support voice delivery", channelName)
	}
	return nil
}

// imageChannelGate applies the trusted runtime channel check for image output.
// It is evaluated for every send_image call so a disabled tool or a text-only
// channel cannot be bypassed by model arguments.
func (al *AgentLoop) imageChannelGate(channelName string) error {
	cfg := al.GetConfig()
	if cfg == nil {
		return fmt.Errorf("images are unavailable: config is not loaded")
	}
	if !cfg.Tools.IsToolEnabled("send_image") {
		return fmt.Errorf("image sending is disabled")
	}
	if cfg.Channels.Get(channelName) == nil {
		return fmt.Errorf("images are unavailable for channel %q", channelName)
	}
	if al.channelManager == nil {
		return fmt.Errorf("images are unavailable: channel manager is not configured")
	}
	runtimeChannel, ok := al.channelManager.GetChannel(channelName)
	if !ok {
		return fmt.Errorf("images are unavailable: channel %q is not running", channelName)
	}
	if _, ok := runtimeChannel.(channels.MediaSender); !ok {
		return fmt.Errorf("channel %q does not support image delivery", channelName)
	}
	if !channels.SupportsCapability(runtimeChannel, channels.CapabilityImage) {
		return fmt.Errorf("channel %q does not support image delivery", channelName)
	}
	return nil
}

// imageGenerationChannelGate applies the trusted runtime channel check for
// generated image output. It mirrors imageChannelGate but keys on the
// generate_image tool switch instead of send_image.
func (al *AgentLoop) imageGenerationChannelGate(channelName string) error {
	cfg := al.GetConfig()
	if cfg == nil {
		return fmt.Errorf("image generation is unavailable: config is not loaded")
	}
	if !cfg.Tools.IsToolEnabled("generate_image") {
		return fmt.Errorf("image generation is disabled")
	}
	if cfg.Channels.Get(channelName) == nil {
		return fmt.Errorf("image generation is unavailable for channel %q", channelName)
	}
	if al.channelManager == nil {
		return fmt.Errorf("image generation is unavailable: channel manager is not configured")
	}
	runtimeChannel, ok := al.channelManager.GetChannel(channelName)
	if !ok {
		return fmt.Errorf("image generation is unavailable: channel %q is not running", channelName)
	}
	if _, ok := runtimeChannel.(channels.MediaSender); !ok {
		return fmt.Errorf("channel %q does not support image delivery", channelName)
	}
	if !channels.SupportsCapability(runtimeChannel, channels.CapabilityImage) {
		return fmt.Errorf("channel %q does not support image delivery", channelName)
	}
	return nil
}

// transcribeAudioChannelGate applies the trusted runtime channel check for
// speech transcription. Chat-scope enforcement is handled by the tool
// registry policy from the transcribe_audio card.
func (al *AgentLoop) transcribeAudioChannelGate(channelName string) error {
	cfg := al.GetConfig()
	if cfg == nil {
		return fmt.Errorf("speech transcription is unavailable: config is not loaded")
	}
	if !cfg.Tools.IsToolEnabled("transcribe_audio") {
		return fmt.Errorf("speech transcription is disabled")
	}
	if cfg.Channels.Get(channelName) == nil {
		return fmt.Errorf("speech transcription is unavailable for channel %q", channelName)
	}
	return nil
}

// zhihuFileChannelGate applies the trusted runtime check for PPTX delivery.
// The tool still returns a local path when no channel/file delivery exists.
func (al *AgentLoop) zhihuFileChannelGate(channelName string) error {
	cfg := al.GetConfig()
	if cfg == nil {
		return fmt.Errorf("Zhihu tools are unavailable: config is not loaded")
	}
	if !cfg.Tools.IsToolEnabled("zhihu_tools") {
		return fmt.Errorf("Zhihu small tools are disabled")
	}
	if cfg.Channels.Get(channelName) == nil {
		return fmt.Errorf("Zhihu tools are unavailable for channel %q", channelName)
	}
	if al.channelManager == nil {
		return fmt.Errorf("Zhihu tools are unavailable: channel manager is not configured")
	}
	runtimeChannel, ok := al.channelManager.GetChannel(channelName)
	if !ok {
		return fmt.Errorf("Zhihu tools are unavailable: channel %q is not running", channelName)
	}
	if _, ok := runtimeChannel.(channels.MediaSender); !ok {
		return fmt.Errorf("channel %q does not support file delivery", channelName)
	}
	return nil
}
