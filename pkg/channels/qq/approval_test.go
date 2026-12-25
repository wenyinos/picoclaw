package qq

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/dto/keyboard"
	"github.com/tencent-connect/botgo/openapi/options"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

type approvalReplyAPI struct {
	fakeQQAPI
	messageID string
}

func (a *approvalReplyAPI) PostGroupMessage(
	ctx context.Context,
	groupID string,
	msg dto.APIMessage,
	opt ...options.Option,
) (*dto.Message, error) {
	a.groupMessages = append(a.groupMessages, msg)
	a.groupTargets = append(a.groupTargets, groupID)
	if a.groupErr != nil {
		return nil, a.groupErr
	}
	return &dto.Message{ID: a.messageID}, nil
}

func newApprovalInteraction(
	interactionID, scene, chatID, senderID, buttonData string,
) *dto.WSInteractionData {
	resolved, _ := json.Marshal(qqInteractionResolved{
		ButtonData: buttonData,
		ButtonID:   "btn-1",
	})
	data := &dto.WSInteractionData{
		ID:    interactionID,
		Scene: scene,
		Data: &dto.InteractionData{
			Type:     dto.InteractionDataType(11),
			Resolved: resolved,
		},
	}
	if scene == "group" {
		data.ChatType = 1
		data.GroupOpenID = chatID
		data.GroupMemberOpenID = senderID
	} else {
		data.ChatType = 2
		data.UserOpenID = senderID
	}
	return data
}

func TestSendApproval_SendsTextMsgWithRestrictedButtons(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	api := &approvalReplyAPI{messageID: "approval-msg-1"}
	ch.api = api
	ch.SetRunning(true)
	ch.setChatKind("group-1", "group")

	msgID, err := ch.SendApproval(
		context.Background(), "group-1", "requester-1", "req-1", "exec", "rm -rf /tmp/demo",
	)
	if err != nil {
		t.Fatalf("SendApproval() error = %v", err)
	}
	if msgID != "approval-msg-1" {
		t.Fatalf("msgID = %q, want approval-msg-1", msgID)
	}
	if !ch.approvals.Match("req-1", "requester-1") {
		t.Fatal("expected requester binding to be stored after send success")
	}

	if len(api.groupMessages) != 1 {
		t.Fatalf("groupMessages = %d, want 1", len(api.groupMessages))
	}
	created := sentTextMessage(t, api.groupMessages[0])
	if created.MsgType != dto.TextMsg {
		t.Fatalf("MsgType = %d, want TextMsg (%d)", created.MsgType, dto.TextMsg)
	}
	if created.Markdown != nil {
		t.Fatalf("expected nil Markdown, got %#v", created.Markdown)
	}
	if !strings.Contains(created.Content, "exec") || !strings.Contains(created.Content, "req-1") {
		t.Fatalf("unexpected approval content = %q", created.Content)
	}
	if created.Keyboard == nil || created.Keyboard.Content == nil || len(created.Keyboard.Content.Rows) != 1 {
		t.Fatalf("unexpected keyboard = %#v", created.Keyboard)
	}
	buttons := created.Keyboard.Content.Rows[0].Buttons
	if len(buttons) != 2 {
		t.Fatalf("len(buttons) = %d, want 2", len(buttons))
	}

	wantSpecs := []struct {
		data  string
		style int
	}{
		{data: "approval:req-1:approve", style: 4},
		{data: "approval:req-1:reject", style: 3},
	}
	for i, spec := range wantSpecs {
		btn := buttons[i]
		if btn.GroupID != "req-1" {
			t.Fatalf("button[%d].GroupID = %q, want req-1", i, btn.GroupID)
		}
		if btn.RenderData == nil || btn.RenderData.Style != spec.style {
			t.Fatalf("button[%d].RenderData = %#v, want style %d", i, btn.RenderData, spec.style)
		}
		if btn.Action == nil {
			t.Fatalf("button[%d].Action is nil", i)
		}
		if btn.Action.Type != keyboard.ActionTypeCallback {
			t.Fatalf("button[%d].Action.Type = %v, want callback", i, btn.Action.Type)
		}
		if btn.Action.Data != spec.data {
			t.Fatalf("button[%d].Action.Data = %q, want %q", i, btn.Action.Data, spec.data)
		}
		if btn.Action.ClickLimit != 1 {
			t.Fatalf("button[%d].Action.ClickLimit = %d, want 1", i, btn.Action.ClickLimit)
		}
		if btn.Action.Permission == nil ||
			btn.Action.Permission.Type != keyboard.PermissionTypeSpecifyUserIDs ||
			len(btn.Action.Permission.SpecifyUserIDs) != 1 ||
			btn.Action.Permission.SpecifyUserIDs[0] != "requester-1" {
			t.Fatalf("button[%d].Action.Permission = %#v", i, btn.Action.Permission)
		}
	}

	ch.ClearApproval("req-1")
	if ch.approvals.Match("req-1", "requester-1") {
		t.Fatal("ClearApproval must delete stored binding")
	}
}

func TestSendApproval_FailureDoesNotStoreRequester(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	api := &approvalReplyAPI{fakeQQAPI: fakeQQAPI{groupErr: errors.New("keyboard rejected")}}
	ch.api = api
	ch.SetRunning(true)
	ch.setChatKind("group-1", "group")

	if _, err := ch.SendApproval(
		context.Background(), "group-1", "requester-1", "req-fail", "exec", "summary",
	); err == nil {
		t.Fatal("expected error when platform rejects approval keyboard")
	}
	if ch.approvals.Match("req-fail", "requester-1") {
		t.Fatal("failed send must not store requester binding")
	}
}

func TestHandleApprovalInteraction_GroupDoubleCheckAndBypass(t *testing.T) {
	ch, messageBus := newTestQQChannel(t, &config.QQSettings{})
	api := &fakeQQAPI{}
	ch.api = api
	ch.SetRunning(true)
	ch.approvals.Store("req-1", "requester-1", 0)
	ch.mutateChatState("group-1", true, func(s *qqChatState) {
		s.kind = "group"
		s.lastMsgID = "prev-msg"
	})

	// Non-requester click must be rejected without consuming the approval or
	// updating passive-reply event state.
	if err := ch.handleInteractionData(newApprovalInteraction(
		"inter-wrong", "group", "group-1", "other-user", "approval:req-1:approve",
	)); err != nil {
		t.Fatalf("handleInteractionData(wrong user) error = %v", err)
	}
	if len(api.interactions) != 1 || api.interactions[0] != "inter-wrong" {
		t.Fatalf("interactions = %#v, want [inter-wrong]", api.interactions)
	}
	if ch.hasLastEventID("group-1") {
		t.Fatal("rejected approval callback must not update lastEventID")
	}
	if !ch.approvals.Match("req-1", "requester-1") {
		t.Fatal("rejected click must not consume requester binding")
	}
	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("unexpected inbound for wrong user: %+v", msg)
	case <-time.After(30 * time.Millisecond):
	}

	// Authorized requester click publishes directly (no typing/placeholder
	// sent to api.groupMessages) and consumes the approval binding.
	if err := ch.handleInteractionData(newApprovalInteraction(
		"inter-ok", "group", "group-1", "requester-1", "approval:req-1:approve",
	)); err != nil {
		t.Fatalf("handleInteractionData(requester) error = %v", err)
	}
	inbound := waitInboundMessage(t, messageBus)
	if inbound.Content != "/approval req-1 approve" {
		t.Fatalf("inbound.Content = %q, want %q", inbound.Content, "/approval req-1 approve")
	}
	if len(api.groupMessages) != 0 {
		t.Fatalf("approval callback must bypass HandleInboundContext, sent %d group msgs", len(api.groupMessages))
	}
	if got, ok := ch.getLastEventID("group-1"); !ok || got != "inter-ok" {
		t.Fatalf("lastEventID = (%q, %v), want (inter-ok, true)", got, ok)
	}

	// Replay click after consumption must be ignored.
	if err := ch.handleInteractionData(newApprovalInteraction(
		"inter-replay", "group", "group-1", "requester-1", "approval:req-1:approve",
	)); err != nil {
		t.Fatalf("handleInteractionData(replay) error = %v", err)
	}
	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("unexpected inbound on replayed approval: %+v", msg)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestHandleApprovalInteraction_DMUsesReadOnlyPolicyCheck(t *testing.T) {
	messageBus := bus.NewMessageBus()
	ch := &QQChannel{
		BaseChannel: channels.NewBaseChannel(
			"qq",
			&config.QQSettings{},
			messageBus,
			nil,
			channels.WithDMAllowList([]string{"user-allowed"}),
		),
		config: &config.QQSettings{},
		api:    &fakeQQAPI{},
		done:   make(chan struct{}),
		ctx:    context.Background(),
	}
	ch.SetPairingConfig("qq", config.DMPolicyPairing, channels.NewPairingStore(t.TempDir()))
	ch.SetRunning(true)
	ch.approvals.Store("req-dm", "user-allowed", 0)

	api := ch.api.(*fakeQQAPI)
	if err := ch.handleInteractionData(newApprovalInteraction(
		"inter-dm-denied", "c2c", "user-stranger", "user-stranger", "approval:req-dm:reject",
	)); err != nil {
		t.Fatalf("handleInteractionData(dm denied) error = %v", err)
	}
	if len(api.c2cMessages) != 0 {
		t.Fatalf("approval callback must not call AuthorizeDM, sent %d pairing replies", len(api.c2cMessages))
	}
	if !ch.approvals.Match("req-dm", "user-allowed") {
		t.Fatal("denied DM click must not consume requester binding")
	}

	if err := ch.handleInteractionData(newApprovalInteraction(
		"inter-dm-ok", "c2c", "user-allowed", "user-allowed", "approval:req-dm:reject",
	)); err != nil {
		t.Fatalf("handleInteractionData(dm ok) error = %v", err)
	}
	inbound := waitInboundMessage(t, messageBus)
	if inbound.Content != "/approval req-dm reject" {
		t.Fatalf("inbound.Content = %q, want %q", inbound.Content, "/approval req-dm reject")
	}
}

func TestHandleApprovalInteraction_MalformedDoesNotFallThrough(t *testing.T) {
	ch, messageBus := newTestQQChannel(t, &config.QQSettings{})
	ch.api = &fakeQQAPI{}
	ch.SetRunning(true)

	if err := ch.handleInteractionData(newApprovalInteraction(
		"inter-bad", "group", "group-1", "member-1", "approval:broken",
	)); err != nil {
		t.Fatalf("handleInteractionData(malformed) error = %v", err)
	}
	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("malformed approval callback must not publish inbound: %+v", msg)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestQQChannel_LazyCachesAndEventExpiry(t *testing.T) {
	var ch QQChannel
	if ch.isDuplicate("m1") {
		t.Fatal("first seen message must not be duplicate")
	}
	if !ch.isDuplicate("m1") {
		t.Fatal("second seen message must be duplicate")
	}
	ch.setChatKind("g1", "group")
	if got := ch.getChatKind("g1"); got != "group" {
		t.Fatalf("getChatKind() = %q, want group", got)
	}

	ch.mutateChatState("g1", true, func(s *qqChatState) {
		s.lastEventID = "evt-old"
		s.eventExpiresAt = time.Now().Add(-time.Second)
	})
	if ch.hasLastEventID("g1") {
		t.Fatal("expired eventID must not be returned")
	}
	msg := &dto.MessageToCreate{}
	ch.applyPassiveReplyMetadata("g1", msg)
	if msg.EventID != "" {
		t.Fatalf("expired eventID must not populate passive reply, got %q", msg.EventID)
	}
}

func TestQQChannel_StopClearsApprovals(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	ch.approvals.Store("req-stop", "user-1", 0)
	if err := ch.Stop(context.Background()); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if ch.approvals.Match("req-stop", "user-1") {
		t.Fatal("Stop() must clear pending approvals")
	}
}
