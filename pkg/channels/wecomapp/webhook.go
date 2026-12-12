package wecomapp

import (
	"crypto/subtle"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	defaultWebhookPath  = "/webhook/wecom-app"
	wecomWebhookMaxBody = 1 << 20 // 1 MiB
)

// wecomAppXMLMessage is the decrypted callback payload. WeCom sends the same
// shape for every message type; unused fields stay empty.
type wecomAppXMLMessage struct {
	XMLName      xml.Name `xml:"xml"`
	ToUserName   string   `xml:"ToUserName"`
	FromUserName string   `xml:"FromUserName"`
	CreateTime   int64    `xml:"CreateTime"`
	MsgType      string   `xml:"MsgType"`
	Content      string   `xml:"Content"`
	MsgID        string   `xml:"MsgId"`
	MediaID      string   `xml:"MediaId"`
	Format       string   `xml:"Format"`
	PicURL       string   `xml:"PicUrl"`
	Recognition  string   `xml:"Recognition"`
	Event        string   `xml:"Event"`
	EventKey     string   `xml:"EventKey"`
	AgentID      string   `xml:"AgentID"`
}

// wecomAppEncryptedEnvelope is the outer encrypted callback body.
type wecomAppEncryptedEnvelope struct {
	XMLName    xml.Name `xml:"xml"`
	ToUserName string   `xml:"ToUserName"`
	Encrypt    string   `xml:"Encrypt"`
	AgentID    string   `xml:"AgentID"`
}

// WebhookPath returns the configured callback path.
func (c *WeComAppChannel) WebhookPath() string {
	if c != nil && c.config != nil && strings.TrimSpace(c.config.WebhookPath) != "" {
		return c.config.WebhookPath
	}
	return defaultWebhookPath
}

// ServeHTTP implements http.Handler. GET performs the URL verification handshake
// and POST receives encrypted message callbacks.
func (c *WeComAppChannel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		c.handleVerification(w, r)
	case http.MethodPost:
		c.handleCallback(w, r)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (c *WeComAppChannel) handleVerification(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	signature := query.Get("msg_signature")
	timestamp := query.Get("timestamp")
	nonce := query.Get("nonce")
	echostr := query.Get("echostr")

	if echostr == "" {
		http.Error(w, "Missing echostr", http.StatusBadRequest)
		return
	}
	if !c.validSignature(signature, timestamp, nonce, echostr) {
		logger.WarnC("wecom_app", "Rejected callback verification with invalid signature")
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	key, err := decodeEncodingAESKey(c.config.EncodingAESKey.String())
	if err != nil {
		logger.ErrorCF("wecom_app", "Invalid EncodingAESKey", map[string]any{"error": err.Error()})
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}
	plaintext, corpID, err := decryptWeComMessage(key, echostr)
	if err != nil {
		logger.WarnCF("wecom_app", "Failed to decrypt echostr", map[string]any{"error": err.Error()})
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	if corpID != c.config.CorpID {
		logger.WarnCF("wecom_app", "Rejected callback with mismatched corp_id", map[string]any{"corp_id": corpID})
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(plaintext)
}

func (c *WeComAppChannel) handleCallback(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, wecomWebhookMaxBody)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	var envelope wecomAppEncryptedEnvelope
	if err := xml.Unmarshal(body, &envelope); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	// Plaintext callback mode: no Encrypt node. Parse and acknowledge directly.
	if strings.TrimSpace(envelope.Encrypt) == "" {
		var msg wecomAppXMLMessage
		if err := xml.Unmarshal(body, &msg); err != nil {
			http.Error(w, "Bad request", http.StatusBadRequest)
			return
		}
		c.acknowledge(w)
		go c.handleInbound(msg)
		return
	}

	query := r.URL.Query()
	signature := query.Get("msg_signature")
	timestamp := query.Get("timestamp")
	nonce := query.Get("nonce")
	if !c.validSignature(signature, timestamp, nonce, envelope.Encrypt) {
		logger.WarnC("wecom_app", "Rejected callback with invalid signature")
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	key, err := decodeEncodingAESKey(c.config.EncodingAESKey.String())
	if err != nil {
		logger.ErrorCF("wecom_app", "Invalid EncodingAESKey", map[string]any{"error": err.Error()})
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}
	plaintext, corpID, err := decryptWeComMessage(key, envelope.Encrypt)
	if err != nil {
		logger.WarnCF("wecom_app", "Failed to decrypt callback", map[string]any{"error": err.Error()})
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	if corpID != c.config.CorpID {
		logger.WarnCF("wecom_app", "Rejected callback with mismatched corp_id", map[string]any{"corp_id": corpID})
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	var msg wecomAppXMLMessage
	if err := xml.Unmarshal(plaintext, &msg); err != nil {
		logger.WarnCF("wecom_app", "Failed to parse decrypted callback", map[string]any{"error": err.Error()})
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	c.acknowledge(w)
	go c.handleInbound(msg)
}

func (c *WeComAppChannel) acknowledge(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("success"))
}

func (c *WeComAppChannel) validSignature(signature, timestamp, nonce, encrypt string) bool {
	if signature == "" || timestamp == "" || nonce == "" {
		return false
	}
	expected := computeWeComSignature(c.config.Token.String(), timestamp, nonce, encrypt)
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(signature)), []byte(expected)) == 1
}

// handleInbound normalizes an application callback into the shared inbound bus
// contract. WeCom applications have no group concept, so every conversation is
// direct and keyed by the sender.
func (c *WeComAppChannel) handleInbound(msg wecomAppXMLMessage) {
	msgType := strings.ToLower(strings.TrimSpace(msg.MsgType))
	if msgType == "" || msgType == "event" {
		return
	}

	senderID := strings.TrimSpace(msg.FromUserName)
	if senderID == "" {
		logger.WarnC("wecom_app", "Ignoring callback without FromUserName")
		return
	}
	chatID := senderID
	messageID := strings.TrimSpace(msg.MsgID)
	if messageID == "" {
		messageID = fmt.Sprintf("%s-%d", senderID, msg.CreateTime)
	}
	scope := channels.BuildMediaScope(c.Name(), chatID, messageID)

	var (
		content   string
		mediaRefs []string
	)
	collectMedia := func(mediaID string) {
		if strings.TrimSpace(mediaID) == "" {
			return
		}
		ref, err := c.storeInboundMedia(c.ctx, scope, messageID, mediaID, msgType)
		if err != nil {
			logger.WarnCF("wecom_app", "Failed to download inbound media", map[string]any{
				"message_id": messageID,
				"media_id":   mediaID,
				"error":      err.Error(),
			})
			return
		}
		mediaRefs = append(mediaRefs, ref)
	}

	switch msgType {
	case "text":
		content = strings.TrimSpace(msg.Content)
	case "image":
		content = "[image]"
		collectMedia(msg.MediaID)
	case "voice":
		content = strings.TrimSpace(msg.Recognition)
		if content == "" {
			content = "[voice]"
		}
		collectMedia(msg.MediaID)
	case "video":
		content = "[video]"
		collectMedia(msg.MediaID)
	case "file":
		content = "[file]"
		collectMedia(msg.MediaID)
	default:
		logger.DebugCF("wecom_app", "Ignoring unsupported callback type", map[string]any{"msg_type": msgType})
		return
	}

	if content == "" && len(mediaRefs) == 0 {
		return
	}

	if c.config.SendThinkingMessage {
		if err := c.sendTextChunk(c.ctx, chatID, thinkingMessage); err != nil {
			logger.WarnCF("wecom_app", "Failed to send thinking placeholder", map[string]any{
				"chat_id": chatID,
				"error":   err.Error(),
			})
		}
	}

	inboundCtx := bus.InboundContext{
		Channel:   c.Name(),
		ChatID:    chatID,
		ChatType:  "direct",
		SenderID:  senderID,
		MessageID: messageID,
		Raw: map[string]string{
			"msg_type":    msgType,
			"msg_id":      msg.MsgID,
			"agent_id":    msg.AgentID,
			"create_time": fmt.Sprintf("%d", msg.CreateTime),
		},
	}
	if msg.Format != "" {
		inboundCtx.Raw["format"] = msg.Format
	}

	if err := c.HandleInboundContext(
		c.ctx,
		chatID,
		content,
		mediaRefs,
		inboundCtx,
		c.newSenderInfo(senderID),
	); err != nil {
		logger.ErrorCF("wecom_app", "Failed to publish inbound message", map[string]any{
			"chat_id": chatID,
			"error":   err.Error(),
		})
	}
}
