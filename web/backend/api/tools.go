package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"strings"

	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/config"
	picotools "github.com/sipeed/picoclaw/pkg/tools"
)

type toolCatalogEntry struct {
	Name        string
	Description string
	Category    string
	ConfigKey   string
}

type toolSupportItem struct {
	Name           string `json:"name"`
	Description    string `json:"description"`
	Category       string `json:"category"`
	ConfigKey      string `json:"config_key"`
	Status         string `json:"status"`
	ReasonCode     string `json:"reason_code,omitempty"`
	PrivateEnabled bool   `json:"private_enabled"`
	GroupEnabled   bool   `json:"group_enabled"`
	GroupLocked    bool   `json:"group_locked"`
}

type toolSupportResponse struct {
	Tools []toolSupportItem `json:"tools"`
}

type toolStateRequest struct {
	Enabled        *bool `json:"enabled"`
	PrivateEnabled *bool `json:"private_enabled"`
	GroupEnabled   *bool `json:"group_enabled"`
}

type webSearchProviderOption struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Configured   bool   `json:"configured"`
	Current      bool   `json:"current"`
	RequiresAuth bool   `json:"requires_auth"`
}

type webSearchProviderConfig struct {
	Enabled    bool     `json:"enabled"`
	MaxResults int      `json:"max_results"`
	BaseURL    string   `json:"base_url,omitempty"`
	APIKey     string   `json:"api_key,omitempty"`
	APIKeys    []string `json:"api_keys,omitempty"`
	Model      string   `json:"model,omitempty"`
	APIKeySet  bool     `json:"api_key_set,omitempty"`
}

type webSearchConfigResponse struct {
	Provider       string                             `json:"provider"`
	CurrentService string                             `json:"current_service"`
	PreferNative   bool                               `json:"prefer_native"`
	Proxy          string                             `json:"proxy,omitempty"`
	Providers      []webSearchProviderOption          `json:"providers"`
	Settings       map[string]webSearchProviderConfig `json:"settings"`
}

type webSearchConfigRequest struct {
	Provider     string                             `json:"provider"`
	PreferNative bool                               `json:"prefer_native"`
	Proxy        string                             `json:"proxy"`
	Settings     map[string]webSearchProviderConfig `json:"settings"`
}

var toolCatalog = []toolCatalogEntry{
	{
		Name:        "read_file",
		Description: "Read file content from the workspace or explicitly allowed paths.",
		Category:    "filesystem",
		ConfigKey:   "read_file",
	},
	{
		Name:        "read_office",
		Description: "Extract readable text from Office documents (.docx, .xlsx, .pptx) within the workspace or allowed paths.",
		Category:    "filesystem",
		ConfigKey:   "read_office",
	},
	{
		Name:        "write_file",
		Description: "Create or overwrite files within the writable workspace scope.",
		Category:    "filesystem",
		ConfigKey:   "write_file",
	},
	{
		Name:        "list_dir",
		Description: "Inspect directories and enumerate files available to the agent.",
		Category:    "filesystem",
		ConfigKey:   "list_dir",
	},
	{
		Name:        "edit_file",
		Description: "Apply targeted edits to existing files without rewriting everything.",
		Category:    "filesystem",
		ConfigKey:   "edit_file",
	},
	{
		Name:        "append_file",
		Description: "Append content to the end of an existing file.",
		Category:    "filesystem",
		ConfigKey:   "append_file",
	},
	{
		Name:        "search_files",
		Description: "Search file paths or contents within the workspace without invoking a shell.",
		Category:    "filesystem",
		ConfigKey:   "search_files",
	},
	{
		Name:        "load_image",
		Description: "Load a local image file so the model can inspect it with vision.",
		Category:    "filesystem",
		ConfigKey:   "load_image",
	},
	{
		Name:        "download_file",
		Description: "Download a public URL into the workspace for later reading or delivery.",
		Category:    "filesystem",
		ConfigKey:   "download_file",
	},
	{
		Name:        "exec",
		Description: "Run shell commands inside the configured workspace sandbox.",
		Category:    "filesystem",
		ConfigKey:   "exec",
	},
	{
		Name:        "run_program",
		Description: "Run an allowlisted program with a structured argv and no shell.",
		Category:    "filesystem",
		ConfigKey:   "run_program",
	},
	{
		Name:        "cron",
		Description: "Schedule one-time or recurring reminders, jobs, and shell commands.",
		Category:    "automation",
		ConfigKey:   "cron",
	},
	{
		Name:        "web_search",
		Description: "Search the web using the configured providers.",
		Category:    "web",
		ConfigKey:   "web",
	},
	{
		Name:        "web_fetch",
		Description: "Fetch and summarize the contents of a webpage.",
		Category:    "web",
		ConfigKey:   "web_fetch",
	},
	{
		Name:        "message",
		Description: "Send a follow-up message back to the active user or chat.",
		Category:    "communication",
		ConfigKey:   "message",
	},
	{
		Name:        "question",
		Description: "Ask the user a numbered multiple-choice question and wait for the next reply.",
		Category:    "communication",
		ConfigKey:   "question",
	},
	{
		Name:        "todo",
		Description: "Create and update the current session's structured task list.",
		Category:    "agents",
		ConfigKey:   "todo",
	},
	{
		Name:        "send_file",
		Description: "Send an outbound file or media attachment to the active chat.",
		Category:    "communication",
		ConfigKey:   "send_file",
	},
	{
		Name:        "group_history",
		Description: "Read the current IM group's local archive (messages or file list).",
		Category:    "communication",
		ConfigKey:   "group_history",
	},
	{
		Name:        "group_file",
		Description: "Obtain a workspace copy of one archived group file for reading.",
		Category:    "communication",
		ConfigKey:   "group_file",
	},
	{
		Name:        "send_image",
		Description: "Search for an image or sticker (including reverse image search through DeepSeek), download it into the workspace cache, and send it to the active chat.",
		Category:    "communication",
		ConfigKey:   "send_image",
	},
	{
		Name:        "send_tts",
		Description: "Synthesize an MP3 voice reply and send it to the active chat when voice is enabled for that channel.",
		Category:    "communication",
		ConfigKey:   "send_tts",
	},
	{
		Name:        "generate_image",
		Description: "Generate 1-4 images from a text prompt through the configured image provider and send them to the active chat.",
		Category:    "communication",
		ConfigKey:   "generate_image",
	},
	{
		Name:        "transcribe_audio",
		Description: "Transcribe an audio URL or a workspace audio file to text through the configured speech provider.",
		Category:    "communication",
		ConfigKey:   "transcribe_audio",
	},
	{
		Name:        "bilibili",
		Description: "Bilibili account and content via the 'bili' command (install with `uv tool install bilibili-cli`). Credentials are managed by the CLI. Reads work in private and group chats; login/logout and writes are private-chat only.",
		Category:    "web",
		ConfigKey:   "bilibili",
	},
	{
		Name:        "xiaohongshu",
		Description: "Xiaohongshu account and content via the 'xhs' command (install with `uv tool install xiaohongshu-cli`). Credentials are managed by the CLI. Reads work in private and group chats; login/logout and writes are private-chat only.",
		Category:    "web",
		ConfigKey:   "xiaohongshu",
	},
	{
		Name:        "zhihu_knowledge",
		Description: "List, search, and upload files to the owner's Zhihu knowledge bases; private chats only.",
		Category:    "web",
		ConfigKey:   "zhihu_knowledge",
	},
	{
		Name:        "zhihu_tools",
		Description: "Parse PDFs and generate PPTX from Zhihu answer/article links; private chats only and quota-limited.",
		Category:    "web",
		ConfigKey:   "zhihu_tools",
	},
	{
		Name:        "zhihu_site_search",
		Description: "Search Zhihu questions, answers and articles.",
		Category:    "web",
		ConfigKey:   "zhihu_site_search",
	},
	{
		Name:        "zhihu_hotlist",
		Description: "Fetch the current Zhihu hot list.",
		Category:    "web",
		ConfigKey:   "zhihu_hotlist",
	},
	{
		Name:        "zhihu_zhida",
		Description: "Ask Zhihu Zhida for a synthesized answer; quota-limited.",
		Category:    "web",
		ConfigKey:   "zhihu_zhida",
	},
	{
		Name:        "find_skills",
		Description: "Search external skill registries for installable skills.",
		Category:    "skills",
		ConfigKey:   "find_skills",
	},
	{
		Name:        "install_skill",
		Description: "Install a skill into the current workspace from a registry.",
		Category:    "skills",
		ConfigKey:   "install_skill",
	},
	{
		Name:        "spawn",
		Description: "Launch a background subagent for long-running or delegated work.",
		Category:    "agents",
		ConfigKey:   "spawn",
	},
	{
		Name:        "spawn_status",
		Description: "Query the status of spawned subagents.",
		Category:    "agents",
		ConfigKey:   "spawn_status",
	},
	{
		Name:        "i2c",
		Description: "Interact with I2C hardware devices exposed on the host.",
		Category:    "hardware",
		ConfigKey:   "i2c",
	},
	{
		Name:        "spi",
		Description: "Interact with SPI hardware devices exposed on the host.",
		Category:    "hardware",
		ConfigKey:   "spi",
	},
	{
		Name:        "serial",
		Description: "Interact with serial ports exposed on the host.",
		Category:    "hardware",
		ConfigKey:   "serial",
	},
	{
		Name:        "tool_search_tool_regex",
		Description: "Discover hidden MCP tools by regex search when tool discovery is enabled.",
		Category:    "discovery",
		ConfigKey:   "mcp.discovery.use_regex",
	},
	{
		Name:        "tool_search_tool_bm25",
		Description: "Discover hidden MCP tools by semantic ranking when tool discovery is enabled.",
		Category:    "discovery",
		ConfigKey:   "mcp.discovery.use_bm25",
	},
}

func (h *Handler) registerToolRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tools", h.handleListTools)
	mux.HandleFunc("PUT /api/tools/{name}/state", h.handleUpdateToolState)
	mux.HandleFunc("GET /api/tools/web-search-config", h.handleGetWebSearchConfig)
	mux.HandleFunc("PUT /api/tools/web-search-config", h.handleUpdateWebSearchConfig)
	mux.HandleFunc("GET /api/tools/media-config", h.handleGetMediaConfig)
	mux.HandleFunc("PUT /api/tools/media-config", h.handleUpdateMediaConfig)
	mux.HandleFunc("POST /api/tools/image-cache/clean", h.handleCleanImageCache)
	mux.HandleFunc("POST /api/tools/mcp/refresh", h.handleRefreshMCPTools)
}

func (h *Handler) handleRefreshMCPTools(w http.ResponseWriter, r *http.Request) {
	h.handleGatewayReload(w, r)
}

func (h *Handler) handleListTools(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to load config: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(toolSupportResponse{
		Tools: buildToolSupport(cfg),
	})
}

func (h *Handler) handleUpdateToolState(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSONBody[toolStateRequest](w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}

	if req.Enabled == nil && req.PrivateEnabled == nil && req.GroupEnabled == nil {
		http.Error(w, "enabled or chat scope is required", http.StatusBadRequest)
		return
	}
	name := r.PathValue("name")
	var badRequestErr error
	err = h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		if req.PrivateEnabled == nil && req.GroupEnabled == nil {
			enabled := req.Enabled != nil && *req.Enabled
			if err := applyToolState(cfg, name, enabled); err != nil {
				badRequestErr = err
				return errConfigValidationFailed
			}
			return nil
		}
		private, group, _ := cfg.Tools.ChatScopeForTool(name)
		if req.PrivateEnabled != nil {
			private = *req.PrivateEnabled
		}
		if req.GroupEnabled != nil {
			group = *req.GroupEnabled
		}
		if err := applyToolChatState(cfg, name, private, group); err != nil {
			badRequestErr = err
			return errConfigValidationFailed
		}
		return nil
	})
	if badRequestErr != nil {
		http.Error(w, badRequestErr.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to save config: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func buildToolSupport(cfg *config.Config) []toolSupportItem {
	items := make([]toolSupportItem, 0, len(toolCatalog))
	for _, entry := range toolCatalog {
		status := "disabled"
		reasonCode := ""

		switch entry.Name {
		case "find_skills", "install_skill":
			if cfg.Tools.IsToolEnabled(entry.ConfigKey) {
				if cfg.Tools.IsToolEnabled("skills") {
					status = "enabled"
				} else {
					status = "blocked"
					reasonCode = "requires_skills"
				}
			}
		case "spawn", "spawn_status":
			if cfg.Tools.IsToolEnabled(entry.ConfigKey) {
				if cfg.Tools.IsToolEnabled("subagent") {
					status = "enabled"
				} else {
					status = "blocked"
					reasonCode = "requires_subagent"
				}
			}
		case "tool_search_tool_regex":
			status, reasonCode = resolveDiscoveryToolSupport(cfg, cfg.Tools.MCP.Discovery.UseRegex)
		case "tool_search_tool_bm25":
			status, reasonCode = resolveDiscoveryToolSupport(cfg, cfg.Tools.MCP.Discovery.UseBM25)
		case "web_search":
			status, reasonCode = resolveWebSearchToolSupport(cfg)
		case "send_tts":
			if cfg.Tools.IsToolEnabled(entry.ConfigKey) {
				provider, err := tts.ResolveTTS(cfg)
				if err != nil || provider == nil {
					status = "blocked"
					reasonCode = "requires_tts_provider"
				} else {
					status = "enabled"
				}
			}
		case "zhihu_knowledge", "zhihu_tools", "zhihu_site_search", "zhihu_hotlist", "zhihu_zhida":
			if cfg.Tools.IsToolEnabled(entry.ConfigKey) {
				if cfg.ZhihuAccessSecret() == "" {
					status = "blocked"
					reasonCode = "requires_access_secret"
				} else {
					status = "enabled"
				}
			}
		case "bilibili":
			if cfg.Tools.IsToolEnabled(entry.ConfigKey) {
				if _, err := picotools.ResolveCLIBinary("bili"); err != nil {
					status = "blocked"
					reasonCode = "requires_bili_cli"
				} else {
					status = "enabled"
				}
			}
		case "xiaohongshu":
			if cfg.Tools.IsToolEnabled(entry.ConfigKey) {
				if _, err := picotools.ResolveCLIBinary("xhs"); err != nil {
					status = "blocked"
					reasonCode = "requires_xhs_cli"
				} else {
					status = "enabled"
				}
			}
		case "i2c", "spi":
			status, reasonCode = resolveHardwareToolSupport(cfg.Tools.IsToolEnabled(entry.ConfigKey))
		case "serial":
			status, reasonCode = resolveSerialToolSupport(cfg.Tools.IsToolEnabled(entry.ConfigKey))
		case "generate_image":
			if cfg.Tools.IsToolEnabled(entry.ConfigKey) {
				if imageProviderConfigured(cfg) {
					status = "enabled"
				} else {
					status = "blocked"
					reasonCode = "requires_image_provider"
				}
			}
		case "transcribe_audio":
			if cfg.Tools.IsToolEnabled(entry.ConfigKey) {
				if asrProviderConfigured(cfg) {
					status = "enabled"
				} else {
					status = "blocked"
					reasonCode = "requires_asr_provider"
				}
			}
		default:
			if cfg.Tools.IsToolEnabled(entry.ConfigKey) {
				status = "enabled"
			}
		}

		privateEnabled, groupEnabled, groupLocked := cfg.Tools.ChatScopeForTool(entry.Name)
		if !privateEnabled && !groupEnabled {
			status = "disabled"
			reasonCode = ""
		}
		items = append(items, toolSupportItem{
			Name:           entry.Name,
			Description:    entry.Description,
			Category:       entry.Category,
			ConfigKey:      entry.ConfigKey,
			Status:         status,
			ReasonCode:     reasonCode,
			PrivateEnabled: privateEnabled,
			GroupEnabled:   groupEnabled,
			GroupLocked:    groupLocked,
		})
	}
	return items
}

func resolveHardwareToolSupport(enabled bool) (string, string) {
	if !enabled {
		return "disabled", ""
	}
	if runtime.GOOS != "linux" {
		return "blocked", "requires_linux"
	}
	return "enabled", ""
}

func resolveSerialToolSupport(enabled bool) (string, string) {
	if !enabled {
		return "disabled", ""
	}
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
		return "enabled", ""
	default:
		return "blocked", "requires_serial_platform"
	}
}

func resolveDiscoveryToolSupport(cfg *config.Config, methodEnabled bool) (string, string) {
	if !cfg.Tools.IsToolEnabled("mcp") {
		return "disabled", ""
	}
	if !cfg.Tools.MCP.Discovery.Enabled {
		return "blocked", "requires_mcp_discovery"
	}
	if !methodEnabled {
		return "disabled", ""
	}
	return "enabled", ""
}

func resolveWebSearchToolSupport(cfg *config.Config) (string, string) {
	if !cfg.Tools.IsToolEnabled("web") {
		return "disabled", ""
	}
	name, err := picotools.ResolveWebSearchProviderName(picotools.WebSearchToolOptionsFromConfig(cfg), "")
	if err != nil || name == "" {
		return "blocked", "requires_search_provider"
	}
	return "enabled", ""
}

func applyToolState(cfg *config.Config, toolName string, enabled bool) error {
	_, _, groupLocked := cfg.Tools.ChatScopeForTool(toolName)
	if err := applyToolChatState(cfg, toolName, enabled, enabled && !groupLocked); err != nil {
		return err
	}
	switch toolName {
	case "read_file":
		cfg.Tools.ReadFile.Enabled = enabled
	case "read_office":
		cfg.Tools.ReadOffice.Enabled = enabled
	case "write_file":
		cfg.Tools.WriteFile.Enabled = enabled
	case "list_dir":
		cfg.Tools.ListDir.Enabled = enabled
	case "edit_file":
		cfg.Tools.EditFile.Enabled = enabled
	case "append_file":
		cfg.Tools.AppendFile.Enabled = enabled
	case "download_file":
		cfg.Tools.DownloadFile.Enabled = enabled
	case "exec":
		cfg.Tools.Exec.Enabled = enabled
	case "run_program":
		cfg.Tools.RunProgram.Enabled = enabled
	case "cron":
		cfg.Tools.Cron.Enabled = enabled
	case "web_search":
		cfg.Tools.Web.Enabled = enabled
	case "web_fetch":
		cfg.Tools.WebFetch.Enabled = enabled
	case "message":
		cfg.Tools.Message.Enabled = enabled
	case "question":
		cfg.Tools.Question.Enabled = enabled
	case "search_files":
		cfg.Tools.SearchFiles.Enabled = enabled
	case "load_image":
		cfg.Tools.LoadImage.Enabled = enabled
	case "send_file":
		cfg.Tools.SendFile.Enabled = enabled
	case "group_history":
		cfg.Tools.GroupHistory.Enabled = enabled
	case "group_file":
		cfg.Tools.GroupFile.Enabled = enabled
	case "send_image":
		cfg.Tools.SendImage.Enabled = enabled
	case "send_tts":
		cfg.Tools.SendTTS.Enabled = enabled
	case "generate_image":
		cfg.Tools.GenerateImage.Enabled = enabled
	case "transcribe_audio":
		cfg.Tools.TranscribeAudio.Enabled = enabled
	case "zhihu_knowledge":
		cfg.Tools.ZhihuKnowledge.Enabled = enabled
	case "zhihu_tools":
		cfg.Tools.ZhihuTools.Enabled = enabled
	case "zhihu_site_search":
		cfg.Tools.ZhihuSiteSearch.Enabled = enabled
	case "zhihu_hotlist":
		cfg.Tools.ZhihuHotlist.Enabled = enabled
	case "zhihu_zhida":
		cfg.Tools.ZhihuZhida.Enabled = enabled
	case "bilibili":
		cfg.Tools.Bilibili.Enabled = enabled
	case "xiaohongshu":
		cfg.Tools.Xiaohongshu.Enabled = enabled
	case "find_skills":
		cfg.Tools.FindSkills.Enabled = enabled
		if enabled {
			cfg.Tools.Skills.Enabled = true
		}
	case "install_skill":
		cfg.Tools.InstallSkill.Enabled = enabled
		if enabled {
			cfg.Tools.Skills.Enabled = true
		}
	case "spawn":
		cfg.Tools.Spawn.Enabled = enabled
		if enabled {
			cfg.Tools.Subagent.Enabled = true
		}
	case "spawn_status":
		cfg.Tools.SpawnStatus.Enabled = enabled
		if enabled {
			cfg.Tools.Spawn.Enabled = true
			cfg.Tools.Subagent.Enabled = true
		}
	case "todo":
		cfg.Tools.Todo.Enabled = enabled
	case "i2c":
		cfg.Tools.I2C.Enabled = enabled
	case "spi":
		cfg.Tools.SPI.Enabled = enabled
	case "serial":
		cfg.Tools.Serial.Enabled = enabled
	case "tool_search_tool_regex":
		cfg.Tools.MCP.Discovery.UseRegex = enabled
		if enabled {
			cfg.Tools.MCP.Enabled = true
			cfg.Tools.MCP.Discovery.Enabled = true
		}
	case "tool_search_tool_bm25":
		cfg.Tools.MCP.Discovery.UseBM25 = enabled
		if enabled {
			cfg.Tools.MCP.Enabled = true
			cfg.Tools.MCP.Discovery.Enabled = true
		}
	default:
		return fmt.Errorf("tool %q cannot be updated", toolName)
	}
	return nil
}

// applyToolChatState updates the per-card private/group switches. Hard
// private-only tools reject enabling the group switch.
func applyToolChatState(cfg *config.Config, toolName string, private, group bool) error {
	toolName = strings.ToLower(strings.TrimSpace(toolName))
	_, _, groupLocked := cfg.Tools.ChatScopeForTool(toolName)
	if groupLocked && group {
		return fmt.Errorf("tool %q is private-chat only", toolName)
	}
	if err := cfg.Tools.SetToolChatScope(toolName, private, group); err != nil {
		return err
	}
	enabled := private || group
	switch toolName {
	case "find_skills", "install_skill":
		if enabled {
			cfg.Tools.Skills.Enabled = true
		}
	case "spawn":
		if enabled {
			cfg.Tools.Subagent.Enabled = true
		}
	case "spawn_status":
		if enabled {
			cfg.Tools.Spawn.Enabled = true
			cfg.Tools.Subagent.Enabled = true
		}
	case "tool_search_tool_regex":
		cfg.Tools.MCP.Discovery.UseRegex = enabled
		if enabled {
			cfg.Tools.MCP.Enabled = true
			cfg.Tools.MCP.Discovery.Enabled = true
		}
	case "tool_search_tool_bm25":
		cfg.Tools.MCP.Discovery.UseBM25 = enabled
		if enabled {
			cfg.Tools.MCP.Enabled = true
			cfg.Tools.MCP.Discovery.Enabled = true
		}
	}
	return nil
}

func (h *Handler) handleGetWebSearchConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to load config: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(buildWebSearchConfigResponse(cfg)); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

func (h *Handler) handleUpdateWebSearchConfig(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSONBody[webSearchConfigRequest](w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}

	provider := normalizeWebSearchProvider(req.Provider)
	if provider == "" {
		http.Error(w, "invalid web search provider", http.StatusBadRequest)
		return
	}

	var savedCfg *config.Config
	err = h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		cfg.Tools.Web.Provider = provider
		cfg.Tools.Web.PreferNative = req.PreferNative
		cfg.Tools.Web.Proxy = strings.TrimSpace(req.Proxy)

		if settings, ok := req.Settings["tavily"]; ok {
			cfg.Tools.Web.Tavily.Enabled = settings.Enabled
			cfg.Tools.Web.Tavily.MaxResults = settings.MaxResults
			cfg.Tools.Web.Tavily.BaseURL = strings.TrimSpace(settings.BaseURL)
			if keys, ok := normalizeWebSearchAPIKeys(settings.APIKeys, settings.APIKey); ok {
				cfg.Tools.Web.Tavily.SetAPIKeys(keys)
			}
		}
		if settings, ok := req.Settings["serpapi"]; ok {
			cfg.Tools.Web.SerpAPI.Enabled = settings.Enabled
			cfg.Tools.Web.SerpAPI.MaxResults = settings.MaxResults
			cfg.Tools.Web.SerpAPI.BaseURL = strings.TrimSpace(settings.BaseURL)
			if key := strings.TrimSpace(settings.APIKey); key != "" {
				cfg.Tools.Web.SerpAPI.APIKey = *config.NewSecureString(key)
			}
		}
		if settings, ok := req.Settings["deepseek_search"]; ok {
			cfg.Tools.Web.DeepSeekSearch.Enabled = settings.Enabled
			cfg.Tools.Web.DeepSeekSearch.MaxResults = settings.MaxResults
			cfg.Tools.Web.DeepSeekSearch.BaseURL = strings.TrimSpace(settings.BaseURL)
			if key := strings.TrimSpace(settings.APIKey); key != "" {
				cfg.Tools.Web.DeepSeekSearch.APIKey = *config.NewSecureString(key)
			}
		}
		if settings, ok := req.Settings["zhihu_search"]; ok {
			cfg.Tools.Web.ZhihuSearch.Enabled = settings.Enabled
			cfg.Tools.Web.ZhihuSearch.MaxResults = settings.MaxResults
			cfg.Tools.Web.ZhihuSearch.BaseURL = strings.TrimSpace(settings.BaseURL)
			if secret := strings.TrimSpace(settings.APIKey); secret != "" {
				cfg.Tools.Web.ZhihuSearch.AccessSecret = *config.NewSecureString(secret)
			}
		}
		copyCfg := *cfg
		savedCfg = &copyCfg
		return nil
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to save config: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(buildWebSearchConfigResponse(savedCfg)); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

func normalizeWebSearchProvider(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "", "auto":
		return "auto"
	case "tavily", "serpapi", "deepseek_search", "zhihu_search":
		return strings.ToLower(strings.TrimSpace(provider))
	default:
		return ""
	}
}

func normalizeWebSearchAPIKeys(apiKeys []string, apiKey string) ([]string, bool) {
	if apiKeys != nil {
		keys := make([]string, 0, len(apiKeys))
		seen := make(map[string]struct{}, len(apiKeys))
		for _, key := range apiKeys {
			trimmed := strings.TrimSpace(key)
			if trimmed == "" {
				continue
			}
			if _, ok := seen[trimmed]; ok {
				continue
			}
			seen[trimmed] = struct{}{}
			keys = append(keys, trimmed)
		}
		return keys, true
	}

	if trimmed := strings.TrimSpace(apiKey); trimmed != "" {
		return []string{trimmed}, true
	}

	return nil, false
}

func buildWebSearchConfigResponse(cfg *config.Config) webSearchConfigResponse {
	opts := picotools.WebSearchToolOptionsFromConfig(cfg)
	current := resolveCurrentWebSearchProvider(cfg)
	settings := map[string]webSearchProviderConfig{
		"tavily": {
			Enabled:    cfg.Tools.Web.Tavily.Enabled,
			MaxResults: cfg.Tools.Web.Tavily.MaxResults,
			BaseURL:    cfg.Tools.Web.Tavily.BaseURL,
			APIKeySet:  len(cfg.Tools.Web.Tavily.APIKeys.Values()) > 0,
		},
		"serpapi": {
			Enabled:    cfg.Tools.Web.SerpAPI.Enabled,
			MaxResults: cfg.Tools.Web.SerpAPI.MaxResults,
			BaseURL:    cfg.Tools.Web.SerpAPI.BaseURL,
			APIKeySet:  cfg.Tools.Web.SerpAPI.APIKey.String() != "",
		},
		"deepseek_search": {
			Enabled:    cfg.Tools.Web.DeepSeekSearch.Enabled,
			MaxResults: cfg.Tools.Web.DeepSeekSearch.MaxResults,
			BaseURL:    cfg.Tools.Web.DeepSeekSearch.BaseURL,
			APIKeySet:  cfg.Tools.Web.DeepSeekSearch.APIKey.String() != "",
		},
		"zhihu_search": {
			Enabled:    cfg.Tools.Web.ZhihuSearch.Enabled,
			MaxResults: cfg.Tools.Web.ZhihuSearch.MaxResults,
			BaseURL:    cfg.Tools.Web.ZhihuSearch.BaseURL,
			APIKeySet:  cfg.Tools.Web.ZhihuSearch.AccessSecret.String() != "",
		},
	}

	providers := []webSearchProviderOption{
		{
			ID:         "auto",
			Label:      "Auto",
			Configured: current != "",
			Current: cfg.Tools.Web.Provider == "" ||
				cfg.Tools.Web.Provider == "auto",
		},
		{
			ID:           "tavily",
			Label:        "Tavily",
			Configured:   picotools.WebSearchProviderReady(opts, "tavily"),
			Current:      current == "tavily",
			RequiresAuth: true,
		},
		{
			ID:           "serpapi",
			Label:        "SerpAPI",
			Configured:   picotools.WebSearchProviderReady(opts, "serpapi"),
			Current:      current == "serpapi",
			RequiresAuth: true,
		},
		{
			ID:           "deepseek_search",
			Label:        "DeepSeek Search",
			Configured:   picotools.WebSearchProviderReady(opts, "deepseek_search"),
			Current:      current == "deepseek_search",
			RequiresAuth: true,
		},
		{
			ID:           "zhihu_search",
			Label:        "Zhihu Search",
			Configured:   picotools.WebSearchProviderReady(opts, "zhihu_search"),
			Current:      current == "zhihu_search",
			RequiresAuth: true,
		},
	}

	provider := normalizeWebSearchProvider(cfg.Tools.Web.Provider)
	if provider == "" {
		provider = "auto"
	}

	return webSearchConfigResponse{
		Provider:       provider,
		CurrentService: current,
		PreferNative:   cfg.Tools.Web.PreferNative,
		Proxy:          cfg.Tools.Web.Proxy,
		Providers:      providers,
		Settings:       settings,
	}
}

func resolveCurrentWebSearchProvider(cfg *config.Config) string {
	if cfg == nil || !cfg.Tools.IsToolEnabled("web") {
		return ""
	}
	selected, err := picotools.ResolveWebSearchProviderName(picotools.WebSearchToolOptionsFromConfig(cfg), "")
	if err != nil {
		return ""
	}
	return selected
}
