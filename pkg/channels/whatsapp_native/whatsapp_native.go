//go:build whatsapp_native

// PicoClaw - Ultra-lightweight personal AI agent
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

package whatsapp

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	sqliteDriver   = "sqlite"
	whatsappDBName = "store.db"

	reconnectInitial    = 5 * time.Second
	reconnectMax        = 5 * time.Minute
	reconnectMultiplier = 2.0

	whatsappStreamEditInterval = 1500 * time.Millisecond
	whatsappTypingInterval     = 8 * time.Second
	whatsappMediaMaxBytes      = 100 << 20
	whatsappMediaTimeout       = 30 * time.Second
)

// WhatsAppNativeChannel implements the WhatsApp channel using whatsmeow (in-process, no external bridge).
type WhatsAppNativeChannel struct {
	*channels.BaseChannel
	config       *config.WhatsAppSettings
	storePath    string
	client       *whatsmeow.Client
	container    *sqlstore.Container
	mu           sync.Mutex
	runCtx       context.Context
	runCancel    context.CancelFunc
	reconnectMu  sync.Mutex
	reconnecting bool
	stopping     atomic.Bool    // set once Stop begins; prevents new wg.Add calls
	wg           sync.WaitGroup // tracks background goroutines (QR handler, reconnect)

	mode         whatsappAccessMode
	contacts     map[string]struct{}
	botCache     *botMessageCache
	botCachePath string
	mediaClient  *http.Client
	mediaStore   media.MediaStore
}

// SetMediaStore injects the shared media store used for inbound/outbound files.
func (c *WhatsAppNativeChannel) SetMediaStore(store media.MediaStore) {
	c.mediaStore = store
	if c.BaseChannel != nil {
		c.BaseChannel.SetMediaStore(store)
	}
}

// NewWhatsAppNativeChannel creates a WhatsApp channel that uses whatsmeow for connection.
// storePath is the directory for the SQLite session store (e.g. workspace/whatsapp).
func NewWhatsAppNativeChannel(
	bc *config.Channel,
	name string,
	cfg *config.WhatsAppSettings,
	bus *bus.MessageBus,
	storePath string,
) (channels.Channel, error) {
	base := channels.NewBaseChannel(name, cfg, bus, bc.AllowFrom, channels.WithMaxMessageLength(65536))
	if storePath == "" {
		storePath = "whatsapp"
	}
	c := &WhatsAppNativeChannel{
		BaseChannel:  base,
		config:       cfg,
		storePath:    storePath,
		mode:         parseWhatsAppMode(cfg.Mode),
		contacts:     whatsappContactSet(cfg.Contacts),
		botCache:     newBotMessageCache(whatsappBotMessageMax),
		botCachePath: whatsappBotMessageCachePath(storePath),
		mediaClient:  &http.Client{Timeout: whatsappMediaTimeout},
	}
	if cfg.RememberBotMessages {
		c.botCache = loadBotMessageCache(c.botCachePath)
	}
	c.SetOwner(c)
	return c, nil
}

func (c *WhatsAppNativeChannel) Start(ctx context.Context) error {
	logger.InfoCF("whatsapp", "Starting WhatsApp native channel (whatsmeow)", map[string]any{"store": c.storePath})

	// Reset lifecycle state from any previous Stop() so a restarted channel
	// behaves correctly.  Use reconnectMu to be consistent with eventHandler
	// and Stop() which coordinate under the same lock.
	c.reconnectMu.Lock()
	c.stopping.Store(false)
	c.reconnecting = false
	c.reconnectMu.Unlock()

	if err := os.MkdirAll(c.storePath, 0o700); err != nil {
		return fmt.Errorf("create session store dir: %w", err)
	}

	dbPath := filepath.Join(c.storePath, whatsappDBName)
	connStr := "file:" + dbPath + "?_foreign_keys=on"

	db, err := sql.Open(sqliteDriver, connStr)
	if err != nil {
		return fmt.Errorf("open whatsapp store: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if _, err = db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		_ = db.Close()
		return fmt.Errorf("enable foreign keys: %w", err)
	}

	waLogger := waLog.Stdout("WhatsApp", "WARN", true)
	container := sqlstore.NewWithDB(db, sqliteDriver, waLogger)
	if err = container.Upgrade(ctx); err != nil {
		_ = db.Close()
		return fmt.Errorf("open whatsapp store: %w", err)
	}

	deviceStore, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = container.Close()
		return fmt.Errorf("get device store: %w", err)
	}

	client := whatsmeow.NewClient(deviceStore, waLogger)

	// Create runCtx/runCancel BEFORE registering event handler and starting
	// goroutines so that Stop() can cancel them at any time, including during
	// the QR-login flow.
	c.runCtx, c.runCancel = context.WithCancel(ctx)

	client.AddEventHandler(c.eventHandler)

	c.mu.Lock()
	c.container = container
	c.client = client
	c.mu.Unlock()

	// cleanupOnError clears struct references and releases resources when
	// Start() fails after fields are already assigned.  This prevents
	// Stop() from operating on stale references (double-close, disconnect
	// of a partially-initialized client, or stray event handler callbacks).
	startOK := false
	defer func() {
		if startOK {
			return
		}
		c.runCancel()
		client.Disconnect()
		c.mu.Lock()
		c.client = nil
		c.container = nil
		c.mu.Unlock()
		_ = container.Close()
	}()

	if client.Store.ID == nil {
		qrChan, err := client.GetQRChannel(c.runCtx)
		if err != nil {
			return fmt.Errorf("get QR channel: %w", err)
		}
		if err := client.Connect(); err != nil {
			return fmt.Errorf("connect: %w", err)
		}
		// Handle QR events in a background goroutine so Start() returns
		// promptly.  The goroutine is tracked via c.wg and respects
		// c.runCtx for cancellation.
		// Guard wg.Add with reconnectMu + stopping check (same protocol
		// as eventHandler) so a concurrent Stop() cannot enter wg.Wait()
		// while we call wg.Add(1).
		c.reconnectMu.Lock()
		if c.stopping.Load() {
			c.reconnectMu.Unlock()
			return fmt.Errorf("channel stopped during QR setup")
		}
		c.wg.Add(1)
		c.reconnectMu.Unlock()
		go func() {
			defer c.wg.Done()
			for {
				select {
				case <-c.runCtx.Done():
					return
				case evt, ok := <-qrChan:
					if !ok {
						return
					}
					if evt.Event == "code" {
						logger.InfoCF("whatsapp", "Scan this QR code with WhatsApp (Linked Devices):", nil)
						qrterminal.GenerateWithConfig(evt.Code, qrterminal.Config{
							Level:      qrterminal.L,
							Writer:     os.Stdout,
							HalfBlocks: true,
						})
					} else {
						logger.InfoCF("whatsapp", "WhatsApp login event", map[string]any{"event": evt.Event})
					}
				}
			}
		}()
	} else {
		if err := client.Connect(); err != nil {
			return fmt.Errorf("connect: %w", err)
		}
	}

	startOK = true
	c.SetRunning(true)
	logger.InfoC("whatsapp", "WhatsApp native channel connected")
	return nil
}

func (c *WhatsAppNativeChannel) Stop(ctx context.Context) error {
	logger.InfoC("whatsapp", "Stopping WhatsApp native channel")

	// Mark as stopping under reconnectMu so the flag is visible to
	// eventHandler atomically with respect to its wg.Add(1) call.
	// This closes the TOCTOU window where eventHandler could check
	// stopping (false), then Stop sets it true + enters wg.Wait,
	// then eventHandler calls wg.Add(1) — causing a panic.
	c.reconnectMu.Lock()
	c.stopping.Store(true)
	c.reconnectMu.Unlock()

	if c.runCancel != nil {
		c.runCancel()
	}

	// Disconnect the client first so any blocking Connect()/reconnect loops
	// can be interrupted before we wait on the goroutines.
	c.mu.Lock()
	client := c.client
	container := c.container
	c.mu.Unlock()

	if client != nil {
		client.Disconnect()
	}

	// Wait for background goroutines (QR handler, reconnect) to finish in a
	// context-aware way so Stop can be bounded by ctx.
	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		// All goroutines have finished.
	case <-ctx.Done():
		// Context canceled or timed out; log and proceed with best-effort cleanup.
		logger.WarnC("whatsapp", fmt.Sprintf("Stop context canceled before all goroutines finished: %v", ctx.Err()))
	}

	// Now it is safe to clear and close resources.
	c.mu.Lock()
	c.client = nil
	c.container = nil
	c.mu.Unlock()

	if container != nil {
		_ = container.Close()
	}
	c.SetRunning(false)
	return nil
}

func (c *WhatsAppNativeChannel) eventHandler(evt any) {
	switch v := evt.(type) {
	case *events.Message:
		c.handleIncoming(v)
	case *events.Disconnected:
		logger.InfoCF("whatsapp", "WhatsApp disconnected, will attempt reconnection", nil)
		c.reconnectMu.Lock()
		if c.reconnecting {
			c.reconnectMu.Unlock()
			return
		}
		// Check stopping while holding the lock so the check and wg.Add
		// are atomic with respect to Stop() setting the flag + calling
		// wg.Wait(). This prevents the TOCTOU race.
		if c.stopping.Load() {
			c.reconnectMu.Unlock()
			return
		}
		c.reconnecting = true
		c.wg.Add(1)
		c.reconnectMu.Unlock()
		go func() {
			defer c.wg.Done()
			c.reconnectWithBackoff()
		}()
	}
}

func (c *WhatsAppNativeChannel) reconnectWithBackoff() {
	defer func() {
		c.reconnectMu.Lock()
		c.reconnecting = false
		c.reconnectMu.Unlock()
	}()

	backoff := reconnectInitial
	for {
		select {
		case <-c.runCtx.Done():
			return
		default:
		}

		c.mu.Lock()
		client := c.client
		c.mu.Unlock()
		if client == nil {
			return
		}

		logger.InfoCF("whatsapp", "WhatsApp reconnecting", map[string]any{"backoff": backoff.String()})
		err := client.Connect()
		if err == nil {
			logger.InfoC("whatsapp", "WhatsApp reconnected")
			return
		}

		logger.WarnCF("whatsapp", "WhatsApp reconnect failed", map[string]any{"error": err.Error()})

		select {
		case <-c.runCtx.Done():
			return
		case <-time.After(backoff):
			if backoff < reconnectMax {
				next := time.Duration(float64(backoff) * reconnectMultiplier)
				if next > reconnectMax {
					next = reconnectMax
				}
				backoff = next
			}
		}
	}
}

func (c *WhatsAppNativeChannel) handleIncoming(evt *events.Message) {
	if evt.Message == nil {
		return
	}
	msg := unwrapWhatsAppMessage(evt.Message)
	if msg == nil {
		return
	}

	// Messages sent by this client can be echoed back by the server; never
	// treat them as user input (prevents self-chat and group loops).
	if c.botCache != nil && c.botCache.Has(evt.Info.ID) {
		return
	}

	senderID := evt.Info.Sender.String()
	chatID := evt.Info.Chat.String()
	content := msg.GetConversation()
	if content == "" {
		content = msg.GetExtendedTextMessage().GetText()
	}
	content = utils.SanitizeMessageContent(content)

	contextInfo := whatsappContextInfo(msg)
	quotedID := ""
	if contextInfo != nil {
		quotedID = contextInfo.GetStanzaID()
	}
	quotedBot := quotedID != "" && c.botCache != nil && c.botCache.Has(quotedID)
	mentioned := quotedBot || c.mentionsOwnUser(contextInfo)

	isGroup := evt.Info.IsGroup || evt.Info.Chat.Server == types.GroupServer
	selfChat := !isGroup && c.isOwnChat(chatID)
	sender := bus.SenderInfo{
		Platform:    "whatsapp",
		PlatformID:  senderID,
		CanonicalID: identity.BuildCanonicalID("whatsapp", senderID),
		DisplayName: evt.Info.PushName,
	}
	if !whatsappAccessAllowed(c.mode, c.contacts, isGroup, selfChat, senderID, mentioned) {
		if isGroup && c.mode == whatsappModeOpen && !mentioned && c.IsAllowedSender(sender) {
			historyContent := content
			if historyContent == "" {
				historyContent = whatsappHistoryMediaPlaceholder(msg)
			}
			if strings.TrimSpace(historyContent) != "" {
				metadata := buildWhatsAppInboundMetadata(evt, chatID, senderID, quotedID, quotedBot, true)
				inboundCtx := bus.InboundContext{
					Channel:   "whatsapp",
					ChatID:    chatID,
					SenderID:  senderID,
					MessageID: evt.Info.ID,
					ChatType:  "group",
					Mentioned: false,
					Raw:       metadata,
				}
				c.CaptureGroupHistory(chatID, historyContent, nil, inboundCtx, sender)
			}
			return
		}
		logger.DebugCF("whatsapp", "Ignoring message outside access mode", map[string]any{
			"chat_id":  chatID,
			"sender":   senderID,
			"mode":     string(c.mode),
			"is_group": isGroup,
		})
		return
	}
	if !isGroup {
		if !c.AuthorizeDM(context.Background(), sender, func(replyCtx context.Context, text string) error {
			c.mu.Lock()
			client := c.client
			c.mu.Unlock()
			if client == nil || !client.IsConnected() || client.Store.ID == nil {
				return channels.ErrNotRunning
			}
			to, parseErr := parseJID(chatID)
			if parseErr != nil {
				return parseErr
			}
			_, sendErr := client.SendMessage(replyCtx, to, &waE2E.Message{
				Conversation: proto.String(text),
			})
			return sendErr
		}) {
			return
		}
	} else if !c.IsAllowedSender(sender) {
		return
	}

	if content == "" {
		// Media-only messages are resolved below; do not drop them here.
		content = ""
	}

	var mediaPaths []string

	peerKind := "direct"
	if isGroup {
		peerKind = "group"
	}
	messageID := evt.Info.ID
	replyReference := c.whatsappReplyReference(chatID, messageID, contextInfo)
	metadata := buildWhatsAppInboundMetadata(evt, chatID, senderID, quotedID, quotedBot, isGroup)
	mediaPaths, mediaPlaceholder := c.downloadInboundMedia(msg, chatID, messageID)
	if content == "" {
		content = mediaPlaceholder
	}
	if content == "" && len(mediaPaths) == 0 && replyReference == nil {
		return
	}

	// Read receipts and typing are best-effort: failures must not drop the
	// message or spam the log.
	c.markRead(evt)

	logger.DebugCF(
		"whatsapp",
		"WhatsApp message received",
		map[string]any{"sender_id": senderID, "content_preview": utils.Truncate(content, 50)},
	)

	inboundCtx := bus.InboundContext{
		Channel:        "whatsapp",
		ChatID:         chatID,
		SenderID:       senderID,
		MessageID:      messageID,
		ChatType:       peerKind,
		Mentioned:      mentioned,
		ReplyReference: replyReference,
		Raw:            metadata,
	}

	c.HandleInboundContext(c.runCtx, chatID, content, mediaPaths, inboundCtx, sender)
}

// whatsappReplyReference converts contextInfo.quotedMessage into the common
// one-level reference. Quoted images are downloaded; files stay summaries.
func (c *WhatsAppNativeChannel) whatsappReplyReference(
	chatID, messageID string,
	contextInfo *waE2E.ContextInfo,
) *bus.ReplyReference {
	if contextInfo == nil {
		return nil
	}
	quoted := contextInfo.GetQuotedMessage()
	if quoted == nil {
		return nil
	}

	ref := &bus.ReplyReference{
		MessageID: strings.TrimSpace(contextInfo.GetStanzaID()),
		AuthorID:  strings.TrimSpace(contextInfo.GetParticipant()),
	}
	switch {
	case quoted.GetConversation() != "":
		ref.Content = utils.SanitizeMessageContent(quoted.GetConversation())
	case quoted.GetExtendedTextMessage() != nil:
		ref.Content = utils.SanitizeMessageContent(quoted.GetExtendedTextMessage().GetText())
	case quoted.GetImageMessage() != nil:
		ref.Content = utils.SanitizeMessageContent(quoted.GetImageMessage().GetCaption())
		if mediaRefs, _ := c.downloadInboundMedia(quoted, chatID, messageID+"-quote"); len(mediaRefs) > 0 {
			ref.Images = append(ref.Images, mediaRefs...)
		}
	case quoted.GetStickerMessage() != nil:
		if mediaRefs, _ := c.downloadInboundMedia(quoted, chatID, messageID+"-quote"); len(mediaRefs) > 0 {
			ref.Images = append(ref.Images, mediaRefs...)
		}
	case quoted.GetVideoMessage() != nil:
		ref.Content = utils.SanitizeMessageContent(quoted.GetVideoMessage().GetCaption())
		ref.Attachments = append(ref.Attachments, bus.ReplyAttachment{Kind: "video", Name: "video"})
	case quoted.GetAudioMessage() != nil:
		ref.Attachments = append(ref.Attachments, bus.ReplyAttachment{Kind: "audio", Name: "audio"})
	case quoted.GetDocumentMessage() != nil:
		name := strings.TrimSpace(quoted.GetDocumentMessage().GetFileName())
		if name == "" {
			name = "file"
		}
		ref.Content = utils.SanitizeMessageContent(quoted.GetDocumentMessage().GetCaption())
		ref.Attachments = append(ref.Attachments, bus.ReplyAttachment{Kind: "file", Name: name})
	default:
		ref.UnavailableReason = "unsupported"
	}

	if ref.Content == "" && len(ref.Images) == 0 && len(ref.Attachments) == 0 &&
		ref.UnavailableReason == "" {
		ref.UnavailableReason = "not-delivered"
	}
	return ref
}

func buildWhatsAppInboundMetadata(
	evt *events.Message,
	chatID, senderID, quotedID string,
	quotedBot, isGroup bool,
) map[string]string {
	metadata := make(map[string]string)
	metadata["message_id"] = evt.Info.ID
	if evt.Info.PushName != "" {
		metadata["user_name"] = evt.Info.PushName
	}
	if quotedID != "" {
		metadata["quoted_message_id"] = quotedID
	}
	if quotedBot {
		metadata["quoted_bot_message"] = "true"
	}
	if isGroup {
		metadata["peer_kind"] = "group"
		metadata["peer_id"] = chatID
	} else {
		metadata["peer_kind"] = "direct"
		metadata["peer_id"] = senderID
	}
	return metadata
}

func whatsappHistoryCaptionedText(caption, tag string) string {
	caption = utils.SanitizeMessageContent(caption)
	if caption != "" {
		return caption + "\n" + tag
	}
	return tag
}

func whatsappHistoryMediaPlaceholder(msg *waE2E.Message) string {
	switch {
	case msg.GetImageMessage() != nil:
		return whatsappHistoryCaptionedText(msg.GetImageMessage().GetCaption(), "[image]")
	case msg.GetVideoMessage() != nil:
		return whatsappHistoryCaptionedText(msg.GetVideoMessage().GetCaption(), "[video]")
	case msg.GetAudioMessage() != nil:
		return "[audio]"
	case msg.GetDocumentMessage() != nil:
		tag := "[document]"
		if name := strings.TrimSpace(msg.GetDocumentMessage().GetFileName()); name != "" {
			tag = fmt.Sprintf("[file: %s]", name)
		}
		return whatsappHistoryCaptionedText(msg.GetDocumentMessage().GetCaption(), tag)
	case msg.GetStickerMessage() != nil:
		return "[sticker]"
	default:
		return ""
	}
}

func (c *WhatsAppNativeChannel) ownID() string {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil || client.Store == nil || client.Store.ID == nil {
		return ""
	}
	return client.Store.ID.ToNonAD().String()
}

// ownLID returns the account's privacy-preserving LID JID when the device has
// one. LID self-chat messages arrive with a @lid chat ID that does not match
// the phone-number JID.
func (c *WhatsAppNativeChannel) ownLID() string {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil || client.Store == nil {
		return ""
	}
	lid := client.Store.GetLID()
	if lid.IsEmpty() {
		return ""
	}
	return lid.ToNonAD().String()
}

// isOwnChat reports whether chatID is the account's own direct chat, matching
// both the phone-number JID and the LID JID.
func (c *WhatsAppNativeChannel) isOwnChat(chatID string) bool {
	if isWhatsAppSelfChat(chatID, c.ownID()) {
		return true
	}
	return isWhatsAppLIDSelfChat(chatID, c.ownLID())
}

func (c *WhatsAppNativeChannel) mentionsOwnUser(info *waE2E.ContextInfo) bool {
	if info == nil {
		return false
	}
	own := normalizeWhatsAppContact(c.ownID())
	if own == "" {
		return false
	}
	for _, mentioned := range info.GetMentionedJID() {
		if normalizeWhatsAppContact(mentioned) == own {
			return true
		}
	}
	return false
}

func (c *WhatsAppNativeChannel) markRead(evt *events.Message) {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return
	}
	ctx := c.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	ts := evt.Info.Timestamp
	if ts.IsZero() {
		ts = time.Now()
	}
	if err := client.MarkRead(
		readCtx,
		[]types.MessageID{evt.Info.ID},
		ts,
		evt.Info.Chat,
		evt.Info.Sender,
	); err != nil {
		logger.DebugCF("whatsapp", "Failed to send read receipt", map[string]any{
			"chat_id": evt.Info.Chat.String(),
			"error":   err.Error(),
		})
	}
}

func (c *WhatsAppNativeChannel) Send(ctx context.Context, msg bus.OutboundMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	c.mu.Lock()
	client := c.client
	c.mu.Unlock()

	if client == nil || !client.IsConnected() {
		return nil, fmt.Errorf("whatsapp connection not established: %w", channels.ErrTemporary)
	}

	// Detect unpaired state: the client is connected (to WhatsApp servers)
	// but has not completed QR-login yet, so sending would fail.
	if client.Store.ID == nil {
		return nil, fmt.Errorf("whatsapp not yet paired (QR login pending): %w", channels.ErrTemporary)
	}

	to, err := parseJID(msg.ChatID)
	if err != nil {
		return nil, fmt.Errorf("invalid chat id %q: %w", msg.ChatID, err)
	}

	waMsg := &waE2E.Message{
		Conversation: proto.String(msg.Content),
	}

	resp, err := client.SendMessage(ctx, to, waMsg)
	if err != nil {
		return nil, fmt.Errorf("whatsapp send: %w", channels.ErrTemporary)
	}
	if resp.ID == "" {
		return nil, nil
	}
	c.recordSentMessage(string(resp.ID))
	return []string{string(resp.ID)}, nil
}

func (c *WhatsAppNativeChannel) recordSentMessage(id string) {
	if strings.TrimSpace(id) == "" {
		return
	}
	if c.botCache == nil {
		c.botCache = newBotMessageCache(whatsappBotMessageMax)
	}
	c.botCache.Add(id)
	if c.config == nil || !c.config.RememberBotMessages {
		return
	}
	if err := c.botCache.save(c.botCachePath); err != nil {
		logger.DebugCF("whatsapp", "Failed to persist bot message cache", map[string]any{
			"path":  c.botCachePath,
			"error": err.Error(),
		})
	}
}

// parseJID converts a chat ID (phone number or JID string) to types.JID.
func parseJID(s string) (types.JID, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return types.JID{}, fmt.Errorf("empty chat id")
	}
	if strings.Contains(s, "@") {
		return types.ParseJID(s)
	}
	return types.NewJID(s, types.DefaultUserServer), nil
}
