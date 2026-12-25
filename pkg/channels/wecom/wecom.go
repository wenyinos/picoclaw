package wecom

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/sipeed/picoclaw/pkg/bottext"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/commands"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	wecomConnectTimeout    = 15 * time.Second
	wecomCommandTimeout    = 10 * time.Second
	wecomUploadTimeout     = 30 * time.Second
	wecomHeartbeatInterval = 30 * time.Second
	// WeCom stream cards expire platform-side after roughly ten minutes. Rotate
	// the stream before that deadline so a long-running turn does not get stuck
	// on an expired card.
	wecomStreamRotateInterval = 9 * time.Minute
	wecomStreamMaxDuration    = 30 * time.Minute
	wecomStreamMinInterval    = 500 * time.Millisecond
	wecomReasoningMinInterval = 1500 * time.Millisecond
	wecomReasoningMaxRunes    = 600
	wecomRouteTTL             = 30 * time.Minute
	wecomMediaTimeout         = 30 * time.Second
	wecomRecentMessageMax     = 1000
	wecomMaxWSReadBytes       = 16 << 20 // 16 MiB
	wecomWriteTimeout         = 10 * time.Second
)

type WeComChannel struct {
	*channels.BaseChannel
	config *config.WeComSettings

	ctx    context.Context
	cancel context.CancelFunc

	conn   *websocket.Conn
	connMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]chan wecomEnvelope

	turnsMu sync.Mutex
	turns   map[string][]wecomTurn

	recent      *recentMessageSet
	routes      *reqIDStore
	mediaClient *http.Client
	commandSend func(wecomCommand, time.Duration) (wecomEnvelope, error)

	streamersMu sync.Mutex
	streamers   map[string]*wecomStreamer

	progressMu sync.Mutex
	progressAt map[string]time.Time
}

type wecomTurn struct {
	ReqID     string
	ChatID    string
	ChatType  uint32
	StreamID  string
	CreatedAt time.Time
}

type wecomStreamer struct {
	channel *WeComChannel
	chatID  string
	turn    wecomTurn

	mu              sync.Mutex
	closed          bool
	lastSentAt      time.Time
	lastReasoningAt time.Time
	streamStartedAt time.Time
	content         string
	reasoning       string
}

type recentMessageSet struct {
	mu   sync.Mutex
	seen map[string]struct{}
	ring []string
	idx  int
}

func newRecentMessageSet(capacity int) *recentMessageSet {
	if capacity <= 0 {
		capacity = wecomRecentMessageMax
	}
	return &recentMessageSet{
		seen: make(map[string]struct{}, capacity),
		ring: make([]string, capacity),
	}
}

func (s *recentMessageSet) Mark(id string) bool {
	if id == "" {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.seen[id]; ok {
		return false
	}
	if old := s.ring[s.idx]; old != "" {
		delete(s.seen, old)
	}
	s.ring[s.idx] = id
	s.idx = (s.idx + 1) % len(s.ring)
	s.seen[id] = struct{}{}
	return true
}

func NewChannel(bc *config.Channel, cfg *config.WeComSettings, messageBus *bus.MessageBus) (*WeComChannel, error) {
	if cfg.BotID == "" || cfg.Secret.String() == "" {
		return nil, fmt.Errorf("wecom bot_id and secret are required")
	}
	if cfg.WebSocketURL == "" {
		cfg.WebSocketURL = wecomDefaultWebSocketURL
	}

	name := config.ChannelWeCom
	var allowFrom config.FlexibleStringSlice
	var opts []channels.BaseChannelOption
	if bc != nil {
		if n := strings.TrimSpace(bc.Name()); n != "" {
			name = n
		}
		allowFrom = bc.AllowFrom
		opts = append(opts,
			channels.WithGroupTrigger(bc.GroupTrigger),
			channels.WithReasoningChannelID(bc.ReasoningChannelID),
			channels.WithBotLanguage(bc.BotLanguage),
		)
	}

	base := channels.NewBaseChannel(name, cfg, messageBus, allowFrom, opts...)

	ch := &WeComChannel{
		BaseChannel: base,
		config:      cfg,
		pending:     make(map[string]chan wecomEnvelope),
		turns:       make(map[string][]wecomTurn),
		recent:      newRecentMessageSet(wecomRecentMessageMax),
		routes:      newReqIDStore(defaultReqIDStorePathFor(name)),
		mediaClient: &http.Client{Timeout: wecomMediaTimeout},
		streamers:   make(map[string]*wecomStreamer),
		progressAt:  make(map[string]time.Time),
	}
	ch.SetOwner(ch)
	return ch, nil
}

func (c *WeComChannel) Start(ctx context.Context) error {
	logger.InfoC("wecom", "Starting WeCom channel...")
	c.ctx, c.cancel = context.WithCancel(ctx)
	c.SetRunning(true)
	go c.connectLoop()
	return nil
}

func (c *WeComChannel) Stop(_ context.Context) error {
	logger.InfoC("wecom", "Stopping WeCom channel...")
	if c.cancel != nil {
		c.cancel()
	}
	c.connMu.Lock()
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
	c.connMu.Unlock()
	c.clearTurns()
	c.SetRunning(false)
	return nil
}

func (c *WeComChannel) BeginStream(_ context.Context, chatID string) (channels.Streamer, error) {
	if c == nil || c.config == nil || !c.config.Streaming.Enabled {
		return nil, fmt.Errorf("streaming disabled in config")
	}
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}

	turn, ok := c.getTurn(chatID)
	if !ok {
		return nil, fmt.Errorf("wecom streaming unavailable: no active turn")
	}
	if time.Since(turn.CreatedAt) > wecomStreamMaxDuration {
		c.consumeTurn(chatID, turn)
		return nil, fmt.Errorf("wecom streaming unavailable: turn expired")
	}

	streamer := &wecomStreamer{
		channel:         c,
		chatID:          chatID,
		turn:            turn,
		streamStartedAt: turn.CreatedAt,
	}
	c.registerStreamer(chatID, streamer)
	return streamer, nil
}

func (c *WeComChannel) Send(ctx context.Context, msg bus.OutboundMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	content := strings.TrimSpace(msg.Content)
	if content == "" {
		return nil, nil
	}

	// Approval prompts are interactive control messages: bypass progress
	// throttling and emit a non-final stream chunk without consuming the turn.
	if isApprovalOutbound(msg) {
		if turn, ok := c.getTurn(msg.ChatID); ok {
			if err := c.sendStreamChunk(turn, false, content); err != nil {
				return nil, err
			}
			return nil, nil
		}
	}

	// Tool feedback is an auxiliary event. When a stream is already active it is
	// shown through the streamer's throttled reasoning/progress channel instead
	// of finalizing the turn; otherwise it is sent as a normal intermediary
	// stream chunk without consuming the turn.
	if isToolFeedbackOutbound(msg) {
		if streamer := c.currentStreamer(msg.ChatID); streamer != nil {
			_ = streamer.UpdateReasoning(ctx, content)
			return nil, nil
		}
		if turn, ok := c.getTurn(msg.ChatID); ok {
			if c.allowProgress(msg.ChatID) {
				if err := c.sendStreamChunk(turn, false, content); err != nil {
					return nil, err
				}
			}
			return nil, nil
		}
	}

	if turn, ok := c.getTurn(msg.ChatID); ok {
		if time.Since(turn.CreatedAt) <= wecomStreamMaxDuration {
			if err := c.sendStreamReply(turn, content); err == nil {
				c.consumeTurn(msg.ChatID, turn)
				return nil, nil
			}
		}
		c.consumeTurn(msg.ChatID, turn)
	}

	if route, ok := c.routes.Get(msg.ChatID); ok {
		if err := c.sendActivePush(route.ChatID, route.ChatType, content); err != nil {
			return nil, err
		}
		return nil, nil
	}

	if err := c.sendActivePush(msg.ChatID, 0, content); err != nil {
		return nil, err
	}
	return nil, nil
}

func (c *WeComChannel) SendMedia(ctx context.Context, msg bus.OutboundMediaMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}

	route, chatType, hasTurn := c.resolveMediaRoute(msg.ChatID)
	chatID := route.ChatID
	if chatID == "" {
		chatID = msg.ChatID
	}

	for _, part := range msg.Parts {
		if strings.TrimSpace(part.Ref) == "" {
			if caption := strings.TrimSpace(part.Caption); caption != "" {
				if err := c.sendActivePush(chatID, chatType, caption); err != nil {
					return nil, err
				}
			}
			continue
		}

		localPath, filename, contentType, cleanup, err := c.resolveOutboundPart(ctx, part)
		if err != nil {
			return nil, fmt.Errorf("wecom resolve media %q: %v: %w", part.Ref, err, channels.ErrSendFailed)
		}

		func() {
			if cleanup != nil {
				defer cleanup()
			}

			uploaded, uploadErr := c.uploadOutboundMedia(ctx, localPath, filename, contentType, part)
			if uploadErr != nil {
				logger.WarnCF("wecom", "Falling back to placeholder after media upload failure", map[string]any{
					"chat_id":      chatID,
					"ref":          part.Ref,
					"filename":     filename,
					"content_type": contentType,
					"error":        uploadErr.Error(),
				})
				if hasTurn {
					if finishErr := c.sendStreamChunk(route, true, ""); finishErr != nil {
						err = finishErr
						return
					}
					c.deleteTurn(msg.ChatID)
					hasTurn = false
				}
				err = c.sendActivePush(chatID, chatType, fallbackWeComMediaText(part, "", filename))
				return
			}

			if hasTurn {
				err = c.sendTurnMedia(route, uploaded)
				c.deleteTurn(msg.ChatID)
				hasTurn = false
			} else {
				err = c.sendActiveMedia(chatID, chatType, uploaded)
			}
			if err != nil {
				return
			}
			if caption := strings.TrimSpace(part.Caption); caption != "" {
				err = c.sendActivePush(chatID, chatType, caption)
			}
		}()
		if err != nil {
			return nil, err
		}
	}

	return nil, nil
}

func (c *WeComChannel) connectLoop() {
	const initialBackoff = time.Second
	backoff := initialBackoff
	for {
		select {
		case <-c.ctx.Done():
			return
		default:
		}

		connected, err := c.runConnection()
		if connected {
			backoff = initialBackoff
		}
		if err != nil {
			logger.WarnCF("wecom", "WeCom connection lost", map[string]any{
				"error":   err.Error(),
				"backoff": backoff.String(),
			})
			select {
			case <-time.After(backoff):
			case <-c.ctx.Done():
				return
			}
			if backoff < time.Minute {
				backoff *= 2
				if backoff > time.Minute {
					backoff = time.Minute
				}
			}
			continue
		}
		return
	}
}

func (c *WeComChannel) runConnection() (bool, error) {
	dialCtx, cancel := context.WithTimeout(c.ctx, wecomConnectTimeout)
	defer cancel()

	conn, resp, err := websocket.DefaultDialer.DialContext(dialCtx, c.config.WebSocketURL, nil)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return false, fmt.Errorf("%w: %v", channels.ErrTemporary, err)
	}
	conn.SetReadLimit(wecomMaxWSReadBytes)

	connCtx, connCancel := context.WithCancel(c.ctx)
	defer connCancel()

	c.connMu.Lock()
	c.conn = conn
	c.connMu.Unlock()
	defer func() {
		c.connMu.Lock()
		if c.conn == conn {
			c.conn = nil
		}
		c.connMu.Unlock()
		_ = conn.Close()
		c.clearTurns()
	}()

	readErrCh := make(chan error, 1)
	go func() {
		readErrCh <- c.readLoop(conn)
	}()

	if writeErr := c.writeAndWait(connCtx, conn, wecomCommand{
		Cmd:     wecomCmdSubscribe,
		Headers: wecomHeaders{ReqID: randomID(10)},
		Body: map[string]string{
			"bot_id": c.config.BotID,
			"secret": c.config.Secret.String(),
		},
	}, wecomCommandTimeout); writeErr != nil {
		return false, writeErr
	}

	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		c.heartbeatLoop(connCtx, conn)
	}()

	err = <-readErrCh
	connCancel()
	_ = conn.Close()
	<-heartbeatDone
	return true, err
}

func (c *WeComChannel) heartbeatLoop(connCtx context.Context, conn *websocket.Conn) {
	ticker := time.NewTicker(wecomHeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := c.writeAndWait(connCtx, conn, wecomCommand{
				Cmd:     wecomCmdPing,
				Headers: wecomHeaders{ReqID: randomID(10)},
			}, wecomCommandTimeout); err != nil {
				logger.WarnCF("wecom", "Heartbeat failed", map[string]any{"error": err.Error()})
				_ = conn.Close()
				return
			}
		case <-connCtx.Done():
			return
		}
	}
}

func (c *WeComChannel) readLoop(conn *websocket.Conn) error {
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			select {
			case <-c.ctx.Done():
				return nil
			default:
				return fmt.Errorf("%w: %v", channels.ErrTemporary, err)
			}
		}

		var env wecomEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			logger.WarnCF("wecom", "Failed to parse WebSocket message", map[string]any{"error": err.Error()})
			continue
		}

		if env.Cmd == "" && env.Headers.ReqID != "" {
			c.pendingMu.Lock()
			ch, ok := c.pending[env.Headers.ReqID]
			if ok {
				delete(c.pending, env.Headers.ReqID)
			}
			c.pendingMu.Unlock()
			if ok {
				ch <- env
			}
			continue
		}

		go c.handleEnvelope(env)
	}
}

func (c *WeComChannel) handleEnvelope(env wecomEnvelope) {
	switch env.Cmd {
	case wecomCmdMsgCallback:
		c.handleMessageCallback(env)
	case wecomCmdEventCallback:
		c.handleEventCallback(env)
	default:
		logger.DebugCF("wecom", "Ignoring unsupported WeCom command", map[string]any{"cmd": env.Cmd})
	}
}

func (c *WeComChannel) handleEventCallback(env wecomEnvelope) {
	var msg wecomIncomingMessage
	if err := json.Unmarshal(env.Body, &msg); err != nil {
		logger.WarnCF("wecom", "Failed to parse WeCom event callback", map[string]any{"error": err.Error()})
	}
}

func (c *WeComChannel) handleMessageCallback(env wecomEnvelope) {
	var msg wecomIncomingMessage
	if err := json.Unmarshal(env.Body, &msg); err != nil {
		logger.WarnCF("wecom", "Failed to parse WeCom message callback", map[string]any{"error": err.Error()})
		return
	}
	if !c.recent.Mark(msg.MsgID) {
		return
	}

	reqID := env.Headers.ReqID
	if reqID == "" {
		logger.WarnC("wecom", "WeCom message callback missing req_id")
		return
	}
	if msg.Event != nil && msg.Event.EventType != "" {
		return
	}

	if err := c.dispatchIncoming(reqID, msg); err != nil {
		logger.WarnCF("wecom", "Failed to dispatch WeCom message", map[string]any{
			"req_id": reqID,
			"error":  err.Error(),
		})
		_ = c.respondImmediate(reqID, "The WeCom message could not be processed.")
	}
}

func (c *WeComChannel) dispatchIncoming(reqID string, msg wecomIncomingMessage) error {
	senderID := msg.From.UserID
	if senderID == "" {
		senderID = "unknown"
	}
	actualChatID := incomingChatID(msg)
	chatType := incomingChatTypeCode(msg.ChatType)
	peerKind := "direct"
	if msg.ChatType == "group" {
		peerKind = "group"
	}

	sender := bus.SenderInfo{
		Platform:    "wecom",
		PlatformID:  senderID,
		CanonicalID: identity.BuildCanonicalID("wecom", senderID),
		DisplayName: senderID,
	}
	if peerKind == "direct" {
		if !c.AuthorizeDM(c.ctx, sender, func(_ context.Context, text string) error {
			return c.respondImmediate(reqID, text)
		}) {
			return nil
		}
	} else if !c.IsAllowedSender(sender) {
		return nil
	}

	var (
		content             string
		quoteText           string
		mediaRefs           []string
		replyReference      *bus.ReplyReference
		groupTriggerChecked bool
		err                 error
	)
	scope := channels.BuildMediaScope(c.Name(), actualChatID, msg.MsgID)
	switch msg.MsgType {
	case "text":
		if msg.Text != nil {
			content = strings.TrimSpace(msg.Text.Content)
		}
	case "voice":
		if msg.Voice != nil {
			content = strings.TrimSpace(msg.Voice.Content)
		}
	case "image":
		if peerKind == "group" {
			if respond, _ := c.ShouldRespondInGroup(false, ""); !respond {
				return nil
			}
			groupTriggerChecked = true
		}
		content = "[image]"
		if msg.Image == nil {
			return fmt.Errorf("image payload is empty")
		}
		mediaRefs, err = c.collectSingleMedia(c.ctx, scope, msg.MsgID, &mediaPayload{
			url:    msg.Image.URL,
			aesKey: msg.Image.AESKey,
		}, "image", ".jpg")
	case "file":
		if peerKind == "group" {
			if respond, _ := c.ShouldRespondInGroup(false, ""); !respond {
				return nil
			}
			groupTriggerChecked = true
		}
		content = "[file]"
		if msg.File == nil {
			return fmt.Errorf("file payload is empty")
		}
		mediaRefs, err = c.collectSingleMedia(c.ctx, scope, msg.MsgID, &mediaPayload{
			url:    msg.File.URL,
			aesKey: msg.File.AESKey,
		}, "file", ".bin")
	case "video":
		if peerKind == "group" {
			if respond, _ := c.ShouldRespondInGroup(false, ""); !respond {
				return nil
			}
			groupTriggerChecked = true
		}
		content = "[video]"
		if msg.Video == nil {
			return fmt.Errorf("video payload is empty")
		}
		mediaRefs, err = c.collectSingleMedia(c.ctx, scope, msg.MsgID, &mediaPayload{
			url:    msg.Video.URL,
			aesKey: msg.Video.AESKey,
		}, "video", ".mp4")
	case "mixed":
		content, mediaRefs, err = c.collectMixedMedia(c.ctx, scope, msg)
	default:
		return c.respondImmediate(reqID, "Unsupported WeCom message type: "+msg.MsgType)
	}
	if err != nil {
		return err
	}
	isMentioned := false
	if peerKind == "group" && !groupTriggerChecked {
		var cleaned string
		isMentioned, cleaned = extractWeComMention(content)
		respond, filtered := c.ShouldRespondInGroup(isMentioned, cleaned)
		if !respond {
			return nil
		}
		content = filtered
	}

	// The channel answers the command menu itself so it also works when the
	// agent is busy or the platform cannot render template cards.
	if isWeComMenuCommand(content) {
		return c.respondImmediate(reqID, wecomMenuText(c.BotLanguage(), peerKind))
	}

	replyReference = c.wecomReplyReference(c.ctx, scope, msg)
	if replyReference != nil {
		quoteText = replyReference.Content
	}

	if content == "" && replyReference == nil && quoteText != "" {
		content = quoteText
	}
	if content == "" && len(mediaRefs) == 0 && replyReference == nil {
		return c.respondImmediate(reqID, "The WeCom message did not contain usable content.")
	}

	turn := wecomTurn{
		ReqID:     reqID,
		ChatID:    actualChatID,
		ChatType:  chatType,
		StreamID:  randomID(10),
		CreatedAt: time.Now(),
	}
	c.queueTurn(actualChatID, turn)
	if err := c.routes.Put(actualChatID, reqID, chatType, wecomRouteTTL); err != nil {
		logger.WarnCF("wecom", "Failed to persist req_id route", map[string]any{
			"chat_id": actualChatID,
			"req_id":  reqID,
			"error":   err.Error(),
		})
	}

	opening := ""
	if c.config.SendThinkingMessage {
		opening = "Processing..."
	}
	if err := c.sendStreamChunk(turn, false, opening); err != nil {
		return err
	}

	metadata := map[string]string{
		"channel":   "wecom",
		"req_id":    reqID,
		"chat_id":   actualChatID,
		"chat_type": msg.ChatType,
		"msg_id":    msg.MsgID,
		"msg_type":  msg.MsgType,
	}
	if quoteText != "" {
		metadata["quote_text"] = quoteText
	}

	inboundCtx := bus.InboundContext{
		Channel:        c.Name(),
		Account:        strings.TrimSpace(msg.AIBotID),
		ChatID:         actualChatID,
		ChatType:       peerKind,
		SenderID:       senderID,
		MessageID:      msg.MsgID,
		Mentioned:      isMentioned,
		ReplyReference: replyReference,
		ReplyHandles: map[string]string{
			"req_id": reqID,
		},
		Raw: metadata,
	}

	c.HandleInboundContext(c.ctx, actualChatID, content, mediaRefs, inboundCtx, sender)
	return nil
}

func (c *WeComChannel) collectSingleMedia(
	ctx context.Context,
	scope, msgID string,
	payload interface {
		GetURL() string
		GetAESKey() string
	},
	label, fallbackExt string,
) ([]string, error) {
	if payload == nil || payload.GetURL() == "" {
		return nil, fmt.Errorf("%s payload is empty", label)
	}
	ref, err := c.storeRemoteMedia(ctx, scope, msgID, payload.GetURL(), payload.GetAESKey(), fallbackExt)
	if err != nil {
		return nil, err
	}
	return []string{ref}, nil
}

type mediaPayload struct {
	url    string
	aesKey string
}

func (p *mediaPayload) GetURL() string    { return p.url }
func (p *mediaPayload) GetAESKey() string { return p.aesKey }

func (c *WeComChannel) collectMixedMedia(
	ctx context.Context,
	scope string,
	msg wecomIncomingMessage,
) (string, []string, error) {
	if msg.Mixed == nil {
		return "", nil, fmt.Errorf("mixed message is empty")
	}

	var textParts []string
	var refs []string
	for idx, item := range msg.Mixed.MsgItem {
		switch item.MsgType {
		case "text":
			if item.Text != nil && strings.TrimSpace(item.Text.Content) != "" {
				textParts = append(textParts, strings.TrimSpace(item.Text.Content))
			}
		case "image":
			if item.Image != nil && item.Image.URL != "" {
				ref, err := c.storeRemoteMedia(
					ctx,
					scope,
					fmt.Sprintf("%s-%d", msg.MsgID, idx),
					item.Image.URL,
					item.Image.AESKey,
					".jpg",
				)
				if err != nil {
					return "", nil, err
				}
				refs = append(refs, ref)
			}
		case "file":
			if item.File != nil && item.File.URL != "" {
				ref, err := c.storeRemoteMedia(
					ctx,
					scope,
					fmt.Sprintf("%s-%d", msg.MsgID, idx),
					item.File.URL,
					item.File.AESKey,
					".bin",
				)
				if err != nil {
					return "", nil, err
				}
				refs = append(refs, ref)
			}
		}
	}

	content := strings.Join(textParts, "\n")
	if content == "" && len(refs) > 0 {
		content = "[media]"
	}
	return content, refs, nil
}

// wecomReplyReference converts the optional quote payload into a transient
// one-level reference. Quoted images are downloaded into the media store;
// quoted files remain name/type summaries only.
func (c *WeComChannel) wecomReplyReference(
	ctx context.Context,
	scope string,
	msg wecomIncomingMessage,
) *bus.ReplyReference {
	quote := msg.Quote
	if quote == nil {
		return nil
	}
	ref := &bus.ReplyReference{}
	var contentParts []string

	appendImage := func(url, aesKey string) {
		if strings.TrimSpace(url) == "" {
			return
		}
		mediaRef, err := c.storeRemoteMedia(
			ctx,
			scope,
			msg.MsgID+"-quote-image",
			url,
			aesKey,
			".jpg",
		)
		if err != nil {
			logger.WarnCF("wecom", "Failed to download quoted image", map[string]any{
				"message_id": msg.MsgID,
				"error":      err.Error(),
			})
			return
		}
		ref.Images = append(ref.Images, mediaRef)
	}
	appendFile := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			name = "file"
		}
		ref.Attachments = append(ref.Attachments, bus.ReplyAttachment{Kind: "file", Name: name})
	}

	// Read by field shape rather than msgtype: quote payloads from older
	// clients can omit msgtype while still carrying a text or media field.
	if quote.Text != nil {
		contentParts = append(contentParts, quote.Text.Content)
	}
	if quote.Voice != nil {
		contentParts = append(contentParts, quote.Voice.Content)
	}
	if quote.Image != nil {
		appendImage(quote.Image.URL, quote.Image.AESKey)
	}
	if quote.File != nil {
		name := strings.TrimSpace(quote.File.FileName)
		if name == "" {
			name = strings.TrimSpace(quote.File.FileNameAlt)
		}
		appendFile(name)
	}
	if quote.Mixed != nil {
		for _, item := range quote.Mixed.MsgItem {
			if item.Text != nil {
				contentParts = append(contentParts, item.Text.Content)
			}
			if item.Image != nil {
				appendImage(item.Image.URL, item.Image.AESKey)
			}
			if item.File != nil {
				name := strings.TrimSpace(item.File.FileName)
				if name == "" {
					name = strings.TrimSpace(item.File.FileNameAlt)
				}
				appendFile(name)
			}
		}
	}

	ref.Content = strings.TrimSpace(strings.Join(contentParts, "\n"))
	if ref.Content == "" && len(ref.Images) == 0 && len(ref.Attachments) == 0 {
		switch strings.ToLower(strings.TrimSpace(quote.MsgType)) {
		case "text", "voice", "image", "file", "mixed":
			ref.UnavailableReason = "not-delivered"
		default:
			ref.UnavailableReason = "unsupported"
		}
	}
	return ref
}

func (c *WeComChannel) respondImmediate(reqID, content string) error {
	turn := wecomTurn{
		ReqID:     reqID,
		StreamID:  randomID(10),
		CreatedAt: time.Now(),
	}
	return c.sendStreamChunk(turn, true, content)
}

func (c *WeComChannel) sendStreamReply(turn wecomTurn, content string) error {
	return c.sendStreamChunk(turn, true, content)
}

func (c *WeComChannel) sendStreamChunk(turn wecomTurn, finish bool, content string) error {
	return c.sendCommand(wecomCommand{
		Cmd:     wecomCmdRespondMsg,
		Headers: wecomHeaders{ReqID: turn.ReqID},
		Body: wecomRespondMsgBody{
			MsgType: "stream",
			Stream: &wecomStreamContent{
				ID:      turn.StreamID,
				Finish:  finish,
				Content: content,
			},
		},
	}, wecomCommandTimeout)
}

func (c *WeComChannel) sendTurnMedia(turn wecomTurn, uploaded *wecomOutboundMedia) error {
	if uploaded == nil {
		return fmt.Errorf("wecom outbound media is nil: %w", channels.ErrSendFailed)
	}
	if err := c.sendCommand(wecomCommand{
		Cmd:     wecomCmdRespondMsg,
		Headers: wecomHeaders{ReqID: turn.ReqID},
		Body:    uploaded.respondBody(),
	}, wecomCommandTimeout); err != nil {
		return err
	}
	return c.sendStreamChunk(turn, true, "")
}

func (c *WeComChannel) sendActivePush(chatID string, chatType uint32, content string) error {
	if strings.TrimSpace(chatID) == "" {
		return fmt.Errorf("empty chat ID: %w", channels.ErrSendFailed)
	}
	return c.sendCommand(wecomCommand{
		Cmd:     wecomCmdSendMsg,
		Headers: wecomHeaders{ReqID: randomID(10)},
		Body: wecomSendMsgBody{
			ChatID:   chatID,
			ChatType: chatType,
			MsgType:  "markdown",
			Markdown: &wecomMarkdownContent{Content: content},
		},
	}, wecomCommandTimeout)
}

func (c *WeComChannel) sendActiveMedia(chatID string, chatType uint32, uploaded *wecomOutboundMedia) error {
	if strings.TrimSpace(chatID) == "" {
		return fmt.Errorf("empty chat ID: %w", channels.ErrSendFailed)
	}
	if uploaded == nil {
		return fmt.Errorf("wecom outbound media is nil: %w", channels.ErrSendFailed)
	}
	return c.sendCommand(wecomCommand{
		Cmd:     wecomCmdSendMsg,
		Headers: wecomHeaders{ReqID: randomID(10)},
		Body:    uploaded.sendBody(chatID, chatType),
	}, wecomCommandTimeout)
}

func (c *WeComChannel) sendCommand(cmd wecomCommand, timeout time.Duration) error {
	_, err := c.sendCommandAck(cmd, timeout)
	return err
}

func (c *WeComChannel) sendCommandAck(cmd wecomCommand, timeout time.Duration) (wecomEnvelope, error) {
	if c.commandSend != nil {
		return c.commandSend(cmd, timeout)
	}
	return c.writeCurrentAck(cmd, timeout)
}

func (c *WeComChannel) writeCurrentAck(cmd wecomCommand, timeout time.Duration) (wecomEnvelope, error) {
	c.connMu.Lock()
	conn := c.conn
	c.connMu.Unlock()
	if conn == nil {
		return wecomEnvelope{}, fmt.Errorf("wecom websocket not connected: %w", channels.ErrTemporary)
	}
	return c.writeAndWaitAck(c.ctx, conn, cmd, timeout)
}

func (c *WeComChannel) writeAndWait(
	ctx context.Context,
	conn *websocket.Conn,
	cmd wecomCommand,
	timeout time.Duration,
) error {
	_, err := c.writeAndWaitAck(ctx, conn, cmd, timeout)
	return err
}

func (c *WeComChannel) writeAndWaitAck(
	ctx context.Context,
	conn *websocket.Conn,
	cmd wecomCommand,
	timeout time.Duration,
) (wecomEnvelope, error) {
	if ctx == nil {
		ctx = c.ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if cmd.Headers.ReqID == "" {
		cmd.Headers.ReqID = randomID(10)
	}
	waitCh := make(chan wecomEnvelope, 1)
	c.pendingMu.Lock()
	c.pending[cmd.Headers.ReqID] = waitCh
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, cmd.Headers.ReqID)
		c.pendingMu.Unlock()
	}()

	data, err := json.Marshal(cmd)
	if err != nil {
		return wecomEnvelope{}, fmt.Errorf("%w: %v", channels.ErrSendFailed, err)
	}
	c.connMu.Lock()
	_ = conn.SetWriteDeadline(time.Now().Add(wecomWriteTimeout))
	err = conn.WriteMessage(websocket.TextMessage, data)
	_ = conn.SetWriteDeadline(time.Time{})
	c.connMu.Unlock()
	if err != nil {
		return wecomEnvelope{}, fmt.Errorf("%w: %v", channels.ErrTemporary, err)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case env := <-waitCh:
		if env.ErrCode != 0 {
			return wecomEnvelope{}, fmt.Errorf(
				"%w: wecom errcode=%d errmsg=%s",
				channels.ErrTemporary,
				env.ErrCode,
				env.ErrMsg,
			)
		}
		return env, nil
	case <-timer.C:
		return wecomEnvelope{}, fmt.Errorf("%w: timeout waiting for WeCom ack", channels.ErrTemporary)
	case <-ctx.Done():
		return wecomEnvelope{}, ctx.Err()
	}
}

func (c *WeComChannel) getTurn(chatID string) (wecomTurn, bool) {
	c.turnsMu.Lock()
	defer c.turnsMu.Unlock()
	queue := c.turns[chatID]
	if len(queue) == 0 {
		return wecomTurn{}, false
	}
	return queue[0], true
}

func (c *WeComChannel) deleteTurn(chatID string) {
	c.turnsMu.Lock()
	defer c.turnsMu.Unlock()
	queue := c.turns[chatID]
	if len(queue) <= 1 {
		delete(c.turns, chatID)
		return
	}
	c.turns[chatID] = queue[1:]
}

func (c *WeComChannel) queueTurn(chatID string, turn wecomTurn) {
	c.turnsMu.Lock()
	defer c.turnsMu.Unlock()
	c.turns[chatID] = append(c.turns[chatID], turn)
}

func (c *WeComChannel) consumeTurn(chatID string, turn wecomTurn) bool {
	c.turnsMu.Lock()
	defer c.turnsMu.Unlock()

	queue := c.turns[chatID]
	if len(queue) == 0 {
		return false
	}
	current := queue[0]
	if current.ReqID != turn.ReqID || current.StreamID != turn.StreamID {
		return false
	}
	if len(queue) == 1 {
		delete(c.turns, chatID)
		return true
	}
	c.turns[chatID] = queue[1:]
	return true
}

func (c *WeComChannel) clearTurns() {
	c.turnsMu.Lock()
	c.turns = make(map[string][]wecomTurn)
	c.turnsMu.Unlock()

	c.streamersMu.Lock()
	c.streamers = make(map[string]*wecomStreamer)
	c.streamersMu.Unlock()
}

func (c *WeComChannel) registerStreamer(chatID string, streamer *wecomStreamer) {
	if streamer == nil {
		return
	}
	c.streamersMu.Lock()
	c.streamers[chatID] = streamer
	c.streamersMu.Unlock()
}

func (c *WeComChannel) unregisterStreamer(chatID string, streamer *wecomStreamer) {
	c.streamersMu.Lock()
	if current, ok := c.streamers[chatID]; ok && current == streamer {
		delete(c.streamers, chatID)
	}
	c.streamersMu.Unlock()
}

func (c *WeComChannel) currentStreamer(chatID string) *wecomStreamer {
	c.streamersMu.Lock()
	defer c.streamersMu.Unlock()
	return c.streamers[chatID]
}

// replaceTurnStream persists a rotated stream ID and refreshes the turn start
// time so expiry checks track the new stream card rather than the original one.
func (c *WeComChannel) replaceTurnStream(chatID, oldStreamID string, updated wecomTurn) bool {
	c.turnsMu.Lock()
	defer c.turnsMu.Unlock()

	queue := c.turns[chatID]
	if len(queue) == 0 {
		return false
	}
	current := queue[0]
	if current.StreamID != oldStreamID {
		return false
	}
	queue[0] = updated
	return true
}

const wecomProgressMaxChats = 1024

// allowProgress throttles intermediary (tool) progress frames per chat.
func (c *WeComChannel) allowProgress(chatID string) bool {
	c.progressMu.Lock()
	defer c.progressMu.Unlock()

	now := time.Now()
	if last, ok := c.progressAt[chatID]; ok && now.Sub(last) < wecomReasoningMinInterval {
		return false
	}
	if _, exists := c.progressAt[chatID]; !exists && len(c.progressAt) >= wecomProgressMaxChats {
		staleBefore := now.Add(-wecomReasoningMinInterval * 10)
		for k, ts := range c.progressAt {
			if ts.Before(staleBefore) {
				delete(c.progressAt, k)
			}
		}
		if len(c.progressAt) >= wecomProgressMaxChats {
			var oldestKey string
			var oldestTime time.Time
			for k, ts := range c.progressAt {
				if oldestKey == "" || ts.Before(oldestTime) {
					oldestKey = k
					oldestTime = ts
				}
			}
			if oldestKey != "" {
				delete(c.progressAt, oldestKey)
			}
		}
	}
	c.progressAt[chatID] = now
	return true
}

func outboundMessageKind(msg bus.OutboundMessage) string {
	if len(msg.Context.Raw) == 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(msg.Context.Raw["message_kind"]))
}

func isApprovalOutbound(msg bus.OutboundMessage) bool {
	return outboundMessageKind(msg) == "approval"
}

func isToolFeedbackOutbound(msg bus.OutboundMessage) bool {
	return outboundMessageKind(msg) == "tool_feedback"
}

func extractWeComMention(content string) (bool, string) {
	fields := strings.Fields(content)
	if len(fields) == 0 {
		return false, ""
	}
	i := 0
	for i < len(fields) && strings.HasPrefix(fields[i], "@") && len(fields[i]) > 1 {
		i++
	}
	if i == 0 {
		return false, strings.TrimSpace(content)
	}
	return true, strings.Join(fields[i:], " ")
}

func isWeComMenuCommand(content string) bool {
	cmd := strings.ToLower(strings.TrimSpace(content))
	return cmd == "/menu" || cmd == "/m"
}

// wecomMenuText renders the command list as plain Markdown text because the
// WeCom template card is not available for every bot/app configuration.
func wecomMenuText(language, peerKind string) string {
	language = bottext.Normalize(language)
	var b strings.Builder
	b.WriteString("**")
	b.WriteString(bottext.T(language, "menu.header"))
	b.WriteString("**\n")
	for _, def := range commands.FilterDefinitionsForChatType(commands.BuiltinDefinitions(), peerKind) {
		if def.Name == "" {
			continue
		}
		description := strings.TrimSpace(def.DescriptionFor(language))
		if description == "" {
			b.WriteString("/" + def.Name + "\n")
			continue
		}
		b.WriteString("/" + def.Name + " - " + description + "\n")
	}
	b.WriteString(bottext.T(language, "menu.footer"))
	return b.String()
}

func randomID(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	if n <= 0 {
		n = 10
	}
	buf := make([]byte, n)
	for i := range buf {
		v, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		buf[i] = alphabet[v.Int64()]
	}
	return string(buf)
}

func (s *wecomStreamer) Update(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	if err := s.validateActiveTurn(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	if err := s.waitInterval(ctx, s.lastSentAt, wecomStreamMinInterval); err != nil {
		return err
	}
	if err := s.rotateIfNeededLocked(ctx); err != nil {
		return err
	}

	if err := s.channel.sendStreamChunk(s.turn, false, content); err != nil {
		return err
	}
	s.content = content
	s.lastSentAt = time.Now()
	return nil
}

// UpdateReasoning shows model reasoning and tool progress through the same
// throttled stream card. It never overwrites an answer that already started
// streaming.
func (s *wecomStreamer) UpdateReasoning(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	if err := s.validateActiveTurn(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(s.content) != "" {
		return nil
	}

	content = trimWeComRunes(strings.TrimSpace(content), wecomReasoningMaxRunes)
	if content == "" {
		return nil
	}
	// Drop progress frames inside the throttle window instead of blocking the
	// agent loop; only the latest tool state matters.
	if !s.lastReasoningAt.IsZero() && time.Since(s.lastReasoningAt) < wecomReasoningMinInterval {
		return nil
	}
	if err := s.rotateIfNeededLocked(ctx); err != nil {
		return err
	}
	if err := s.channel.sendStreamChunk(s.turn, false, content); err != nil {
		return err
	}
	s.reasoning = content
	s.lastReasoningAt = time.Now()
	return nil
}

// FinalizeReasoning keeps the stream open; reasoning text is only a transient
// progress view and the final answer replaces it via Finalize.
func (s *wecomStreamer) FinalizeReasoning(_ context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	content = strings.TrimSpace(content)
	if content != "" {
		s.reasoning = trimWeComRunes(content, wecomReasoningMaxRunes)
	}
	return nil
}

func (s *wecomStreamer) Finalize(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	if err := s.validateActiveTurn(); err != nil {
		s.channel.unregisterStreamer(s.chatID, s)
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.rotateIfNeededLocked(ctx); err != nil {
		return err
	}
	if err := s.channel.sendStreamChunk(s.turn, true, content); err != nil {
		return err
	}

	s.content = content
	s.closed = true
	s.channel.unregisterStreamer(s.chatID, s)
	s.channel.consumeTurn(s.chatID, s.turn)
	return nil
}

func (s *wecomStreamer) Cancel(_ context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return
	}
	if s.validateActiveTurn() == nil {
		_ = s.channel.sendStreamChunk(s.turn, true, s.content)
		s.channel.consumeTurn(s.chatID, s.turn)
	}
	s.closed = true
	s.channel.unregisterStreamer(s.chatID, s)
}

func (s *wecomStreamer) validateActiveTurn() error {
	if time.Since(s.turn.CreatedAt) > wecomStreamMaxDuration {
		s.channel.consumeTurn(s.chatID, s.turn)
		return fmt.Errorf("wecom streaming unavailable: turn expired")
	}
	current, ok := s.channel.getTurn(s.chatID)
	if !ok || current.ReqID != s.turn.ReqID || current.StreamID != s.turn.StreamID {
		return fmt.Errorf("wecom streaming unavailable: turn no longer active")
	}
	return nil
}

func (s *wecomStreamer) waitInterval(ctx context.Context, last time.Time, interval time.Duration) error {
	if last.IsZero() {
		return nil
	}
	wait := time.Until(last.Add(interval))
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// rotateIfNeededLocked finalizes the current stream card and starts a new one
// before the platform-side stream deadline. Callers must hold s.mu.
func (s *wecomStreamer) rotateIfNeededLocked(ctx context.Context) error {
	if s.streamStartedAt.IsZero() {
		s.streamStartedAt = s.turn.CreatedAt
	}
	if time.Since(s.streamStartedAt) < wecomStreamRotateInterval {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	previousStreamID := s.turn.StreamID
	if err := s.channel.sendStreamChunk(s.turn, true, s.content); err != nil {
		return err
	}

	now := time.Now()
	s.turn.StreamID = randomID(10)
	s.turn.CreatedAt = now
	s.streamStartedAt = now
	s.lastSentAt = time.Time{}
	s.lastReasoningAt = time.Time{}
	if !s.channel.replaceTurnStream(s.chatID, previousStreamID, s.turn) {
		return fmt.Errorf("wecom streaming unavailable: turn no longer active")
	}
	return nil
}

func trimWeComRunes(value string, limit int) string {
	if limit <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}
