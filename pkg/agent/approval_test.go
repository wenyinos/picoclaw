package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/agent/interfaces"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

type fakeApprovalChannel struct {
	mu             sync.Mutex
	sentApprovalID string
	sentRequester  string
	sentTool       string
	sentSummary    string
	sendErr        error
	clearedIDs     []string
	onSend         func(approvalID string)
}

func (f *fakeApprovalChannel) Name() string                { return "discord" }
func (f *fakeApprovalChannel) Start(context.Context) error { return nil }
func (f *fakeApprovalChannel) Stop(context.Context) error  { return nil }
func (f *fakeApprovalChannel) Send(context.Context, bus.OutboundMessage) ([]string, error) {
	return nil, nil
}
func (f *fakeApprovalChannel) IsRunning() bool                     { return true }
func (f *fakeApprovalChannel) IsAllowed(string) bool               { return true }
func (f *fakeApprovalChannel) IsAllowedSender(bus.SenderInfo) bool { return true }
func (f *fakeApprovalChannel) ReasoningChannelID() string          { return "" }

func (f *fakeApprovalChannel) SendApproval(
	_ context.Context,
	_, requesterID, approvalID, tool, summary string,
) (string, error) {
	f.mu.Lock()
	f.sentRequester = requesterID
	f.sentApprovalID = approvalID
	f.sentTool = tool
	f.sentSummary = summary
	err := f.sendErr
	cb := f.onSend
	f.mu.Unlock()
	if cb != nil {
		cb(approvalID)
	}
	if err != nil {
		return "", err
	}
	return "msg-approval-1", nil
}

func (f *fakeApprovalChannel) ClearApproval(approvalID string) {
	f.mu.Lock()
	f.clearedIDs = append(f.clearedIDs, approvalID)
	f.mu.Unlock()
}

type fakeApprovalChannelManager struct {
	interfaces.ChannelManager
	mu      sync.Mutex
	ch      channels.Channel
	sent    []bus.OutboundMessage
	sentCh  chan bus.OutboundMessage
	sendErr error
}

func (m *fakeApprovalChannelManager) GetChannel(string) (channels.Channel, bool) {
	if m.ch == nil {
		return nil, false
	}
	return m.ch, true
}

func (m *fakeApprovalChannelManager) SendMessage(_ context.Context, msg bus.OutboundMessage) error {
	m.mu.Lock()
	m.sent = append(m.sent, msg)
	err := m.sendErr
	ch := m.sentCh
	m.mu.Unlock()
	if ch != nil {
		select {
		case ch <- msg:
		default:
		}
	}
	return err
}

func TestApprovalConfigRequires(t *testing.T) {
	cfg := config.ApprovalConfig{Enabled: true, Tools: []string{"exec"}}
	if !cfg.Requires("exec") || !cfg.Requires("EXEC") {
		t.Fatal("exec should require approval")
	}
	if cfg.Requires("read_file") {
		t.Fatal("read_file should not require approval")
	}
	if (config.ApprovalConfig{Enabled: true}).Requires("anything") {
		t.Fatal("an enabled empty tool list must not gate every tool")
	}
	if (config.ApprovalConfig{Enabled: false, Tools: []string{"exec"}}).Requires("exec") {
		t.Fatal("disabled approval must not gate tools")
	}
}

func TestResolveApprovalOnlyRequester(t *testing.T) {
	al := &AgentLoop{pendingApprovals: newApprovalStore()}
	p := &pendingApproval{
		id:       "ap_1",
		channel:  "discord",
		chatID:   "chat-1",
		senderID: "user-1",
		decision: make(chan ApprovalDecision, 1),
	}
	al.pendingApprovals.put(p)

	if ok, reason := al.resolveApproval("ap_1", "intruder", true); ok {
		t.Fatal("non-requester must not resolve")
	} else if reason == "" {
		t.Fatal("expected a reason")
	}
	if al.pendingApprovals.get("ap_1") == nil {
		t.Fatal("non-requester click must not consume the approval")
	}

	if ok, _ := al.resolveApproval("ap_1", "user-1", true); !ok {
		t.Fatal("requester should resolve")
	}
	select {
	case decision := <-p.decision:
		if !decision.Approved {
			t.Fatal("decision should be approved")
		}
	case <-time.After(time.Second):
		t.Fatal("decision was not delivered")
	}
	if al.pendingApprovals.get("ap_1") != nil {
		t.Fatal("approval was not removed")
	}
}

func TestTryHandleApprovalCommand(t *testing.T) {
	cm := &fakeApprovalChannelManager{sentCh: make(chan bus.OutboundMessage, 2)}
	al := &AgentLoop{
		pendingApprovals: newApprovalStore(),
		channelManager:   cm,
	}
	p := &pendingApproval{
		id:       "ap_2",
		channel:  "discord",
		chatID:   "chat-1",
		senderID: "user-1",
		decision: make(chan ApprovalDecision, 1),
	}
	al.pendingApprovals.put(p)

	if !al.tryHandleApprovalCommand(bus.InboundMessage{
		Channel:   "discord",
		ChatID:    "chat-1",
		SenderID:  "user-1",
		MessageID: "reply-anchor-1",
		Context: bus.InboundContext{
			Channel:  "discord",
			ChatID:   "chat-1",
			TopicID:  "topic-9",
			SenderID: "user-1",
		},
		Content: "/approval ap_2 reject",
	}) {
		t.Fatal("command was not handled")
	}
	select {
	case decision := <-p.decision:
		if decision.Approved {
			t.Fatal("decision should be rejected")
		}
	case <-time.After(time.Second):
		t.Fatal("decision was not delivered")
	}
	select {
	case out := <-cm.sentCh:
		if out.Context.Raw[metadataKeyMessageKind] != messageKindApproval {
			t.Fatalf("message_kind = %q, want %q", out.Context.Raw[metadataKeyMessageKind], messageKindApproval)
		}
		if out.Context.TopicID != "topic-9" {
			t.Fatalf("TopicID = %q, want %q", out.Context.TopicID, "topic-9")
		}
		if out.ReplyToMessageID != "reply-anchor-1" {
			t.Fatalf("ReplyToMessageID = %q, want %q", out.ReplyToMessageID, "reply-anchor-1")
		}
	case <-time.After(time.Second):
		t.Fatal("approval reply was not sent")
	}
}

func TestTryHandleApprovalTextMultiplePendingRefusesBlindDecision(t *testing.T) {
	cm := &fakeApprovalChannelManager{sentCh: make(chan bus.OutboundMessage, 4)}
	al := &AgentLoop{
		pendingApprovals: newApprovalStore(),
		channelManager:   cm,
	}
	p1 := &pendingApproval{
		id:       "ap_first",
		channel:  "discord",
		chatID:   "chat-1",
		senderID: "user-1",
		tool:     "exec",
		decision: make(chan ApprovalDecision, 1),
	}
	p2 := &pendingApproval{
		id:       "ap_second",
		channel:  "discord",
		chatID:   "chat-1",
		senderID: "user-1",
		tool:     "write_file",
		decision: make(chan ApprovalDecision, 1),
	}
	al.pendingApprovals.put(p1)
	al.pendingApprovals.put(p2)

	// Ordinary chat text must not be intercepted.
	if al.tryHandleApprovalText(bus.InboundMessage{
		Channel:  "discord",
		ChatID:   "chat-1",
		SenderID: "user-1",
		Content:  "hello there",
	}) {
		t.Fatal("ordinary chat text must not be consumed")
	}

	// Blind "yes" with two pending approvals must refuse and list both IDs.
	if !al.tryHandleApprovalText(bus.InboundMessage{
		Channel:  "discord",
		ChatID:   "chat-1",
		SenderID: "user-1",
		Content:  "yes",
	}) {
		t.Fatal("expected ambiguous approval text to be handled with disambiguation reply")
	}
	if al.pendingApprovals.get("ap_first") == nil || al.pendingApprovals.get("ap_second") == nil {
		t.Fatal("ambiguous approval text must not resolve or remove pending approvals")
	}
	select {
	case out := <-cm.sentCh:
		if !strings.Contains(out.Content, "ap_first") ||
			!strings.Contains(out.Content, "exec") ||
			!strings.Contains(out.Content, "ap_second") ||
			!strings.Contains(out.Content, "write_file") ||
			!strings.Contains(out.Content, "/approval <id> approve|reject") {
			t.Fatalf("unexpected disambiguation reply: %q", out.Content)
		}
		if out.Context.Raw[metadataKeyMessageKind] != messageKindApproval {
			t.Fatalf("message_kind = %q, want %q", out.Context.Raw[metadataKeyMessageKind], messageKindApproval)
		}
	case <-time.After(time.Second):
		t.Fatal("expected disambiguation reply")
	}

	// Once one is removed, only one remains and text approval succeeds.
	al.pendingApprovals.remove(p1)
	if !al.tryHandleApprovalText(bus.InboundMessage{
		Channel:  "discord",
		ChatID:   "chat-1",
		SenderID: "user-1",
		Content:  "yes",
	}) {
		t.Fatal("expected single pending approval text to resolve")
	}
	select {
	case d := <-p2.decision:
		if !d.Approved {
			t.Fatal("expected p2 to be approved")
		}
	case <-time.After(time.Second):
		t.Fatal("p2 decision was not delivered")
	}
}

func TestApprovalOutboundMessagePreservesInboundContextWithoutMutation(t *testing.T) {
	in := &bus.InboundContext{
		Channel:          "telegram",
		ChatID:           "group-1",
		ChatType:         "group",
		TopicID:          "42",
		ReplyToMessageID: "orig-7",
		Raw:              map[string]string{"custom": "keep"},
	}
	out := approvalOutboundMessage("telegram", "group-1", "Approve?", in, "orig-7")
	if out.Context.Raw[metadataKeyMessageKind] != messageKindApproval {
		t.Fatalf("message_kind = %q, want %q", out.Context.Raw[metadataKeyMessageKind], messageKindApproval)
	}
	if out.Context.Raw[metadataKeyMessageKind] == messageKindToolFeedback {
		t.Fatal("approval messages must never reuse tool_feedback")
	}
	if out.Context.Raw["custom"] != "keep" {
		t.Fatalf("expected existing Raw metadata to be preserved: %+v", out.Context.Raw)
	}
	if _, leaked := in.Raw[metadataKeyMessageKind]; leaked {
		t.Fatal("approvalOutboundMessage must not mutate caller inboundCtx.Raw")
	}
	if out.Context.TopicID != "42" || out.ReplyToMessageID != "orig-7" {
		t.Fatalf("expected TopicID/ReplyToMessageID to be preserved, got %+v", out)
	}
}

func TestFormatApprovalSummaryRedactionURLAndTruncation(t *testing.T) {
	cfg := &config.Config{}
	summary := formatApprovalSummary(cfg, "exec", map[string]any{
		"command":    "curl https://alice:secret@example.com/hook?token=abc#frag\n--silent",
		"cwd":        "/tmp/work",
		"data":       "excluded-data",
		"content":    "excluded-content",
		"cookies":    "sid=secret",
		"xsec_token": "xsec-secret",
		"text":       "excluded-text",
		"value":      "excluded-value",
	})
	if strings.Contains(summary, "alice:secret") || strings.Contains(summary, "token=abc") ||
		strings.Contains(summary, "#frag") || strings.Contains(summary, "excluded-") ||
		strings.Contains(summary, "sid=secret") || strings.Contains(summary, "xsec-secret") ||
		strings.Contains(summary, "\n") {
		t.Fatalf("summary leaked sensitive/excluded/newline content: %q", summary)
	}
	if !strings.Contains(summary, "https://example.com/hook") || !strings.Contains(summary, "cwd=/tmp/work") {
		t.Fatalf("expected sanitized URL and cwd in summary, got %q", summary)
	}

	// Sensitive key substring redaction for allowed/mcp_ keys.
	mcpSummary := formatApprovalSummary(cfg, "mcp_github", map[string]any{
		"action":    "list",
		"auth_mode": "oauth",
		"keys":      "should-exclude",
		"old_text":  "should-exclude",
		"new_text":  "should-exclude",
	})
	if strings.Contains(mcpSummary, "should-exclude") || strings.Contains(mcpSummary, "oauth") {
		t.Fatalf("mcp summary leaked excluded/sensitive value: %q", mcpSummary)
	}

	// JSON array of URLs must strip every URL cleanly.
	urlsSummary := formatApprovalSummary(cfg, "web_fetch", map[string]any{
		"urls": []string{
			"https://u:p@a.example/one?k=1#f",
			"https://b.example/two?secret=2",
		},
	})
	if strings.Contains(urlsSummary, "u:p") || strings.Contains(urlsSummary, "k=1") ||
		strings.Contains(urlsSummary, "secret=2") {
		t.Fatalf("urls array leaked query/user/fragment: %q", urlsSummary)
	}
	if !strings.Contains(urlsSummary, "https://a.example/one") ||
		!strings.Contains(urlsSummary, "https://b.example/two") {
		t.Fatalf("expected sanitized array URLs, got %q", urlsSummary)
	}

	// Single value <= 120 runes and total <= 240 runes.
	longSummary := formatApprovalSummary(cfg, "exec", map[string]any{
		"command": strings.Repeat("甲", 180),
		"cwd":     strings.Repeat("乙", 180),
		"workdir": strings.Repeat("丙", 180),
	})
	if utf8.RuneCountInString(longSummary) > approvalSummaryMaxTotalRune {
		t.Fatalf(
			"summary rune count = %d, exceeds %d",
			utf8.RuneCountInString(longSummary),
			approvalSummaryMaxTotalRune,
		)
	}
	if first := strings.Split(longSummary, ", ")[0]; utf8.RuneCountInString(
		first,
	) > approvalSummaryMaxValueRune+len(
		"command=",
	) {
		t.Fatalf("single value exceeded cap: %q", first)
	}

	if got := formatApprovalSummary(cfg, "exec", nil); got != "" {
		t.Fatalf("nil args should produce empty summary, got %q", got)
	}
}

func TestRequestToolApprovalCallsCleanerAndPassesSummary(t *testing.T) {
	ch := &fakeApprovalChannel{}
	cm := &fakeApprovalChannelManager{ch: ch, sentCh: make(chan bus.OutboundMessage, 2)}
	cfg := &config.Config{}
	cfg.Tools.Approval = config.ApprovalConfig{
		Enabled:        true,
		Tools:          []string{"exec"},
		TimeoutSeconds: 5,
	}
	al := &AgentLoop{
		cfg:              cfg,
		channelManager:   cm,
		pendingApprovals: newApprovalStore(),
	}
	ch.onSend = func(approvalID string) {
		go func() {
			_, _ = al.resolveApproval(approvalID, "user-1", true)
		}()
	}

	decision, requested := al.RequestToolApproval(
		context.Background(),
		"discord",
		"chat-1",
		"user-1",
		"sess-1",
		"exec",
		&bus.InboundContext{Channel: "discord", ChatID: "chat-1", TopicID: "t1"},
		"m-1",
		map[string]any{"command": "echo hi"},
	)
	if !requested || !decision.Approved {
		t.Fatalf("unexpected decision: requested=%v decision=%+v", requested, decision)
	}
	ch.mu.Lock()
	gotReq := ch.sentRequester
	gotTool := ch.sentTool
	gotSummary := ch.sentSummary
	gotApprovalID := ch.sentApprovalID
	gotCleared := append([]string(nil), ch.clearedIDs...)
	ch.clearedIDs = nil
	ch.sendErr = errors.New("buttons unsupported")
	ch.onSend = func(approvalID string) {
		go func() {
			time.Sleep(10 * time.Millisecond)
			_, _ = al.resolveApproval(approvalID, "user-1", false)
		}()
	}
	ch.mu.Unlock()

	if gotReq != "user-1" || gotTool != "exec" || gotSummary != "command=echo hi" {
		t.Fatalf("unexpected SendApproval args: req=%q tool=%q summary=%q",
			gotReq, gotTool, gotSummary)
	}
	if len(gotCleared) != 1 || gotCleared[0] != gotApprovalID {
		t.Fatalf("expected ClearApproval(%q), got %+v", gotApprovalID, gotCleared)
	}

	// Verify text fallback also triggers ClearApproval and includes Details + message_kind=approval.
	decision, requested = al.RequestToolApproval(
		context.Background(),
		"discord",
		"chat-1",
		"user-1",
		"sess-1",
		"exec",
		&bus.InboundContext{Channel: "discord", ChatID: "chat-1", TopicID: "t2"},
		"m-2",
		map[string]any{"command": "ls -la"},
	)
	if !requested || decision.Approved {
		t.Fatalf("expected rejected fallback decision: requested=%v decision=%+v", requested, decision)
	}
	ch.mu.Lock()
	fbApprovalID := ch.sentApprovalID
	fbCleared := append([]string(nil), ch.clearedIDs...)
	ch.mu.Unlock()
	if len(fbCleared) != 1 || fbCleared[0] != fbApprovalID {
		t.Fatalf("expected fallback ClearApproval(%q), got %+v", fbApprovalID, fbCleared)
	}
	select {
	case out := <-cm.sentCh:
		if !strings.Contains(out.Content, "Details: command=ls -la") {
			t.Fatalf("expected Details summary in text fallback: %q", out.Content)
		}
		if out.Context.Raw[metadataKeyMessageKind] != messageKindApproval {
			t.Fatalf(
				"fallback message_kind = %q, want %q",
				out.Context.Raw[metadataKeyMessageKind],
				messageKindApproval,
			)
		}
		if out.Context.TopicID != "t2" || out.ReplyToMessageID != "m-2" {
			t.Fatalf("expected fallback to keep topic/reply: %+v", out)
		}
	case <-time.After(time.Second):
		t.Fatal("expected fallback text message")
	}
}

func TestResolveApprovalWithIdentityLinks(t *testing.T) {
	al := &AgentLoop{
		cfg: &config.Config{
			Session: config.SessionConfig{
				IdentityLinks: map[string][]string{
					"alice": {"telegram:tg-1", "discord:dc-1"},
				},
			},
		},
		pendingApprovals: newApprovalStore(),
	}
	p := &pendingApproval{
		id:        "ap_link_1",
		channel:   "telegram",
		chatID:    "chat-1",
		senderID:  "tg-1",
		tool:      "exec",
		createdAt: time.Now(),
		decision:  make(chan ApprovalDecision, 1),
	}
	al.pendingApprovals.put(p)

	if ok, _ := al.resolveApprovalForChannel("ap_link_1", "discord", "dc-intruder", true); ok {
		t.Fatal("intruder must not resolve approval")
	}
	if ok, reply := al.resolveApprovalForChannel("ap_link_1", "discord", "dc-1", true); !ok {
		t.Fatalf("linked sender should resolve approval, got: %s", reply)
	}
	select {
	case d := <-p.decision:
		if !d.Approved {
			t.Fatal("expected Approved=true")
		}
	default:
		t.Fatal("expected decision on channel")
	}
}
