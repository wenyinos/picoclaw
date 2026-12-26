package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

type ToolDiscoveryConfig struct {
	Enabled          bool `json:"enabled"            env:"PICOCLAW_TOOLS_DISCOVERY_ENABLED"`
	TTL              int  `json:"ttl"                env:"PICOCLAW_TOOLS_DISCOVERY_TTL"`
	MaxSearchResults int  `json:"max_search_results" env:"PICOCLAW_MAX_SEARCH_RESULTS"`
	UseBM25          bool `json:"use_bm25"           env:"PICOCLAW_TOOLS_DISCOVERY_USE_BM25"`
	UseRegex         bool `json:"use_regex"          env:"PICOCLAW_TOOLS_DISCOVERY_USE_REGEX"`
}

// ToolChatScope controls which conversation kinds may execute one tool. Group
// also covers public/channel-style chats. A nil scope keeps legacy behavior:
// an enabled tool is available in both private and group chats.
type ToolChatScope struct {
	Private bool `json:"private"`
	Group   bool `json:"group"`
}

type ToolConfig struct {
	Enabled   bool           `json:"enabled"              yaml:"-" env:"ENABLED"`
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
	Enabled    bool         `json:"enabled"          yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_SERPAPI_ENABLED"`
	APIKey     SecureString `json:"api_key,omitzero" yaml:"api_key,omitempty" env:"PICOCLAW_TOOLS_WEB_SERPAPI_API_KEY"`
	BaseURL    string       `json:"base_url"         yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_SERPAPI_BASE_URL"`
	MaxResults int          `json:"max_results"      yaml:"-"                 env:"PICOCLAW_TOOLS_WEB_SERPAPI_MAX_RESULTS"`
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
	Enabled      bool         `json:"enabled"                yaml:"-"                       env:"PICOCLAW_TOOLS_WEB_ZHIHU_ENABLED"`
	AccessSecret SecureString `json:"access_secret,omitzero" yaml:"access_secret,omitempty" env:"PICOCLAW_TOOLS_WEB_ZHIHU_ACCESS_SECRET"`
	BaseURL      string       `json:"base_url"               yaml:"-"                       env:"PICOCLAW_TOOLS_WEB_ZHIHU_BASE_URL"`
	MaxResults   int          `json:"max_results"            yaml:"-"                       env:"PICOCLAW_TOOLS_WEB_ZHIHU_MAX_RESULTS"`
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
	ToolConfig     `                     yaml:"-"                         envPrefix:"PICOCLAW_TOOLS_WEB_"`
	Brave          BraveConfig          `yaml:"brave,omitempty"                                           json:"brave"`
	Tavily         TavilyConfig         `yaml:"tavily,omitempty"                                          json:"tavily"`
	SerpAPI        SerpAPIConfig        `yaml:"serpapi,omitempty"                                         json:"serpapi"`
	Kagi           KagiConfig           `yaml:"kagi,omitempty"                                            json:"kagi"`
	Sogou          SogouConfig          `yaml:"-"                                                         json:"sogou"`
	DuckDuckGo     DuckDuckGoConfig     `yaml:"-"                                                         json:"duckduckgo"`
	Gemini         GeminiSearchConfig   `yaml:"gemini,omitempty"                                          json:"gemini"`
	Perplexity     PerplexityConfig     `yaml:"perplexity,omitempty"                                      json:"perplexity"`
	SearXNG        SearXNGConfig        `yaml:"-"                                                         json:"searxng"`
	GLMSearch      GLMSearchConfig      `yaml:"glm_search,omitempty"                                      json:"glm_search"`
	BaiduSearch    BaiduSearchConfig    `yaml:"baidu_search,omitempty"                                    json:"baidu_search"`
	DeepSeekSearch DeepSeekSearchConfig `yaml:"deepseek_search,omitempty"                                 json:"deepseek_search"`
	ZhihuSearch    ZhihuSearchConfig    `yaml:"zhihu_search,omitempty"                                    json:"zhihu_search"`
	Provider       string               `yaml:"-"                                                         json:"provider,omitempty" env:"PICOCLAW_TOOLS_WEB_PROVIDER"`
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
	ToolConfig          `                    envPrefix:"PICOCLAW_TOOLS_EXEC_"`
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
	ToolConfig       `                    envPrefix:"PICOCLAW_TOOLS_RUN_PROGRAM_"`
	AllowRemote      bool                `                                        json:"allow_remote"       env:"PICOCLAW_TOOLS_RUN_PROGRAM_ALLOW_REMOTE"`
	AllowedChatKinds FlexibleStringSlice `                                        json:"allowed_chat_kinds" env:"PICOCLAW_TOOLS_RUN_PROGRAM_ALLOWED_CHAT_KINDS"`
	AllowNetwork     bool                `                                        json:"allow_network"      env:"PICOCLAW_TOOLS_RUN_PROGRAM_ALLOW_NETWORK"`
	Isolation        string              `                                        json:"isolation"          env:"PICOCLAW_TOOLS_RUN_PROGRAM_ISOLATION"`
	TimeoutSeconds   int                 `                                        json:"timeout_seconds"    env:"PICOCLAW_TOOLS_RUN_PROGRAM_TIMEOUT_SECONDS"`
	AllowedPrograms  map[string][]string `                                        json:"allowed_programs"   env:"PICOCLAW_TOOLS_RUN_PROGRAM_ALLOWED_PROGRAMS"`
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
	FilterMinLength int                   `json:"filter_min_length" yaml:"-"                          env:"PICOCLAW_TOOLS_FILTER_MIN_LENGTH"`
	Web             WebToolsConfig        `json:"web"               yaml:"web,omitempty"`
	Cron            CronToolsConfig       `json:"cron"              yaml:"-"`
	Exec            ExecConfig            `json:"exec"              yaml:"-"`
	RunProgram      RunProgramConfig      `json:"run_program"       yaml:"-"`
	Skills          SkillsToolsConfig     `json:"skills"            yaml:"skills,omitempty"`
	MediaCleanup    MediaCleanupConfig    `json:"media_cleanup"     yaml:"-"`
	MCP             MCPConfig             `json:"mcp"               yaml:"-"`
	AppendFile      ToolConfig            `json:"append_file"       yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_APPEND_FILE_"`
	DownloadFile    ToolConfig            `json:"download_file"     yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_DOWNLOAD_FILE_"`
	EditFile        ToolConfig            `json:"edit_file"         yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_EDIT_FILE_"`
	FindSkills      ToolConfig            `json:"find_skills"       yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_FIND_SKILLS_"`
	GroupHistory    GroupHistoryConfig    `json:"group_history"     yaml:"-"`
	GroupFile       ToolConfig            `json:"group_file"        yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_GROUP_FILE_"`
	GenerateImage   GenerateImageConfig   `json:"generate_image"    yaml:"generate_image,omitempty"`
	TranscribeAudio TranscribeAudioConfig `json:"transcribe_audio"  yaml:"transcribe_audio,omitempty"`
	Approval        ApprovalConfig        `json:"approval"          yaml:"-"`
	ImageInput      ImageInputConfig      `json:"image_input"       yaml:"-"`
	I2C             ToolConfig            `json:"i2c"               yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_I2C_"`
	InstallSkill    ToolConfig            `json:"install_skill"     yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_INSTALL_SKILL_"`
	ListDir         ToolConfig            `json:"list_dir"          yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_LIST_DIR_"`
	LoadImage       ToolConfig            `json:"load_image"        yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_LOAD_IMAGE_"`
	Message         MessageToolsConfig    `json:"message"           yaml:"-"`
	Question        ToolConfig            `json:"question"          yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_QUESTION_"`
	ReadFile        ReadFileToolConfig    `json:"read_file"         yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_READ_FILE_"`
	ReadOffice      ToolConfig            `json:"read_office"       yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_READ_OFFICE_"`
	SearchFiles     ToolConfig            `json:"search_files"      yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_SEARCH_FILES_"`
	Serial          ToolConfig            `json:"serial"            yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_SERIAL_"`
	SendFile        ToolConfig            `json:"send_file"         yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_SEND_FILE_"`
	SendImage       ToolConfig            `json:"send_image"        yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_SEND_IMAGE_"`
	SendTTS         ToolConfig            `json:"send_tts"          yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_SEND_TTS_"`
	Bilibili        ToolConfig            `json:"bilibili"          yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_BILIBILI_"`
	Xiaohongshu     ToolConfig            `json:"xiaohongshu"       yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_XIAOHONGSHU_"`
	ZhihuKnowledge  ToolConfig            `json:"zhihu_knowledge"   yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_ZHIHU_KNOWLEDGE_"`
	ZhihuTools      ToolConfig            `json:"zhihu_tools"       yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_ZHIHU_TOOLS_"`
	ZhihuSiteSearch ToolConfig            `json:"zhihu_site_search" yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_ZHIHU_SITE_SEARCH_"`
	ZhihuHotlist    ToolConfig            `json:"zhihu_hotlist"     yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_ZHIHU_HOTLIST_"`
	ZhihuZhida      ToolConfig            `json:"zhihu_zhida"       yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_ZHIHU_ZHIDA_"`
	ZhihuAPI        ZhihuAPIConfig        `json:"zhihu_api"         yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_ZHIHU_API_"`
	Spawn           ToolConfig            `json:"spawn"             yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_SPAWN_"`
	SpawnStatus     ToolConfig            `json:"spawn_status"      yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_SPAWN_STATUS_"`
	SPI             ToolConfig            `json:"spi"               yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_SPI_"`
	Subagent        ToolConfig            `json:"subagent"          yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_SUBAGENT_"`
	Todo            ToolConfig            `json:"todo"              yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_TODO_"`
	WebFetch        ToolConfig            `json:"web_fetch"         yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_WEB_FETCH_"`
	WriteFile       ToolConfig            `json:"write_file"        yaml:"-"                                                                 envPrefix:"PICOCLAW_TOOLS_WRITE_FILE_"`
}

const (
	ImageProviderTeleAI = "teleai"
	ImageProviderAgnes  = "agnes"
	ASRProviderTeleAI   = "teleai"
	ASRProviderMimo     = "mimo"
	ASRProviderWhisper  = "whisper"
)

// GenerateImageConfig configures the image generation tool. The active
// provider selects one entry from Providers; every field stays editable in the
// dashboard so the generation channel is never hard-coded.
type GenerateImageConfig struct {
	ToolConfig     `                                       yaml:"-"`
	ActiveProvider string                                 `yaml:"-"                   json:"active_provider,omitempty"`
	Providers      map[string]GenerateImageProviderConfig `yaml:"providers,omitempty" json:"providers,omitempty"`
}

// GenerateImageProviderConfig holds non-secret settings for one image
// generation provider. AppID and APIKey are SecureString values exported to
// .security.yml by MarshalYAML.
type GenerateImageProviderConfig struct {
	BaseURL                string       `json:"base_url,omitempty"                 yaml:"-"`
	SubmitPath             string       `json:"submit_path,omitempty"              yaml:"-"`
	QueryPath              string       `json:"query_path,omitempty"               yaml:"-"`
	FileBaseURL            string       `json:"file_base_url,omitempty"            yaml:"-"`
	Model                  string       `json:"model,omitempty"                    yaml:"-"`
	TaskID                 int          `json:"task_id,omitempty"                  yaml:"-"`
	Size                   string       `json:"size,omitempty"                     yaml:"-"`
	TimeoutSeconds         int          `json:"timeout_seconds,omitempty"          yaml:"-"`
	PollIntervalSeconds    int          `json:"poll_interval_seconds,omitempty"    yaml:"-"`
	DownloadTimeoutSeconds int          `json:"download_timeout_seconds,omitempty" yaml:"-"`
	AppID                  SecureString `json:"app_id,omitzero"                    yaml:"app_id,omitempty"`
	APIKey                 SecureString `json:"api_key,omitzero"                   yaml:"api_key,omitempty"`
}

// MarshalYAML exports only credentials to .security.yml; non-sensitive fields
// remain in config.json.
func (c GenerateImageConfig) MarshalYAML() (any, error) {
	type secureProvider struct {
		AppID  SecureString `yaml:"app_id,omitempty"`
		APIKey SecureString `yaml:"api_key,omitempty"`
	}
	providers := make(map[string]secureProvider)
	for id, profile := range c.Providers {
		if profile.AppID.String() == "" && profile.APIKey.String() == "" {
			continue
		}
		providers[id] = secureProvider{AppID: profile.AppID, APIKey: profile.APIKey}
	}
	if len(providers) == 0 {
		return nil, nil
	}
	return struct {
		Providers map[string]secureProvider `yaml:"providers,omitempty"`
	}{Providers: providers}, nil
}

// EffectiveTimeoutSeconds returns the configured poll window, defaulting to 600s.
func (c GenerateImageConfig) EffectiveTimeoutSeconds() int {
	v := c.activeProviderProfile().TimeoutSeconds
	if v <= 0 {
		return 600
	}
	if v < 60 {
		return 60
	}
	if v > 1800 {
		return 1800
	}
	return v
}

// EffectivePollIntervalSeconds returns the poll interval, defaulting to 3s.
func (c GenerateImageConfig) EffectivePollIntervalSeconds() int {
	v := c.activeProviderProfile().PollIntervalSeconds
	if v <= 0 {
		return 3
	}
	if v < 1 {
		return 1
	}
	if v > 10 {
		return 10
	}
	return v
}

// EffectiveDownloadTimeoutSeconds returns the per-image download timeout.
func (c GenerateImageConfig) EffectiveDownloadTimeoutSeconds() int {
	v := c.activeProviderProfile().DownloadTimeoutSeconds
	if v <= 0 {
		return 120
	}
	if v < 10 {
		return 10
	}
	if v > 600 {
		return 600
	}
	return v
}

func (c GenerateImageConfig) activeProviderProfile() GenerateImageProviderConfig {
	if c.Providers == nil {
		return GenerateImageProviderConfig{}
	}
	return c.Providers[c.ActiveProvider]
}

// TranscribeAudioConfig configures the speech-to-text tool and the inbound
// auto-transcription path. AutoTranscribeInbound is opt-in.
type TranscribeAudioConfig struct {
	ToolConfig            `                                         yaml:"-"`
	AutoTranscribeInbound bool                                     `yaml:"-"                   json:"auto_transcribe_inbound"`
	ActiveProvider        string                                   `yaml:"-"                   json:"active_provider,omitempty"`
	Providers             map[string]TranscribeAudioProviderConfig `yaml:"providers,omitempty" json:"providers,omitempty"`
}

// TranscribeAudioProviderConfig holds non-secret settings for one speech
// provider. AppID and APIKey are exported to .security.yml by MarshalYAML.
type TranscribeAudioProviderConfig struct {
	BaseURL        string `json:"base_url,omitempty"        yaml:"-"`
	ShortPath      string `json:"short_path,omitempty"      yaml:"-"`
	Model          string `json:"model,omitempty"           yaml:"-"`
	Language       string `json:"language,omitempty"        yaml:"-"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" yaml:"-"`
	DeviceUUID     string `json:"device_uuid,omitempty"     yaml:"-"`

	// Deprecated: fields from the 1.2.6 non-streaming file-link ASR provider.
	// They remain defined so configs written by 1.2.6 still load, but the short
	// speech recognition provider ignores them.
	FilePath            string `json:"file_path,omitempty"             yaml:"-"`
	QueryPath           string `json:"query_path,omitempty"            yaml:"-"`
	StreamPath          string `json:"stream_path,omitempty"           yaml:"-"`
	PublicBaseURL       string `json:"public_base_url,omitempty"       yaml:"-"`
	PollIntervalSeconds int    `json:"poll_interval_seconds,omitempty" yaml:"-"`

	AppID  SecureString `json:"app_id,omitzero"  yaml:"app_id,omitempty"`
	APIKey SecureString `json:"api_key,omitzero" yaml:"api_key,omitempty"`
}

// MarshalYAML exports only credentials to .security.yml; non-sensitive fields
// remain in config.json.
func (c TranscribeAudioConfig) MarshalYAML() (any, error) {
	type secureProvider struct {
		AppID  SecureString `yaml:"app_id,omitempty"`
		APIKey SecureString `yaml:"api_key,omitempty"`
	}
	providers := make(map[string]secureProvider)
	for id, profile := range c.Providers {
		if profile.AppID.String() == "" && profile.APIKey.String() == "" {
			continue
		}
		providers[id] = secureProvider{AppID: profile.AppID, APIKey: profile.APIKey}
	}
	if len(providers) == 0 {
		return nil, nil
	}
	return struct {
		Providers map[string]secureProvider `yaml:"providers,omitempty"`
	}{Providers: providers}, nil
}

// EffectiveTimeoutSeconds returns the configured poll window, defaulting to 600s.
func (c TranscribeAudioConfig) EffectiveTimeoutSeconds() int {
	v := c.activeProviderProfile().TimeoutSeconds
	if v <= 0 {
		return 600
	}
	if v < 60 {
		return 60
	}
	if v > 1800 {
		return 1800
	}
	return v
}

// EffectivePollIntervalSeconds returns the poll interval, defaulting to 2s.
func (c TranscribeAudioConfig) EffectivePollIntervalSeconds() int {
	v := c.activeProviderProfile().PollIntervalSeconds
	if v <= 0 {
		return 2
	}
	if v < 1 {
		return 1
	}
	if v > 10 {
		return 10
	}
	return v
}

func (c TranscribeAudioConfig) activeProviderProfile() TranscribeAudioProviderConfig {
	if c.Providers == nil {
		return TranscribeAudioProviderConfig{}
	}
	return c.Providers[c.ActiveProvider]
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
	MaxFileBytes  int64  `json:"max_file_bytes,omitempty" yaml:"-"`
	DBPath        string `json:"db_path,omitempty"        yaml:"-"`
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
	Enabled             *bool `json:"enabled,omitempty"                yaml:"-"`
	MaxSourceBytes      int64 `json:"max_source_bytes,omitempty"       yaml:"-"`
	MaxImagesPerMessage int   `json:"max_images_per_message,omitempty" yaml:"-"`
	MaxModelImageBytes  int64 `json:"max_model_image_bytes,omitempty"  yaml:"-"`
	MaxTotalModelBytes  int64 `json:"max_total_model_bytes,omitempty"  yaml:"-"`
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
	Enabled             bool   `json:"enabled"                yaml:"-"`
	TargetsPath         string `json:"targets_path,omitempty" yaml:"-"`
	AllowHTTP           bool   `json:"allow_http"             yaml:"-"`
	MirrorUserInput     bool   `json:"mirror_user_input"      yaml:"-"`
	DeliverModelAnswers bool   `json:"deliver_model_answers"  yaml:"-"`
	MaxTargets          int    `json:"max_targets,omitempty"  yaml:"-"`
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

//nolint:recvcheck // Marshal methods use value receivers while Unmarshal/mutators require pointer receivers.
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

//nolint:recvcheck // Marshal methods use value receivers while Unmarshal/mutators require pointer receivers.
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
