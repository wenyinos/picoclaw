package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sipeed/picoclaw/pkg/channels/probe"
	"github.com/sipeed/picoclaw/pkg/config"
)

type channelProbeResult = probe.Result

func (h *Handler) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	channelName := strings.TrimSpace(r.PathValue("name"))
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	bc := cfg.Channels.Get(channelName)
	if bc == nil {
		http.Error(w, "Channel not found", http.StatusNotFound)
		return
	}

	result := probeChannelConfig(r.Context(), bc)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

func probeChannelConfig(ctx context.Context, bc *config.Channel) channelProbeResult {
	return probe.ProbeChannelConfig(ctx, bc)
}
