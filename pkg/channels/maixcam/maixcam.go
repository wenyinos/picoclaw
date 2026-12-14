package maixcam

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	maixCamAuthTimeout   = 10 * time.Second
	maixCamWriteTimeout  = 10 * time.Second
	maixCamChallengeSize = 32
	maixCamAuthType      = "auth"
	maixCamAuthChallenge = "auth_challenge"
	maixCamAuthOK        = "auth_ok"
)

type MaixCamChannel struct {
	*channels.BaseChannel
	config     *config.MaixCamSettings
	listener   net.Listener
	ctx        context.Context
	cancel     context.CancelFunc
	clients    map[net.Conn]string // authenticated conn -> device ID
	clientsMux sync.RWMutex
	sendMu     sync.Mutex
	devices    map[string]string // device ID -> pre-shared secret
}

type MaixCamMessage struct {
	Type      string         `json:"type"`
	Tips      string         `json:"tips"`
	Timestamp float64        `json:"timestamp"`
	Data      map[string]any `json:"data"`
	DeviceID  string         `json:"device_id,omitempty"`
	MAC       string         `json:"mac,omitempty"`
}

type maixCamAuthChallengeMessage struct {
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
}

type maixCamAuthOKMessage struct {
	Type     string `json:"type"`
	DeviceID string `json:"device_id"`
}

func NewMaixCamChannel(
	bc *config.Channel,
	cfg *config.MaixCamSettings,
	bus *bus.MessageBus,
) (*MaixCamChannel, error) {
	if cfg == nil {
		return nil, fmt.Errorf("maixcam settings are required")
	}
	devices := make(map[string]string, len(cfg.Devices))
	for _, device := range cfg.Devices {
		id := strings.TrimSpace(device.DeviceID)
		if id == "" {
			return nil, fmt.Errorf("maixcam device_id is required")
		}
		if _, exists := devices[id]; exists {
			return nil, fmt.Errorf("duplicate maixcam device_id %q", id)
		}
		secret := device.Secret.String()
		if secret == "" {
			return nil, fmt.Errorf("maixcam device %q secret is required", id)
		}
		devices[id] = secret
	}

	base := channels.NewBaseChannel(
		"maixcam",
		cfg,
		bus,
		bc.AllowFrom,
		channels.WithReasoningChannelID(bc.ReasoningChannelID),
	)

	return &MaixCamChannel{
		BaseChannel: base,
		config:      cfg,
		clients:     make(map[net.Conn]string),
		devices:     devices,
	}, nil
}

func (c *MaixCamChannel) Start(ctx context.Context) error {
	logger.InfoC("maixcam", "Starting MaixCam channel server")

	c.ctx, c.cancel = context.WithCancel(ctx)

	addr := fmt.Sprintf("%s:%d", c.config.Host, c.config.Port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		c.cancel()
		return fmt.Errorf("failed to listen on %s: %w", addr, err)
	}

	c.listener = listener
	c.SetRunning(true)

	if len(c.devices) == 0 {
		logger.WarnC("maixcam", "No MaixCam devices configured; all connections will be rejected")
	}

	logger.InfoCF("maixcam", "MaixCam server listening", map[string]any{
		"host":    c.config.Host,
		"port":    c.config.Port,
		"devices": len(c.devices),
	})

	go c.acceptConnections()

	return nil
}

func (c *MaixCamChannel) acceptConnections() {
	logger.DebugC("maixcam", "Starting connection acceptor")

	for {
		select {
		case <-c.ctx.Done():
			logger.InfoC("maixcam", "Stopping connection acceptor")
			return
		default:
			conn, err := c.listener.Accept()
			if err != nil {
				if c.IsRunning() {
					logger.ErrorCF("maixcam", "Failed to accept connection", map[string]any{
						"error": err.Error(),
					})
				}
				return
			}

			logger.InfoCF("maixcam", "New connection from MaixCam device", map[string]any{
				"remote_addr": conn.RemoteAddr().String(),
			})

			go c.handleConnection(conn)
		}
	}
}

func (c *MaixCamChannel) handleConnection(conn net.Conn) {
	logger.DebugC("maixcam", "Handling MaixCam connection")

	defer func() {
		conn.Close()
		c.clientsMux.Lock()
		delete(c.clients, conn)
		c.clientsMux.Unlock()
		logger.DebugC("maixcam", "Connection closed")
	}()

	decoder := json.NewDecoder(conn)
	deviceID, ok := c.authenticateConnection(conn, decoder)
	if !ok {
		return
	}
	if !c.registerClient(conn, deviceID) {
		return
	}
	logger.InfoCF("maixcam", "MaixCam device authenticated", map[string]any{
		"device_id":   deviceID,
		"remote_addr": conn.RemoteAddr().String(),
	})
	c.sendMu.Lock()
	_ = conn.SetWriteDeadline(time.Now().Add(maixCamWriteTimeout))
	writeErr := json.NewEncoder(conn).Encode(maixCamAuthOKMessage{
		Type:     maixCamAuthOK,
		DeviceID: deviceID,
	})
	c.sendMu.Unlock()
	if writeErr != nil {
		logger.WarnCF("maixcam", "Failed to send auth acknowledgement", map[string]any{
			"device_id": deviceID,
			"error":     writeErr.Error(),
		})
		return
	}

	_ = conn.SetReadDeadline(time.Time{})
	_ = conn.SetWriteDeadline(time.Time{})

	for {
		select {
		case <-c.ctx.Done():
			return
		default:
			var msg MaixCamMessage
			if err := decoder.Decode(&msg); err != nil {
				if err.Error() != "EOF" {
					logger.ErrorCF("maixcam", "Failed to decode message", map[string]any{
						"device_id": deviceID,
						"error":     err.Error(),
					})
				}
				return
			}

			c.processMessage(msg, conn, deviceID)
		}
	}
}

// authenticateConnection performs the HMAC challenge handshake. The server
// generates a fresh random challenge, then verifies the device's HMAC-SHA256
// proof against its configured pre-shared secret. Any failure closes the
// connection before it is registered in clients.
func (c *MaixCamChannel) authenticateConnection(conn net.Conn, decoder *json.Decoder) (string, bool) {
	challengeBytes := make([]byte, maixCamChallengeSize)
	if _, err := rand.Read(challengeBytes); err != nil {
		logger.ErrorCF("maixcam", "Failed to generate auth challenge", map[string]any{
			"error": err.Error(),
		})
		return "", false
	}
	challenge := hex.EncodeToString(challengeBytes)
	c.sendMu.Lock()
	_ = conn.SetWriteDeadline(time.Now().Add(maixCamAuthTimeout))
	writeErr := json.NewEncoder(conn).Encode(maixCamAuthChallengeMessage{
		Type:      maixCamAuthChallenge,
		Challenge: challenge,
	})
	c.sendMu.Unlock()
	if writeErr != nil {
		logger.WarnCF("maixcam", "Failed to send auth challenge", map[string]any{
			"remote_addr": conn.RemoteAddr().String(),
			"error":       writeErr.Error(),
		})
		return "", false
	}

	_ = conn.SetReadDeadline(time.Now().Add(maixCamAuthTimeout))
	var msg MaixCamMessage
	if err := decoder.Decode(&msg); err != nil {
		logger.WarnCF("maixcam", "Failed to read auth response", map[string]any{
			"remote_addr": conn.RemoteAddr().String(),
			"error":       err.Error(),
		})
		return "", false
	}
	if msg.Type != maixCamAuthType {
		logger.WarnCF("maixcam", "Rejected unauthenticated MaixCam connection", map[string]any{
			"remote_addr": conn.RemoteAddr().String(),
			"type":        msg.Type,
		})
		return "", false
	}
	deviceID := strings.TrimSpace(msg.DeviceID)
	secret, exists := c.devices[deviceID]
	if !exists || secret == "" {
		logger.WarnCF("maixcam", "Rejected unknown MaixCam device", map[string]any{
			"device_id": deviceID,
		})
		return "", false
	}
	provided, err := hex.DecodeString(strings.TrimSpace(msg.MAC))
	if err != nil {
		logger.WarnCF("maixcam", "Rejected malformed MaixCam auth proof", map[string]any{
			"device_id": deviceID,
		})
		return "", false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(challenge))
	expected := mac.Sum(nil)
	if subtle.ConstantTimeCompare(provided, expected) != 1 {
		logger.WarnCF("maixcam", "Rejected MaixCam device with invalid auth proof", map[string]any{
			"device_id": deviceID,
		})
		return "", false
	}
	if !c.IsAllowedSender(maixCamSenderInfo(deviceID)) {
		logger.WarnCF("maixcam", "Rejected MaixCam device not in allow_from", map[string]any{
			"device_id": deviceID,
		})
		return "", false
	}

	return deviceID, true
}

// registerClient atomically rejects duplicate connections for the same device
// ID: the first authenticated connection stays active and the newcomer closes.
func (c *MaixCamChannel) registerClient(conn net.Conn, deviceID string) bool {
	c.clientsMux.Lock()
	defer c.clientsMux.Unlock()
	for _, existing := range c.clients {
		if existing == deviceID {
			logger.WarnCF("maixcam", "Rejected duplicate MaixCam device connection", map[string]any{
				"device_id": deviceID,
			})
			return false
		}
	}
	c.clients[conn] = deviceID
	return true
}

func maixCamSenderInfo(deviceID string) bus.SenderInfo {
	return bus.SenderInfo{
		Platform:    "maixcam",
		PlatformID:  deviceID,
		CanonicalID: identity.BuildCanonicalID("maixcam", deviceID),
	}
}

func (c *MaixCamChannel) processMessage(msg MaixCamMessage, conn net.Conn, deviceID string) {
	switch msg.Type {
	case "person_detected":
		c.handlePersonDetection(msg, deviceID)
	case "heartbeat":
		logger.DebugC("maixcam", "Received heartbeat")
	case "status":
		c.handleStatusUpdate(msg)
	case maixCamAuthType:
		logger.WarnCF("maixcam", "Ignoring repeated auth message on authenticated connection", map[string]any{
			"device_id": deviceID,
		})
	default:
		logger.WarnCF("maixcam", "Unknown message type", map[string]any{
			"type": msg.Type,
		})
	}
}

func (c *MaixCamChannel) handlePersonDetection(msg MaixCamMessage, deviceID string) {
	logger.InfoCF("maixcam", "", map[string]any{
		"device_id": deviceID,
		"timestamp": msg.Timestamp,
		"data":      msg.Data,
	})

	senderID := deviceID
	chatID := deviceID

	classInfo, ok := msg.Data["class_name"].(string)
	if !ok {
		classInfo = "person"
	}

	score, _ := msg.Data["score"].(float64)
	x, _ := msg.Data["x"].(float64)
	y, _ := msg.Data["y"].(float64)
	w, _ := msg.Data["w"].(float64)
	h, _ := msg.Data["h"].(float64)

	content := fmt.Sprintf("📷 Person detected!\nClass: %s\nConfidence: %.2f%%\nPosition: (%.0f, %.0f)\nSize: %.0fx%.0f",
		classInfo, score*100, x, y, w, h)

	metadata := map[string]string{
		"device_id": deviceID,
		"timestamp": fmt.Sprintf("%.0f", msg.Timestamp),
		"class_id":  fmt.Sprintf("%.0f", msg.Data["class_id"]),
		"score":     fmt.Sprintf("%.2f", score),
		"x":         fmt.Sprintf("%.0f", x),
		"y":         fmt.Sprintf("%.0f", y),
		"w":         fmt.Sprintf("%.0f", w),
		"h":         fmt.Sprintf("%.0f", h),
	}

	sender := maixCamSenderInfo(deviceID)
	if !c.IsAllowedSender(sender) {
		return
	}

	inboundCtx := bus.InboundContext{
		Channel:  "maixcam",
		ChatID:   chatID,
		ChatType: "channel",
		SenderID: senderID,
		Raw:      metadata,
	}

	c.HandleInboundContext(c.ctx, chatID, content, nil, inboundCtx, sender)
}

func (c *MaixCamChannel) handleStatusUpdate(msg MaixCamMessage) {
	logger.InfoCF("maixcam", "Status update from MaixCam", map[string]any{
		"status": msg.Data,
	})
}

func (c *MaixCamChannel) Stop(ctx context.Context) error {
	logger.InfoC("maixcam", "Stopping MaixCam channel")
	c.SetRunning(false)

	// Cancel context first to signal goroutines to exit
	if c.cancel != nil {
		c.cancel()
	}

	if c.listener != nil {
		c.listener.Close()
	}

	c.clientsMux.Lock()
	defer c.clientsMux.Unlock()

	for conn := range c.clients {
		conn.Close()
	}
	c.clients = make(map[net.Conn]string)

	logger.InfoC("maixcam", "MaixCam channel stopped")
	return nil
}

func (c *MaixCamChannel) Send(ctx context.Context, msg bus.OutboundMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}

	// Check ctx before entering write path
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	targetID := strings.TrimSpace(msg.ChatID)
	if targetID == "" {
		return nil, fmt.Errorf("maixcam send: empty target device id")
	}

	c.clientsMux.RLock()
	var target net.Conn
	matches := 0
	for conn, deviceID := range c.clients {
		if deviceID == targetID {
			target = conn
			matches++
		}
	}
	connected := len(c.clients)
	c.clientsMux.RUnlock()

	if matches == 0 {
		if connected == 0 {
			logger.WarnC("maixcam", "No MaixCam devices connected")
			return nil, fmt.Errorf("no connected MaixCam devices")
		}
		return nil, fmt.Errorf("maixcam device %q is not connected", targetID)
	}
	if matches > 1 || target == nil {
		return nil, fmt.Errorf("maixcam device %q has multiple active connections", targetID)
	}

	response := map[string]any{
		"type":      "command",
		"timestamp": float64(0),
		"message":   msg.Content,
		"chat_id":   msg.ChatID,
		"device_id": targetID,
	}

	data, err := json.Marshal(response)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal response: %w", err)
	}

	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	_ = target.SetWriteDeadline(time.Now().Add(maixCamWriteTimeout))
	_, err = target.Write(data)
	_ = target.SetWriteDeadline(time.Time{})
	if err != nil {
		logger.ErrorCF("maixcam", "Failed to send to client", map[string]any{
			"device_id":   targetID,
			"remote_addr": target.RemoteAddr().String(),
			"error":       err.Error(),
		})
		return nil, fmt.Errorf("maixcam send to %q: %w: %v", targetID, channels.ErrTemporary, err)
	}
	return nil, nil
}
