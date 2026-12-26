package pico

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	picoApprovalActionApprove = "approve"
	picoApprovalActionReject  = "reject"
	picoMaxApprovalBodyBytes  = 64 * 1024
)

var (
	_ channels.ApprovalPrompter = (*PicoChannel)(nil)
	_ channels.ApprovalCleaner  = (*PicoChannel)(nil)
)

type picoPendingApproval struct {
	approvalID  string
	chatID      string
	sessionID   string
	messageID   string
	requesterID string
	tool        string
	summary     string
	status      string
	createdAt   time.Time
}

func (p *picoPendingApproval) toPayload(content string) map[string]any {
	payload := map[string]any{
		"message_id":             p.messageID,
		PayloadKeyKind:           MessageKindApproval,
		PayloadKeyApprovalID:     p.approvalID,
		PayloadKeyTool:           p.tool,
		PayloadKeySummary:        p.summary,
		PayloadKeyApprovalStatus: p.status,
		PayloadKeyContent:        content,
		PayloadKeyActions:        []string{picoApprovalActionApprove, picoApprovalActionReject},
	}
	return payload
}

func formatPicoApprovalText(tool, summary string) string {
	tool = strings.TrimSpace(tool)
	if tool == "" {
		tool = "tool"
	}
	summary = strings.TrimSpace(summary)
	if summary != "" {
		return fmt.Sprintf("Approval required for tool %q: %s", tool, summary)
	}
	return fmt.Sprintf("Approval required for tool %q.", tool)
}

func formatPicoApprovalResolvedText(tool, summary, status string) string {
	base := formatPicoApprovalText(tool, summary)
	switch status {
	case ApprovalStatusApproved:
		return base + " [Approved]"
	case ApprovalStatusRejected:
		return base + " [Rejected]"
	case ApprovalStatusExpired:
		return base + " [Expired]"
	default:
		return base
	}
}

// SendApproval implements channels.ApprovalPrompter for the Pico Web UI.
// It broadcasts a message.create frame with kind="approval" and tracks the
// request so reconnects can replay pending cards and HTTP/WS actions can
// resolve it without triggering typing.stop.
func (c *PicoChannel) SendApproval(
	ctx context.Context,
	chatID, requesterID, approvalID, tool, summary string,
) (string, error) {
	if !c.IsRunning() {
		return "", channels.ErrNotRunning
	}

	approvalID = strings.TrimSpace(approvalID)
	if approvalID == "" {
		return "", fmt.Errorf("pico approval ID is empty")
	}

	sessionID := strings.TrimPrefix(chatID, "pico:")
	msgID := uuid.New().String()
	pending := &picoPendingApproval{
		approvalID:  approvalID,
		chatID:      chatID,
		sessionID:   sessionID,
		messageID:   msgID,
		requesterID: strings.TrimSpace(requesterID),
		tool:        strings.TrimSpace(tool),
		summary:     strings.TrimSpace(summary),
		status:      ApprovalStatusPending,
		createdAt:   time.Now(),
	}

	c.approvalsMu.Lock()
	if c.pendingApprovals == nil {
		c.pendingApprovals = make(map[string]*picoPendingApproval)
	}
	c.pendingApprovals[approvalID] = pending
	c.approvalsMu.Unlock()

	content := formatPicoApprovalText(pending.tool, pending.summary)
	outMsg := newMessage(TypeMessageCreate, pending.toPayload(content))
	if err := c.broadcast(chatID, outMsg); err != nil {
		c.approvalsMu.Lock()
		delete(c.pendingApprovals, approvalID)
		c.approvalsMu.Unlock()
		return "", fmt.Errorf("pico send approval: %w", err)
	}

	return msgID, nil
}

// ClearApproval implements channels.ApprovalCleaner.
// If the approval is still pending when cleared (timeout/cancel), clients are
// notified via message.update with status="expired".
func (c *PicoChannel) ClearApproval(approvalID string) {
	approvalID = strings.TrimSpace(approvalID)
	if approvalID == "" {
		return
	}

	c.approvalsMu.Lock()
	pending, ok := c.pendingApprovals[approvalID]
	if !ok {
		c.approvalsMu.Unlock()
		return
	}
	wasPending := pending.status == ApprovalStatusPending
	var chatID string
	var updateMsg PicoMessage
	if wasPending {
		pending.status = ApprovalStatusExpired
		chatID = pending.chatID
		content := formatPicoApprovalResolvedText(pending.tool, pending.summary, ApprovalStatusExpired)
		updateMsg = newMessage(TypeMessageUpdate, pending.toPayload(content))
	}
	delete(c.pendingApprovals, approvalID)
	c.approvalsMu.Unlock()

	if wasPending && chatID != "" {
		_ = c.broadcast(chatID, updateMsg)
	}
}

// replayPendingApprovals resends any still-pending approval cards for the
// newly connected session so browser refreshes and reconnects can recover them.
func (c *PicoChannel) replayPendingApprovals(pc *picoConn) {
	if pc == nil {
		return
	}

	c.approvalsMu.RLock()
	var items []PicoMessage
	for _, pending := range c.pendingApprovals {
		if pending.sessionID != pc.sessionID || pending.status != ApprovalStatusPending {
			continue
		}
		content := formatPicoApprovalText(pending.tool, pending.summary)
		msg := newMessage(TypeMessageCreate, pending.toPayload(content))
		msg.SessionID = pending.sessionID
		items = append(items, msg)
	}
	c.approvalsMu.RUnlock()

	for _, msg := range items {
		if err := pc.writeJSON(msg); err != nil {
			logger.DebugCF("pico", "Failed to replay pending approval card", map[string]any{
				"conn_id":     pc.id,
				"session_id":  pc.sessionID,
				"approval_id": msg.Payload[PayloadKeyApprovalID],
				"error":       err.Error(),
			})
			return
		}
	}
}

func normalizePicoApprovalAction(action string) (string, string, bool) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case picoApprovalActionApprove, "approved", "allow", "yes":
		return picoApprovalActionApprove, ApprovalStatusApproved, true
	case picoApprovalActionReject, "rejected", "deny", "no":
		return picoApprovalActionReject, ApprovalStatusRejected, true
	default:
		return "", "", false
	}
}

func (c *PicoChannel) resolveApprovalAction(
	ctx context.Context,
	approvalID string,
	action string,
	senderID string,
	sessionID string,
	messageID string,
) (string, error) {
	approvalID = strings.TrimSpace(approvalID)
	if approvalID == "" {
		return "", fmt.Errorf("approval_id is required")
	}
	normalizedAction, status, ok := normalizePicoApprovalAction(action)
	if !ok {
		return "", fmt.Errorf("invalid approval action %q", action)
	}

	senderID = strings.TrimSpace(senderID)
	if senderID == "" {
		senderID = "pico-user"
	}

	c.approvalsMu.Lock()
	pending, exists := c.pendingApprovals[approvalID]
	if !exists {
		c.approvalsMu.Unlock()
		return "", fmt.Errorf("approval %q not found or already expired", approvalID)
	}
	if pending.status != ApprovalStatusPending {
		currentStatus := pending.status
		c.approvalsMu.Unlock()
		return "", fmt.Errorf("approval %q is already %s", approvalID, currentStatus)
	}
	if sessionID != "" && pending.sessionID != sessionID {
		c.approvalsMu.Unlock()
		return "", fmt.Errorf("approval %q does not belong to this session", approvalID)
	}
	if pending.requesterID != "" && senderID != pending.requesterID {
		c.approvalsMu.Unlock()
		return "", fmt.Errorf("only the requester can resolve this approval")
	}

	pending.status = status
	chatID := pending.chatID
	targetSessionID := pending.sessionID
	cardMsgID := pending.messageID
	content := formatPicoApprovalResolvedText(pending.tool, pending.summary, status)
	updatePayload := pending.toPayload(content)
	delete(c.pendingApprovals, approvalID)
	c.approvalsMu.Unlock()

	updateMsg := newMessage(TypeMessageUpdate, updatePayload)
	if err := c.broadcast(chatID, updateMsg); err != nil {
		logger.DebugCF("pico", "Failed to broadcast approval card update", map[string]any{
			"chat_id":     chatID,
			"approval_id": approvalID,
			"status":      status,
			"error":       err.Error(),
		})
	}

	sender := bus.SenderInfo{
		Platform:    "pico",
		PlatformID:  senderID,
		CanonicalID: identity.BuildCanonicalID("pico", senderID),
	}
	inbound := bus.InboundMessage{
		Context: bus.InboundContext{
			Channel:   "pico",
			ChatID:    chatID,
			ChatType:  "direct",
			SenderID:  senderID,
			MessageID: messageID,
			Raw: map[string]string{
				"platform":            "pico",
				"session_id":          targetSessionID,
				"approval_id":         approvalID,
				"approval_message_id": cardMsgID,
			},
		},
		Sender:  sender,
		Content: fmt.Sprintf("/approval %s %s", approvalID, normalizedAction),
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := c.PublishDirectInbound(ctx, inbound); err != nil {
		return "", fmt.Errorf("pico publish approval decision: %w", err)
	}
	return status, nil
}

type picoApprovalHTTPRequest struct {
	ApprovalID string `json:"approval_id"`
	Action     string `json:"action"`
	SessionID  string `json:"session_id,omitempty"`
}

func (c *PicoChannel) handleApprovalHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !c.IsRunning() {
		http.Error(w, "channel not running", http.StatusServiceUnavailable)
		return
	}
	if !c.authenticate(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, picoMaxApprovalBodyBytes)
	defer func() { _ = r.Body.Close() }()

	var req picoApprovalHTTPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePicoJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	status, err := c.resolveApprovalAction(
		r.Context(),
		req.ApprovalID,
		req.Action,
		"pico-user",
		strings.TrimSpace(req.SessionID),
		"",
	)
	if err != nil {
		writePicoJSONError(w, http.StatusConflict, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"approval_id": strings.TrimSpace(req.ApprovalID),
		"status":      status,
	})
}

func (c *PicoChannel) handleApprovalResolveWS(pc *picoConn, msg PicoMessage) {
	approvalID, _ := msg.Payload[PayloadKeyApprovalID].(string)
	action, _ := msg.Payload[PayloadKeyAction].(string)
	sessionID := strings.TrimSpace(msg.SessionID)
	if sessionID == "" {
		sessionID = pc.sessionID
	}

	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}

	if _, err := c.resolveApprovalAction(ctx, approvalID, action, "pico-user", sessionID, msg.ID); err != nil {
		errMsg := newErrorWithPayload("approval_error", err.Error(), map[string]any{
			"request_id":  msg.ID,
			"approval_id": strings.TrimSpace(approvalID),
		})
		_ = pc.writeJSON(errMsg)
	}
}

func writePicoJSONError(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    false,
		"error": message,
	})
}
