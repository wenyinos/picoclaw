package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"

	"github.com/sipeed/picoclaw/pkg"
	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/logger"
)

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
		logger.Warn("config file is too short; using default config")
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
		logger.WarnCF(
			"config",
			"memory.private_channels is deprecated and ignored; private memories are visible to every channel by default, use private_channel_exclusions to opt out",
			map[string]any{"deprecated_value": cfg.Memory.PrivateChannels},
		)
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
	case "read_office":
		return &t.ReadOffice, true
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
	case "generate_image":
		return &t.GenerateImage.ToolConfig, true
	case "transcribe_audio":
		return &t.TranscribeAudio.ToolConfig, true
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
	case "bilibili":
		return &t.Bilibili, true
	case "xiaohongshu":
		return &t.Xiaohongshu, true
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
	case "read_office":
		return t.ReadOffice.Enabled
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
	case "generate_image":
		return t.GenerateImage.Enabled
	case "transcribe_audio":
		return t.TranscribeAudio.Enabled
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
	case "bilibili":
		return t.Bilibili.Enabled
	case "xiaohongshu":
		return t.Xiaohongshu.Enabled
	case "write_file":
		return t.WriteFile.Enabled
	case "mcp":
		return t.MCP.Enabled
	default:
		return true
	}
}
