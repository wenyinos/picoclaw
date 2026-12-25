package qq

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/dto/keyboard"
	"github.com/tencent-connect/botgo/interaction/signature"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newTestQQChannel(t *testing.T, settings *config.QQSettings) (*QQChannel, *bus.MessageBus) {
	t.Helper()
	messageBus := bus.NewMessageBus()
	ch := &QQChannel{
		BaseChannel: channels.NewBaseChannel("qq", settings, messageBus, nil,
			channels.WithGroupTrigger(config.GroupTriggerConfig{}),
		),
		config: settings,
		done:   make(chan struct{}),
		ctx:    context.Background(),
	}
	return ch, messageBus
}

func rawEventPayload(t *testing.T, eventType dto.EventType, data any) (*dto.WSPayload, []byte) {
	t.Helper()
	body, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("json.Marshal(): %v", err)
	}
	payload := &dto.WSPayload{RawMessage: body}
	payload.Type = eventType
	return payload, body
}

func TestHandleRawEvent_GroupMessageGate(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "enabled"}[enabled], func(t *testing.T) {
			ch, messageBus := newTestQQChannel(t, &config.QQSettings{
				ReceiveAllGroupMessages: enabled,
			})
			payload, body := rawEventPayload(t, eventGroupMessageCreate, map[string]any{
				"id":           "msg-full",
				"group_openid": "group-open-1",
				"content":      "hello everyone",
				"author":       map[string]any{"member_openid": "member-1", "username": "alice"},
			})

			if err := ch.dispatchGatewayEvent(string(payload.Type), body); err != nil {
				t.Fatalf("handleRawEvent() error = %v", err)
			}

			if !enabled {
				select {
				case inbound := <-messageBus.InboundChan():
					t.Fatalf("unexpected inbound when disabled: %+v", inbound)
				case <-time.After(50 * time.Millisecond):
				}
				return
			}

			inbound := waitInboundMessage(t, messageBus)
			if inbound.ChatID != "group-open-1" {
				t.Fatalf("ChatID = %q, want group-open-1", inbound.ChatID)
			}
			if inbound.Context.ChatType != "group" || inbound.SenderID != "member-1" {
				t.Fatalf("context = %+v", inbound.Context)
			}
			if inbound.Context.Mentioned {
				t.Fatal("full group message must not be marked as mentioned")
			}
		})
	}
}

func TestHandleGroupMessageData_MentionOnlyFiltersFullMessages(t *testing.T) {
	ch, messageBus := newTestQQChannel(t, &config.QQSettings{})
	ch.BaseChannel = channels.NewBaseChannel("qq", nil, messageBus, nil,
		channels.WithGroupTrigger(config.GroupTriggerConfig{MentionOnly: true}),
	)

	if err := ch.handleGroupMessageData(&qqGroupMessageData{
		ID:          "msg-full",
		GroupOpenID: "group-1",
		Content:     "ordinary chat",
		Author:      &qqMessageAuthor{MemberOpenID: "member-1"},
	}, false); err != nil {
		t.Fatalf("handleGroupMessageData() error = %v", err)
	}
	select {
	case inbound := <-messageBus.InboundChan():
		t.Fatalf("unexpected inbound for non-mentioned full message: %+v", inbound)
	case <-time.After(50 * time.Millisecond):
	}

	if err := ch.handleGroupMessageData(&qqGroupMessageData{
		ID:          "msg-at",
		GroupOpenID: "group-1",
		Content:     "hello",
		Author:      &qqMessageAuthor{MemberOpenID: "member-1"},
	}, true); err != nil {
		t.Fatalf("handleGroupMessageData() error = %v", err)
	}
	inbound := waitInboundMessage(t, messageBus)
	if !inbound.Context.Mentioned {
		t.Fatal("AT message must be marked as mentioned")
	}
}

func TestHandleInteraction_RespondsAndPublishes(t *testing.T) {
	ch, messageBus := newTestQQChannel(t, &config.QQSettings{})
	api := &fakeQQAPI{}
	ch.api = api
	ch.SetRunning(true)

	resolved, _ := json.Marshal(qqInteractionResolved{ButtonData: "/confirm", ButtonID: "ok"})
	err := ch.handleInteractionData(&dto.WSInteractionData{
		ID:                "interaction-1",
		Scene:             "group",
		ChatType:          1,
		GroupOpenID:       "group-1",
		GroupMemberOpenID: "member-1",
		Data: &dto.InteractionData{
			Type:     dto.InteractionDataType(11),
			Resolved: resolved,
		},
	})
	if err != nil {
		t.Fatalf("handleInteraction() error = %v", err)
	}
	if len(api.interactions) != 1 || api.interactions[0] != "interaction-1" {
		t.Fatalf("interactions = %#v", api.interactions)
	}

	inbound := waitInboundMessage(t, messageBus)
	if inbound.Content != "/confirm" {
		t.Fatalf("Content = %q", inbound.Content)
	}
	if inbound.Context.Raw["button_id"] != "ok" {
		t.Fatalf("button_id = %q", inbound.Context.Raw["button_id"])
	}
	if inbound.Context.Raw["interaction_id"] != "interaction-1" {
		t.Fatalf("interaction_id = %q", inbound.Context.Raw["interaction_id"])
	}
}

func TestHandleInteraction_FeedbackDoesNotRespond(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	api := &fakeQQAPI{}
	ch.api = api
	ch.SetRunning(true)

	err := ch.handleInteractionData(&dto.WSInteractionData{
		ID:         "interaction-feedback",
		Scene:      "c2c",
		UserOpenID: "user-1",
		Data:       &dto.InteractionData{Type: dto.InteractionDataType(13)},
	})
	if err != nil {
		t.Fatalf("handleInteraction() error = %v", err)
	}
	if len(api.interactions) != 0 {
		t.Fatalf("type=13 must not be responded to, got %#v", api.interactions)
	}
}

func TestRecallMessage_RoutesByChatKind(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	api := &fakeQQAPI{}
	ch.api = api
	ch.setChatKind("group-1", "group")
	ch.setChatKind("user-1", "direct")

	if err := ch.RecallMessage(context.Background(), "group-1", "msg-1"); err != nil {
		t.Fatalf("RecallMessage(group) error = %v", err)
	}
	if err := ch.RecallMessage(context.Background(), "user-1", "msg-2"); err != nil {
		t.Fatalf("RecallMessage(c2c) error = %v", err)
	}
	if len(api.retractGroup) != 1 || api.retractGroup[0] != "group-1/msg-1" {
		t.Fatalf("retractGroup = %#v", api.retractGroup)
	}
	if len(api.retractC2C) != 1 || api.retractC2C[0] != "user-1/msg-2" {
		t.Fatalf("retractC2C = %#v", api.retractC2C)
	}
}

func TestSendStructured_IncludesKeyboard(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	api := &fakeQQAPI{}
	ch.api = api
	ch.SetRunning(true)

	_, err := ch.SendStructured(context.Background(), "group-1", QQStructuredMessage{
		Content:  "choose",
		Keyboard: &keyboard.MessageKeyboard{ID: "template-1"},
	})
	if err != nil {
		t.Fatalf("SendStructured() error = %v", err)
	}
	if len(api.groupMessages) != 1 {
		t.Fatalf("groupMessages = %d", len(api.groupMessages))
	}
	created, ok := api.groupMessages[0].(*dto.MessageToCreate)
	if !ok {
		t.Fatalf("message type = %T", api.groupMessages[0])
	}
	if created.Keyboard == nil || created.Keyboard.ID != "template-1" {
		t.Fatalf("keyboard = %#v", created.Keyboard)
	}
	if created.MsgType != dto.MarkdownMsg {
		t.Fatalf("MsgType = %d, want MarkdownMsg", created.MsgType)
	}
}

func TestLifecycleEvent_NotifyGate(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "enabled"}[enabled], func(t *testing.T) {
			ch, _ := newTestQQChannel(t, &config.QQSettings{NotifyGroupEvents: enabled})
			api := &fakeQQAPI{}
			ch.api = api
			ch.SetRunning(true)

			payload, body := rawEventPayload(t, eventGroupMemberAdd, map[string]any{
				"group_openid":  "group-1",
				"member_openid": "member-2",
			})
			if err := ch.dispatchGatewayEvent(string(payload.Type), body); err != nil {
				t.Fatalf("handleRawEvent() error = %v", err)
			}
			if enabled {
				if len(api.groupMessages) != 1 {
					t.Fatalf("groupMessages = %d, want 1", len(api.groupMessages))
				}
				created := api.groupMessages[0].(*dto.MessageToCreate)
				if !strings.Contains(created.Content, "member-2") {
					t.Fatalf("notice = %q", created.Content)
				}
			} else if len(api.groupMessages) != 0 {
				t.Fatalf("notifications must be disabled, got %d", len(api.groupMessages))
			}
		})
	}
}

func TestWebhookValidation_Signature(t *testing.T) {
	settings := &config.QQSettings{AppID: "app-1", Transport: "webhook"}
	settings.AppSecret = *config.NewSecureString("test-secret")
	ch, _ := newTestQQChannel(t, settings)

	request := httptest.NewRequest(http.MethodPost, "/webhook/qq", strings.NewReader(
		`{"op":13,"d":{"plain_token":"token-1","event_ts":"1725442341"}}`,
	))
	recorder := httptest.NewRecorder()
	ch.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var response qqWebhookValidationResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("json.Unmarshal(): %v", err)
	}
	if response.PlainToken != "token-1" {
		t.Fatalf("plain_token = %q", response.PlainToken)
	}
	header := http.Header{}
	header.Set(signature.HeaderSig, response.Signature)
	header.Set(signature.HeaderTimestamp, "1725442341")
	ok, err := signature.Verify("test-secret", header, []byte("token-1"))
	if err != nil || !ok {
		t.Fatalf("signature.Verify() = %v, %v", ok, err)
	}
}

func TestWebhookRejectsMismatchedAppID(t *testing.T) {
	settings := &config.QQSettings{AppID: "app-1", Transport: "webhook"}
	settings.AppSecret = *config.NewSecureString("test-secret")
	ch, _ := newTestQQChannel(t, settings)

	request := httptest.NewRequest(
		http.MethodPost,
		"/webhook/qq",
		strings.NewReader(`{"op":0,"t":"C2C_MESSAGE_CREATE","d":{}}`),
	)
	request.Header.Set("X-Bot-Appid", "other-app")
	recorder := httptest.NewRecorder()
	ch.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recorder.Code)
	}
}

func TestWebhookDisabledReturnsNotFound(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{Transport: "websocket"})
	recorder := httptest.NewRecorder()
	ch.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/webhook/qq", strings.NewReader(`{"op":0}`)))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

func TestWebhookDispatchesGroupMessage(t *testing.T) {
	settings := &config.QQSettings{
		AppID:                   "app-1",
		Transport:               "webhook",
		ReceiveAllGroupMessages: true,
	}
	settings.AppSecret = *config.NewSecureString("test-secret")
	ch, messageBus := newTestQQChannel(t, settings)
	ch.api = &fakeQQAPI{}
	ch.SetRunning(true)

	body := `{"op":0,"t":"GROUP_MESSAGE_CREATE","d":{"id":"msg-full","group_openid":"group-1","content":"hello","author":{"member_openid":"member-1"}}}`
	request := httptest.NewRequest(http.MethodPost, "/webhook/qq", strings.NewReader(body))
	request.Header.Set("X-Bot-Appid", "app-1")
	request.Header.Set(signature.HeaderTimestamp, "1725442341")
	sig, err := signature.Generate("test-secret", request.Header, []byte(body))
	if err != nil {
		t.Fatalf("signature.Generate(): %v", err)
	}
	request.Header.Set(signature.HeaderSig, sig)
	recorder := httptest.NewRecorder()
	ch.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	inbound := waitInboundMessage(t, messageBus)
	if inbound.ChatID != "group-1" || inbound.Content != "hello" {
		t.Fatalf("inbound = %+v", inbound)
	}
}

func TestHandleGroupMessage_ClearsInteractionEventID(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	ch.ctx = context.Background()
	ch.setLastEventID("group-1", "interaction-1")

	if err := ch.handleGroupMessageData(&qqGroupMessageData{
		ID:          "msg-1",
		GroupOpenID: "group-1",
		Content:     "hello",
		Author:      &qqMessageAuthor{MemberOpenID: "member-1"},
	}, true); err != nil {
		t.Fatalf("handleGroupMessageData(): %v", err)
	}
	if ch.hasLastEventID("group-1") {
		t.Fatal("new group message must clear the interaction event ID")
	}
}

func TestHandleInteraction_DuplicateRespondsOnce(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	api := &fakeQQAPI{}
	ch.api = api
	ch.SetRunning(true)

	interaction := &dto.WSInteractionData{
		ID:         "interaction-dup",
		Scene:      "c2c",
		UserOpenID: "user-1",
		Data:       &dto.InteractionData{Type: dto.InteractionDataType(11)},
	}
	if err := ch.handleInteractionData(interaction); err != nil {
		t.Fatalf("handleInteraction(): %v", err)
	}
	if err := ch.handleInteractionData(interaction); err != nil {
		t.Fatalf("handleInteraction() duplicate: %v", err)
	}
	if len(api.interactions) != 1 {
		t.Fatalf("interactions = %#v, want one response", api.interactions)
	}
}

func TestQQStructuredFallback(t *testing.T) {
	ark, _ := json.Marshal(map[string]any{
		"prompt": "card prompt",
		"fields": map[string]any{"title": "card title", "desc": "card desc"},
	})
	got := qqStructuredFallback(&qqGroupMessageData{
		ArkData: ark,
		MsgElements: []json.RawMessage{
			json.RawMessage(`{"content":"element one"}`),
			json.RawMessage(`{"msg_elements":[{"content":"nested"}]}`),
		},
	})
	for _, want := range []string{"card prompt", "card title", "card desc", "element one", "nested"} {
		if !strings.Contains(got, want) {
			t.Fatalf("fallback %q missing %q", got, want)
		}
	}
}

func TestDispatchGatewayEvent_UsesGroupOpenID(t *testing.T) {
	ch, messageBus := newTestQQChannel(t, &config.QQSettings{})

	body := []byte(`{"id":"at-1","group_openid":"group-open-1",` +
		`"content":"hello","author":{"member_openid":"member-1"}}`)
	if err := ch.dispatchGatewayEvent(string(dto.EventGroupAtMessageCreate), body); err != nil {
		t.Fatalf("dispatchGatewayEvent(): %v", err)
	}
	inbound := waitInboundMessage(t, messageBus)
	if inbound.ChatID != "group-open-1" {
		t.Fatalf("ChatID = %q, want group-open-1", inbound.ChatID)
	}
	if !inbound.Context.Mentioned {
		t.Fatal("AT message must be marked as mentioned")
	}
}

func TestWebhookRejectsInvalidSignature(t *testing.T) {
	settings := &config.QQSettings{AppID: "app-1", Transport: "webhook"}
	settings.AppSecret = *config.NewSecureString("test-secret")
	ch, _ := newTestQQChannel(t, settings)

	body := `{"op":0,"t":"C2C_MESSAGE_CREATE","d":{}}`
	request := httptest.NewRequest(http.MethodPost, "/webhook/qq", strings.NewReader(body))
	request.Header.Set("X-Bot-Appid", "app-1")
	request.Header.Set("X-Signature-Timestamp", "1725442341")
	request.Header.Set("X-Signature-Ed25519", "deadbeef")
	recorder := httptest.NewRecorder()
	ch.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recorder.Code)
	}
}

func TestWebhookDispatchesC2CMessage(t *testing.T) {
	settings := &config.QQSettings{AppID: "app-1", Transport: "webhook"}
	settings.AppSecret = *config.NewSecureString("test-secret")
	ch, messageBus := newTestQQChannel(t, settings)
	ch.api = &fakeQQAPI{}
	ch.SetRunning(true)

	body := `{"op":0,"t":"C2C_MESSAGE_CREATE","d":{"id":"c2c-1","content":"hi","author":{"id":"user-1"}}}`
	request := httptest.NewRequest(http.MethodPost, "/webhook/qq", strings.NewReader(body))
	request.Header.Set("X-Bot-Appid", "app-1")
	request.Header.Set(signature.HeaderTimestamp, "1725442341")
	sig, err := signature.Generate("test-secret", request.Header, []byte(body))
	if err != nil {
		t.Fatalf("signature.Generate(): %v", err)
	}
	request.Header.Set(signature.HeaderSig, sig)

	recorder := httptest.NewRecorder()
	ch.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	inbound := waitInboundMessage(t, messageBus)
	if inbound.ChatID != "user-1" || inbound.Context.ChatType != "direct" {
		t.Fatalf("inbound = %+v", inbound)
	}
}

func TestFullGroupMessage_MentionedByIsYou(t *testing.T) {
	ch, messageBus := newTestQQChannel(t, &config.QQSettings{ReceiveAllGroupMessages: true})
	ch.BaseChannel = channels.NewBaseChannel("qq", nil, messageBus, nil,
		channels.WithGroupTrigger(config.GroupTriggerConfig{MentionOnly: true}),
	)
	ch.config = &config.QQSettings{ReceiveAllGroupMessages: true}

	payload, body := rawEventPayload(t, eventGroupMessageCreate, map[string]any{
		"id":           "msg-full-mention",
		"group_openid": "group-1",
		"content":      "hello",
		"author":       map[string]any{"member_openid": "member-1"},
		"mentions":     []any{map[string]any{"is_you": true}},
	})
	if err := ch.dispatchGatewayEvent(string(payload.Type), body); err != nil {
		t.Fatalf("handleRawEvent(): %v", err)
	}
	inbound := waitInboundMessage(t, messageBus)
	if !inbound.Context.Mentioned {
		t.Fatal("full message with is_you mention must be marked as mentioned")
	}
}

func TestIgnoredFullMessage_DoesNotBlockAT(t *testing.T) {
	ch, messageBus := newTestQQChannel(t, &config.QQSettings{ReceiveAllGroupMessages: true})
	ch.BaseChannel = channels.NewBaseChannel("qq", nil, messageBus, nil,
		channels.WithGroupTrigger(config.GroupTriggerConfig{MentionOnly: true}),
	)
	ch.config = &config.QQSettings{ReceiveAllGroupMessages: true}

	payload, body := rawEventPayload(t, eventGroupMessageCreate, map[string]any{
		"id":           "same-id",
		"group_openid": "group-1",
		"content":      "ordinary chat",
		"author":       map[string]any{"member_openid": "member-1"},
	})
	if err := ch.dispatchGatewayEvent(string(payload.Type), body); err != nil {
		t.Fatalf("handleRawEvent(full): %v", err)
	}
	select {
	case inbound := <-messageBus.InboundChan():
		t.Fatalf("unexpected inbound for ignored full message: %+v", inbound)
	case <-time.After(50 * time.Millisecond):
	}

	atPayload, atBody := rawEventPayload(t, dto.EventGroupAtMessageCreate, map[string]any{
		"id":           "same-id",
		"group_openid": "group-1",
		"content":      "hello",
		"author":       map[string]any{"member_openid": "member-1"},
	})
	if err := ch.dispatchGatewayEvent(string(atPayload.Type), atBody); err != nil {
		t.Fatalf("handleRawEvent(AT): %v", err)
	}
	inbound := waitInboundMessage(t, messageBus)
	if inbound.MessageID != "same-id" {
		t.Fatalf("MessageID = %q", inbound.MessageID)
	}
}

func TestQQGroupAttachments_PreferVoiceWavURL(t *testing.T) {
	msg := &qqGroupMessageData{
		Attachments: []*qqMessageAttachment{{
			URL:         "https://example.com/voice.silk",
			FileName:    "voice.silk",
			ContentType: "voice",
			VoiceWavURL: "https://example.com/voice.wav",
		}},
	}
	attachments := msg.botgoAttachments()
	if len(attachments) != 1 {
		t.Fatalf("attachments = %d", len(attachments))
	}
	if attachments[0].URL != "https://example.com/voice.wav" {
		t.Fatalf("URL = %q, want WAV URL", attachments[0].URL)
	}
	if attachments[0].ContentType != "audio/wav" {
		t.Fatalf("ContentType = %q", attachments[0].ContentType)
	}
}

func TestTryHandleMenuCommand_SendsNativeKeyboard(t *testing.T) {
	ch, messageBus := newTestQQChannel(t, &config.QQSettings{MenuKeyboard: true})
	api := &fakeQQAPI{}
	ch.api = api
	ch.SetRunning(true)
	ch.setChatKind("group-1", "group")

	if !ch.tryHandleMenuCommand(context.Background(), "group-1", "/menu") {
		t.Fatal("tryHandleMenuCommand(group) returned false")
	}
	if len(api.groupMessages) != 1 {
		t.Fatalf("groupMessages = %d, want 1", len(api.groupMessages))
	}
	created, ok := api.groupMessages[0].(*dto.MessageToCreate)
	if !ok || created.Keyboard == nil || created.Keyboard.Content == nil {
		t.Fatalf("group keyboard payload = %#v", api.groupMessages[0])
	}
	rows := created.Keyboard.Content.Rows
	if len(rows) != 2 || len(rows[0].Buttons) != 3 || len(rows[1].Buttons) != 1 {
		t.Fatalf("group rows = %#v, want [3, 1]", rows)
	}
	if got := rows[0].Buttons[0].Action.Data; got != "/status" {
		t.Fatalf("first button data = %q, want /status", got)
	}
	if got := rows[0].Buttons[0].Action.Type; got != keyboard.ActionTypeCallback {
		t.Fatalf("first button action = %v, want callback", got)
	}
	for _, row := range rows {
		for _, btn := range row.Buttons {
			if btn.Action.Data == "/model" || btn.Action.Data == "/session" {
				t.Fatalf("group menu must exclude direct-only command %q", btn.Action.Data)
			}
		}
	}

	ch.setChatKind("user-1", "direct")
	if !ch.tryHandleMenuCommand(context.Background(), "user-1", "/menu") {
		t.Fatal("tryHandleMenuCommand(direct) returned false")
	}
	if len(api.c2cMessages) != 1 {
		t.Fatalf("c2cMessages = %d, want 1", len(api.c2cMessages))
	}
	directCreated, ok := api.c2cMessages[0].(*dto.MessageToCreate)
	if !ok || directCreated.Keyboard == nil || directCreated.Keyboard.Content == nil {
		t.Fatalf("direct keyboard payload = %#v", api.c2cMessages[0])
	}
	directRows := directCreated.Keyboard.Content.Rows
	if len(directRows) != 2 || len(directRows[0].Buttons) != 3 || len(directRows[1].Buttons) != 3 {
		t.Fatalf("direct rows = %#v, want [3, 3]", directRows)
	}

	select {
	case <-messageBus.InboundChan():
		t.Fatal("menu command must not be dispatched to the agent")
	default:
	}
}

func TestTryHandleMenuCommand_DisabledFallsThrough(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{MenuKeyboard: false})
	if ch.tryHandleMenuCommand(context.Background(), "group-1", "/menu") {
		t.Fatal("disabled menu must return false")
	}
}

func TestQQReplyReferenceExtractsText(t *testing.T) {
	scene := &qqMessageScene{Ext: []string{"ref_msg_idx=REF-1"}}
	elements := []json.RawMessage{
		json.RawMessage(`{"msg_idx":"REF-1","content":"quoted question","author":{"id":"user-2","username":"Bob"}}`),
	}
	ref := (&QQChannel{}).qqReplyReference("group-1", "msg-1", scene, elements)
	if ref == nil || ref.Content != "quoted question" {
		t.Fatalf("reply reference = %#v", ref)
	}
	if ref.MessageID != "REF-1" || ref.AuthorID != "user-2" || ref.AuthorName != "Bob" {
		t.Fatalf("reply reference metadata = %#v", ref)
	}
}
