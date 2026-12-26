package channels

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sipeed/picoclaw/pkg/bottext"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/grouphistory"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

var (
	uniqueIDCounter uint64
	uniqueIDPrefix  string
)

func init() {
	// One-time read from crypto/rand for a unique prefix (single syscall).
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// fallback to time-based prefix
		binary.BigEndian.PutUint64(b[:], uint64(time.Now().UnixNano()))
	}
	uniqueIDPrefix = hex.EncodeToString(b[:])
}

// audioAnnotationRe matches audio/voice annotations injected by channels (e.g. [voice], [audio: file.ogg]).
var audioAnnotationRe = regexp.MustCompile(`\[(voice|audio)(?::[^\]]*)?\]`)

// uniqueID generates a process-unique ID using a random prefix and an atomic counter.
// This ID is intended for internal correlation (e.g. media scope keys) and is NOT
// cryptographically secure — it must not be used in contexts where unpredictability matters.
func uniqueID() string {
	n := atomic.AddUint64(&uniqueIDCounter, 1)
	return uniqueIDPrefix + strconv.FormatUint(n, 16)
}

type Channel interface {
	Name() string
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	Send(ctx context.Context, msg bus.OutboundMessage) ([]string, error)
	IsRunning() bool
	IsAllowed(senderID string) bool
	IsAllowedSender(sender bus.SenderInfo) bool
	ReasoningChannelID() string
}

// BaseChannelOption is a functional option for configuring a BaseChannel.
type BaseChannelOption func(*BaseChannel)

// WithMaxMessageLength sets the maximum message length (in runes) for a channel.
// Messages exceeding this limit will be automatically split by the Manager.
// A value of 0 means no limit.
func WithMaxMessageLength(n int) BaseChannelOption {
	return func(c *BaseChannel) { c.maxMessageLength = n }
}

// WithGroupTrigger sets the group trigger configuration for a channel.
func WithGroupTrigger(gt config.GroupTriggerConfig) BaseChannelOption {
	return func(c *BaseChannel) { c.groupTrigger = gt }
}

// WithReasoningChannelID sets the reasoning channel ID where thoughts should be sent.
func WithReasoningChannelID(id string) BaseChannelOption {
	return func(c *BaseChannel) { c.reasoningChannelID = id }
}

// WithBotLanguage sets the locale used for command/menu text.
func WithBotLanguage(language string) BaseChannelOption {
	return func(c *BaseChannel) { c.botLanguage = language }
}

// WithDMAllowList sets an explicit direct-message allowlist (e.g. Telegram dm_allow_from)
// used by DM authorization and HandleMessageWithContext instead of the channel-wide allowList.
func WithDMAllowList(allowList []string) BaseChannelOption {
	cleaned := make([]string, 0, len(allowList))
	for _, s := range allowList {
		if s != "" {
			cleaned = append(cleaned, s)
		}
	}
	return func(c *BaseChannel) {
		c.dmAllowList = cleaned
		c.hasDMAllowList = true
	}
}

// WithIdentityLinks sets optional cross-platform identity links for allowlist
// and DM authorization matching.
func WithIdentityLinks(links map[string][]string) BaseChannelOption {
	return func(c *BaseChannel) {
		c.SetIdentityLinks(links)
	}
}

// MessageLengthProvider is an opt-in interface that channels implement
// to advertise their maximum message length. The Manager uses this via
// type assertion to decide whether to split outbound messages.
type MessageLengthProvider interface {
	MaxMessageLength() int
}

type BaseChannel struct {
	config              any
	bus                 *bus.MessageBus
	running             atomic.Bool
	name                string
	allowList           []string
	maxMessageLength    int
	groupTrigger        config.GroupTriggerConfig
	mediaStore          media.MediaStore
	placeholderRecorder PlaceholderRecorder
	owner               Channel // the concrete channel that embeds this BaseChannel
	reasoningChannelID  string
	botLanguage         string
	dmAllowList         []string
	hasDMAllowList      bool
	pairingStore        *PairingStore
	pairingChannelKey   string
	dmPolicy            string
	identityLinks       map[string][]string
}

func NewBaseChannel(
	name string,
	config any,
	bus *bus.MessageBus,
	allowList []string,
	opts ...BaseChannelOption,
) *BaseChannel {
	isEmpty := true
	for _, s := range allowList {
		if s != "" {
			isEmpty = false
			break
		}
	}
	if isEmpty {
		allowList = []string{}
	}
	bc := &BaseChannel{
		config:    config,
		bus:       bus,
		name:      name,
		allowList: allowList,
	}
	for _, opt := range opts {
		opt(bc)
	}

	return bc
}

// MaxMessageLength returns the maximum message length (in runes) for this channel.
// A value of 0 means no limit.
func (c *BaseChannel) MaxMessageLength() int {
	return c.maxMessageLength
}

// BotLanguage returns the configured locale for command and menu text.
func (c *BaseChannel) BotLanguage() string {
	if c == nil {
		return "zh"
	}
	return c.botLanguage
}

// ShouldRespondInGroup determines whether the bot should respond in a group chat.
// Each channel is responsible for:
//  1. Detecting isMentioned (platform-specific)
//  2. Stripping bot mention from content (platform-specific)
//  3. Calling this method to get the group response decision
//
// Logic:
//   - If isMentioned → always respond
//   - If mention_only configured and not mentioned → ignore
//   - If prefixes configured → respond if content starts with any prefix (strip it)
//   - If prefixes configured but no match and not mentioned → ignore
//   - Otherwise (no group_trigger configured) → respond to all (permissive default)
func (c *BaseChannel) ShouldRespondInGroup(isMentioned bool, content string) (bool, string) {
	gt := c.groupTrigger

	// Mentioned → always respond
	if isMentioned {
		return true, strings.TrimSpace(content)
	}

	// mention_only → require mention
	if gt.MentionOnly {
		return false, content
	}

	// Prefix matching
	if len(gt.Prefixes) > 0 {
		for _, prefix := range gt.Prefixes {
			if prefix != "" && strings.HasPrefix(content, prefix) {
				return true, strings.TrimSpace(strings.TrimPrefix(content, prefix))
			}
		}
		// Prefixes configured but none matched and not mentioned → ignore
		return false, content
	}

	// No group_trigger configured → permissive (respond to all)
	return true, strings.TrimSpace(content)
}

func (c *BaseChannel) Name() string {
	return c.name
}

// SetName updates the channel name. Used by the manager after channel creation
// to ensure the name matches the config key (which may differ from the type).
func (c *BaseChannel) SetName(name string) {
	c.name = name
}

func (c *BaseChannel) ReasoningChannelID() string {
	return c.reasoningChannelID
}

func (c *BaseChannel) IsRunning() bool {
	return c.running.Load()
}

func (c *BaseChannel) IsAllowed(senderID string) bool {
	if len(c.allowList) == 0 {
		return true
	}

	// Extract parts from compound senderID like "123456|username"
	idPart := senderID
	userPart := ""
	if idx := strings.Index(senderID, "|"); idx > 0 {
		idPart = senderID[:idx]
		userPart = senderID[idx+1:]
	}

	for _, allowed := range c.allowList {
		if allowed == "*" {
			return true
		}
		// Strip leading "@" from allowed value for username matching
		trimmed := strings.TrimPrefix(allowed, "@")
		allowedID := trimmed
		allowedUser := ""
		if idx := strings.Index(trimmed, "|"); idx > 0 {
			allowedID = trimmed[:idx]
			allowedUser = trimmed[idx+1:]
		}

		// Support either side using "id|username" compound form.
		// This keeps backward compatibility with legacy Telegram allowlist entries.
		if senderID == allowed ||
			idPart == allowed ||
			senderID == trimmed ||
			idPart == trimmed ||
			idPart == allowedID ||
			(allowedUser != "" && senderID == allowedUser) ||
			(userPart != "" && (userPart == allowed || userPart == trimmed || userPart == allowedUser)) {
			return true
		}
	}

	return false
}

// SetBotLanguage updates the locale used for command, menu and pairing messages.
func (c *BaseChannel) SetBotLanguage(language string) {
	c.botLanguage = language
}

// SetPairingConfig injects the per-channel DM pairing store, instance key and policy.
func (c *BaseChannel) SetPairingConfig(channelKey, dmPolicy string, store *PairingStore) {
	c.pairingChannelKey = strings.TrimSpace(channelKey)
	c.dmPolicy = strings.ToLower(strings.TrimSpace(dmPolicy))
	c.pairingStore = store
}

// SetIdentityLinks replaces the optional cross-platform identity links used
// for allowlist and DM authorization matching.
func (c *BaseChannel) SetIdentityLinks(links map[string][]string) {
	if len(links) == 0 {
		c.identityLinks = nil
		return
	}
	cloned := make(map[string][]string, len(links))
	for k, v := range links {
		dup := make([]string, len(v))
		copy(dup, v)
		cloned[k] = dup
	}
	c.identityLinks = cloned
}

func (c *BaseChannel) effectivePairingChannelKey() string {
	if c.pairingChannelKey != "" {
		return c.pairingChannelKey
	}
	return c.name
}

func senderMatchesAllowList(sender bus.SenderInfo, allowList []string) bool {
	return senderMatchesAllowListWithLinks(sender, allowList, nil)
}

func senderMatchesAllowListWithLinks(sender bus.SenderInfo, allowList []string, links map[string][]string) bool {
	for _, allowed := range allowList {
		if allowed == "*" || identity.MatchAllowedWithLinks(sender, allowed, links) {
			return true
		}
	}
	return false
}

// IsApprovedByPairing reports whether sender has been approved via DM pairing
// for this channel instance.
func (c *BaseChannel) IsApprovedByPairing(sender bus.SenderInfo) bool {
	if c.pairingStore == nil {
		return false
	}
	return c.pairingStore.IsApproved(c.effectivePairingChannelKey(), sender)
}

func (c *BaseChannel) effectiveDMAllowList() []string {
	if c.hasDMAllowList {
		return c.dmAllowList
	}
	return c.allowList
}

// IsDMAllowed reports whether sender is permitted to send direct messages on this channel.
func (c *BaseChannel) IsDMAllowed(sender bus.SenderInfo) bool {
	return c.IsDMAllowedWithList(sender, c.effectiveDMAllowList())
}

// IsDMAllowedWithList evaluates DM authorization against an explicit allowlist
// (for example Telegram's scoped dm_allow_from) plus pairing approvals.
func (c *BaseChannel) IsDMAllowedWithList(sender bus.SenderInfo, allowList []string) bool {
	switch c.dmPolicy {
	case config.DMPolicyOpen:
		return true
	case config.DMPolicyPairing, config.DMPolicyAllowlist:
		if senderMatchesAllowListWithLinks(sender, allowList, c.identityLinks) {
			return true
		}
		return c.IsApprovedByPairing(sender)
	default:
		// Unconfigured (e.g. unit tests constructing BaseChannel directly) keeps
		// legacy behavior so existing callers remain compatible.
		if len(allowList) == 0 {
			return true
		}
		if senderMatchesAllowListWithLinks(sender, allowList, c.identityLinks) {
			return true
		}
		return c.IsApprovedByPairing(sender)
	}
}

// AuthorizeDM checks direct-message access using the channel allowlist and
// pairing policy. In pairing mode it issues a one-time code via reply (rate-limited).
func (c *BaseChannel) AuthorizeDM(
	ctx context.Context,
	sender bus.SenderInfo,
	reply func(ctx context.Context, text string) error,
) bool {
	return c.AuthorizeDMWithList(ctx, sender, c.effectiveDMAllowList(), reply)
}

// AuthorizeDMWithList checks direct-message access using an explicit allowlist
// and issues a localized pairing instruction when dm_policy is "pairing".
func (c *BaseChannel) AuthorizeDMWithList(
	ctx context.Context,
	sender bus.SenderInfo,
	allowList []string,
	reply func(ctx context.Context, text string) error,
) bool {
	if c.IsDMAllowedWithList(sender, allowList) {
		return true
	}
	if c.dmPolicy != config.DMPolicyPairing || c.pairingStore == nil {
		return false
	}

	channelKey := c.effectivePairingChannelKey()
	code, shouldReply, err := c.pairingStore.RequestPairing(channelKey, sender)
	if err != nil {
		logger.WarnCF("channels", "Failed to issue DM pairing code", map[string]any{
			"channel": channelKey,
			"error":   err.Error(),
		})
		return false
	}
	if !shouldReply || reply == nil {
		return false
	}

	notice := bottext.T(c.BotLanguage(), "pairing.dm_prompt", code, channelKey)
	if ctx == nil {
		ctx = context.Background()
	}
	replyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := reply(replyCtx, notice); err != nil {
		logger.WarnCF("channels", "Failed to deliver DM pairing notice", map[string]any{
			"channel": channelKey,
			"error":   err.Error(),
		})
	}
	return false
}

// IsAllowedSender checks whether a structured SenderInfo is permitted by the allow-list.
// It delegates to identity.MatchAllowed for each entry, providing unified matching
// across all legacy formats and the new canonical "platform:id" format.
func (c *BaseChannel) IsAllowedSender(sender bus.SenderInfo) bool {
	if len(c.allowList) == 0 {
		return true
	}

	if senderMatchesAllowListWithLinks(sender, c.allowList, c.identityLinks) {
		return true
	}

	return c.IsApprovedByPairing(sender)
}

func (c *BaseChannel) supportsGroupHistory() bool {
	if c == nil {
		return false
	}
	if c.owner != nil {
		if _, ok := c.owner.(CapabilityProvider); ok {
			return SupportsCapability(c.owner, CapabilityGroupHistory)
		}
	}
	return grouphistory.CaptureEnabled(c.name)
}

func (c *BaseChannel) buildInboundMessage(
	deliveryChatID, content string,
	mediaRefs []string,
	inboundCtx bus.InboundContext,
	sender bus.SenderInfo,
) bus.InboundMessage {
	senderID := strings.TrimSpace(inboundCtx.SenderID)
	resolvedSenderID := senderID
	if sender.CanonicalID != "" {
		resolvedSenderID = sender.CanonicalID
	}
	if resolvedSenderID == "" {
		resolvedSenderID = senderID
	}

	inboundCtx.Channel = c.name
	if inboundCtx.ChatID == "" {
		inboundCtx.ChatID = deliveryChatID
	}
	if inboundCtx.SenderID == "" {
		inboundCtx.SenderID = resolvedSenderID
	}

	scope := BuildMediaScope(c.name, deliveryChatID, inboundCtx.MessageID)
	msg := bus.InboundMessage{
		Context:    inboundCtx,
		Sender:     sender,
		Content:    content,
		Media:      mediaRefs,
		MediaScope: scope,
	}
	return bus.NormalizeInboundMessage(msg)
}

// PublishDirectInbound normalizes and publishes msg directly to the bus
// without triggering group-history capture, typing, reaction, or placeholder.
func (c *BaseChannel) PublishDirectInbound(ctx context.Context, msg bus.InboundMessage) error {
	if c == nil || c.bus == nil {
		return nil
	}
	msg = bus.NormalizeInboundMessage(msg)
	if err := c.bus.PublishInbound(ctx, msg); err != nil {
		logger.ErrorCF("channels", "Failed to publish direct inbound message", map[string]any{
			"channel": c.name,
			"chat_id": msg.ChatID,
			"error":   err.Error(),
		})
		return err
	}
	return nil
}

// CaptureGroupHistory records a group message in the local archive without
// publishing it to the bus or triggering typing, reaction, or placeholder.
func (c *BaseChannel) CaptureGroupHistory(
	deliveryChatID, content string,
	mediaRefs []string,
	inboundCtx bus.InboundContext,
	senderOpts ...bus.SenderInfo,
) {
	if c == nil || !c.supportsGroupHistory() || grouphistory.Default() == nil {
		return
	}
	var sender bus.SenderInfo
	if len(senderOpts) > 0 {
		sender = senderOpts[0]
	}
	msg := c.buildInboundMessage(deliveryChatID, content, mediaRefs, inboundCtx, sender)
	grouphistory.CaptureInboundMessage(c.name, msg, c.mediaStore)
}

func (c *BaseChannel) HandleMessageWithContext(
	ctx context.Context,
	deliveryChatID, content string,
	media []string,
	inboundCtx bus.InboundContext,
	senderOpts ...bus.SenderInfo,
) error {
	// Use SenderInfo-based allow check when available, else fall back to string
	var sender bus.SenderInfo
	if len(senderOpts) > 0 {
		sender = senderOpts[0]
	}
	senderID := strings.TrimSpace(inboundCtx.SenderID)
	isDM := bus.IsPrivateChatType(inboundCtx.ChatType)
	if isDM && (c.dmPolicy == config.DMPolicyPairing || c.dmPolicy == config.DMPolicyAllowlist) {
		if sender.CanonicalID != "" || sender.PlatformID != "" {
			if !c.IsDMAllowed(sender) {
				return nil
			}
		} else {
			dmAllow := c.effectiveDMAllowList()
			if len(dmAllow) == 0 ||
				!senderMatchesAllowListWithLinks(
					bus.SenderInfo{
						Platform:    c.name,
						PlatformID:  senderID,
						CanonicalID: identity.BuildCanonicalID(c.name, senderID),
					},
					dmAllow,
					c.identityLinks,
				) {
				return nil
			}
		}
	} else if sender.CanonicalID != "" || sender.PlatformID != "" {
		if !c.IsAllowedSender(sender) {
			return nil
		}
	} else {
		if !c.IsAllowed(senderID) {
			return nil
		}
	}

	msg := c.buildInboundMessage(deliveryChatID, content, media, inboundCtx, sender)

	// The group archive is a passive, owner-controlled local record. Recording
	// never triggers a reply and is a no-op for private chats and channels
	// without group-history support.
	if c.supportsGroupHistory() {
		grouphistory.CaptureInboundMessage(c.name, msg, c.mediaStore)
	}

	// Auto-trigger typing indicator, message reaction, and placeholder before publishing.
	// Each capability is independent — all three may fire for the same message.
	// Note: even when streaming is available, we still show typing + placeholder on inbound.
	// If streaming actually activates, preSend will skip the placeholder edit (streamActive map)
	// and the typing stop will still be called. This avoids the problem of compile-time interface
	// checks incorrectly skipping indicators when streaming may not work at runtime.
	if c.owner != nil && c.placeholderRecorder != nil {
		// Typing
		if tc, ok := c.owner.(TypingCapable); ok {
			if stop, err := tc.StartTyping(ctx, deliveryChatID); err == nil {
				c.placeholderRecorder.RecordTypingStop(c.name, deliveryChatID, stop)
			}
		}
		// Reaction
		if rc, ok := c.owner.(ReactionCapable); ok && msg.MessageID != "" {
			if undo, err := rc.ReactToMessage(ctx, deliveryChatID, msg.MessageID); err == nil {
				c.placeholderRecorder.RecordReactionUndo(c.name, deliveryChatID, undo)
			}
		}
		// Placeholder — independent pipeline.
		// Skip when the message contains audio: the agent will send the
		// placeholder after transcription completes, so the user sees
		// "Thinking…" only once the voice has been processed.
		if !audioAnnotationRe.MatchString(content) {
			if pc, ok := c.owner.(PlaceholderCapable); ok {
				if phID, err := pc.SendPlaceholder(ctx, deliveryChatID); err == nil && phID != "" {
					c.placeholderRecorder.RecordPlaceholder(c.name, deliveryChatID, phID)
				}
			}
		}
	}

	if err := c.bus.PublishInbound(ctx, msg); err != nil {
		logger.ErrorCF("channels", "Failed to publish inbound message", map[string]any{
			"channel": c.name,
			"chat_id": deliveryChatID,
			"error":   err.Error(),
		})
		return err
	}
	return nil
}

// HandleInboundContext publishes a normalized inbound message using only the
// structured context.
func (c *BaseChannel) HandleInboundContext(
	ctx context.Context,
	deliveryChatID, content string,
	media []string,
	inboundCtx bus.InboundContext,
	senderOpts ...bus.SenderInfo,
) error {
	return c.HandleMessageWithContext(ctx, deliveryChatID, content, media, inboundCtx, senderOpts...)
}

func (c *BaseChannel) SetRunning(running bool) {
	c.running.Store(running)
}

// SetMediaStore injects a MediaStore into the channel.
func (c *BaseChannel) SetMediaStore(s media.MediaStore) { c.mediaStore = s }

// GetMediaStore returns the injected MediaStore (may be nil).
func (c *BaseChannel) GetMediaStore() media.MediaStore { return c.mediaStore }

// SetPlaceholderRecorder injects a PlaceholderRecorder into the channel.
func (c *BaseChannel) SetPlaceholderRecorder(r PlaceholderRecorder) {
	c.placeholderRecorder = r
}

// GetPlaceholderRecorder returns the injected PlaceholderRecorder (may be nil).
func (c *BaseChannel) GetPlaceholderRecorder() PlaceholderRecorder {
	return c.placeholderRecorder
}

// SetOwner injects the concrete channel that embeds this BaseChannel.
// This allows HandleMessage to auto-trigger TypingCapable / ReactionCapable / PlaceholderCapable.
func (c *BaseChannel) SetOwner(ch Channel) {
	c.owner = ch
}

// BuildMediaScope constructs a scope key for media lifecycle tracking.
func BuildMediaScope(channel, chatID, messageID string) string {
	id := messageID
	if id == "" {
		id = uniqueID()
	}
	return channel + ":" + chatID + ":" + id
}
