// PicoClaw - Ultra-lightweight personal AI agent
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"weak"

	"gopkg.in/yaml.v3"

	"github.com/sipeed/picoclaw/pkg/fileutil"
)

const (
	SecurityConfigFile = ".security.yml"
)

// securityPath returns the path to security.yml relative to the config file
func securityPath(configPath string) string {
	configDir := filepath.Dir(configPath)
	return filepath.Join(configDir, SecurityConfigFile)
}

// SecurityPath returns the paired security file path for a config path.
func SecurityPath(configPath string) string {
	return securityPath(configPath)
}

// loadSecurityConfig loads the security configuration from security.yml
// and merges secure field values into the config.
func loadSecurityConfig(cfg *Config, securityPath string) error {
	if cfg == nil {
		return fmt.Errorf("config is nil")
	}

	data, err := os.ReadFile(securityPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to read security config: %w", err)
	}

	// Save existing channels and ModelList before unmarshal
	savedChannels := make(ChannelsConfig, len(cfg.Channels))
	for name, bc := range cfg.Channels {
		savedChannels[name] = bc
	}
	savedVoice := cfg.Voice
	savedVoice.TTS.Providers = make(map[string]VoiceTTSProviderConfig)
	for id, profile := range cfg.Voice.TTS.Providers {
		savedVoice.TTS.Providers[id] = profile
	}
	savedGenerateImage := saveGenerateImageSettings(cfg.Tools.GenerateImage)
	savedTranscribeAudio := saveTranscribeAudioSettings(cfg.Tools.TranscribeAudio)
	// savedModelList := cfg.ModelList

	// Parse YAML once into a yaml.Node tree and reuse it for channels,
	// top-level config fields, and legacy skills security fields.
	var rootNode yaml.Node
	if err := yaml.Unmarshal(data, &rootNode); err != nil {
		return fmt.Errorf("failed to parse security config: %w", err)
	}

	// Extract channels and legacy skills nodes from the parsed mapping.
	var channelsNode *yaml.Node
	var skillsNode *yaml.Node
	if len(rootNode.Content) > 0 && rootNode.Content[0] != nil && rootNode.Content[0].Kind == yaml.MappingNode {
		content := rootNode.Content[0].Content
		for i := 0; i+1 < len(content); i += 2 {
			keyNode := content[i]
			valNode := content[i+1]
			if keyNode == nil || valNode == nil {
				continue
			}
			key := strings.TrimSpace(keyNode.Value)
			if channelsNode == nil && (key == "channels" || key == "channel_list") {
				channelsNode = valNode
			} else if skillsNode == nil && key == "skills" {
				skillsNode = valNode
			}
		}
	}

	if err := rejectUnknownSecurityTopLevelKeys(&rootNode, securityPath); err != nil {
		return err
	}

	// Decode non-channel fields from the already-parsed node tree.
	// This will resolve encrypted values for model_list, tools, etc.
	if len(rootNode.Content) > 0 {
		if err := rootNode.Decode(cfg); err != nil {
			return fmt.Errorf("failed to parse security config %s: %w", securityPath, err)
		}
	}
	if skillsNode != nil {
		if err := applyLegacySkillsSecurityNode(cfg, skillsNode); err != nil {
			return fmt.Errorf("failed to parse legacy skills security config: %w", err)
		}
	}

	// Restore non-sensitive voice settings and merge only sensitive voice fields
	// from the security file. YAML unmarshalling alone would replace the full
	// VoiceConfig with the partial security representation.
	secureVoice := cfg.Voice
	cfg.Voice = savedVoice
	if secureVoice.ElevenLabsAPIKey.String() != "" {
		cfg.Voice.ElevenLabsAPIKey = secureVoice.ElevenLabsAPIKey
	}
	for providerID, secureProfile := range secureVoice.TTS.Providers {
		profile := cfg.Voice.TTS.Providers[providerID]
		profile.APIKey = secureProfile.APIKey
		if cfg.Voice.TTS.Providers == nil {
			cfg.Voice.TTS.Providers = make(map[string]VoiceTTSProviderConfig)
		}
		cfg.Voice.TTS.Providers[providerID] = profile
	}

	// Restore non-sensitive image/ASR settings and merge only credentials from
	// the security file, mirroring the VoiceConfig handling above.
	secureGenerateImage := cfg.Tools.GenerateImage
	cfg.Tools.GenerateImage = savedGenerateImage
	for providerID, secureProfile := range secureGenerateImage.Providers {
		profile := cfg.Tools.GenerateImage.Providers[providerID]
		if secureProfile.AppID.String() != "" {
			profile.AppID = secureProfile.AppID
		}
		if secureProfile.APIKey.String() != "" {
			profile.APIKey = secureProfile.APIKey
		}
		if cfg.Tools.GenerateImage.Providers == nil {
			cfg.Tools.GenerateImage.Providers = make(map[string]GenerateImageProviderConfig)
		}
		cfg.Tools.GenerateImage.Providers[providerID] = profile
	}
	secureTranscribeAudio := cfg.Tools.TranscribeAudio
	cfg.Tools.TranscribeAudio = savedTranscribeAudio
	for providerID, secureProfile := range secureTranscribeAudio.Providers {
		profile := cfg.Tools.TranscribeAudio.Providers[providerID]
		if secureProfile.AppID.String() != "" {
			profile.AppID = secureProfile.AppID
		}
		if secureProfile.APIKey.String() != "" {
			profile.APIKey = secureProfile.APIKey
		}
		if cfg.Tools.TranscribeAudio.Providers == nil {
			cfg.Tools.TranscribeAudio.Providers = make(map[string]TranscribeAudioProviderConfig)
		}
		cfg.Tools.TranscribeAudio.Providers[providerID] = profile
	}

	// Restore channels from saved, then manually merge from security.yml
	cfg.Channels = make(ChannelsConfig)
	for name, savedBC := range savedChannels {
		cfg.Channels[name] = savedBC
	}

	// If we found a channels node in security.yml, merge it into existing channels
	if channelsNode != nil {
		if err := cfg.Channels.UnmarshalYAML(channelsNode); err != nil {
			return fmt.Errorf("failed to merge channels from security config: %w", err)
		}
	}

	return nil
}

// saveGenerateImageSettings deep-copies the non-secret image generation
// settings so loadSecurityConfig can restore them after decoding the partial
// security projection.
func saveGenerateImageSettings(cfg GenerateImageConfig) GenerateImageConfig {
	out := cfg
	out.Providers = make(map[string]GenerateImageProviderConfig, len(cfg.Providers))
	for id, profile := range cfg.Providers {
		out.Providers[id] = profile
	}
	return out
}

// saveTranscribeAudioSettings deep-copies the non-secret ASR settings.
func saveTranscribeAudioSettings(cfg TranscribeAudioConfig) TranscribeAudioConfig {
	out := cfg
	out.Providers = make(map[string]TranscribeAudioProviderConfig, len(cfg.Providers))
	for id, profile := range cfg.Providers {
		out.Providers[id] = profile
	}
	return out
}

func applyLegacySkillsSecurityNode(cfg *Config, skillsNode *yaml.Node) error {
	if cfg == nil || skillsNode == nil || skillsNode.Kind != yaml.MappingNode {
		return nil
	}

	for i := 0; i+1 < len(skillsNode.Content); i += 2 {
		nameNode := skillsNode.Content[i]
		valueNode := skillsNode.Content[i+1]
		if nameNode == nil || valueNode == nil {
			continue
		}

		name := strings.TrimSpace(nameNode.Value)
		if name == "" || name == "registries" {
			continue
		}

		if name == "github" {
			var legacyGitHub SkillsGithubConfig
			if err := valueNode.Decode(&legacyGitHub); err != nil {
				return err
			}
			if cfg.Tools.Skills.Github.Token.String() == "" && legacyGitHub.Token.String() != "" {
				cfg.Tools.Skills.Github.Token = legacyGitHub.Token
			}
		}

		var legacyRegistry SkillRegistryConfig
		if err := valueNode.Decode(&legacyRegistry); err != nil {
			return err
		}
		legacyRegistry.Name = name
		if legacyRegistry.AuthToken.String() == "" {
			if name == "github" && cfg.Tools.Skills.Github.Token.String() != "" {
				legacyRegistry.AuthToken = cfg.Tools.Skills.Github.Token
			} else {
				continue
			}
		}

		registryCfg, ok := cfg.Tools.Skills.Registries.Get(name)
		if !ok {
			registryCfg = SkillRegistryConfig{
				Name:  name,
				Param: map[string]any{},
			}
		}
		if registryCfg.Param == nil {
			registryCfg.Param = map[string]any{}
		}
		if registryCfg.AuthToken.String() == "" {
			registryCfg.AuthToken = legacyRegistry.AuthToken
		}
		if registryCfg.BaseURL == "" && legacyRegistry.BaseURL != "" {
			registryCfg.BaseURL = legacyRegistry.BaseURL
		}
		for key, value := range legacyRegistry.Param {
			if _, exists := registryCfg.Param[key]; !exists {
				registryCfg.Param[key] = value
			}
		}
		cfg.Tools.Skills.Registries.Set(name, registryCfg)
	}

	return nil
}

// encodeSecurityYAML encodes a security projection to YAML.
func encodeSecurityYAML(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("failed to marshal security config: %w", err)
	}
	return buf.Bytes(), nil
}

// marshalSecurityConfig encodes the security projection to YAML.
func marshalSecurityConfig(sec *Config) ([]byte, error) {
	return encodeSecurityYAML(sec)
}

// saveSecurityConfig saves the security configuration to security.yml
func saveSecurityConfig(securityPath string, sec *Config) error {
	data, err := marshalSecurityConfig(sec)
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(securityPath, data, 0o600)
}

var sensitiveReplacerCache sync.Map // map[weak.Pointer[Config]]*strings.Replacer

// SensitiveDataReplacer returns the strings.Replacer for filtering sensitive data.
// It uses a weak-pointer cache with runtime.AddCleanup so Config remains safe to
// copy by value, concurrent readers stay lock-free, and entries are reclaimed on GC.
func (sec *Config) SensitiveDataReplacer() *strings.Replacer {
	if sec == nil {
		return strings.NewReplacer()
	}
	key := weak.Make(sec)
	if r, ok := sensitiveReplacerCache.Load(key); ok {
		return r.(*strings.Replacer)
	}
	r := sec.buildSensitiveDataReplacer()
	actual, loaded := sensitiveReplacerCache.LoadOrStore(key, r)
	if !loaded {
		runtime.AddCleanup(sec, func(k weak.Pointer[Config]) {
			sensitiveReplacerCache.Delete(k)
		}, key)
	}
	return actual.(*strings.Replacer)
}

func (sec *Config) buildSensitiveDataReplacer() *strings.Replacer {
	values := sec.collectSensitiveValues()
	if len(values) == 0 {
		return strings.NewReplacer()
	}

	// Build old/new pairs for strings.Replacer
	var pairs []string
	for _, v := range values {
		if len(v) > 3 {
			pairs = append(pairs, v, "[FILTERED]")
		}
	}
	if len(pairs) == 0 {
		return strings.NewReplacer()
	}
	return strings.NewReplacer(pairs...)
}

// collectSensitiveValues collects all sensitive strings from SecurityConfig using reflection.
func (sec *Config) collectSensitiveValues() []string {
	var values []string
	collectSensitive(reflect.ValueOf(sec), &values)
	return values
}

// collectSensitive recursively traverses the value and collects SecureString/SecureStrings values.
func collectSensitive(v reflect.Value, values *[]string) {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}

	t := v.Type()

	// MCPServerConfig: collect all header values and sensitive env values
	// while keeping map[string]string compatibility for frontend and CLI.
	if t == reflect.TypeOf(MCPServerConfig{}) {
		if srv, ok := v.Interface().(MCPServerConfig); ok {
			for _, val := range srv.Headers {
				if val != "" {
					*values = append(*values, val)
				}
			}
			for key, val := range srv.Env {
				if val != "" && isSensitiveEnvKey(key) {
					*values = append(*values, val)
				}
			}
		}
		return
	}

	// Channel: use CollectSensitiveValues() method
	if t == reflect.TypeOf(Channel{}) {
		if method := v.MethodByName("CollectSensitiveValues"); method.IsValid() {
			results := method.Call(nil)
			if len(results) > 0 {
				if vals, ok := results[0].Interface().([]string); ok {
					*values = append(*values, vals...)
				}
			}
		}
		return
	}

	// SecureString: collect via String() method (defined on *SecureString)
	if t == reflect.TypeOf(SecureString{}) {
		// Create a new pointer to make it addressable for method calls
		ptr := reflect.New(t)
		ptr.Elem().Set(v)
		result := ptr.MethodByName("String").Call(nil)
		if len(result) > 0 {
			if s := result[0].String(); s != "" {
				*values = append(*values, s)
			}
		}
		return
	}

	// SecureStrings ([]*SecureString): iterate and collect each element
	if t == reflect.TypeOf(SecureStrings{}) {
		for i := 0; i < v.Len(); i++ {
			elem := v.Index(i)
			for elem.Kind() == reflect.Pointer || elem.Kind() == reflect.Interface {
				if elem.IsNil() {
					elem = reflect.Value{}
					break
				}
				elem = elem.Elem()
			}
			if elem.IsValid() && elem.Type() == reflect.TypeOf(SecureString{}) {
				result := elem.Addr().MethodByName("String").Call(nil)
				if len(result) > 0 {
					if s := result[0].String(); s != "" {
						*values = append(*values, s)
					}
				}
			}
		}
		return
	}

	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !t.Field(i).IsExported() {
				continue
			}
			collectSensitive(v.Field(i), values)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			collectSensitive(v.Index(i), values)
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			collectSensitive(v.MapIndex(key), values)
		}
	}
}

var sensitiveEnvKeyMarkers = []string{
	"KEY",
	"TOKEN",
	"SECRET",
	"PASS",
	"AUTH",
	"CRED",
	"COOKIE",
	"PRIVATE",
	"BEARER",
}

func isSensitiveEnvKey(key string) bool {
	upper := strings.ToUpper(key)
	for _, marker := range sensitiveEnvKeyMarkers {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

// allowedSecurityTopLevelKeys lists the top-level keys that the security
// projection (.security.yml) may legitimately contain. ToolsConfig is inlined
// into Config, so its yaml-tagged sections appear at the root.
var allowedSecurityTopLevelKeys = map[string]struct{}{
	"channel_list":     {},
	"channels":         {},
	"model_list":       {},
	"voice":            {},
	"web":              {},
	"skills":           {},
	"generate_image":   {},
	"transcribe_audio": {},
}

// rejectUnknownSecurityTopLevelKeys fails closed on unknown top-level keys in
// .security.yml so typos in credential sections are surfaced instead of being
// silently ignored. Nested provider keys remain flexible because provider maps
// are user-defined.
func rejectUnknownSecurityTopLevelKeys(rootNode *yaml.Node, securityPath string) error {
	if rootNode == nil || len(rootNode.Content) == 0 || rootNode.Content[0] == nil {
		return nil
	}
	doc := rootNode.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil
	}
	var unknown []string
	for i := 0; i+1 < len(doc.Content); i += 2 {
		key := strings.TrimSpace(doc.Content[i].Value)
		if key == "" {
			continue
		}
		if _, ok := allowedSecurityTopLevelKeys[key]; !ok {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	return fmt.Errorf("security config %s contains unknown top-level field(s): %s",
		securityPath, strings.Join(unknown, ", "))
}
