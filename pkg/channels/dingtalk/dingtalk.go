// PicoClaw - Ultra-lightweight personal AI agent
// DingTalk channel implementation using Stream Mode

package dingtalk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/open-dingtalk/dingtalk-stream-sdk-go/chatbot"
	"github.com/open-dingtalk/dingtalk-stream-sdk-go/client"
	dinglog "github.com/open-dingtalk/dingtalk-stream-sdk-go/logger"

	"github.com/sipeed/picoclaw/pkg/bottext"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/commands"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/utils"
)

// DingTalkChannel implements the Channel interface for DingTalk (钉钉)
// It uses WebSocket for receiving messages via stream mode and API for sending
type DingTalkChannel struct {
	*channels.BaseChannel
	config       *config.DingTalkSettings
	clientID     string
	clientSecret string
	streamClient *client.StreamClient
	ctx          context.Context
	cancel       context.CancelFunc
	// Map to store session webhooks for each chat
	sessionWebhooks sync.Map // chatID -> sessionWebhook
	// api drives access-token, media, AI card and robot message calls.
	api *apiClient
	// remoteMediaClient is only set by unit tests to stub outbound remote fetches.
	remoteMediaClient *http.Client
	// now is injectable so streaming throttle tests do not have to sleep.
	now func() time.Time
}

// NewDingTalkChannel creates a new DingTalk channel instance
func NewDingTalkChannel(
	bc *config.Channel,
	cfg *config.DingTalkSettings,
	messageBus *bus.MessageBus,
) (*DingTalkChannel, error) {
	if cfg.ClientID == "" || cfg.ClientSecret.String() == "" {
		return nil, fmt.Errorf("dingtalk client_id and client_secret are required")
	}

	// Set the logger for the Stream SDK
	dinglog.SetLogger(logger.NewLogger("dingtalk"))

	base := channels.NewBaseChannel("dingtalk", cfg, messageBus, bc.AllowFrom,
		channels.WithMaxMessageLength(20000),
		channels.WithGroupTrigger(bc.GroupTrigger),
		channels.WithReasoningChannelID(bc.ReasoningChannelID),
		channels.WithBotLanguage(bc.BotLanguage),
	)

	ch := &DingTalkChannel{
		BaseChannel:  base,
		config:       cfg,
		clientID:     cfg.ClientID,
		clientSecret: cfg.ClientSecret.String(),
		api:          newAPIClient(cfg.ClientID, cfg.ClientSecret.String()),
		now:          time.Now,
	}
	ch.SetOwner(ch)
	return ch, nil
}

// Start initializes the DingTalk channel with Stream Mode
func (c *DingTalkChannel) Start(ctx context.Context) error {
	logger.InfoC("dingtalk", "Starting DingTalk channel (Stream Mode)...")

	c.ctx, c.cancel = context.WithCancel(ctx)

	// Create credential config
	cred := client.NewAppCredentialConfig(c.clientID, c.clientSecret)

	// Create the stream client with options
	c.streamClient = client.NewStreamClient(
		client.WithAppCredential(cred),
		client.WithAutoReconnect(true),
	)

	// Register chatbot callback handler (IChatBotMessageHandler is a function type)
	c.streamClient.RegisterChatBotCallbackRouter(c.onChatBotMessageReceived)

	// Start the stream client
	if err := c.streamClient.Start(c.ctx); err != nil {
		return fmt.Errorf("failed to start stream client: %w", err)
	}

	c.SetRunning(true)
	logger.InfoC("dingtalk", "DingTalk channel started (Stream Mode)")
	return nil
}

// Stop gracefully stops the DingTalk channel
func (c *DingTalkChannel) Stop(ctx context.Context) error {
	logger.InfoC("dingtalk", "Stopping DingTalk channel...")

	if c.cancel != nil {
		c.cancel()
	}

	if c.streamClient != nil {
		c.streamClient.Close()
	}

	c.SetRunning(false)
	logger.InfoC("dingtalk", "DingTalk channel stopped")
	return nil
}

// Send sends a message to DingTalk via the chatbot reply API.
//
// Markdown is attempted first (session webhook, then robot API as a fallback)
// and plain text is used when the platform rejects markdown. Long content is
// split so every chunk stays below the configured message limit.
func (c *DingTalkChannel) Send(ctx context.Context, msg bus.OutboundMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}

	content := msg.Content
	if strings.TrimSpace(content) == "" {
		return nil, nil
	}

	chunks := channels.SplitMessage(content, c.MaxMessageLength())
	if len(chunks) == 0 {
		chunks = []string{content}
	}

	logger.DebugCF("dingtalk", "Sending message", map[string]any{
		"chat_id": msg.ChatID,
		"chunks":  len(chunks),
		"preview": utils.Truncate(content, 100),
	})

	for _, chunk := range chunks {
		if err := c.sendChunk(ctx, msg, chunk); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// sendChunk delivers one already-split message chunk. It prefers the session
// webhook captured from the inbound event and falls back to the robot API when
// no webhook is available (for example after a restart).
func (c *DingTalkChannel) sendChunk(ctx context.Context, msg bus.OutboundMessage, chunk string) error {
	if webhook, ok := c.sessionWebhook(msg.ChatID); ok {
		return c.SendDirectReply(ctx, webhook, chunk)
	}

	if c.robotConfigured() {
		chatType := c.chatTypeFor(msg.ChatID, msg.Context.ChatType)
		if c.textReplyFormat() {
			if err := c.sendRobotText(ctx, msg.ChatID, chatType, chunk); err != nil {
				return fmt.Errorf("dingtalk send: robot text failed: %w", err)
			}
			return nil
		}
		markdownErr := c.sendRobotMarkdown(ctx, msg.ChatID, chatType, chunk)
		if markdownErr == nil {
			return nil
		}
		textErr := c.sendRobotText(ctx, msg.ChatID, chatType, chunk)
		if textErr != nil {
			return fmt.Errorf(
				"dingtalk send: robot markdown failed (%v), text failed (%v): %w",
				markdownErr,
				textErr,
				channels.ErrTemporary,
			)
		}
		return nil
	}

	return fmt.Errorf("no session_webhook or robot_code found for chat %s, cannot send message", msg.ChatID)
}

// textReplyFormat reports whether reply_format=text is configured. Any other
// value keeps the historical markdown-first behaviour.
func (c *DingTalkChannel) textReplyFormat() bool {
	return c != nil && c.config != nil &&
		strings.EqualFold(strings.TrimSpace(c.config.ReplyFormat), "text")
}

func (c *DingTalkChannel) sessionWebhook(chatID string) (string, bool) {
	raw, ok := c.sessionWebhooks.Load(chatID)
	if !ok {
		return "", false
	}
	webhook, ok := raw.(string)
	if !ok || strings.TrimSpace(webhook) == "" {
		return "", false
	}
	return webhook, true
}

func (c *DingTalkChannel) robotConfigured() bool {
	return c != nil && c.config != nil && strings.TrimSpace(c.config.RobotCode) != ""
}

// chatTypeFor resolves group/direct for robot calls. Inbound events normally
// set ChatType; the conversation-id prefix is only a best-effort fallback.
func (c *DingTalkChannel) chatTypeFor(chatID, contextChatType string) string {
	chatType := strings.ToLower(strings.TrimSpace(contextChatType))
	switch chatType {
	case "group", "direct":
		return chatType
	}
	if strings.HasPrefix(strings.TrimSpace(chatID), "cid") {
		return "group"
	}
	return "direct"
}

func (c *DingTalkChannel) sendRobotMarkdown(ctx context.Context, chatID, chatType, content string) error {
	return c.api.sendRobotMessage(ctx, c.config.RobotCode, chatID, chatType, "sampleMarkdown", map[string]any{
		"title": "PicoClaw",
		"text":  content,
	})
}

func (c *DingTalkChannel) sendRobotText(ctx context.Context, chatID, chatType, content string) error {
	return c.api.sendRobotMessage(ctx, c.config.RobotCode, chatID, chatType, "sampleText", map[string]any{
		"content": content,
	})
}

// onChatBotMessageReceived implements the IChatBotMessageHandler function signature
// This is called by the Stream SDK when a new message arrives
// IChatBotMessageHandler is: func(c context.Context, data *chatbot.BotCallbackDataModel) ([]byte, error)
func (c *DingTalkChannel) onChatBotMessageReceived(
	ctx context.Context,
	data *chatbot.BotCallbackDataModel,
) ([]byte, error) {
	if data == nil {
		return nil, nil
	}

	// Extract message content from Text field
	content := strings.TrimSpace(data.Text.Content)
	if content == "" {
		// Try to extract from Content interface{} if Text is empty
		if contentMap, ok := data.Content.(map[string]any); ok {
			if textContent, ok := contentMap["content"].(string); ok {
				content = strings.TrimSpace(textContent)
			}
		}
	}

	if content == "" {
		return nil, nil // Ignore empty messages
	}

	senderID := strings.TrimSpace(data.SenderStaffId)
	if senderID == "" {
		senderID = strings.TrimSpace(data.SenderId)
	}
	senderNick := strings.TrimSpace(data.SenderNick)

	chatID := strings.TrimSpace(data.ConversationId)
	if chatID == "" && data.ConversationType == "1" {
		// Fallback for direct chats when conversation_id is absent.
		chatID = senderID
	}
	if chatID == "" {
		return nil, nil
	}

	metadata := map[string]string{
		"sender_name":       senderNick,
		"conversation_id":   data.ConversationId,
		"conversation_type": data.ConversationType,
		"platform":          "dingtalk",
		"session_webhook":   data.SessionWebhook,
	}

	// Build sender info before group trigger filtering so unauthorized senders
	// never trigger group history capture or webhook caching.
	platformID := senderID
	if platformID == "" {
		platformID = chatID
	}
	resolvedSenderID := senderID
	if resolvedSenderID == "" {
		resolvedSenderID = platformID
	}
	sender := bus.SenderInfo{
		Platform:    "dingtalk",
		PlatformID:  platformID,
		CanonicalID: identity.BuildCanonicalID("dingtalk", platformID),
		DisplayName: senderNick,
	}

	var (
		chatType    string
		isMentioned bool
	)
	if data.ConversationType == "1" {
		chatType = "direct"
		if !c.AuthorizeDM(ctx, sender, func(replyCtx context.Context, text string) error {
			return c.sendWebhookText(replyCtx, data.SessionWebhook, text)
		}) {
			return nil, nil
		}
	} else {
		chatType = "group"
		if !c.IsAllowedSender(sender) {
			return nil, nil
		}
		isMentioned = data.IsInAtList
		if isMentioned {
			content = stripLeadingAtMentions(content)
		}
		// In group chats, apply unified group trigger filtering
		respond, cleaned := c.ShouldRespondInGroup(isMentioned, content)
		if !respond {
			c.CaptureGroupHistory(chatID, content, nil, bus.InboundContext{
				Channel:   c.Name(),
				ChatID:    chatID,
				ChatType:  "group",
				SenderID:  resolvedSenderID,
				MessageID: strings.TrimSpace(data.MsgId),
				Mentioned: isMentioned,
				Raw:       metadata,
			}, sender)
			return nil, nil
		}
		content = cleaned
	}

	logger.DebugCF("dingtalk", "Received message", map[string]any{
		"sender_nick": senderNick,
		"sender_id":   senderID,
		"preview":     utils.Truncate(content, 50),
	})

	// Store the session webhook only after authorization succeeds.
	if _, exists := c.sessionWebhooks.Load(chatID); !exists {
		const maxSessionWebhooks = 1024
		count := 0
		c.sessionWebhooks.Range(func(_, _ any) bool {
			count++
			return count < maxSessionWebhooks
		})
		if count >= maxSessionWebhooks {
			evict := maxSessionWebhooks / 4
			c.sessionWebhooks.Range(func(k, _ any) bool {
				c.sessionWebhooks.Delete(k)
				evict--
				return evict > 0
			})
		}
	}
	c.sessionWebhooks.Store(chatID, data.SessionWebhook)

	// card_menu renders /menu as an AI Card before the command reaches the
	// agent. Card failures fall through so /menu still replies as text.
	if c.cardMenuEnabled() && isDingTalkMenuCommand(content) {
		if c.sendMenuCard(ctx, chatID, chatType) {
			return nil, nil
		}
	}

	inboundCtx := bus.InboundContext{
		Channel:   c.Name(),
		ChatID:    chatID,
		ChatType:  chatType,
		SenderID:  resolvedSenderID,
		MessageID: strings.TrimSpace(data.MsgId),
		Mentioned: isMentioned,
		Raw:       metadata,
	}
	if data.SessionWebhook != "" {
		inboundCtx.ReplyHandles = map[string]string{
			"session_webhook": data.SessionWebhook,
		}
	}

	c.HandleInboundContext(ctx, chatID, content, nil, inboundCtx, sender)

	// Return nil to indicate we've handled the message asynchronously
	// The response will be sent through the message bus
	return nil, nil
}

// SendDirectReply sends a direct reply using the session webhook. The
// configured reply_format decides between plain text and markdown (which falls
// back to text when the platform rejects it).
func (c *DingTalkChannel) SendDirectReply(ctx context.Context, sessionWebhook, content string) error {
	if c.textReplyFormat() {
		if err := c.sendWebhookText(ctx, sessionWebhook, content); err != nil {
			return fmt.Errorf("dingtalk send: text failed: %w", err)
		}
		return nil
	}

	markdownErr := c.sendWebhookMarkdown(ctx, sessionWebhook, content)
	if markdownErr == nil {
		return nil
	}

	if textErr := c.sendWebhookText(ctx, sessionWebhook, content); textErr != nil {
		return fmt.Errorf(
			"dingtalk send: markdown failed (%v), text failed (%v): %w",
			markdownErr,
			textErr,
			channels.ErrTemporary,
		)
	}
	return nil
}

// sendWebhookMarkdown delivers markdown without the plain-text fallback. Media
// delivery uses it to detect whether markdown image references are supported.
func (c *DingTalkChannel) sendWebhookMarkdown(ctx context.Context, sessionWebhook, content string) error {
	return c.postWebhook(ctx, sessionWebhook, map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"title": dingTalkCardTitle,
			"text":  content,
		},
	})
}

func (c *DingTalkChannel) sendWebhookText(ctx context.Context, sessionWebhook, content string) error {
	return c.postWebhook(ctx, sessionWebhook, map[string]any{
		"msgtype": "text",
		"text":    map[string]string{"content": content},
	})
}

// postWebhook posts a session webhook payload and treats a non-zero errcode as
// a failure even when the HTTP status is 200.
func (c *DingTalkChannel) postWebhook(ctx context.Context, sessionWebhook string, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("dingtalk webhook: encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sessionWebhook, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("dingtalk webhook: create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "*/*")

	resp, err := c.api.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("dingtalk webhook: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("dingtalk webhook: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("dingtalk webhook: HTTP %d: %s", resp.StatusCode, truncateBody(respBody))
	}

	var decoded struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(respBody, &decoded); err == nil && decoded.ErrCode != 0 {
		return fmt.Errorf("dingtalk webhook: errcode=%d errmsg=%s", decoded.ErrCode, decoded.ErrMsg)
	}
	return nil
}

func stripLeadingAtMentions(content string) string {
	fields := strings.Fields(content)
	if len(fields) == 0 {
		return ""
	}

	i := 0
	for i < len(fields) && strings.HasPrefix(fields[i], "@") {
		i++
	}
	if i == 0 {
		return strings.TrimSpace(content)
	}
	return strings.Join(fields[i:], " ")
}

// cardMenuEnabled reports whether /menu should be rendered as an AI Card.
func (c *DingTalkChannel) cardMenuEnabled() bool {
	return c != nil && c.config != nil && c.config.CardMenu && c.cardStreamingEnabled()
}

func isDingTalkMenuCommand(text string) bool {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) != 1 || !strings.HasPrefix(fields[0], "/") {
		return false
	}
	command := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	if idx := strings.Index(command, "@"); idx >= 0 {
		command = command[:idx]
	}
	return command == "menu" || command == "m"
}

// sendMenuCard renders the localized command menu into the configured AI Card
// template. It returns false on any failure so the agent can reply with text.
func (c *DingTalkChannel) sendMenuCard(ctx context.Context, chatID, chatType string) bool {
	content := c.menuText(chatType)
	if strings.TrimSpace(content) == "" || strings.TrimSpace(chatID) == "" {
		return false
	}
	_, err := c.api.createCard(ctx, cardCreateRequest{
		CardTemplateID:     c.config.CardTemplateID,
		OutTrackID:         randomID(),
		RobotCode:          c.config.RobotCode,
		OpenConversationID: chatID,
		CardData: cardParamMap{CardParamMap: map[string]string{
			"title":   dingTalkCardTitle,
			"content": content,
		}},
	})
	if err != nil {
		logger.WarnCF("dingtalk", "card menu unavailable; falling back to text menu", map[string]any{
			"chat_id": chatID,
			"error":   err.Error(),
		})
		return false
	}
	return true
}

func (c *DingTalkChannel) menuText(chatType string) string {
	language := bottext.Normalize(c.BotLanguage())
	var b strings.Builder
	b.WriteString(bottext.T(language, "menu.header"))
	b.WriteString("\n")
	for _, def := range commands.FilterDefinitionsForChatType(commands.BuiltinDefinitions(), chatType) {
		b.WriteString(fmt.Sprintf("/%s - %s\n", def.Name, def.DescriptionFor(language)))
	}
	return strings.TrimRight(b.String(), "\n")
}
