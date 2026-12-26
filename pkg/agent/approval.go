package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	approvalReplyTimeout        = 10 * time.Second
	approvalSummaryMaxValueRune = 120
	approvalSummaryMaxTotalRune = 240
)

var (
	approvalInlineURLRe = regexp.MustCompile(`https?://[^\s"',;)\]}>]+`)

	approvalExcludedKeys = map[string]struct{}{
		"data":       {},
		"keys":       {},
		"content":    {},
		"old_text":   {},
		"new_text":   {},
		"cookies":    {},
		"xsec_token": {},
		"text":       {},
		"value":      {},
	}

	approvalSensitiveSubstrings = []string{
		"cookie",
		"token",
		"secret",
		"password",
		"passwd",
		"api_key",
		"apikey",
		"auth",
		"credential",
		"private_key",
		"access_key",
		"session",
		"bearer",
		"signature",
		"xsec",
	}

	approvalCommonSafeKeys = map[string]struct{}{
		"action":     {},
		"method":     {},
		"operation":  {},
		"command":    {},
		"cmd":        {},
		"program":    {},
		"path":       {},
		"file_path":  {},
		"dir":        {},
		"directory":  {},
		"cwd":        {},
		"workdir":    {},
		"url":        {},
		"query":      {},
		"q":          {},
		"keyword":    {},
		"name":       {},
		"filename":   {},
		"channel":    {},
		"chat_id":    {},
		"to":         {},
		"target":     {},
		"id":         {},
		"repo":       {},
		"source":     {},
		"model":      {},
		"provider":   {},
		"limit":      {},
		"timeout":    {},
		"confirm":    {},
		"subcommand": {},
		"bvid":       {},
		"note_id":    {},
		"user_id":    {},
		"job_id":     {},
		"message_id": {},
		"reply_to":   {},
	}

	approvalToolAllowKeys = map[string]map[string]struct{}{
		"exec": {
			"command": {}, "cmd": {}, "cwd": {}, "dir": {}, "workdir": {}, "working_dir": {}, "timeout": {},
		},
		"run_program": {
			"program":     {},
			"path":        {},
			"args":        {},
			"cwd":         {},
			"dir":         {},
			"workdir":     {},
			"working_dir": {},
			"timeout":     {},
		},
		"read_file": {
			"path": {}, "file_path": {}, "dir": {}, "directory": {}, "root": {}, "offset": {}, "limit": {},
		},
		"write_file": {
			"path": {}, "file_path": {}, "dir": {}, "directory": {}, "root": {},
		},
		"edit_file": {
			"path": {}, "file_path": {}, "dir": {}, "directory": {}, "root": {},
		},
		"append_file": {
			"path": {}, "file_path": {}, "dir": {}, "directory": {}, "root": {},
		},
		"list_dir": {
			"path": {}, "dir": {}, "directory": {}, "root": {}, "limit": {},
		},
		"search_files": {
			"path": {}, "dir": {}, "directory": {}, "root": {}, "pattern": {}, "query": {}, "glob": {}, "limit": {},
		},
		"send_file": {
			"path": {}, "file_path": {}, "filename": {}, "name": {}, "channel": {}, "chat_id": {}, "to": {},
		},
		"download_file": {
			"url": {}, "path": {}, "file_path": {}, "filename": {}, "name": {},
		},
		"web_fetch": {
			"url": {}, "urls": {}, "method": {}, "limit": {},
		},
		"web_search": {
			"query": {}, "q": {}, "domain": {}, "domains": {}, "limit": {}, "max_results": {},
		},
		"bilibili": {
			"action": {}, "subcommand": {}, "id": {}, "bvid": {}, "user_id": {}, "url": {},
			"query": {}, "keyword": {}, "method": {}, "path": {}, "file_path": {}, "confirm": {},
		},
		"xiaohongshu": {
			"action": {}, "subcommand": {}, "id": {}, "note_id": {}, "user_id": {}, "url": {},
			"query": {}, "keyword": {}, "method": {}, "path": {}, "file_path": {}, "confirm": {},
		},
		"memory": {
			"action": {}, "id": {}, "query": {}, "category": {}, "domain": {}, "limit": {}, "scope": {}, "target": {},
		},
		"cron": {
			"action": {}, "id": {}, "job_id": {}, "name": {}, "schedule": {}, "expr": {},
			"channel": {}, "chat_id": {}, "enabled": {},
		},
		"message": {
			"action": {}, "channel": {}, "chat_id": {}, "to": {}, "target": {}, "reply_to": {}, "message_id": {},
		},
		"install_skill": {
			"name": {}, "skill": {}, "source": {}, "url": {}, "repo": {}, "version": {}, "ref": {},
		},
		"generate_image": {
			"action":       {},
			"provider":     {},
			"model":        {},
			"size":         {},
			"aspect_ratio": {},
			"quality":      {},
			"count":        {},
			"n":            {},
		},
		"transcribe_audio": {
			"action": {}, "provider": {}, "model": {}, "path": {}, "file_path": {}, "language": {}, "url": {},
		},
	}
)

type pendingApproval struct {
	id         string
	channel    string
	chatID     string
	senderID   string
	sessionKey string
	tool       string
	createdAt  time.Time
	decision   chan ApprovalDecision
}

type approvalStore struct {
	mu     sync.Mutex
	byID   map[string]*pendingApproval
	byChat map[string][]*pendingApproval
}

func newApprovalStore() *approvalStore {
	return &approvalStore{
		byID:   make(map[string]*pendingApproval),
		byChat: make(map[string][]*pendingApproval),
	}
}

func approvalChatKey(channel, chatID, senderID string) string {
	return strings.ToLower(channel) + "\x00" + chatID + "\x00" + senderID
}

func (s *approvalStore) put(p *pendingApproval) {
	if p == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[p.id] = p
	key := approvalChatKey(p.channel, p.chatID, p.senderID)
	s.byChat[key] = append(s.byChat[key], p)
}

func (s *approvalStore) get(id string) *pendingApproval {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byID[id]
}

func (s *approvalStore) listChat(channel, chatID, senderID string) []*pendingApproval {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.byChat[approvalChatKey(channel, chatID, senderID)]
	if len(list) == 0 {
		return nil
	}
	out := make([]*pendingApproval, len(list))
	copy(out, list)
	return out
}

func (s *approvalStore) remove(p *pendingApproval) {
	if p == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID[p.id] == p {
		delete(s.byID, p.id)
	}
	key := approvalChatKey(p.channel, p.chatID, p.senderID)
	list := s.byChat[key]
	if len(list) == 0 {
		return
	}
	kept := list[:0]
	for _, item := range list {
		if item != p {
			kept = append(kept, item)
		}
	}
	if len(kept) == 0 {
		delete(s.byChat, key)
		return
	}
	// Clear trailing references to avoid retaining removed approvals.
	for i := len(kept); i < len(list); i++ {
		list[i] = nil
	}
	s.byChat[key] = kept
}

func randomApprovalID() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("ap_%d", time.Now().UnixNano())
	}
	return "ap_" + hex.EncodeToString(raw[:])
}

func approvalOutboundMessage(
	channel, chatID, content string,
	inboundCtx *bus.InboundContext,
	replyToMessageID string,
) bus.OutboundMessage {
	outCtx := outboundContextFromInbound(inboundCtx, channel, chatID, replyToMessageID)
	raw := make(map[string]string, len(outCtx.Raw)+1)
	maps.Copy(raw, outCtx.Raw)
	raw[metadataKeyMessageKind] = messageKindApproval
	outCtx.Raw = raw
	return bus.OutboundMessage{
		Channel:          channel,
		ChatID:           chatID,
		ReplyToMessageID: replyToMessageID,
		Context:          outCtx,
		Content:          content,
	}
}

func truncateApprovalRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || s == "" {
		return ""
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	ellipsis := "..."
	if maxRunes <= len(ellipsis) {
		return string([]rune(s)[:maxRunes])
	}
	return string([]rune(s)[:maxRunes-len(ellipsis)]) + ellipsis
}

func approvalKeyAllowed(lowerTool, lowerKey string) bool {
	if _, excluded := approvalExcludedKeys[lowerKey]; excluded {
		return false
	}
	if allowSet, ok := approvalToolAllowKeys[lowerTool]; ok {
		_, allowed := allowSet[lowerKey]
		return allowed
	}
	if strings.HasPrefix(lowerTool, "mcp_") {
		_, allowed := approvalCommonSafeKeys[lowerKey]
		return allowed
	}
	_, allowed := approvalCommonSafeKeys[lowerKey]
	return allowed
}

func isSensitiveApprovalKey(lowerKey string) bool {
	for _, sub := range approvalSensitiveSubstrings {
		if strings.Contains(lowerKey, sub) {
			return true
		}
	}
	return false
}

func sanitizeApprovalURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return raw
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func sanitizeEmbeddedApprovalURLs(s string) string {
	return approvalInlineURLRe.ReplaceAllStringFunc(s, func(match string) string {
		trimmed := strings.TrimRight(match, `),;"']}`)
		suffix := match[len(trimmed):]
		return sanitizeApprovalURL(trimmed) + suffix
	})
}

func stringifyApprovalArg(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return fmt.Sprint(val)
	case nil:
		return ""
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return fmt.Sprint(val)
		}
		return string(b)
	}
}

func formatApprovalSummary(cfg *config.Config, tool string, args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	lowerTool := strings.ToLower(strings.TrimSpace(tool))
	keys := make([]string, 0, len(args))
	for k := range args {
		if approvalKeyAllowed(lowerTool, strings.ToLower(strings.TrimSpace(k))) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		lowerKey := strings.ToLower(strings.TrimSpace(k))
		if isSensitiveApprovalKey(lowerKey) {
			parts = append(parts, k+"=[REDACTED]")
			continue
		}
		val := stringifyApprovalArg(args[k])
		if lowerKey == "url" || lowerKey == "urls" {
			val = sanitizeApprovalURL(val)
		}
		val = sanitizeEmbeddedApprovalURLs(val)
		if cfg != nil {
			val = cfg.FilterSensitiveData(val)
		}
		val = strings.Join(strings.Fields(val), " ")
		if val == "" {
			continue
		}
		val = truncateApprovalRunes(val, approvalSummaryMaxValueRune)
		parts = append(parts, k+"="+val)
	}
	if len(parts) == 0 {
		return ""
	}
	return truncateApprovalRunes(strings.Join(parts, ", "), approvalSummaryMaxTotalRune)
}

// RequestToolApproval asks the active chat to approve one tool call. The bool
// return reports whether approval was requested; false means the tool is not
// in the approval list.
func (al *AgentLoop) RequestToolApproval(
	ctx context.Context,
	channel, chatID, senderID, sessionKey, tool string,
	inboundCtx *bus.InboundContext,
	replyToMessageID string,
	args map[string]any,
) (ApprovalDecision, bool) {
	if al == nil || al.cfg == nil || !al.cfg.Tools.Approval.Requires(tool) {
		return ApprovalDecision{Approved: true}, false
	}
	if al.channelManager == nil || strings.TrimSpace(channel) == "" || strings.TrimSpace(chatID) == "" {
		return ApprovalDecision{Approved: false, Reason: "approval unavailable: no active chat"}, true
	}
	if al.pendingApprovals == nil {
		al.pendingApprovals = newApprovalStore()
	}

	p := &pendingApproval{
		id:         randomApprovalID(),
		channel:    channel,
		chatID:     chatID,
		senderID:   senderID,
		sessionKey: sessionKey,
		tool:       tool,
		createdAt:  time.Now(),
		decision:   make(chan ApprovalDecision, 1),
	}
	al.pendingApprovals.put(p)

	var approvalCleaner channels.ApprovalCleaner
	defer func() {
		al.pendingApprovals.remove(p)
		if approvalCleaner != nil {
			approvalCleaner.ClearApproval(p.id)
		}
	}()

	summary := formatApprovalSummary(al.cfg, tool, args)

	sentWithButtons := false
	if ch, ok := al.channelManager.GetChannel(channel); ok {
		if cleaner, ok := ch.(channels.ApprovalCleaner); ok {
			approvalCleaner = cleaner
		}
		if prompter, ok := ch.(channels.ApprovalPrompter); ok {
			if _, err := prompter.SendApproval(ctx, chatID, senderID, p.id, tool, summary); err == nil {
				sentWithButtons = true
			} else {
				logger.WarnCF("agent", "Approval buttons failed; falling back to text", map[string]any{
					"channel":     channel,
					"chat_id":     chatID,
					"approval_id": p.id,
					"error":       err.Error(),
				})
			}
		}
	}
	if !sentWithButtons {
		prompt := fmt.Sprintf("Approval required for tool %q. Only the requester can decide.\n", tool)
		if summary != "" {
			prompt += "Details: " + summary + "\n"
		}
		prompt += fmt.Sprintf("Reply 批准/同意/yes or 拒绝/不同意/no.\nApproval ID: %s", p.id)
		msg := approvalOutboundMessage(channel, chatID, prompt, inboundCtx, replyToMessageID)
		if err := al.channelManager.SendMessage(ctx, msg); err != nil {
			return ApprovalDecision{Approved: false, Reason: "approval prompt delivery failed: " + err.Error()}, true
		}
	}

	timeout := time.Duration(al.cfg.Tools.Approval.EffectiveTimeoutSeconds()) * time.Second
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case decision := <-p.decision:
		return decision, true
	case <-timer.C:
		return ApprovalDecision{Approved: false, Reason: "approval timed out"}, true
	case <-ctx.Done():
		return ApprovalDecision{Approved: false, Reason: "approval cancelled"}, true
	}
}

// resolveApproval resolves one pending approval. Only the requester may decide.
func (al *AgentLoop) resolveApproval(id, userID string, approved bool) (bool, string) {
	return al.resolveApprovalForChannel(id, "", userID, approved)
}

func (al *AgentLoop) approvalSenderMatches(p *pendingApproval, channel, userID string) bool {
	trimmedUser := strings.TrimSpace(userID)
	if p == nil || trimmedUser == "" {
		return false
	}
	if trimmedUser == p.senderID {
		return true
	}
	if al == nil || al.cfg == nil || len(al.cfg.Session.IdentityLinks) == 0 {
		return false
	}
	links := al.cfg.Session.IdentityLinks
	reqLinked := identity.ResolveLinkedID(p.channel, p.senderID, links)
	if reqLinked == "" {
		return false
	}
	actorChannel := strings.TrimSpace(channel)
	if actorChannel == "" {
		actorChannel = p.channel
	}
	actorLinked := identity.ResolveLinkedID(actorChannel, trimmedUser, links)
	return actorLinked != "" && strings.EqualFold(reqLinked, actorLinked)
}

func (al *AgentLoop) resolveApprovalForChannel(id, channel, userID string, approved bool) (bool, string) {
	if al == nil || al.pendingApprovals == nil {
		return false, "no pending approval"
	}
	p := al.pendingApprovals.get(id)
	if p == nil {
		return false, "approval not found or expired"
	}
	if !al.approvalSenderMatches(p, channel, userID) {
		return false, "only the requester can decide"
	}
	reason := ""
	if !approved {
		reason = "rejected by requester"
	}
	select {
	case p.decision <- ApprovalDecision{Approved: approved, Reason: reason}:
	default:
	}
	al.pendingApprovals.remove(p)
	if approved {
		return true, "Approval recorded."
	}
	return true, "Approval rejected."
}

func (al *AgentLoop) sendApprovalReplyAsync(
	channel, chatID, reply string,
	inboundCtx *bus.InboundContext,
	replyToMessageID string,
) {
	cm := al.channelManager
	if cm == nil {
		return
	}
	msg := approvalOutboundMessage(channel, chatID, reply, inboundCtx, replyToMessageID)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), approvalReplyTimeout)
		defer cancel()
		if err := cm.SendMessage(ctx, msg); err != nil {
			logger.WarnCF("agent", "Failed to send approval reply", map[string]any{
				"channel": channel,
				"chat_id": chatID,
				"error":   err.Error(),
			})
		}
	}()
}

// tryHandleApprovalCommand handles /approval <id> approve|reject while a turn
// is blocked waiting for the decision. It runs in the main loop before session
// steering so it is not queued behind the waiting turn.
func (al *AgentLoop) tryHandleApprovalCommand(msg bus.InboundMessage) bool {
	fields := strings.Fields(strings.TrimSpace(msg.Content))
	if len(fields) != 3 || !strings.EqualFold(strings.TrimPrefix(fields[0], "/"), "approval") {
		return false
	}
	action := strings.ToLower(fields[2])
	approved := action == "approve" || action == "yes" || action == "批准" || action == "同意"
	if !approved && action != "reject" && action != "no" && action != "拒绝" && action != "不同意" {
		return false
	}
	handled, reply := al.resolveApprovalForChannel(fields[1], msg.Channel, msg.SenderID, approved)
	if !handled {
		reply = "Approval failed: " + reply
	}
	al.sendApprovalReplyAsync(msg.Channel, msg.ChatID, reply, &msg.Context, msg.MessageID)
	return true
}

// tryHandleApprovalText resolves the text fallback (numbered-button channels
// that reject custom keyboards). When multiple approvals are pending for the
// same sender in a chat, blind text approval is refused and the IDs are listed.
func (al *AgentLoop) tryHandleApprovalText(msg bus.InboundMessage) bool {
	if al == nil || al.pendingApprovals == nil {
		return false
	}
	text := strings.ToLower(strings.TrimSpace(msg.Content))
	var approved bool
	switch text {
	case "批准", "同意", "yes", "approve", "ok":
		approved = true
	case "拒绝", "不同意", "no", "reject":
		approved = false
	default:
		return false
	}
	list := al.pendingApprovals.listChat(msg.Channel, msg.ChatID, msg.SenderID)
	if len(list) == 0 {
		return false
	}
	if len(list) > 1 {
		var b strings.Builder
		b.WriteString("Multiple approvals are pending. Click a button or reply /approval <id> approve|reject:\n")
		for _, item := range list {
			fmt.Fprintf(&b, "- %s (%s)\n", item.id, item.tool)
		}
		al.sendApprovalReplyAsync(
			msg.Channel,
			msg.ChatID,
			strings.TrimSpace(b.String()),
			&msg.Context,
			msg.MessageID,
		)
		return true
	}
	handled, reply := al.resolveApprovalForChannel(list[0].id, msg.Channel, msg.SenderID, approved)
	if handled {
		al.sendApprovalReplyAsync(msg.Channel, msg.ChatID, reply, &msg.Context, msg.MessageID)
	}
	return handled
}
