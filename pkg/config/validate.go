package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bottext"
)

// Validate aggregates semantic configuration checks and returns a joined error
// if any check fails.
func Validate(cfg *Config) error {
	errs := ValidateAll(cfg)
	if len(errs) == 0 {
		return nil
	}
	joined := make([]error, 0, len(errs))
	for _, msg := range errs {
		joined = append(joined, errors.New(msg))
	}
	return errors.Join(joined...)
}

// ValidateAll checks the config for common errors before saving or starting.
// It returns a list of human-readable error strings; empty means valid.
func ValidateAll(cfg *Config) []string {
	if cfg == nil {
		return []string{"config is nil"}
	}

	var errs []string

	// Validate model_list entries
	if err := cfg.ValidateModelList(); err != nil {
		errs = append(errs, err.Error())
	}

	if err := cfg.ValidateTurnProfile(); err != nil {
		errs = append(errs, err.Error())
	}

	if err := cfg.ValidateExecSecurity(); err != nil {
		errs = append(errs, err.Error())
	}

	// Gateway port range
	if cfg.Gateway.Port != 0 && (cfg.Gateway.Port < 1 || cfg.Gateway.Port > 65535) {
		errs = append(errs, fmt.Sprintf("gateway.port %d is out of valid range (1-65535)", cfg.Gateway.Port))
	}

	if err := cfg.Heartbeat.QuietHours.Validate(); err != nil {
		errs = append(errs, err.Error())
	}

	if !bottext.IsSupported(cfg.Agents.Defaults.BotLanguage) {
		errs = append(errs, fmt.Sprintf(
			"agents.defaults.bot_language %q is not supported (want zh, en, pt-BR, bn-IN or cs)",
			cfg.Agents.Defaults.BotLanguage,
		))
	}

	agentIDs := make(map[string]struct{})
	if len(cfg.Agents.List) == 0 {
		agentIDs["main"] = struct{}{}
	} else {
		for _, agentCfg := range cfg.Agents.List {
			if id := strings.ToLower(strings.TrimSpace(agentCfg.ID)); id != "" {
				agentIDs[id] = struct{}{}
			}
		}
	}
	for name, bc := range cfg.Channels {
		if bc == nil {
			continue
		}
		if agentID := strings.TrimSpace(bc.AgentID); agentID != "" {
			if _, ok := agentIDs[strings.ToLower(agentID)]; !ok {
				errs = append(errs, fmt.Sprintf(
					"channel %q agent_id %q does not match a configured agent",
					name,
					agentID,
				))
			}
		}
		if alias := bc.DisplayName; len([]rune(alias)) > 64 {
			errs = append(errs, fmt.Sprintf("channel %q alias must be 64 characters or fewer", name))
		}
		if err := ValidateDMPolicy(bc.DMPolicy); err != nil {
			errs = append(errs, fmt.Sprintf("channel %q: %v", name, err))
		}
	}

	switch cfg.Session.DmScope {
	case "", "per-channel-peer", "per-channel", "per-peer", "global":
	default:
		errs = append(errs, fmt.Sprintf(
			"session.dm_scope %q is not supported (want per-channel-peer, per-channel, per-peer or global)",
			cfg.Session.DmScope,
		))
	}

	// Max parallel turns: 0 and 1 both mean sequential processing.
	if cfg.Agents.Defaults.MaxParallelTurns < 0 || cfg.Agents.Defaults.MaxParallelTurns > 8 {
		errs = append(errs, fmt.Sprintf(
			"agents.defaults.max_parallel_turns %d is out of valid range (0-8)",
			cfg.Agents.Defaults.MaxParallelTurns,
		))
	}

	for name, bc := range cfg.Channels {
		streaming, ok := extractChannelStreamingConfig(bc)
		if !ok {
			continue
		}
		if streaming.ThrottleSeconds < 0 {
			errs = append(errs, fmt.Sprintf("channel %q streaming.throttle_seconds must be >= 0", name))
		}
		if streaming.MinGrowthChars < 0 {
			errs = append(errs, fmt.Sprintf("channel %q streaming.min_growth_chars must be >= 0", name))
		}
	}

	for name, bc := range cfg.Channels {
		if bc == nil || bc.Type != ChannelDingTalk {
			continue
		}
		var ding struct {
			ReplyFormat string `json:"reply_format"`
		}
		if err := json.Unmarshal(bc.Settings, &ding); err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(ding.ReplyFormat)) {
		case "", "card", "text":
		default:
			errs = append(errs, fmt.Sprintf(
				"channel %q reply_format %q is invalid (want card or text)",
				name,
				ding.ReplyFormat,
			))
		}
	}

	// Pico channel: token required when enabled
	{
		bc := cfg.Channels.GetByType(ChannelPico)
		if bc != nil && bc.Enabled {
			if decoded, err := bc.GetDecoded(); err == nil && decoded != nil {
				if c, ok := decoded.(*PicoSettings); ok && c.Token.String() == "" {
					errs = append(errs, "channels.pico.token is required when pico channel is enabled")
				}
			}
		}
	}

	// Telegram: token required when enabled
	{
		bc := cfg.Channels.GetByType(ChannelTelegram)
		if bc != nil && bc.Enabled {
			if decoded, err := bc.GetDecoded(); err == nil && decoded != nil {
				if c, ok := decoded.(*TelegramSettings); ok && c.Token.String() == "" {
					errs = append(errs, "channels.telegram.token is required when telegram channel is enabled")
				}
			}
		}
	}

	// Discord: token required when enabled
	{
		bc := cfg.Channels.GetByType(ChannelDiscord)
		if bc != nil && bc.Enabled {
			if decoded, err := bc.GetDecoded(); err == nil && decoded != nil {
				if c, ok := decoded.(*DiscordSettings); ok && c.Token.String() == "" {
					errs = append(errs, "channels.discord.token is required when discord channel is enabled")
				}
			}
		}
	}

	{
		bc := cfg.Channels.GetByType(ChannelWeCom)
		if bc != nil && bc.Enabled {
			if decoded, err := bc.GetDecoded(); err == nil && decoded != nil {
				if c, ok := decoded.(*WeComSettings); ok {
					if c.BotID == "" {
						errs = append(errs, "channels.wecom.bot_id is required when wecom channel is enabled")
					}
					if c.Secret.String() == "" {
						errs = append(errs, "channels.wecom.secret is required when wecom channel is enabled")
					}
				}
			}
		}
	}

	if cfg.Tools.Exec.Enabled {
		if cfg.Tools.Exec.EnableDenyPatterns {
			errs = append(
				errs,
				validateRegexPatterns("tools.exec.custom_deny_patterns", cfg.Tools.Exec.CustomDenyPatterns)...)
		}
		errs = append(
			errs,
			validateRegexPatterns("tools.exec.custom_allow_patterns", cfg.Tools.Exec.CustomAllowPatterns)...)
	}

	return errs
}

func validateRegexPatterns(field string, patterns []string) []string {
	var errs []string
	for index, pattern := range patterns {
		if _, err := regexp.Compile(pattern); err != nil {
			errs = append(errs, fmt.Sprintf("%s[%d] is not a valid regular expression: %v", field, index, err))
		}
	}
	return errs
}

func extractChannelStreamingConfig(bc *Channel) (StreamingConfig, bool) {
	if bc == nil {
		return StreamingConfig{}, false
	}

	decoded, err := bc.GetDecoded()
	if err != nil || decoded == nil {
		return StreamingConfig{}, false
	}

	value := reflect.ValueOf(decoded)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return StreamingConfig{}, false
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return StreamingConfig{}, false
	}

	field := value.FieldByName("Streaming")
	if !field.IsValid() || !field.CanInterface() {
		return StreamingConfig{}, false
	}
	streaming, ok := field.Interface().(StreamingConfig)
	return streaming, ok
}
