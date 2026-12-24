package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
)

type channelCatalogItem struct {
	Name         string `json:"name"`
	DisplayName  string `json:"display_name,omitempty"`
	ConfigKey    string `json:"config_key"`
	Variant      string `json:"variant,omitempty"`
	VoiceCapable bool   `json:"voice_capable"`
	Instance     bool   `json:"instance,omitempty"`
	Type         string `json:"type,omitempty"`
}

var channelCatalog = []channelCatalogItem{
	{Name: "weixin", ConfigKey: "weixin", VoiceCapable: true},
	{Name: "telegram", ConfigKey: "telegram", VoiceCapable: true},
	{Name: "discord", ConfigKey: "discord", VoiceCapable: true},
	{Name: "slack", ConfigKey: "slack", VoiceCapable: true},
	{Name: "feishu", ConfigKey: "feishu", VoiceCapable: true},
	{Name: "dingtalk", ConfigKey: "dingtalk"},
	{Name: "line", ConfigKey: "line", VoiceCapable: true},
	{Name: "qq", ConfigKey: "qq", VoiceCapable: true},
	{Name: "onebot", ConfigKey: "onebot", VoiceCapable: true},
	{Name: "wecom", ConfigKey: "wecom", VoiceCapable: true},
	{Name: "wecom_app", ConfigKey: "wecom_app", VoiceCapable: true},
	{Name: "email", ConfigKey: "email"},
	{Name: "imessage", ConfigKey: "imessage"},
	{Name: "matrix", ConfigKey: "matrix"},
	{Name: "whatsapp", ConfigKey: "whatsapp", Variant: "bridge"},
	{Name: "whatsapp_native", ConfigKey: "whatsapp", Variant: "native"},
	{Name: "pico", ConfigKey: "pico", VoiceCapable: true},
	{Name: "maixcam", ConfigKey: "maixcam"},
	{Name: "irc", ConfigKey: "irc"},
	{Name: "mqtt", ConfigKey: "mqtt"},
}

type channelConfigResponse struct {
	Config            any      `json:"config"`
	ConfiguredSecrets []string `json:"configured_secrets"`
	ConfigKey         string   `json:"config_key"`
	Variant           string   `json:"variant,omitempty"`
	AgentIDs          []string `json:"agent_ids,omitempty"`
}

// registerChannelRoutes binds channel catalog and instance management endpoints.
func (h *Handler) registerChannelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/channels/catalog", h.handleListChannelCatalog)
	mux.HandleFunc("GET /api/channels/{name}/config", h.handleGetChannelConfig)
	mux.HandleFunc("GET /api/channels/{name}/pairing", h.handleGetChannelPairing)
	mux.HandleFunc("POST /api/channels/{name}/pairing/approve", h.handleApproveChannelPairing)
	mux.HandleFunc("POST /api/channels/{name}/pairing/reject", h.handleRejectChannelPairing)
	mux.HandleFunc("DELETE /api/channels/{name}/pairing/{id}", h.handleRevokeChannelPairing)
	mux.HandleFunc("POST /api/channels/{name}/test", h.handleTestChannel)
	mux.HandleFunc("POST /api/channels/instances", h.handleCreateChannelInstance)
	mux.HandleFunc("DELETE /api/channels/instances/{name}", h.handleDeleteChannelInstance)
}

var channelInstanceNameRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// handleListChannelCatalog returns the static catalog plus every configured
// channel instance. Multi-bot setups appear as separate entries.
//
//	GET /api/channels/catalog
func (h *Handler) handleListChannelCatalog(w http.ResponseWriter, r *http.Request) {
	items := append([]channelCatalogItem(nil), channelCatalog...)
	if cfg, err := config.LoadConfig(h.configPath); err == nil {
		known := make(map[string]struct{}, len(items))
		for _, item := range items {
			known[item.Name] = struct{}{}
		}
		names := make([]string, 0, len(cfg.Channels))
		for name := range cfg.Channels {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if _, exists := known[name]; exists {
				continue
			}
			bc := cfg.Channels[name]
			if bc == nil {
				continue
			}
			voiceCapable := false
			for _, static := range channelCatalog {
				if strings.EqualFold(static.ConfigKey, bc.Type) || strings.EqualFold(static.Name, bc.Type) {
					voiceCapable = static.VoiceCapable
					break
				}
			}
			items = append(items, channelCatalogItem{
				Name:         name,
				DisplayName:  name,
				ConfigKey:    name,
				VoiceCapable: voiceCapable,
				Instance:     true,
				Type:         bc.Type,
			})
		}
		// Console-only alias overrides the display name for static and
		// instance channels alike; routing keeps using the config key.
		for i := range items {
			if bc := cfg.Channels.Get(items[i].Name); bc != nil {
				if alias := strings.TrimSpace(bc.DisplayName); alias != "" {
					items[i].DisplayName = alias
				}
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"channels": items,
	})
}

// handleGetChannelConfig returns safe channel config plus secret presence metadata.
//
//	GET /api/channels/{name}/config
func (h *Handler) handleGetChannelConfig(w http.ResponseWriter, r *http.Request) {
	channelName := r.PathValue("name")
	item, ok := findChannelCatalogItem(channelName)
	if !ok {
		// Instance names are not in the static catalog; accept any configured
		// channel key and render it with the generic form.
		cfg, err := config.LoadConfig(h.configPath)
		if err == nil {
			if bc := cfg.Channels.Get(channelName); bc != nil {
				item = channelCatalogItem{Name: channelName, DisplayName: channelName, ConfigKey: channelName}
				ok = true
			}
		}
	}
	if !ok {
		http.Error(w, "Channel not found", http.StatusNotFound)
		return
	}

	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}

	resp := buildChannelConfigResponse(cfg, item)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

type channelInstanceRequest struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// handleCreateChannelInstance adds another channel instance (multi-bot).
//
//	POST /api/channels/instances {"name":"telegram_work","type":"telegram"}
func (h *Handler) handleCreateChannelInstance(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSONBody[channelInstanceRequest](w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	channelType := strings.TrimSpace(req.Type)
	if !channelInstanceNameRe.MatchString(name) {
		http.Error(w, "name must match [a-zA-Z0-9_-]{1,64}", http.StatusBadRequest)
		return
	}
	proto, ok := findChannelCatalogItem(channelType)
	if !ok {
		for _, item := range channelCatalog {
			if strings.EqualFold(item.ConfigKey, channelType) {
				proto = item
				ok = true
				break
			}
		}
	}
	if !ok {
		http.Error(w, fmt.Sprintf("Unsupported channel type %q", channelType), http.StatusBadRequest)
		return
	}

	base := defaultChannelConfig(proto.ConfigKey)
	if base == nil {
		http.Error(w, "Default channel config is unavailable", http.StatusInternalServerError)
		return
	}
	data, err := json.Marshal(base)
	if err != nil {
		http.Error(w, "Failed to clone channel config", http.StatusInternalServerError)
		return
	}
	instance := &config.Channel{}
	if err := json.Unmarshal(data, instance); err != nil {
		http.Error(w, "Failed to clone channel config", http.StatusInternalServerError)
		return
	}
	instance.SetName(name)
	instance.Type = proto.ConfigKey

	var conflictErr error
	err = h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		if cfg.Channels.Get(name) != nil {
			conflictErr = fmt.Errorf("A channel with that name already exists")
			return errConfigValidationFailed
		}
		cfg.Channels[name] = instance
		return nil
	})
	if conflictErr != nil {
		http.Error(w, conflictErr.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "Failed to save config", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"channel": channelCatalogItem{
			Name:        name,
			DisplayName: name,
			ConfigKey:   name,
			Instance:    true,
			Type:        proto.ConfigKey,
		},
	})
}

// handleDeleteChannelInstance removes a channel instance from the config.
//
//	DELETE /api/channels/instances/{name}
func (h *Handler) handleDeleteChannelInstance(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		http.Error(w, "name is required", http.StatusBadRequest)
		return
	}
	var notFoundErr error
	err := h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		if cfg.Channels.Get(name) == nil {
			notFoundErr = fmt.Errorf("Channel not found")
			return errConfigValidationFailed
		}
		delete(cfg.Channels, name)
		return nil
	})
	if notFoundErr != nil {
		http.Error(w, notFoundErr.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to save config", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func findChannelCatalogItem(name string) (channelCatalogItem, bool) {
	for _, item := range channelCatalog {
		if item.Name == name {
			return item, true
		}
	}
	return channelCatalogItem{}, false
}

func buildChannelConfigResponse(cfg *config.Config, item channelCatalogItem) channelConfigResponse {
	resp := channelConfigResponse{
		ConfiguredSecrets: []string{},
		ConfigKey:         item.ConfigKey,
		Variant:           item.Variant,
		AgentIDs:          configuredAgentIDs(cfg),
	}

	bc := cfg.Channels.Get(item.ConfigKey)
	if bc == nil {
		bc = defaultChannelConfig(item.ConfigKey)
		if bc == nil {
			resp.Config = map[string]any{}
			return resp
		}
	}

	decoded, err := bc.GetDecoded()
	if err != nil || decoded == nil {
		settings := map[string]any{}
		addChannelCommonConfig(settings, bc)
		resp.Config = settings
		return resp
	}

	secrets := collectConfiguredSecrets(decoded)
	resp.ConfiguredSecrets = secrets
	secretSet := make(map[string]struct{}, len(secrets))
	for _, key := range secrets {
		secretSet[key] = struct{}{}
	}

	// Marshal through Channel.MarshalJSON so SecureString/SecureStrings are
	// masked as "[NOT_HERE]" instead of leaking raw settings JSON.
	raw, err := json.Marshal(bc)
	if err != nil {
		settings := map[string]any{}
		addChannelCommonConfig(settings, bc)
		resp.Config = settings
		return resp
	}
	var envelope struct {
		Settings map[string]any `json:"settings"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		settings := map[string]any{}
		addChannelCommonConfig(settings, bc)
		resp.Config = settings
		return resp
	}

	settings := envelope.Settings
	if settings == nil {
		settings = map[string]any{}
	}
	stripSecretFields(settings, secretSet)
	addChannelCommonConfig(settings, bc)
	resp.Config = settings

	return resp
}

func collectConfiguredSecrets(decoded any) []string {
	seen := make(map[string]struct{})
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
			if v.IsNil() {
				return
			}
			v = v.Elem()
		}
		if v.Kind() != reflect.Struct {
			return
		}
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			sf := t.Field(i)
			if !sf.IsExported() {
				continue
			}
			fv := v.Field(i)
			name := jsonFieldName(sf)

			switch val := fv.Interface().(type) {
			case config.SecureString:
				if name != "" && val.String() != "" {
					seen[name] = struct{}{}
				}
				continue
			case *config.SecureString:
				if name != "" && val != nil && val.String() != "" {
					seen[name] = struct{}{}
				}
				continue
			case config.SecureStrings:
				if name != "" {
					for _, elem := range val {
						if elem != nil && elem.String() != "" {
							seen[name] = struct{}{}
							break
						}
					}
				}
				continue
			}

			walk(fv)
		}
	}

	walk(reflect.ValueOf(decoded))
	if len(seen) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(seen))
	for key := range seen {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func jsonFieldName(sf reflect.StructField) string {
	tag := sf.Tag.Get("json")
	if tag == "-" {
		return ""
	}
	name := strings.Split(tag, ",")[0]
	return strings.TrimSpace(name)
}

func stripSecretFields(m map[string]any, secretSet map[string]struct{}) {
	for k, v := range m {
		if _, isSecret := secretSet[k]; isSecret {
			delete(m, k)
			continue
		}
		if s, ok := v.(string); ok && s == "[NOT_HERE]" {
			delete(m, k)
			continue
		}
		if arr, ok := v.([]any); ok {
			hasPlaceholder := false
			for _, elem := range arr {
				if s, ok := elem.(string); ok && s == "[NOT_HERE]" {
					hasPlaceholder = true
					break
				}
			}
			if hasPlaceholder {
				delete(m, k)
				continue
			}
		}
		if nested, ok := v.(map[string]any); ok {
			stripSecretFields(nested, secretSet)
		}
	}
}

func defaultChannelConfig(configKey string) *config.Channel {
	return config.DefaultConfig().Channels.Get(configKey)
}

// configuredAgentIDs mirrors the agent registry: without agents.list the
// implicit agent is "main".
func configuredAgentIDs(cfg *config.Config) []string {
	if cfg == nil {
		return nil
	}
	if len(cfg.Agents.List) == 0 {
		return []string{"main"}
	}
	ids := make([]string, 0, len(cfg.Agents.List))
	for _, agentCfg := range cfg.Agents.List {
		if id := strings.TrimSpace(agentCfg.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func addChannelCommonConfig(settings map[string]any, bc *config.Channel) {
	settings["enabled"] = bc.Enabled
	settings["voice_enabled"] = bc.VoiceEnabled
	if bc.AgentID != "" {
		settings["agent_id"] = bc.AgentID
	}
	if bc.DisplayName != "" {
		settings["alias"] = bc.DisplayName
	}
	if len(bc.AllowFrom) > 0 {
		settings["allow_from"] = []string(bc.AllowFrom)
	}
	if !config.IsDMPairingExemptChannelType(bc.Type) {
		settings["dm_policy"] = bc.EffectiveDMPolicy()
	}
	if bc.ReasoningChannelID != "" {
		settings["reasoning_channel_id"] = bc.ReasoningChannelID
	}
	if bc.GroupTrigger.MentionOnly || len(bc.GroupTrigger.Prefixes) > 0 {
		settings["group_trigger"] = bc.GroupTrigger
	}
	if bc.Typing.Enabled {
		settings["typing"] = bc.Typing
	}
	if bc.Placeholder.Enabled || len(bc.Placeholder.Text) > 0 {
		settings["placeholder"] = bc.Placeholder
	}
	if bc.MessageMode != "" {
		settings["message_mode"] = bc.MessageMode
	}
	if bc.ContextEnhancement != nil {
		settings["context_enhancement"] = bc.ContextEnhancement
	}
	if _, exists := settings["streaming"]; !exists {
		if streaming, ok := channelStreamingConfig(bc); ok {
			if !streaming.IsZero() {
				settings["streaming"] = streaming
			}
		}
	}
}

func channelStreamingConfig(bc *config.Channel) (config.StreamingConfig, bool) {
	if bc == nil {
		return config.StreamingConfig{}, false
	}

	decoded, err := bc.GetDecoded()
	if err != nil || decoded == nil {
		return config.StreamingConfig{}, false
	}

	value := reflect.ValueOf(decoded)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return config.StreamingConfig{}, false
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return config.StreamingConfig{}, false
	}

	field := value.FieldByName("Streaming")
	if !field.IsValid() || !field.CanInterface() {
		return config.StreamingConfig{}, false
	}
	streaming, ok := field.Interface().(config.StreamingConfig)
	return streaming, ok
}
