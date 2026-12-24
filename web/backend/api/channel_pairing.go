package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

const maxPairingActionBodyBytes = 16 << 10

type channelPairingResponse struct {
	Channel  string                     `json:"channel"`
	DMPolicy string                     `json:"dm_policy"`
	Exempt   bool                       `json:"exempt"`
	Pending  []channels.PairingPending  `json:"pending"`
	Approved []channels.PairingApproved `json:"approved"`
}

type channelPairingCodeRequest struct {
	Code string `json:"code"`
}

func (h *Handler) resolvePairingChannel(
	w http.ResponseWriter,
	r *http.Request,
	requireNonExempt bool,
) (string, *config.Channel, bool, bool) {
	name := strings.TrimSpace(r.PathValue("name"))
	if !channelInstanceNameRe.MatchString(name) {
		writeAPIError(w, http.StatusBadRequest, "invalid channel name")
		return "", nil, false, false
	}

	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to load config: "+err.Error())
		return "", nil, false, false
	}
	configKey := name
	var bc *config.Channel
	if item, ok := findChannelCatalogItem(name); ok {
		configKey = item.ConfigKey
		bc = cfg.Channels.Get(configKey)
		if bc == nil {
			bc = defaultChannelConfig(configKey)
		}
	} else {
		bc = cfg.Channels.Get(name)
	}
	if bc == nil {
		writeAPIError(w, http.StatusNotFound, "channel not found")
		return "", nil, false, false
	}
	channelType := strings.TrimSpace(bc.Type)
	if channelType == "" {
		channelType = configKey
	}
	exempt := config.IsDMPairingExemptChannelType(channelType)
	if requireNonExempt && exempt {
		writeAPIError(w, http.StatusBadRequest, "DM pairing is not supported for this channel type")
		return "", nil, false, false
	}
	return configKey, bc, exempt, true
}

func writeChannelPairingSnapshot(
	w http.ResponseWriter,
	channelName string,
	bc *config.Channel,
	exempt bool,
	store *channels.PairingStore,
) {
	resp := channelPairingResponse{
		Channel:  channelName,
		DMPolicy: bc.EffectiveDMPolicy(),
		Exempt:   exempt,
		Pending:  []channels.PairingPending{},
		Approved: []channels.PairingApproved{},
	}
	if !exempt {
		snap, err := store.List(channelName)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "failed to read pairing state: "+err.Error())
			return
		}
		resp.Pending = snap.Pending
		resp.Approved = snap.Approved
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleGetChannelPairing returns pending and approved DM pairing entries for one channel.
//
//	GET /api/channels/{name}/pairing
func (h *Handler) handleGetChannelPairing(w http.ResponseWriter, r *http.Request) {
	name, bc, exempt, ok := h.resolvePairingChannel(w, r, false)
	if !ok {
		return
	}
	writeChannelPairingSnapshot(w, name, bc, exempt, channels.NewPairingStore(config.GetHome()))
}

// handleApproveChannelPairing approves one pending DM pairing code.
//
//	POST /api/channels/{name}/pairing/approve
func (h *Handler) handleApproveChannelPairing(w http.ResponseWriter, r *http.Request) {
	name, bc, exempt, ok := h.resolvePairingChannel(w, r, true)
	if !ok {
		return
	}
	req, err := decodeJSONBody[channelPairingCodeRequest](w, r, maxPairingActionBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}
	code := channels.NormalizePairingCode(req.Code)
	if code == "" {
		writeAPIError(w, http.StatusBadRequest, "pairing code is required")
		return
	}
	store := channels.NewPairingStore(config.GetHome())
	if _, err := store.Approve(name, code); err != nil {
		if errors.Is(err, channels.ErrPairingCodeNotFound) {
			writeAPIError(w, http.StatusNotFound, err.Error())
			return
		}
		writeAPIError(w, http.StatusInternalServerError, "failed to approve pairing code: "+err.Error())
		return
	}
	writeChannelPairingSnapshot(w, name, bc, exempt, store)
}

// handleRejectChannelPairing removes one pending DM pairing request.
//
//	POST /api/channels/{name}/pairing/reject
func (h *Handler) handleRejectChannelPairing(w http.ResponseWriter, r *http.Request) {
	name, bc, exempt, ok := h.resolvePairingChannel(w, r, true)
	if !ok {
		return
	}
	req, err := decodeJSONBody[channelPairingCodeRequest](w, r, maxPairingActionBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}
	code := channels.NormalizePairingCode(req.Code)
	if code == "" {
		writeAPIError(w, http.StatusBadRequest, "pairing code is required")
		return
	}
	store := channels.NewPairingStore(config.GetHome())
	if err := store.Reject(name, code); err != nil {
		if errors.Is(err, channels.ErrPairingCodeNotFound) {
			writeAPIError(w, http.StatusNotFound, err.Error())
			return
		}
		writeAPIError(w, http.StatusInternalServerError, "failed to reject pairing code: "+err.Error())
		return
	}
	writeChannelPairingSnapshot(w, name, bc, exempt, store)
}

// handleRevokeChannelPairing revokes an approved DM sender for one channel.
//
//	DELETE /api/channels/{name}/pairing/{id}
func (h *Handler) handleRevokeChannelPairing(w http.ResponseWriter, r *http.Request) {
	name, bc, exempt, ok := h.resolvePairingChannel(w, r, true)
	if !ok {
		return
	}
	rawID := r.PathValue("id")
	targetID, err := url.PathUnescape(rawID)
	if err != nil || strings.TrimSpace(targetID) == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid approved sender id")
		return
	}
	store := channels.NewPairingStore(config.GetHome())
	if err := store.Revoke(name, targetID); err != nil {
		if errors.Is(err, channels.ErrPairingApprovedNotFound) {
			writeAPIError(w, http.StatusNotFound, err.Error())
			return
		}
		writeAPIError(w, http.StatusInternalServerError, "failed to revoke approved sender: "+err.Error())
		return
	}
	writeChannelPairingSnapshot(w, name, bc, exempt, store)
}
