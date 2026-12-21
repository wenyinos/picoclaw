package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/sipeed/picoclaw/web/backend/launcherconfig"
)

type launcherConfigPayload struct {
	Port                 int      `json:"port"`
	Public               bool     `json:"public"`
	AllowedCIDRs         []string `json:"allowed_cidrs"`
	AllowLocalhostBypass bool     `json:"allow_localhost_bypass"`
	TrustedProxyCIDRs    []string `json:"trusted_proxy_cidrs"`
}

type launcherConfigUpdatePayload struct {
	Port                 int      `json:"port"`
	Public               bool     `json:"public"`
	AllowedCIDRs         []string `json:"allowed_cidrs"`
	AllowLocalhostBypass *bool    `json:"allow_localhost_bypass"`
	TrustedProxyCIDRs    []string `json:"trusted_proxy_cidrs"`
}

func (h *Handler) registerLauncherConfigRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/system/launcher-config", h.handleGetLauncherConfig)
	mux.HandleFunc("PUT /api/system/launcher-config", h.handleUpdateLauncherConfig)
}

func (h *Handler) launcherConfigPath() string {
	return launcherconfig.PathForAppConfig(h.configPath)
}

func (h *Handler) launcherFallbackConfig() launcherconfig.Config {
	port := h.serverPort
	if port <= 0 {
		port = launcherconfig.DefaultPort
	}
	return launcherconfig.Config{
		Port:                 port,
		Public:               h.serverPublic,
		AllowedCIDRs:         append([]string(nil), h.serverCIDRs...),
		AllowLocalhostBypass: h.serverAllowLocalhostBypass,
		TrustedProxyCIDRs:    append([]string(nil), h.serverTrustedProxyCIDRs...),
	}
}

func (h *Handler) loadLauncherConfig() (launcherconfig.Config, error) {
	return launcherconfig.Load(h.launcherConfigPath(), h.launcherFallbackConfig())
}

func (h *Handler) handleGetLauncherConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := h.loadLauncherConfig()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to load launcher config: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(launcherConfigPayload{
		Port:                 cfg.Port,
		Public:               cfg.Public,
		AllowedCIDRs:         append([]string(nil), cfg.AllowedCIDRs...),
		AllowLocalhostBypass: cfg.AllowLocalhostBypass,
		TrustedProxyCIDRs:    append([]string(nil), cfg.TrustedProxyCIDRs...),
	})
}

func (h *Handler) handleUpdateLauncherConfig(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeJSONBody[launcherConfigUpdatePayload](w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}

	var saved launcherconfig.Config
	var validationErr error
	err = launcherconfig.Update(
		h.launcherConfigPath(),
		h.launcherFallbackConfig(),
		func(cfg *launcherconfig.Config) error {
			cfg.Port = payload.Port
			cfg.Public = payload.Public
			cfg.AllowedCIDRs = append([]string(nil), payload.AllowedCIDRs...)
			if payload.AllowLocalhostBypass != nil {
				cfg.AllowLocalhostBypass = *payload.AllowLocalhostBypass
			}
			cfg.TrustedProxyCIDRs = append([]string(nil), payload.TrustedProxyCIDRs...)
			cfg.LegacyLauncherToken = ""
			if err := launcherconfig.Validate(*cfg); err != nil {
				validationErr = err
				return err
			}
			saved = *cfg
			return nil
		},
	)
	if validationErr != nil && errors.Is(err, validationErr) {
		http.Error(w, validationErr.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to save launcher config: %v", err), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, launcherConfigPayload{
		Port:                 saved.Port,
		Public:               saved.Public,
		AllowedCIDRs:         append([]string(nil), saved.AllowedCIDRs...),
		AllowLocalhostBypass: saved.AllowLocalhostBypass,
		TrustedProxyCIDRs:    append([]string(nil), saved.TrustedProxyCIDRs...),
	})
}
