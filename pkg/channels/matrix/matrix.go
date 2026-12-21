// Package matrix implements a Matrix Client-Server API channel.
//
// The unencrypted CS API supports login, sync, room join, message send/edit,
// typing, reactions, threads and media upload/download. With the goolm build
// tag, e2ee_mode=optional/required enables Olm/Megolm for encrypted rooms;
// text, notice and media events are encrypted with the room session, and the
// crypto store is persisted separately.
package matrix

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	componentName = "matrix"

	// threadSuffix keeps a Matrix thread in its own PicoClaw session while the
	// room ID stays intact. Room IDs themselves never contain this marker in
	// practice, so the first occurrence is an unambiguous split point.
	threadSuffix = ":thread:"

	defaultMaxAttachmentBytes int64 = 50 << 20
	defaultAPITimeout               = 30 * time.Second
)

// matrixE2EE is the optional encryption backend. It is implemented only in
// builds with the goolm tag; other builds return a clear unavailable error.
type matrixE2EE interface {
	// Decrypt decrypts one m.room.encrypted event. ok=false means the event
	// could not be decrypted and must be skipped.
	Decrypt(ctx context.Context, roomID string, event matrixEvent) (matrixEvent, bool)
	// IsEncrypted reports whether the room has m.room.encryption state.
	IsEncrypted(ctx context.Context, roomID string) (bool, error)
	// Encrypt encrypts a room message when the room is encrypted. encrypted is
	// false for unencrypted rooms and the caller sends the plaintext content.
	Encrypt(ctx context.Context, roomID string, content any) (any, bool, error)
	Close() error
}

// MatrixChannel implements channels.Channel for a Matrix homeserver.
type MatrixChannel struct {
	*channels.BaseChannel

	bc *config.Channel
	// cfg is the decoded channel settings. It is read-only after construction
	// except for the access token learned during password login.
	cfg *config.MatrixSettings

	homeserver     string
	userID         string
	accessToken    string
	deviceID       string
	workspace      string
	httpClient     *http.Client
	syncHTTPClient *http.Client
	syncStorePath  string

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	e2ee matrixE2EE

	mu          sync.RWMutex
	since       string
	directRooms map[string]bool
	joinedCount map[string]int
	sentEvents  map[string]struct{}

	txnCounter uint64
}

var (
	_ channels.Channel            = (*MatrixChannel)(nil)
	_ channels.MessageEditor      = (*MatrixChannel)(nil)
	_ channels.TypingCapable      = (*MatrixChannel)(nil)
	_ channels.ReactionCapable    = (*MatrixChannel)(nil)
	_ channels.StreamingCapable   = (*MatrixChannel)(nil)
	_ channels.PlaceholderCapable = (*MatrixChannel)(nil)
	_ channels.CapabilityProvider = (*MatrixChannel)(nil)
)

// NewMatrixChannel creates a Matrix channel from decoded config.
func NewMatrixChannel(
	bc *config.Channel,
	cfg *config.MatrixSettings,
	messageBus *bus.MessageBus,
	workspace ...string,
) (*MatrixChannel, error) {
	if cfg == nil {
		return nil, fmt.Errorf("matrix: settings are required")
	}
	homeserver := strings.TrimRight(strings.TrimSpace(cfg.Homeserver), "/")
	if homeserver == "" {
		return nil, fmt.Errorf("matrix: homeserver is required")
	}
	if strings.TrimSpace(cfg.UserID) == "" {
		return nil, fmt.Errorf("matrix: user_id is required")
	}
	if cfg.AccessToken.String() == "" && cfg.Password.String() == "" {
		return nil, fmt.Errorf("matrix: access_token or password is required")
	}

	base := channels.NewBaseChannel(
		config.ChannelMatrix,
		cfg,
		messageBus,
		bc.AllowFrom,
		channels.WithMaxMessageLength(30000),
		channels.WithGroupTrigger(bc.GroupTrigger),
		channels.WithReasoningChannelID(bc.ReasoningChannelID),
	)

	ch := &MatrixChannel{
		BaseChannel:    base,
		bc:             bc,
		cfg:            cfg,
		homeserver:     homeserver,
		userID:         strings.TrimSpace(cfg.UserID),
		accessToken:    strings.TrimSpace(cfg.AccessToken.String()),
		deviceID:       strings.TrimSpace(cfg.DeviceID),
		httpClient:     &http.Client{Timeout: defaultAPITimeout},
		syncHTTPClient: &http.Client{Timeout: 0},
		syncStorePath:  resolveSyncStorePath(cfg),
		directRooms:    map[string]bool{},
		joinedCount:    map[string]int{},
		sentEvents:     map[string]struct{}{},
	}
	if len(workspace) > 0 {
		ch.workspace = strings.TrimSpace(workspace[0])
	}
	base.SetOwner(ch)
	return ch, nil
}

// Start logs in (if needed) and begins the sync loop.
func (c *MatrixChannel) Start(ctx context.Context) error {
	mode := strings.ToLower(strings.TrimSpace(c.cfg.E2EEMode))
	switch mode {
	case "", "off", "optional", "required":
	default:
		return fmt.Errorf("matrix: invalid e2ee_mode %q (want off|optional|required)", mode)
	}

	if c.IsRunning() {
		if mode == "required" && c.e2ee == nil {
			return fmt.Errorf("matrix: e2ee_mode=required is not available in this build or failed to start")
		}
		return nil
	}

	if err := c.ensureLoggedIn(ctx); err != nil {
		return err
	}
	if c.userID == "" {
		return fmt.Errorf("matrix: login did not return a user_id")
	}

	c.ctx, c.cancel = context.WithCancel(ctx)
	if mode != "" && mode != "off" {
		if err := c.startE2EE(c.ctx, mode); err != nil {
			if mode == "required" {
				c.cancel()
				c.cancel = nil
				return fmt.Errorf("matrix: e2ee_mode=required failed: %w", err)
			}
			logger.WarnCF(componentName, "Matrix E2EE unavailable; continuing with plaintext rooms", map[string]any{
				"e2ee_mode": mode,
				"error":     err.Error(),
			})
		}
	}
	c.loadSince()
	c.SetRunning(true)
	// In E2EE mode the mautrix crypto client owns the sync loop; running the
	// plaintext loop as well would advance the same device's to-device cursor
	// and can drop room keys.
	if c.e2ee == nil {
		c.wg.Add(1)
		go c.syncLoop(c.ctx)
	}

	logger.InfoCF(componentName, "Matrix channel started", map[string]any{
		"homeserver": c.homeserver,
		"user_id":    c.userID,
		"e2ee":       c.e2ee != nil,
	})
	return nil
}

// Stop terminates the sync loop.
func (c *MatrixChannel) Stop(ctx context.Context) error {
	c.SetRunning(false)
	if c.cancel != nil {
		c.cancel()
	}
	if c.e2ee != nil {
		_ = c.e2ee.Close()
		c.e2ee = nil
	}
	c.wg.Wait()
	c.cancel = nil
	logger.InfoC(componentName, "Matrix channel stopped")
	return nil
}

// Send sends a plain text (with optional HTML) message to a room or thread.
func (c *MatrixChannel) Send(ctx context.Context, msg bus.OutboundMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	roomID, threadRoot := splitChatID(msg.ChatID)
	if roomID == "" {
		return nil, fmt.Errorf("matrix: chat id is empty: %w", channels.ErrSendFailed)
	}
	if strings.TrimSpace(msg.Content) == "" {
		return nil, nil
	}

	content := c.formatMessageContent(msg.Content)
	if threadRoot != "" {
		relates := map[string]any{
			"rel_type": "m.thread",
			"event_id": threadRoot,
		}
		if msg.ReplyToMessageID != "" {
			relates["m.in_reply_to"] = map[string]string{"event_id": msg.ReplyToMessageID}
		}
		content["m.relates_to"] = relates
	} else if msg.ReplyToMessageID != "" {
		content["m.relates_to"] = map[string]any{
			"m.in_reply_to": map[string]string{"event_id": msg.ReplyToMessageID},
		}
	}

	eventID, err := c.sendRoomEvent(ctx, roomID, "m.room.message", content)
	if err != nil {
		return nil, err
	}
	c.recordSentEvent(eventID)
	return []string{eventID}, nil
}

// SendMedia uploads and sends media parts.
func (c *MatrixChannel) SendMedia(ctx context.Context, msg bus.OutboundMediaMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	roomID, threadRoot := splitChatID(msg.ChatID)
	if roomID == "" {
		return nil, fmt.Errorf("matrix: chat id is empty: %w", channels.ErrSendFailed)
	}
	store := c.GetMediaStore()
	if store == nil {
		return nil, fmt.Errorf("matrix: no media store available: %w", channels.ErrSendFailed)
	}

	var eventIDs []string
	for _, part := range msg.Parts {
		localPath, err := store.Resolve(part.Ref)
		if err != nil {
			logger.ErrorCF(componentName, "Failed to resolve media ref", map[string]any{
				"ref":   part.Ref,
				"error": err.Error(),
			})
			continue
		}
		eventID, err := c.sendMediaPart(ctx, roomID, threadRoot, localPath, part)
		if err != nil {
			logger.ErrorCF(componentName, "Failed to send media part", map[string]any{
				"ref":   part.Ref,
				"error": err.Error(),
			})
			continue
		}
		if eventID != "" {
			eventIDs = append(eventIDs, eventID)
			c.recordSentEvent(eventID)
		}
	}
	if len(eventIDs) == 0 {
		return nil, fmt.Errorf("matrix: no media parts were sent: %w", channels.ErrSendFailed)
	}
	return eventIDs, nil
}

// EditMessage replaces an existing event using m.replace.
func (c *MatrixChannel) EditMessage(ctx context.Context, chatID string, messageID string, content string) error {
	roomID, _ := splitChatID(chatID)
	if roomID == "" || messageID == "" {
		return fmt.Errorf("matrix: chat id or message id is empty: %w", channels.ErrSendFailed)
	}

	newContent := c.formatMessageContent(content)
	body := map[string]any{
		"msgtype":       "m.text",
		"body":          content,
		"m.new_content": newContent,
		"m.relates_to": map[string]string{
			"rel_type": "m.replace",
			"event_id": messageID,
		},
	}
	_, err := c.sendRoomEvent(ctx, roomID, "m.room.message", body)
	return err
}

// SendPlaceholder implements channels.PlaceholderCapable.
func (c *MatrixChannel) SendPlaceholder(ctx context.Context, chatID string) (string, error) {
	if c.bc == nil || !c.bc.Placeholder.Enabled {
		return "", nil
	}
	text := c.bc.Placeholder.GetRandomText()
	roomID, threadRoot := splitChatID(chatID)
	eventID, err := c.sendTextEvent(ctx, roomID, threadRoot, "", text)
	if err != nil {
		return "", err
	}
	return eventID, nil
}

// StartTyping implements channels.TypingCapable.
func (c *MatrixChannel) StartTyping(ctx context.Context, chatID string) (func(), error) {
	roomID, _ := splitChatID(chatID)
	if roomID == "" || c.userID == "" {
		return func() {}, nil
	}
	if err := c.setTyping(ctx, roomID, true); err != nil {
		return func() {}, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			stopCtx := context.Background()
			if c.ctx != nil {
				stopCtx = c.ctx
			}
			if err := c.setTyping(stopCtx, roomID, false); err != nil {
				logger.DebugCF(componentName, "Failed to stop typing", map[string]any{
					"room_id": roomID,
					"error":   err.Error(),
				})
			}
		})
	}, nil
}

// ReactToMessage implements channels.ReactionCapable with a 👀 annotation.
func (c *MatrixChannel) ReactToMessage(ctx context.Context, chatID, messageID string) (func(), error) {
	roomID, _ := splitChatID(chatID)
	if roomID == "" || messageID == "" {
		return func() {}, nil
	}
	eventID, err := c.sendReaction(ctx, roomID, messageID, "👀")
	if err != nil {
		return func() {}, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			undoCtx := context.Background()
			if c.ctx != nil {
				undoCtx = c.ctx
			}
			if err := c.redactEvent(undoCtx, roomID, eventID, "reaction removed"); err != nil {
				logger.DebugCF(componentName, "Failed to remove reaction", map[string]any{
					"room_id":  roomID,
					"event_id": eventID,
					"error":    err.Error(),
				})
			}
		})
	}, nil
}

// Capabilities implements channels.CapabilityProvider.
func (c *MatrixChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityMedia:       true,
		channels.CapabilityFile:        true,
		channels.CapabilityImage:       true,
		channels.CapabilityVoice:       true,
		channels.CapabilityMessageEdit: true,
		channels.CapabilityStreaming:   true,
		channels.CapabilityTyping:      true,
		channels.CapabilityReaction:    true,
		channels.CapabilityThread:      true,
		channels.CapabilityPlaceholder: true,
	}
}

func (c *MatrixChannel) nextTxnID() string {
	n := atomic.AddUint64(&c.txnCounter, 1)
	return fmt.Sprintf("picoclaw-%d-%d", n, nowUnixNano())
}

func splitChatID(chatID string) (roomID, threadRoot string) {
	chatID = strings.TrimSpace(chatID)
	if idx := strings.Index(chatID, threadSuffix); idx > 0 {
		return chatID[:idx], chatID[idx+len(threadSuffix):]
	}
	return chatID, ""
}

func (c *MatrixChannel) recordSentEvent(eventID string) {
	if eventID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.sentEvents) >= 2048 {
		// Bound the cache. These IDs are only used as a fast path for
		// trigger_on_reply=bot-only; dropping the whole cache is fine because
		// the fallback fetches the event sender from the homeserver.
		c.sentEvents = map[string]struct{}{}
	}
	c.sentEvents[eventID] = struct{}{}
}

func (c *MatrixChannel) wasSentByBot(eventID string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.sentEvents[eventID]
	return ok
}

func (c *MatrixChannel) getSince() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.since
}

func (c *MatrixChannel) setSince(since string) {
	c.mu.Lock()
	c.since = since
	c.mu.Unlock()
}

func (c *MatrixChannel) markDirectRoom(roomID string) {
	c.mu.Lock()
	c.directRooms[roomID] = true
	c.mu.Unlock()
}

func (c *MatrixChannel) knownDirectRoom(roomID string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.directRooms[roomID]
}

func (c *MatrixChannel) cacheJoinedCount(roomID string, count int) {
	c.mu.Lock()
	c.joinedCount[roomID] = count
	c.mu.Unlock()
}

func (c *MatrixChannel) cachedJoinedCount(roomID string) (int, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	count, ok := c.joinedCount[roomID]
	return count, ok
}
