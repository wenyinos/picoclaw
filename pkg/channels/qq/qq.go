package qq

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	qqconfig "github.com/ProgramCX/GoQQBot/pkg/config"
	"github.com/ProgramCX/GoQQBot/pkg/goqqrobot"
	"github.com/ProgramCX/GoQQBot/pkg/message"
	qqtypes "github.com/ProgramCX/GoQQBot/shared/types"
	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/openapi/options"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	dedupTTL      = 5 * time.Minute
	dedupInterval = 60 * time.Second
	dedupMaxSize  = 10000 // hard cap on dedup map entries
	typingResend  = 8 * time.Second
	typingSeconds = 10
	bytesPerMiB   = 1024 * 1024

	qqToolProgressInterval = 1500 * time.Millisecond
	qqDefaultTextChunkSize = 2000
	qqEventIDTTL           = 5 * time.Minute
	qqChatStateMaxSize     = 2048
)

// qqToolProgressEnabled is off by default: QQ groups get noisy quickly and
// every progress message consumes the passive reply window. Keep this as a
// package var so tests can opt in without adding a config field.
var qqToolProgressEnabled = false

type qqAPI interface {
	WS(ctx context.Context, params map[string]string, body string) (*dto.WebsocketAP, error)
	PostGroupMessage(
		ctx context.Context, groupID string, msg dto.APIMessage, opt ...options.Option,
	) (*dto.Message, error)
	PostC2CMessage(
		ctx context.Context, userID string, msg dto.APIMessage, opt ...options.Option,
	) (*dto.Message, error)
	RetractGroupMessage(ctx context.Context, groupID, msgID string, opt ...options.Option) error
	RetractC2CMessage(ctx context.Context, userID, msgID string, opt ...options.Option) error
	PutInteraction(ctx context.Context, interactionID string, body string) error
	Transport(ctx context.Context, method, url string, body any) ([]byte, error)
}

type qqChatState struct {
	kind           string
	lastMsgID      string
	lastEventID    string
	eventExpiresAt time.Time
	msgSeqCounter  *atomic.Uint64
}

type QQChannel struct {
	*channels.BaseChannel
	bc         *config.Channel
	config     *config.QQSettings
	api        qqAPI
	bot        *goqqrobot.Bot
	ctx        context.Context
	cancel     context.CancelFunc
	downloadFn func(urlStr, filename string) string

	// Bounded per-chat routing and passive-reply state (lazily initialized).
	chatStatesOnce sync.Once
	chatStates     *channels.BoundedCache[string, *qqChatState]

	// Bounded TTL dedup cache (lazily initialized).
	dedupOnce sync.Once
	dedup     *channels.BoundedCache[string, struct{}]

	// Tracks which user may resolve each pending native approval button.
	approvals channels.ApprovalRequesterStore

	// Throttles tool progress messages per chat.
	toolProgressMu sync.Mutex
	toolProgressAt map[string]time.Time

	// done is closed on Stop to shut down the dedup janitor.
	done     chan struct{}
	stopOnce sync.Once
}

func NewQQChannel(bc *config.Channel, cfg *config.QQSettings, messageBus *bus.MessageBus) (*QQChannel, error) {
	base := channels.NewBaseChannel("qq", cfg, messageBus, bc.AllowFrom,
		channels.WithMaxMessageLength(cfg.MaxMessageLength),
		channels.WithGroupTrigger(bc.GroupTrigger),
		channels.WithReasoningChannelID(bc.ReasoningChannelID),
		channels.WithBotLanguage(bc.BotLanguage),
	)

	ch := &QQChannel{
		BaseChannel:    base,
		bc:             bc,
		config:         cfg,
		toolProgressAt: make(map[string]time.Time),
		done:           make(chan struct{}),
	}
	ch.SetOwner(ch)
	return ch, nil
}

func (c *QQChannel) Start(ctx context.Context) error {
	if c.config.AppID == "" || c.config.AppSecret.String() == "" {
		return fmt.Errorf("QQ app_id and app_secret not configured")
	}

	transport := "websocket"
	if c.config.QQWebhookMode() {
		transport = "webhook"
	}
	logger.InfoCF("qq", "Starting QQ bot", map[string]any{"transport": transport})

	// Reinitialize shutdown signal for clean restart.
	c.done = make(chan struct{})
	c.stopOnce = sync.Once{}

	// create child context
	c.ctx, c.cancel = context.WithCancel(ctx)

	// GoQQBot owns access-token acquisition/refresh and the HTTP transport for
	// both gateway and webhook modes.
	c.api = newGoQQAPI(c.config.AppID, c.config.AppSecret.String())

	if !c.config.QQWebhookMode() {
		bot, err := goqqrobot.NewWithConfig(c.gatewayConfig(), nil)
		if err != nil {
			return fmt.Errorf("failed to create QQ gateway bot: %w", err)
		}
		c.bot = bot
		dispatch := func(eventCtx *qqtypes.Context) error {
			if eventCtx == nil || eventCtx.Payload == nil {
				return nil
			}
			return c.dispatchGatewayEvent(string(eventCtx.Payload.T), eventCtx.Payload.D)
		}
		// Message events are covered by OnAnyMessage; interactions and
		// lifecycle events are registered explicitly below.
		bot.OnAnyMessage(dispatch)
		for _, eventID := range qqGatewayEventSubscriptions() {
			bot.OnEvent(eventID, dispatch)
		}
		go func() {
			if err := bot.Run(c.ctx); err != nil && c.ctx.Err() == nil {
				logger.ErrorCF("qq", "QQ gateway stopped", map[string]any{"error": err.Error()})
				c.SetRunning(false)
			}
		}()
	} else {
		logger.InfoCF("qq", "QQ webhook mode enabled", map[string]any{
			"path": c.config.QQWebhookPath(),
		})
	}

	// start dedup janitor goroutine
	go c.dedupJanitor()

	// Pre-register reasoning_channel_id as group chat if configured,
	// so outbound-only destinations are routed correctly.
	if c.bc.ReasoningChannelID != "" {
		c.setChatKind(c.bc.ReasoningChannelID, "group")
	}

	c.SetRunning(true)
	logger.InfoC("qq", "QQ bot started successfully")

	return nil
}

// gatewayConfig maps the channel settings onto GoQQBot's gateway config.
func (c *QQChannel) gatewayConfig() qqconfig.Config {
	cfg := qqconfig.DefaultConfig()
	cfg.Bot.AppId = c.config.AppID
	cfg.Bot.AppSecret = c.config.AppSecret.String()
	cfg.Connection.Mode = "websocket"
	intents := []string{"GROUP_AND_C2C_EVENT", "INTERACTION"}
	if c.notifyGroupEvents() {
		intents = append(intents, "GROUP_MEMBER_EVENT")
	}
	cfg.Connection.WebSocket.Intents = intents
	return *cfg
}

// qqGatewayEventSubscriptions lists non-message events routed through the same
// dispatcher. Message events are covered by OnAnyMessage.
func qqGatewayEventSubscriptions() []message.EventId {
	names := []string{
		"INTERACTION_CREATE",
		"GROUP_ADD_ROBOT", "GROUP_DEL_ROBOT",
		"GROUP_MEMBER_ADD", "GROUP_MEMBER_REMOVE", "GROUP_JOIN_REQUEST",
		"C2C_MSG_RECEIVE", "C2C_MSG_REJECT",
		"GROUP_MSG_RECEIVE", "GROUP_MSG_REJECT",
		"FRIEND_ADD", "FRIEND_DEL",
	}
	out := make([]message.EventId, 0, len(names))
	for _, name := range names {
		out = append(out, message.EventId(name))
	}
	return out
}

func (c *QQChannel) Stop(ctx context.Context) error {
	logger.InfoC("qq", "Stopping QQ bot")
	c.SetRunning(false)
	c.approvals.Clear()

	// Signal the dedup janitor to stop (idempotent).
	c.stopOnce.Do(func() { close(c.done) })

	if c.cancel != nil {
		c.cancel()
	}

	return nil
}

func (c *QQChannel) dedupCache() *channels.BoundedCache[string, struct{}] {
	c.dedupOnce.Do(func() {
		c.dedup = channels.NewBoundedCache[string, struct{}](dedupMaxSize, dedupTTL)
	})
	return c.dedup
}

func (c *QQChannel) chatStateCache() *channels.BoundedCache[string, *qqChatState] {
	c.chatStatesOnce.Do(func() {
		c.chatStates = channels.NewBoundedCache[string, *qqChatState](qqChatStateMaxSize, 0)
	})
	return c.chatStates
}

func cloneQQChatState(old *qqChatState, exists bool) *qqChatState {
	if !exists || old == nil {
		return &qqChatState{}
	}
	cp := *old
	return &cp
}

func (c *QQChannel) mutateChatState(chatID string, refreshOrder bool, fn func(s *qqChatState)) {
	if chatID == "" {
		return
	}
	c.chatStateCache().Mutate(chatID, refreshOrder, func(old *qqChatState, exists bool) (*qqChatState, bool) {
		next := cloneQQChatState(old, exists)
		fn(next)
		return next, true
	})
}

func (c *QQChannel) setChatKind(chatID, kind string) {
	if kind == "" {
		return
	}
	c.mutateChatState(chatID, true, func(s *qqChatState) {
		s.kind = kind
	})
}

// getChatKind returns the chat type for a given chatID ("group" or "direct").
// Unknown chatIDs default to "group" and log a warning, since QQ group IDs are
// more common as outbound-only destinations (e.g. reasoning_channel_id).
func (c *QQChannel) getChatKind(chatID string) string {
	if st, ok := c.chatStateCache().Peek(chatID); ok && st != nil && st.kind != "" {
		return st.kind
	}
	logger.DebugCF("qq", "Unknown chat type for chatID, defaulting to group", map[string]any{
		"chat_id": chatID,
	})
	return "group"
}

func (c *QQChannel) getLastMsgID(chatID string) string {
	if st, ok := c.chatStateCache().Peek(chatID); ok && st != nil {
		return st.lastMsgID
	}
	return ""
}

func (c *QQChannel) setLastEventID(chatID, eventID string) {
	c.mutateChatState(chatID, true, func(s *qqChatState) {
		s.lastEventID = eventID
		if eventID == "" {
			s.eventExpiresAt = time.Time{}
			return
		}
		s.eventExpiresAt = time.Now().Add(qqEventIDTTL)
	})
}

func (c *QQChannel) getLastEventID(chatID string) (string, bool) {
	st, ok := c.chatStateCache().Peek(chatID)
	if !ok || st == nil || st.lastEventID == "" {
		return "", false
	}
	now := time.Now()
	if !st.eventExpiresAt.IsZero() && !st.eventExpiresAt.After(now) {
		eventID := st.lastEventID
		c.mutateChatState(chatID, false, func(s *qqChatState) {
			if s.lastEventID == eventID && !s.eventExpiresAt.IsZero() && !s.eventExpiresAt.After(now) {
				s.lastEventID = ""
				s.eventExpiresAt = time.Time{}
			}
		})
		return "", false
	}
	return st.lastEventID, true
}

func (c *QQChannel) hasLastEventID(chatID string) bool {
	_, ok := c.getLastEventID(chatID)
	return ok
}

func (c *QQChannel) resetMsgSeqCounter(chatID string) {
	c.mutateChatState(chatID, true, func(s *qqChatState) {
		s.msgSeqCounter = newSeqCounter()
	})
}

func newSeqCounter() *atomic.Uint64 {
	return new(atomic.Uint64)
}

func (c *QQChannel) receiveAllGroupMessages() bool {
	return c != nil && c.config != nil && c.config.ReceiveAllGroupMessages
}

func (c *QQChannel) notifyGroupEvents() bool {
	return c != nil && c.config != nil && c.config.NotifyGroupEvents
}

// rememberEventID keeps an interaction ID available for passive replies and
// expires it, so later ordinary messages in the same chat do not reuse it.
func (c *QQChannel) rememberEventID(chatID, eventID string) {
	if chatID == "" || eventID == "" {
		return
	}
	c.setLastEventID(chatID, eventID)
}

func (c *QQChannel) Send(ctx context.Context, msg bus.OutboundMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}

	chatID, kindHint, normErr := normalizeOutboundChatID(msg.ChatID)
	if normErr != nil {
		logger.ErrorCF("qq", "Rejected outbound message with invalid chat id", map[string]any{
			"chat_id": msg.ChatID,
			"error":   normErr.Error(),
		})
		return nil, fmt.Errorf("qq send: %v: %w", normErr, channels.ErrSendFailed)
	}
	if chatID != msg.ChatID {
		logger.WarnCF("qq", "Normalized session-scoped chat id for QQ send", map[string]any{
			"raw_chat_id": msg.ChatID,
			"chat_id":     chatID,
			"chat_kind":   kindHint,
		})
	}
	if kindHint != "" {
		c.setChatKind(chatID, kindHint)
	}
	if hint := normalizeChatKind(msg.Context.ChatType); hint != "" {
		c.setChatKind(chatID, hint)
	}
	msg.ChatID = chatID

	chatKind := c.getChatKind(chatID)

	if isQQToolFeedback(msg) {
		if !qqToolProgressEnabled {
			return nil, nil
		}
		if !c.allowToolProgress(chatID) {
			return nil, nil
		}
		msg.Content = qqToolProgressText(msg.Content)
		if strings.TrimSpace(msg.Content) == "" {
			return nil, nil
		}
	}

	// Build message with content.
	msgToCreate := &dto.MessageToCreate{
		Content: msg.Content,
		MsgType: dto.TextMsg,
	}

	// Use Markdown message type if enabled in config.
	useMarkdown := c.config.SendMarkdown
	if useMarkdown {
		msgToCreate.MsgType = dto.MarkdownMsg
		msgToCreate.Markdown = &dto.Markdown{
			Content: msg.Content,
		}
		// Clear plain content to avoid sending duplicate text.
		msgToCreate.Content = ""
	}

	c.applyPassiveReplyMetadata(chatID, msgToCreate)

	// Sanitize URLs in group messages to avoid QQ's URL blacklist rejection.
	c.sanitizeQQOutboundURLs(chatKind, msgToCreate)

	// Route to group or C2C.
	var (
		sentMsg *dto.Message
		err     error
	)
	if chatKind == "group" {
		sentMsg, err = c.api.PostGroupMessage(ctx, chatID, msgToCreate)
	} else {
		sentMsg, err = c.api.PostC2CMessage(ctx, chatID, msgToCreate)
	}

	if err != nil && useMarkdown {
		logger.WarnCF("qq", "Markdown send rejected, falling back to plain text", map[string]any{
			"chat_id":   chatID,
			"chat_kind": chatKind,
			"error":     err.Error(),
		})
		return c.sendPlainTextFallback(ctx, chatKind, chatID, msg.Content)
	}
	if err != nil {
		logger.ErrorCF("qq", "Failed to send message", map[string]any{
			"chat_id":   chatID,
			"chat_kind": chatKind,
			"error":     err.Error(),
		})
		return nil, fmt.Errorf("qq send: %w", channels.ErrTemporary)
	}

	if sentMsg == nil {
		return nil, nil
	}
	return []string{sentMsg.ID}, nil
}

func (c *QQChannel) sanitizeQQOutboundURLs(chatKind string, msg *dto.MessageToCreate) {
	if chatKind != "group" {
		return
	}
	if msg.Content != "" {
		msg.Content = sanitizeURLs(msg.Content)
	}
	if msg.Markdown != nil && msg.Markdown.Content != "" {
		msg.Markdown.Content = sanitizeURLs(msg.Markdown.Content)
	}
}

// sendPlainTextFallback sends the Markdown-rejected content as one or more
// plain-text messages, preserving passive-reply metadata per chunk.
func (c *QQChannel) sendPlainTextFallback(
	ctx context.Context,
	chatKind, chatID, content string,
) ([]string, error) {
	limit := qqDefaultTextChunkSize
	if c.config != nil && c.config.MaxMessageLength > 0 {
		limit = c.config.MaxMessageLength
	}

	var ids []string
	for _, chunk := range splitQQText(content, limit) {
		msg := &dto.MessageToCreate{
			Content: chunk,
			MsgType: dto.TextMsg,
		}
		c.applyPassiveReplyMetadata(chatID, msg)
		c.sanitizeQQOutboundURLs(chatKind, msg)

		var (
			sent *dto.Message
			err  error
		)
		if chatKind == "group" {
			sent, err = c.api.PostGroupMessage(ctx, chatID, msg)
		} else {
			sent, err = c.api.PostC2CMessage(ctx, chatID, msg)
		}
		if err != nil {
			logger.ErrorCF("qq", "Plain-text fallback failed", map[string]any{
				"chat_id":   chatID,
				"chat_kind": chatKind,
				"error":     err.Error(),
			})
			return nil, fmt.Errorf("qq send: %w", channels.ErrTemporary)
		}
		if sent != nil && sent.ID != "" {
			ids = append(ids, sent.ID)
		}
	}
	return ids, nil
}

func isQQToolFeedback(msg bus.OutboundMessage) bool {
	if len(msg.Context.Raw) == 0 {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(msg.Context.Raw["message_kind"]), "tool_feedback")
}

// qqToolProgressText keeps only the first line of tool feedback so groups see
// a compact "🔧 tool" indicator instead of full arguments.
func qqToolProgressText(content string) string {
	line := strings.TrimSpace(content)
	if idx := strings.IndexAny(line, "\r\n"); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if line == "" {
		return ""
	}
	if !strings.HasPrefix(line, "🔧") {
		line = "🔧 " + line
	}
	return line
}

func (c *QQChannel) allowToolProgress(chatID string) bool {
	c.toolProgressMu.Lock()
	defer c.toolProgressMu.Unlock()

	now := time.Now()
	if c.toolProgressAt == nil {
		c.toolProgressAt = make(map[string]time.Time)
	}
	if last, ok := c.toolProgressAt[chatID]; ok && now.Sub(last) < qqToolProgressInterval {
		return false
	}
	c.toolProgressAt[chatID] = now
	return true
}

// splitQQText splits content on rune boundaries, preferring newlines so long
// fallback replies stay readable.
func splitQQText(content string, limit int) []string {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil
	}
	if limit <= 0 {
		return []string{content}
	}
	runes := []rune(content)
	if len(runes) <= limit {
		return []string{content}
	}

	var chunks []string
	for len(runes) > limit {
		cut := limit
		for i := limit - 1; i > limit/2; i-- {
			if runes[i] == '\n' {
				cut = i + 1
				break
			}
		}
		chunk := strings.TrimRight(string(runes[:cut]), "\n")
		if strings.TrimSpace(chunk) != "" {
			chunks = append(chunks, chunk)
		}
		runes = runes[cut:]
	}
	if rest := strings.TrimSpace(string(runes)); rest != "" {
		chunks = append(chunks, rest)
	}
	return chunks
}

// StartTyping implements channels.TypingCapable.
// It sends an InputNotify (msg_type=6) immediately and re-sends every 8 seconds.
// The returned stop function is idempotent and cancels the goroutine.
func (c *QQChannel) StartTyping(ctx context.Context, chatID string) (func(), error) {
	normalized, kindHint, err := normalizeOutboundChatID(chatID)
	if err != nil {
		return func() {}, nil
	}
	chatID = normalized
	if kindHint != "" {
		c.setChatKind(chatID, kindHint)
	}

	// We need a stored msg_id for passive InputNotify; skip if none available.
	msgID := c.getLastMsgID(chatID)
	if msgID == "" {
		return func() {}, nil
	}

	chatKind := c.getChatKind(chatID)

	sendTyping := func(sendCtx context.Context) {
		typingMsg := &dto.MessageToCreate{
			MsgType: dto.InputNotifyMsg,
			MsgID:   msgID,
			InputNotify: &dto.InputNotify{
				InputType:   1,
				InputSecond: typingSeconds,
			},
		}

		var err error
		if chatKind == "group" {
			_, err = c.api.PostGroupMessage(sendCtx, chatID, typingMsg)
		} else {
			_, err = c.api.PostC2CMessage(sendCtx, chatID, typingMsg)
		}
		if err != nil {
			logger.DebugCF("qq", "Failed to send typing indicator", map[string]any{
				"chat_id": chatID,
				"error":   err.Error(),
			})
		}
	}

	// Send immediately.
	sendTyping(c.ctx)

	typingCtx, cancel := context.WithCancel(c.ctx)
	go channels.RunTypingLoop(typingCtx, nil, typingResend, 0, sendTyping)

	return cancel, nil
}

// SendMedia implements the channels.MediaSender interface.
// QQ group/C2C media sending is a two-step flow:
// 1. Upload media to /files using a remote URL or base64-encoded local bytes.
// 2. Send a msg_type=7 message using the returned file_info.
func (c *QQChannel) SendMedia(ctx context.Context, msg bus.OutboundMediaMessage) ([]string, error) {
	res := c.SendMediaResult(ctx, msg)
	if res.State == channels.DeliveryConfirmed {
		return res.MessageIDs, nil
	}
	if res.Err != nil {
		return res.MessageIDs, res.Err
	}
	return res.MessageIDs, fmt.Errorf("qq send media: %w", channels.ErrTemporary)
}

// SendMediaResult reports per-part results so the manager can retry only the
// attachments that were not confirmed.
func (c *QQChannel) SendMediaResult(ctx context.Context, msg bus.OutboundMediaMessage) channels.MediaSendResult {
	result := channels.MediaSendResult{State: channels.DeliveryFailed}
	if !c.IsRunning() {
		result.Err = channels.ErrNotRunning
		return result
	}

	chatID, kindHint, err := normalizeOutboundChatID(msg.ChatID)
	if err != nil {
		logger.ErrorCF("qq", "Rejected outbound media with invalid chat id", map[string]any{
			"chat_id": msg.ChatID,
			"error":   err.Error(),
		})
		result.Err = fmt.Errorf("qq send media: %v: %w", err, channels.ErrSendFailed)
		return result
	}
	if chatID != msg.ChatID {
		logger.WarnCF("qq", "Normalized session-scoped chat id for QQ media send", map[string]any{
			"raw_chat_id": msg.ChatID,
			"chat_id":     chatID,
			"chat_kind":   kindHint,
		})
	}
	if kindHint != "" {
		c.setChatKind(chatID, kindHint)
	}
	if hint := normalizeChatKind(msg.Context.ChatType); hint != "" {
		c.setChatKind(chatID, hint)
	}
	msg.ChatID = chatID
	chatKind := c.getChatKind(chatID)

	messageIDs := make([]string, 0, len(msg.Parts))
	for i, part := range msg.Parts {
		partID := part.PartID
		if partID == "" {
			partID = fmt.Sprintf("part-%d", i)
		}
		fileInfo, uploadErr := c.uploadMedia(ctx, chatKind, chatID, part)
		if uploadErr != nil {
			logger.ErrorCF("qq", "Failed to upload media", map[string]any{
				"type":    part.Type,
				"chat_id": chatID,
				"error":   uploadErr.Error(),
			})
			classified := classifyQQMediaError("upload", uploadErr)
			result.Err = classified
			result.FailedPart = i
			if len(messageIDs) > 0 {
				result.State = channels.DeliveryPartial
			} else if errors.Is(classified, channels.ErrOutcomeUnknown) {
				result.State = channels.DeliveryUnknown
			} else {
				result.State = channels.DeliveryFailed
			}
			result.MessageIDs = messageIDs
			result.Parts = append(result.Parts, channels.MediaPartResult{
				PartID: partID, Index: i, State: result.State, Err: classified,
			})
			return result
		}
		sentMsg, sendErr := c.sendUploadedMedia(ctx, chatKind, chatID, part, fileInfo)
		if sendErr != nil {
			logger.ErrorCF("qq", "Failed to send media", map[string]any{
				"type":    part.Type,
				"chat_id": chatID,
				"error":   sendErr.Error(),
			})
			classified := classifyQQMediaError("send", sendErr)
			result.Err = classified
			result.FailedPart = i
			if len(messageIDs) > 0 {
				result.State = channels.DeliveryPartial
			} else if errors.Is(classified, channels.ErrOutcomeUnknown) {
				result.State = channels.DeliveryUnknown
			} else {
				result.State = channels.DeliveryFailed
			}
			result.MessageIDs = messageIDs
			result.Parts = append(result.Parts, channels.MediaPartResult{
				PartID: partID, Index: i, State: result.State, Err: classified,
			})
			return result
		}
		var partIDs []string
		if sentMsg != nil && sentMsg.ID != "" {
			partIDs = []string{sentMsg.ID}
			messageIDs = append(messageIDs, sentMsg.ID)
		}
		result.Parts = append(result.Parts, channels.MediaPartResult{
			PartID: partID, Index: i, State: channels.DeliveryConfirmed, MessageIDs: partIDs,
		})
	}

	result.State = channels.DeliveryConfirmed
	result.MessageIDs = messageIDs
	return result
}

func classifyQQMediaError(stage string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, channels.ErrOutcomeUnknown),
		errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("qq %s media: %v: %w", stage, err, channels.ErrOutcomeUnknown)
	case errors.Is(err, channels.ErrSendFailed):
		if stage == "upload" {
			return err
		}
		return fmt.Errorf("qq send media: %w", err)
	default:
		return fmt.Errorf("qq send media: %v: %w", err, channels.ErrTemporary)
	}
}

type qqMediaUpload struct {
	FileType   uint64 `json:"file_type"`
	URL        string `json:"url,omitempty"`
	FileData   string `json:"file_data,omitempty"`
	FileName   string `json:"file_name,omitempty"`
	SrvSendMsg bool   `json:"srv_send_msg,omitempty"`
}

func (c *QQChannel) uploadMedia(
	ctx context.Context,
	chatKind, chatID string,
	part bus.MediaPart,
) ([]byte, error) {
	payload, err := c.buildMediaUpload(part)
	if err != nil {
		return nil, err
	}

	body, err := c.api.Transport(ctx, http.MethodPost, c.mediaUploadURL(chatKind, chatID), payload)
	if err != nil {
		return nil, err
	}

	var uploaded dto.Message
	if err := json.Unmarshal(body, &uploaded); err != nil {
		return nil, fmt.Errorf("qq decode media upload response: %w", err)
	}
	if len(uploaded.FileInfo) == 0 {
		return nil, fmt.Errorf("qq upload media: missing file_info")
	}

	return uploaded.FileInfo, nil
}

func (c *QQChannel) buildMediaUpload(part bus.MediaPart) (*qqMediaUpload, error) {
	payload := &qqMediaUpload{}

	mediaRef := part.Ref
	if isHTTPURL(mediaRef) {
		payload.FileType = qqFileType(c.outboundMediaType(part, ""))
		payload.URL = mediaRef
		payload.FileName = qqUploadFilename(part, mediaRef, payload.FileType)
		return payload, nil
	}

	store := c.GetMediaStore()
	if store == nil {
		return nil, fmt.Errorf("no media store available: %w", channels.ErrSendFailed)
	}

	resolved, meta, err := store.ResolveWithMeta(part.Ref)
	if err != nil {
		return nil, fmt.Errorf("qq resolve media ref %q: %v: %w", part.Ref, err, channels.ErrSendFailed)
	}
	if part.Filename == "" {
		part.Filename = meta.Filename
	}
	if part.ContentType == "" {
		part.ContentType = meta.ContentType
	}

	if isHTTPURL(resolved) {
		payload.FileType = qqFileType(c.outboundMediaType(part, ""))
		payload.URL = resolved
		payload.FileName = qqUploadFilename(part, resolved, payload.FileType)
		return payload, nil
	}

	payload.FileType = qqFileType(c.outboundMediaType(part, resolved))
	payload.FileName = qqUploadFilename(part, resolved, payload.FileType)

	if limitBytes := c.maxBase64FileSizeBytes(); limitBytes > 0 {
		info, statErr := os.Stat(resolved)
		if statErr != nil {
			return nil, fmt.Errorf("qq stat local media %q: %v: %w", resolved, statErr, channels.ErrSendFailed)
		}
		if info.Size() > limitBytes {
			return nil, fmt.Errorf(
				"qq local media %q exceeds max_base64_file_size_mib (%d > %d bytes): %w",
				resolved,
				info.Size(),
				limitBytes,
				channels.ErrSendFailed,
			)
		}
	}

	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, fmt.Errorf("qq read local media %q: %v: %w", resolved, err, channels.ErrSendFailed)
	}

	payload.FileData = base64.StdEncoding.EncodeToString(data)
	if payload.FileName == "" {
		payload.FileName = filepath.Base(resolved)
	}
	return payload, nil
}

func qqUploadFilename(part bus.MediaPart, resolved string, fileType uint64) string {
	if fileType != qqFileType("file") {
		return ""
	}
	if part.Filename != "" {
		return part.Filename
	}
	if isHTTPURL(resolved) {
		if parsed, err := url.Parse(resolved); err == nil {
			if base := path.Base(parsed.Path); base != "" && base != "." && base != "/" {
				return base
			}
		}
		return ""
	}

	if base := filepath.Base(resolved); base != "" && base != "." {
		return base
	}
	return ""
}

func (c *QQChannel) outboundMediaType(part bus.MediaPart, localPath string) string {
	if part.Type != "audio" && part.Type != "voice" {
		return part.Type
	}

	if localPath == "" {
		logger.InfoCF("qq", "Sending audio as file because duration is unavailable", map[string]any{
			"ref":      part.Ref,
			"filename": part.Filename,
		})
		return "file"
	}

	duration, ok, err := qqAudioDuration(localPath, part.Filename, part.ContentType)
	if err != nil {
		logger.WarnCF("qq", "Failed to detect audio duration, sending as file", map[string]any{
			"ref":      part.Ref,
			"filename": part.Filename,
			"error":    err.Error(),
		})
		return "file"
	}
	if !ok {
		logger.InfoCF("qq", "Sending audio as file because duration is unavailable", map[string]any{
			"ref":      part.Ref,
			"filename": part.Filename,
		})
		return "file"
	}
	if duration > qqVoiceMaxDuration {
		logger.InfoCF("qq", "Sending audio as file because it exceeds QQ voice limit", map[string]any{
			"ref":              part.Ref,
			"filename":         part.Filename,
			"duration_seconds": duration.Seconds(),
			"limit_seconds":    qqVoiceMaxDuration.Seconds(),
		})
		return "file"
	}

	return "audio"
}

func (c *QQChannel) sendUploadedMedia(
	ctx context.Context,
	chatKind, chatID string,
	part bus.MediaPart,
	fileInfo []byte,
) (*dto.Message, error) {
	msg := &dto.MessageToCreate{
		Content: part.Caption,
		MsgType: dto.RichMediaMsg,
		Media: &dto.MediaInfo{
			FileInfo: fileInfo,
		},
	}
	c.applyPassiveReplyMetadata(chatID, msg)

	if chatKind == "group" && msg.Content != "" {
		msg.Content = sanitizeURLs(msg.Content)
	}

	if chatKind == "group" {
		sentMsg, err := c.api.PostGroupMessage(ctx, chatID, msg)
		return sentMsg, err
	}
	sentMsg, err := c.api.PostC2CMessage(ctx, chatID, msg)
	return sentMsg, err
}

func (c *QQChannel) applyPassiveReplyMetadata(chatID string, msg *dto.MessageToCreate) {
	eventID, hasEvent := c.getLastEventID(chatID)
	st, ok := c.chatStateCache().Peek(chatID)
	if !ok || st == nil {
		return
	}

	// Interaction callbacks must be answered with event_id, not msg_id.
	if hasEvent {
		msg.EventID = eventID
		if st.msgSeqCounter != nil {
			msg.MsgSeq = uint32(st.msgSeqCounter.Add(1))
		}
		return
	}

	if st.lastMsgID != "" {
		msg.MsgID = st.lastMsgID
		// Increment msg_seq atomically for multi-part replies.
		if st.msgSeqCounter != nil {
			msg.MsgSeq = uint32(st.msgSeqCounter.Add(1))
		}
	}
}

// mediaUploadURL returns the relative upload path; the GoQQBot API client
// joins it onto its own base URL.
func (c *QQChannel) mediaUploadURL(chatKind, chatID string) string {
	if chatKind == "group" {
		return fmt.Sprintf("/v2/groups/%s/files", chatID)
	}
	return fmt.Sprintf("/v2/users/%s/files", chatID)
}

func qqFileType(partType string) uint64 {
	switch partType {
	case "image":
		return 1
	case "video":
		return 2
	case "audio":
		return 3
	default:
		return 4
	}
}

func (c *QQChannel) maxBase64FileSizeBytes() int64 {
	if c.config == nil {
		return 0
	}
	if c.config.MaxBase64FileSizeMiB <= 0 {
		return 0
	}
	return c.config.MaxBase64FileSizeMiB * bytesPerMiB
}

func (c *QQChannel) accountID() string {
	if c.config == nil {
		return ""
	}
	return c.config.AppID
}

// handleC2CMessage handles SDK C2C events. The live WebSocket/webhook path uses
// the raw parser in registerC2CRawHandler so platform ASR fields are preserved;
// this adapter remains for SDK callers and tests.
func (c *QQChannel) extractInboundAttachments(
	chatID, messageID string,
	attachments []*dto.MessageAttachment,
) ([]string, []string) {
	if len(attachments) == 0 {
		return nil, nil
	}

	scope := channels.BuildMediaScope("qq", chatID, messageID)
	mediaPaths := make([]string, 0, len(attachments))
	notes := make([]string, 0, len(attachments))

	storeMedia := func(localPath string, attachment *dto.MessageAttachment) string {
		if store := c.GetMediaStore(); store != nil {
			ref, err := store.Store(localPath, media.MediaMeta{
				Filename:      qqAttachmentFilename(attachment),
				ContentType:   attachment.ContentType,
				Source:        "qq",
				CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
			}, scope)
			if err == nil {
				return ref
			}
		}
		return localPath
	}

	for _, attachment := range attachments {
		if attachment == nil {
			continue
		}

		filename := qqAttachmentFilename(attachment)
		if localPath := c.downloadAttachment(attachment.URL, filename); localPath != "" {
			mediaPaths = append(mediaPaths, storeMedia(localPath, attachment))
		} else if attachment.URL != "" {
			mediaPaths = append(mediaPaths, attachment.URL)
		}

		notes = append(notes, qqAttachmentNote(attachment))
	}

	return mediaPaths, notes
}

func (c *QQChannel) downloadAttachment(urlStr, filename string) string {
	if urlStr == "" {
		return ""
	}
	if c.downloadFn != nil {
		return c.downloadFn(urlStr, filename)
	}

	return utils.DownloadFile(urlStr, filename, utils.DownloadOptions{
		LoggerPrefix: "qq",
		ExtraHeaders: c.downloadHeaders(),
	})
}

func (c *QQChannel) downloadHeaders() map[string]string {
	headers := map[string]string{}

	if c.config.AppID != "" {
		headers["X-Union-Appid"] = c.config.AppID
	}

	if api, ok := c.api.(*goqqAPI); ok && api != nil {
		if tk, err := api.client.AccessToken(context.Background()); err == nil && tk != "" {
			headers["Authorization"] = "QQBot " + tk
		}
	}

	if len(headers) == 0 {
		return nil
	}
	return headers
}

func qqAttachmentFilename(attachment *dto.MessageAttachment) string {
	if attachment == nil {
		return "attachment"
	}
	if attachment.FileName != "" {
		return attachment.FileName
	}
	if attachment.URL != "" {
		if parsed, err := url.Parse(attachment.URL); err == nil {
			if base := path.Base(parsed.Path); base != "" && base != "." && base != "/" {
				return base
			}
		}
	}

	switch qqAttachmentKind(attachment) {
	case "image":
		return "image"
	case "audio":
		return "audio"
	case "video":
		return "video"
	default:
		return "attachment"
	}
}

func qqAttachmentKind(attachment *dto.MessageAttachment) string {
	if attachment == nil {
		return "file"
	}

	contentType := strings.ToLower(attachment.ContentType)
	filename := strings.ToLower(attachment.FileName)

	switch {
	case strings.HasPrefix(contentType, "image/"):
		return "image"
	case strings.HasPrefix(contentType, "video/"):
		return "video"
	case strings.HasPrefix(contentType, "audio/"), contentType == "application/ogg", contentType == "application/x-ogg":
		return "audio"
	}

	switch filepath.Ext(filename) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".svg":
		return "image"
	case ".mp4", ".avi", ".mov", ".webm", ".mkv":
		return "video"
	case ".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac", ".wma", ".opus", ".silk":
		return "audio"
	default:
		return "file"
	}
}

func qqAttachmentNote(attachment *dto.MessageAttachment) string {
	filename := qqAttachmentFilename(attachment)

	switch qqAttachmentKind(attachment) {
	case "image":
		return fmt.Sprintf("[image: %s]", filename)
	case "audio":
		return fmt.Sprintf("[audio: %s]", filename)
	case "video":
		return fmt.Sprintf("[video: %s]", filename)
	default:
		return fmt.Sprintf("[file: %s]", filename)
	}
}

// isDuplicate checks whether a message has been seen within the TTL window.
func (c *QQChannel) isDuplicate(messageID string) bool {
	return !c.dedupCache().AddIfAbsent(messageID, struct{}{})
}

// dedupJanitor periodically evicts expired entries from the dedup cache.
func (c *QQChannel) dedupJanitor() {
	ticker := time.NewTicker(dedupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			c.dedupCache().PurgeExpired()
		}
	}
}

func (c *QQChannel) recordChatState(chatID, kind, msgID string, counter *atomic.Uint64) {
	c.mutateChatState(chatID, true, func(s *qqChatState) {
		s.kind = kind
		s.lastMsgID = msgID
		s.lastEventID = ""
		s.eventExpiresAt = time.Time{}
		s.msgSeqCounter = counter
	})
}

// isHTTPURL returns true if s starts with http:// or https://.
func isHTTPURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

func appendContent(content, suffix string) string {
	if suffix == "" {
		return content
	}
	if content == "" {
		return suffix
	}
	return content + "\n" + suffix
}

// urlPattern matches URLs with explicit http(s):// scheme.
// Only scheme-prefixed URLs are matched to avoid false positives on bare text
// like version numbers (e.g., "1.2.3") or domain-like fragments.
var urlPattern = regexp.MustCompile(
	`(?i)` +
		`https?://` + // required scheme
		`(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+` + // domain parts
		`[a-zA-Z]{2,}` + // TLD
		`(?:[/?#]\S*)?`, // optional path/query/fragment
)

// sanitizeURLs replaces dots in URL domains with "。" (fullwidth period)
// to prevent QQ's URL blacklist from rejecting the message.
func sanitizeURLs(text string) string {
	return urlPattern.ReplaceAllStringFunc(text, func(match string) string {
		// Split into scheme + rest (scheme is always present).
		idx := strings.Index(match, "://")
		scheme := match[:idx+3]
		rest := match[idx+3:]

		// Find where the domain ends (first / ? or #).
		domainEnd := len(rest)
		for i, ch := range rest {
			if ch == '/' || ch == '?' || ch == '#' {
				domainEnd = i
				break
			}
		}

		domain := rest[:domainEnd]
		path := rest[domainEnd:]

		// Replace dots in domain only.
		domain = strings.ReplaceAll(domain, ".", "。")

		return scheme + domain + path
	})
}

// VoiceCapabilities returns the voice capabilities of the channel.
func (c *QQChannel) VoiceCapabilities() channels.VoiceCapabilities {
	return channels.VoiceCapabilities{ASR: true, TTS: true}
}
