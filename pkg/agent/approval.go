package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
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
	byChat map[string]*pendingApproval
}

func newApprovalStore() *approvalStore {
	return &approvalStore{
		byID:   make(map[string]*pendingApproval),
		byChat: make(map[string]*pendingApproval),
	}
}

func approvalChatKey(channel, chatID, senderID string) string {
	return strings.ToLower(channel) + "\x00" + chatID + "\x00" + senderID
}

func (s *approvalStore) put(p *pendingApproval) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[p.id] = p
	s.byChat[approvalChatKey(p.channel, p.chatID, p.senderID)] = p
}

func (s *approvalStore) get(id string) *pendingApproval {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byID[id]
}

func (s *approvalStore) getChat(channel, chatID, senderID string) *pendingApproval {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byChat[approvalChatKey(channel, chatID, senderID)]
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
	if s.byChat[key] == p {
		delete(s.byChat, key)
	}
}

func randomApprovalID() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("ap_%d", time.Now().UnixNano())
	}
	return "ap_" + hex.EncodeToString(raw[:])
}

// RequestToolApproval asks the active chat to approve one tool call. The bool
// return reports whether approval was requested; false means the tool is not
// in the approval list.
func (al *AgentLoop) RequestToolApproval(
	ctx context.Context,
	channel, chatID, senderID, sessionKey, tool string,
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

	prompt := fmt.Sprintf(
		"Approval required for tool %q. Only the requester can decide.\nReply 批准/同意/yes or 拒绝/不同意/no.\nApproval ID: %s",
		tool, p.id,
	)
	sentWithButtons := false
	if ch, ok := al.channelManager.GetChannel(channel); ok {
		if prompter, ok := ch.(channels.ApprovalPrompter); ok {
			if _, err := prompter.SendApproval(ctx, chatID, senderID, p.id, tool); err == nil {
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
		msg := bus.OutboundMessage{
			Channel: channel,
			ChatID:  chatID,
			Context: bus.NewOutboundContext(channel, chatID, ""),
			Content: prompt,
		}
		if err := al.channelManager.SendMessage(ctx, msg); err != nil {
			al.pendingApprovals.remove(p)
			return ApprovalDecision{Approved: false, Reason: "approval prompt delivery failed: " + err.Error()}, true
		}
	}

	timeout := time.Duration(al.cfg.Tools.Approval.EffectiveTimeoutSeconds()) * time.Second
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case decision := <-p.decision:
		al.pendingApprovals.remove(p)
		return decision, true
	case <-timer.C:
		al.pendingApprovals.remove(p)
		return ApprovalDecision{Approved: false, Reason: "approval timed out"}, true
	case <-ctx.Done():
		al.pendingApprovals.remove(p)
		return ApprovalDecision{Approved: false, Reason: "approval cancelled"}, true
	}
}

// resolveApproval resolves one pending approval. Only the requester may decide.
func (al *AgentLoop) resolveApproval(id, userID string, approved bool) (bool, string) {
	if al == nil || al.pendingApprovals == nil {
		return false, "no pending approval"
	}
	p := al.pendingApprovals.get(id)
	if p == nil {
		return false, "approval not found or expired"
	}
	if strings.TrimSpace(userID) == "" || userID != p.senderID {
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

const approvalReplyTimeout = 10 * time.Second

func (al *AgentLoop) sendApprovalReplyAsync(channel, chatID, reply string) {
	cm := al.channelManager
	if cm == nil {
		return
	}
	msg := bus.OutboundMessage{
		Channel: channel,
		ChatID:  chatID,
		Context: bus.NewOutboundContext(channel, chatID, ""),
		Content: reply,
	}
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
	handled, reply := al.resolveApproval(fields[1], msg.SenderID, approved)
	if !handled {
		reply = "Approval failed: " + reply
	}
	al.sendApprovalReplyAsync(msg.Channel, msg.ChatID, reply)
	return true
}

// tryHandleApprovalText resolves the text fallback (numbered-button channels
// that reject custom keyboards).
func (al *AgentLoop) tryHandleApprovalText(msg bus.InboundMessage) bool {
	if al == nil || al.pendingApprovals == nil {
		return false
	}
	p := al.pendingApprovals.getChat(msg.Channel, msg.ChatID, msg.SenderID)
	if p == nil {
		return false
	}
	text := strings.ToLower(strings.TrimSpace(msg.Content))
	approved := false
	switch text {
	case "批准", "同意", "yes", "approve", "ok":
		approved = true
	case "拒绝", "不同意", "no", "reject":
		approved = false
	default:
		return false
	}
	handled, reply := al.resolveApproval(p.id, msg.SenderID, approved)
	if handled {
		al.sendApprovalReplyAsync(msg.Channel, msg.ChatID, reply)
	}
	return handled
}
