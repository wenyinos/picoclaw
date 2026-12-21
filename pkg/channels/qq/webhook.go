package qq

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/interaction/signature"

	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
)

var _ channels.WebhookHandler = (*QQChannel)(nil)

const qqWebhookMaxBodySize = 4 << 20 // 4 MiB

type qqWebhookEnvelope struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d"`
	T  dto.EventType   `json:"t"`
	ID string          `json:"id"`
	S  int             `json:"s"`
}

type qqWebhookValidation struct {
	PlainToken string `json:"plain_token"`
	EventTS    string `json:"event_ts"`
}

type qqWebhookValidationResponse struct {
	PlainToken string `json:"plain_token"`
	Signature  string `json:"signature"`
}

// WebhookPath implements channels.WebhookHandler. The handler is registered on
// the shared gateway server unconditionally; ServeHTTP rejects requests unless
// transport=webhook.
func (c *QQChannel) WebhookPath() string {
	if c == nil || c.config == nil {
		return "/webhook/qq"
	}
	return c.config.QQWebhookPath()
}

// ServeHTTP implements http.Handler for QQ webhook events.
func (c *QQChannel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if c == nil || c.config == nil || !c.config.QQWebhookMode() {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, qqWebhookMaxBodySize)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, "Request entity too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	var envelope qqWebhookEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	// Callback URL validation.
	if envelope.Op == 13 {
		if appID := strings.TrimSpace(r.Header.Get("X-Bot-Appid")); appID != "" && appID != c.config.AppID {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		c.handleWebhookValidation(w, envelope.D)
		return
	}

	if !c.verifyWebhookRequest(r, body) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	// Acknowledge first; QQ retries when the response is slow.
	w.WriteHeader(http.StatusOK)
	if envelope.Op == 0 && envelope.T != "" {
		go c.dispatchWebhookEvent(envelope.T, envelope.D)
	}
}

func (c *QQChannel) handleWebhookValidation(w http.ResponseWriter, data json.RawMessage) {
	var validation qqWebhookValidation
	if err := json.Unmarshal(data, &validation); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	header := http.Header{}
	header.Set(signature.HeaderTimestamp, validation.EventTS)
	sig, err := signature.Generate(c.config.AppSecret.String(), header, []byte(validation.PlainToken))
	if err != nil {
		logger.ErrorCF("qq", "Failed to sign webhook validation", map[string]any{
			"error": err.Error(),
		})
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(qqWebhookValidationResponse{
		PlainToken: validation.PlainToken,
		Signature:  sig,
	})
}

func (c *QQChannel) verifyWebhookRequest(r *http.Request, body []byte) bool {
	if appID := strings.TrimSpace(r.Header.Get("X-Bot-Appid")); appID != "" && appID != c.config.AppID {
		logger.WarnCF("qq", "Rejected webhook with mismatched AppID", map[string]any{
			"app_id": appID,
		})
		return false
	}

	sigHeader := strings.TrimSpace(r.Header.Get(signature.HeaderSig))
	timestamp := strings.TrimSpace(r.Header.Get(signature.HeaderTimestamp))
	if sigHeader == "" || timestamp == "" {
		logger.WarnC("qq", "Rejected webhook without Ed25519 signature headers")
		return false
	}

	ok, err := signature.Verify(c.config.AppSecret.String(), r.Header, body)
	if err != nil || !ok {
		logger.WarnC("qq", "Rejected webhook with invalid Ed25519 signature")
		return false
	}
	return true
}

func (c *QQChannel) dispatchWebhookEvent(eventType dto.EventType, data json.RawMessage) {
	switch eventType {
	case dto.EventGroupAtMessageCreate:
		var msg qqGroupMessageData
		if err := json.Unmarshal(data, &msg); err != nil {
			logger.WarnCF("qq", "Failed to parse webhook group AT message", map[string]any{"error": err.Error()})
			return
		}
		if err := c.handleGroupMessageData(&msg, true); err != nil {
			logger.WarnCF("qq", "Failed to handle webhook group AT message", map[string]any{"error": err.Error()})
		}
	case eventGroupMessageCreate:
		if !c.receiveAllGroupMessages() {
			return
		}
		var msg qqGroupMessageData
		if err := json.Unmarshal(data, &msg); err != nil {
			logger.WarnCF("qq", "Failed to parse webhook group message", map[string]any{"error": err.Error()})
			return
		}
		if err := c.handleGroupMessageData(&msg, false); err != nil {
			logger.WarnCF("qq", "Failed to handle webhook group message", map[string]any{"error": err.Error()})
		}
	case dto.EventC2CMessageCreate:
		var msg qqC2CMessageData
		if err := json.Unmarshal(data, &msg); err != nil {
			logger.WarnCF("qq", "Failed to parse webhook C2C message", map[string]any{"error": err.Error()})
			return
		}
		if err := c.handleC2CMessageData(&msg); err != nil {
			logger.WarnCF("qq", "Failed to handle webhook C2C message", map[string]any{"error": err.Error()})
		}
	case dto.EventInteractionCreate:
		var interaction dto.WSInteractionData
		if err := json.Unmarshal(data, &interaction); err != nil {
			logger.WarnCF("qq", "Failed to parse webhook interaction", map[string]any{"error": err.Error()})
			return
		}
		if err := c.handleInteractionData(&interaction); err != nil {
			logger.WarnCF("qq", "Failed to handle webhook interaction", map[string]any{"error": err.Error()})
		}
	case dto.EventC2CFriendAdd, dto.EventC2CFriendDel:
		var friend dto.WSC2CFriendData
		if err := json.Unmarshal(data, &friend); err != nil {
			logger.WarnCF("qq", "Failed to parse webhook friend event", map[string]any{"error": err.Error()})
			return
		}
		if err := c.handleC2CFriendData(string(eventType), &friend); err != nil {
			logger.WarnCF("qq", "Failed to handle webhook friend event", map[string]any{"error": err.Error()})
		}
	default:
		if isQQLifecycleEvent(eventType) {
			var lifecycle qqLifecycleEvent
			if err := json.Unmarshal(data, &lifecycle); err != nil {
				logger.WarnCF("qq", "Failed to parse webhook lifecycle event", map[string]any{"error": err.Error()})
				return
			}
			c.handleLifecycleEvent(eventType, &lifecycle)
		}
	}
}

func isQQLifecycleEvent(eventType dto.EventType) bool {
	switch eventType {
	case eventGroupAddRobot, eventGroupDelRobot, eventGroupMemberAdd,
		eventGroupMemberRemove, eventGroupJoinRequest, eventC2CMsgReceive, eventC2CMsgReject,
		eventGroupMsgReceive, eventGroupMsgReject:
		return true
	default:
		return false
	}
}
