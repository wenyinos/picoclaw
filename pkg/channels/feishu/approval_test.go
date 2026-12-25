//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func makeApprovalEvent(
	chatID, messageID, userID, openID, approvalID, action, tool string,
) *callback.CardActionTriggerEvent {
	var userIDPtr *string
	if userID != "" {
		u := userID
		userIDPtr = &u
	}
	return &callback.CardActionTriggerEvent{
		Event: &callback.CardActionTriggerRequest{
			Operator: &callback.Operator{
				UserID: userIDPtr,
				OpenID: openID,
			},
			Action: &callback.CallBackAction{
				Value: map[string]any{
					"approval_id":     approvalID,
					"approval_action": action,
					"tool":            tool,
				},
			},
			Context: &callback.Context{
				OpenChatID:    chatID,
				OpenMessageID: messageID,
			},
		},
	}
}

func TestExtractFeishuOperatorIDPreference(t *testing.T) {
	tests := []struct {
		name string
		op   *callback.Operator
		want string
	}{
		{name: "nil operator", op: nil, want: ""},
		{
			name: "user_id preferred over open_id",
			op:   &callback.Operator{UserID: strPtr(" u_123 "), OpenID: "ou_456"},
			want: "u_123",
		},
		{
			name: "blank user_id falls back to open_id",
			op:   &callback.Operator{UserID: strPtr("   "), OpenID: " ou_456 "},
			want: "ou_456",
		},
		{
			name: "nil user_id falls back to open_id",
			op:   &callback.Operator{UserID: nil, OpenID: "ou_789"},
			want: "ou_789",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractFeishuOperatorID(tt.op); got != tt.want {
				t.Fatalf("extractFeishuOperatorID() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSendApprovalSendsSchema2CardAndStoresRequester(t *testing.T) {
	srv := newFeishuTestServer(t)
	ch := newTestFeishuChannel(t, srv.server.URL, &config.FeishuSettings{})

	msgID, err := ch.SendApproval(context.Background(), "oc_chat", "u_req", "ap_1", "exec", "ls -la")
	if err != nil {
		t.Fatalf("SendApproval() error = %v", err)
	}
	if msgID != "om_created" {
		t.Fatalf("SendApproval() msgID = %q, want om_created", msgID)
	}
	if !ch.approvals.Match("ap_1", "u_req") {
		t.Fatal("expected requester binding to be stored after send")
	}

	creates := srv.creates()
	if len(creates) != 1 {
		t.Fatalf("create requests = %d, want 1", len(creates))
	}
	rawCard, _ := creates[0].body["content"].(string)
	var card struct {
		Schema string `json:"schema"`
		Header struct {
			Title struct {
				Content string `json:"content"`
			} `json:"title"`
		} `json:"header"`
		Body struct {
			Elements []struct {
				Tag       string `json:"tag"`
				Type      string `json:"type"`
				Content   string `json:"content"`
				Behaviors []struct {
					Type  string         `json:"type"`
					Value map[string]any `json:"value"`
				} `json:"behaviors"`
			} `json:"elements"`
		} `json:"body"`
	}
	if err := json.Unmarshal([]byte(rawCard), &card); err != nil {
		t.Fatalf("unmarshal approval card: %v\nraw=%s", err, rawCard)
	}
	if card.Schema != "2.0" {
		t.Fatalf("schema = %q, want 2.0", card.Schema)
	}
	if card.Header.Title.Content == "" {
		t.Fatal("approval card header title must not be empty")
	}
	var gotMarkdown string
	var gotApprove, gotReject bool
	for _, elem := range card.Body.Elements {
		if elem.Tag == "markdown" {
			gotMarkdown = elem.Content
		}
		if elem.Tag == "button" && len(elem.Behaviors) == 1 && elem.Behaviors[0].Type == "callback" {
			val := elem.Behaviors[0].Value
			if val["approval_id"] != "ap_1" || val["tool"] != "exec" {
				t.Fatalf("unexpected callback value: %#v", val)
			}
			switch elem.Type {
			case "primary":
				gotApprove = val["approval_action"] == "approve"
			case "danger":
				gotReject = val["approval_action"] == "reject"
			}
		}
	}
	if !strings.Contains(gotMarkdown, "exec") || !strings.Contains(gotMarkdown, "ls -la") {
		t.Fatalf("approval markdown = %q, want tool and summary", gotMarkdown)
	}
	if !gotApprove || !gotReject {
		t.Fatalf("expected primary approve and danger reject buttons: approve=%v reject=%v", gotApprove, gotReject)
	}

	// Delivery failure must not store a requester binding.
	srv.mu.Lock()
	srv.failCreate = true
	srv.mu.Unlock()
	if _, err := ch.SendApproval(context.Background(), "oc_chat", "u_req", "ap_fail", "exec", ""); err == nil {
		t.Fatal("expected error on failed card delivery")
	}
	if ch.approvals.Match("ap_fail", "u_req") {
		t.Fatal("requester binding must not be stored when send fails")
	}

	// ClearApproval removes a single entry; Stop clears all remaining entries.
	ch.ClearApproval("ap_1")
	if ch.approvals.Match("ap_1", "u_req") {
		t.Fatal("expected ap_1 to be cleared by ClearApproval")
	}
	ch.approvals.Store("ap_stop", "u_req", 0)
	if err := ch.Stop(context.Background()); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if ch.approvals.Match("ap_stop", "u_req") {
		t.Fatal("expected ap_stop to be cleared on Stop")
	}
	if _, err := ch.SendApproval(context.Background(), "oc_chat", "u_req", "ap_after_stop", "exec", ""); !errors.Is(
		err,
		channels.ErrNotRunning,
	) {
		t.Fatalf("SendApproval while stopped = %v, want ErrNotRunning", err)
	}
}

func TestHandleApprovalCardActionBypassesNativeCommandPanelAndUpdatesCard(t *testing.T) {
	msgBus := bus.NewMessageBus()
	defer msgBus.Close()

	cfg := &config.FeishuSettings{NativeCommandPanel: false}
	ch := &FeishuChannel{
		BaseChannel: channels.NewBaseChannel("feishu", cfg, msgBus, []string{"feishu_ops:u_req"}),
		config:      cfg,
	}
	ch.SetName("feishu_ops")
	ch.lastInbound.Store("oc_group", bus.InboundContext{ChatType: "group"})
	ch.approvals.Store("ap_1", "u_req", 0)

	event := makeApprovalEvent("oc_group", "om_card_1", "u_req", "ou_req", "ap_1", "approve", "exec")
	resp, err := ch.handleCardActionTrigger(context.Background(), event)
	if err != nil {
		t.Fatalf("handleCardActionTrigger() error = %v", err)
	}
	if resp.Toast == nil || resp.Toast.Type != "success" {
		t.Fatalf("expected success toast, got %+v", resp.Toast)
	}
	if resp.Card == nil || resp.Card.Type != "raw" {
		t.Fatalf("expected raw resolved card, got %+v", resp.Card)
	}
	cardJSON, err := json.Marshal(resp.Card.Data)
	if err != nil {
		t.Fatalf("marshal resolved card: %v", err)
	}
	if strings.Contains(string(cardJSON), `"button"`) {
		t.Fatalf("resolved approval card must not retain buttons: %s", cardJSON)
	}

	select {
	case msg := <-msgBus.InboundChan():
		if msg.Channel != "feishu_ops" {
			t.Fatalf("Channel = %q, want feishu_ops", msg.Channel)
		}
		if msg.SenderID != "u_req" {
			t.Fatalf("SenderID = %q, want u_req", msg.SenderID)
		}
		if msg.Context.ChatType != "group" {
			t.Fatalf("ChatType = %q, want group", msg.Context.ChatType)
		}
		if msg.MessageID != "om_card_1" {
			t.Fatalf("MessageID = %q, want om_card_1", msg.MessageID)
		}
		if msg.Content != "/approval ap_1 approve" {
			t.Fatalf("Content = %q, want /approval ap_1 approve", msg.Content)
		}
	default:
		t.Fatal("expected approval decision to be published")
	}

	// Second click is rejected without updating card or publishing again.
	dupResp, err := ch.handleCardActionTrigger(context.Background(), event)
	if err != nil {
		t.Fatalf("duplicate handleCardActionTrigger() error = %v", err)
	}
	if dupResp.Toast == nil || dupResp.Toast.Type != "warning" || dupResp.Card != nil {
		t.Fatalf("expected warning toast and nil card on duplicate click, got %+v", dupResp)
	}
	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("unexpected duplicate inbound message: %+v", msg)
	default:
	}
}

func TestHandleApprovalCardActionWrongRequesterDoesNotConsumeOrUpdate(t *testing.T) {
	msgBus := bus.NewMessageBus()
	defer msgBus.Close()

	cfg := &config.FeishuSettings{}
	ch := &FeishuChannel{
		BaseChannel: channels.NewBaseChannel("feishu", cfg, msgBus, nil),
		config:      cfg,
	}
	ch.approvals.Store("ap_2", "u_owner", 0)

	wrongEvent := makeApprovalEvent("oc_group", "om_card_2", "u_other", "ou_other", "ap_2", "reject", "exec")
	resp, err := ch.handleCardActionTrigger(context.Background(), wrongEvent)
	if err != nil {
		t.Fatalf("handleCardActionTrigger() error = %v", err)
	}
	if resp.Toast == nil || resp.Toast.Type != "warning" || resp.Card != nil {
		t.Fatalf("expected warning toast and nil card for wrong requester, got %+v", resp)
	}
	if !ch.approvals.Match("ap_2", "u_owner") {
		t.Fatal("wrong requester click must not consume approval")
	}
	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("unexpected message from wrong requester: %+v", msg)
	default:
	}
}

func TestHandleApprovalCardActionUsesReadOnlyDMCheck(t *testing.T) {
	msgBus := bus.NewMessageBus()
	defer msgBus.Close()

	pairing := channels.NewPairingStore(t.TempDir())
	cfg := &config.FeishuSettings{}
	ch := &FeishuChannel{
		BaseChannel: channels.NewBaseChannel("feishu", cfg, msgBus, nil),
		config:      cfg,
	}
	ch.SetPairingConfig("feishu", config.DMPolicyPairing, pairing)
	ch.lastInbound.Store("oc_dm", bus.InboundContext{ChatType: "direct"})
	ch.approvals.Store("ap_dm", "u_stranger", 0)

	event := makeApprovalEvent("oc_dm", "om_card_dm", "u_stranger", "ou_stranger", "ap_dm", "approve", "exec")
	resp, err := ch.handleCardActionTrigger(context.Background(), event)
	if err != nil {
		t.Fatalf("handleCardActionTrigger() error = %v", err)
	}
	if resp.Toast == nil || resp.Toast.Type != "warning" || resp.Card != nil {
		t.Fatalf("expected warning toast and nil card for unauthorized DM, got %+v", resp)
	}
	if !ch.approvals.Match("ap_dm", "u_stranger") {
		t.Fatal("unauthorized DM click must not consume approval")
	}

	snapshot, err := pairing.List("feishu")
	if err != nil {
		t.Fatalf("pairing.List() error = %v", err)
	}
	if len(snapshot.Pending) != 0 {
		t.Fatalf("approval card action must not issue pairing requests, got %d", len(snapshot.Pending))
	}
}
