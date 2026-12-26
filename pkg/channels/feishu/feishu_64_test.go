//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import (
	"context"
	"errors"
	"testing"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/grouphistory"
	"github.com/sipeed/picoclaw/pkg/media"
)

func TestExtractContent(t *testing.T) {
	tests := []struct {
		name        string
		messageType string
		rawContent  string
		want        string
	}{
		{
			name:        "text message",
			messageType: "text",
			rawContent:  `{"text": "hello world"}`,
			want:        "hello world",
		},
		{
			name:        "text message invalid JSON",
			messageType: "text",
			rawContent:  `not json`,
			want:        "not json",
		},
		{
			name:        "post message returns raw JSON",
			messageType: "post",
			rawContent:  `{"title": "test post"}`,
			want:        `{"title": "test post"}`,
		},
		{
			name:        "image message returns empty",
			messageType: "image",
			rawContent:  `{"image_key": "img_xxx"}`,
			want:        "",
		},
		{
			name:        "file message with filename",
			messageType: "file",
			rawContent:  `{"file_key": "file_xxx", "file_name": "report.pdf"}`,
			want:        "report.pdf",
		},
		{
			name:        "file message without filename",
			messageType: "file",
			rawContent:  `{"file_key": "file_xxx"}`,
			want:        "",
		},
		{
			name:        "audio message with filename",
			messageType: "audio",
			rawContent:  `{"file_key": "file_xxx", "file_name": "recording.ogg"}`,
			want:        "recording.ogg",
		},
		{
			name:        "media message with filename",
			messageType: "media",
			rawContent:  `{"file_key": "file_xxx", "file_name": "video.mp4"}`,
			want:        "video.mp4",
		},
		{
			name:        "unknown message type returns raw",
			messageType: "sticker",
			rawContent:  `{"sticker_id": "sticker_xxx"}`,
			want:        `{"sticker_id": "sticker_xxx"}`,
		},
		{
			name:        "empty raw content",
			messageType: "text",
			rawContent:  "",
			want:        "",
		},
		{
			name:        "interactive card returns raw JSON",
			messageType: "interactive",
			rawContent:  `{"schema":"2.0","body":{"elements":[{"tag":"markdown","content":"Hello from card"}]}}`,
			want:        `{"schema":"2.0","body":{"elements":[{"tag":"markdown","content":"Hello from card"}]}}`,
		},
		{
			name:        "interactive card with complex structure returns raw JSON",
			messageType: "interactive",
			rawContent:  `{"header":{"title":{"tag":"plain_text","content":"Title"}},"elements":[{"tag":"div","text":{"tag":"lark_md","content":"Card content"}}]}`,
			want:        `{"header":{"title":{"tag":"plain_text","content":"Title"}},"elements":[{"tag":"div","text":{"tag":"lark_md","content":"Card content"}}]}`,
		},
		{
			name:        "interactive card invalid JSON returns as-is",
			messageType: "interactive",
			rawContent:  `not valid json`,
			want:        `not valid json`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractContent(tt.messageType, tt.rawContent)
			if got != tt.want {
				t.Errorf("extractContent(%q, %q) = %q, want %q", tt.messageType, tt.rawContent, got, tt.want)
			}
		})
	}
}

func TestAppendMediaTags(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		messageType string
		mediaRefs   []string
		want        string
	}{
		{
			name:        "no refs returns content unchanged",
			content:     "hello",
			messageType: "image",
			mediaRefs:   nil,
			want:        "hello",
		},
		{
			name:        "empty refs returns content unchanged",
			content:     "hello",
			messageType: "image",
			mediaRefs:   []string{},
			want:        "hello",
		},
		{
			name:        "image with content",
			content:     "check this",
			messageType: "image",
			mediaRefs:   []string{"ref1"},
			want:        "check this [image: photo]",
		},
		{
			name:        "image empty content",
			content:     "",
			messageType: "image",
			mediaRefs:   []string{"ref1"},
			want:        "[image: photo]",
		},
		{
			name:        "audio",
			content:     "listen",
			messageType: "audio",
			mediaRefs:   []string{"ref1"},
			want:        "listen [audio]",
		},
		{
			name:        "media/video",
			content:     "watch",
			messageType: "media",
			mediaRefs:   []string{"ref1"},
			want:        "watch [video]",
		},
		{
			name:        "file",
			content:     "report.pdf",
			messageType: "file",
			mediaRefs:   []string{"ref1"},
			want:        "report.pdf [file]",
		},
		{
			name:        "unknown type",
			content:     "something",
			messageType: "sticker",
			mediaRefs:   []string{"ref1"},
			want:        "something [attachment]",
		},
		{
			name:        "interactive card with images returns content unchanged",
			content:     `{"schema":"2.0","body":{"elements":[{"tag":"img","img_key":"img_123"}]}}`,
			messageType: "interactive",
			mediaRefs:   []string{"ref1"},
			want:        `{"schema":"2.0","body":{"elements":[{"tag":"img","img_key":"img_123"}]}}`,
		},
		{
			name:        "post message with images returns content unchanged",
			content:     `{"zh_cn":{"title":"","content":[[{"tag":"img","image_key":"img_001"}]]}}`,
			messageType: "post",
			mediaRefs:   []string{"ref1"},
			want:        `{"zh_cn":{"title":"","content":[[{"tag":"img","image_key":"img_001"}]]}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := appendMediaTags(tt.content, tt.messageType, tt.mediaRefs)
			if got != tt.want {
				t.Errorf(
					"appendMediaTags(%q, %q, %v) = %q, want %q",
					tt.content,
					tt.messageType,
					tt.mediaRefs,
					got,
					tt.want,
				)
			}
		})
	}
}

func TestExtractFeishuSenderID(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	tests := []struct {
		name   string
		sender *larkim.EventSender
		want   string
	}{
		{
			name:   "nil sender",
			sender: nil,
			want:   "",
		},
		{
			name:   "nil sender ID",
			sender: &larkim.EventSender{SenderId: nil},
			want:   "",
		},
		{
			name: "userId preferred",
			sender: &larkim.EventSender{
				SenderId: &larkim.UserId{
					UserId:  strPtr("u_abc123"),
					OpenId:  strPtr("ou_def456"),
					UnionId: strPtr("on_ghi789"),
				},
			},
			want: "u_abc123",
		},
		{
			name: "openId fallback",
			sender: &larkim.EventSender{
				SenderId: &larkim.UserId{
					UserId:  strPtr(""),
					OpenId:  strPtr("ou_def456"),
					UnionId: strPtr("on_ghi789"),
				},
			},
			want: "ou_def456",
		},
		{
			name: "unionId fallback",
			sender: &larkim.EventSender{
				SenderId: &larkim.UserId{
					UserId:  strPtr(""),
					OpenId:  strPtr(""),
					UnionId: strPtr("on_ghi789"),
				},
			},
			want: "on_ghi789",
		},
		{
			name: "all empty strings",
			sender: &larkim.EventSender{
				SenderId: &larkim.UserId{
					UserId:  strPtr(""),
					OpenId:  strPtr(""),
					UnionId: strPtr(""),
				},
			},
			want: "",
		},
		{
			name: "nil userId pointer falls through",
			sender: &larkim.EventSender{
				SenderId: &larkim.UserId{
					UserId:  nil,
					OpenId:  strPtr("ou_def456"),
					UnionId: nil,
				},
			},
			want: "ou_def456",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractFeishuSenderID(tt.sender)
			if got != tt.want {
				t.Errorf("extractFeishuSenderID() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFinalizeTrackedToolFeedbackMessage_ClearAfterSuccessfulEdit(t *testing.T) {
	ch := &FeishuChannel{
		progress: channels.NewToolFeedbackAnimator(nil),
	}
	ch.RecordToolFeedbackMessage("chat-1", "msg-1", "🔧 `read_file`")

	msgIDs, handled := ch.finalizeTrackedToolFeedbackMessage(
		context.Background(),
		"chat-1",
		"final reply",
		func(_ context.Context, chatID, messageID, content string) error {
			if chatID != "chat-1" || messageID != "msg-1" || content != "final reply" {
				t.Fatalf("unexpected edit args: %s %s %s", chatID, messageID, content)
			}
			return nil
		},
	)
	if !handled {
		t.Fatal("expected finalizeTrackedToolFeedbackMessage to handle tracked message")
	}
	if len(msgIDs) != 1 || msgIDs[0] != "msg-1" {
		t.Fatalf("unexpected msgIDs: %v", msgIDs)
	}
	if _, ok := ch.currentToolFeedbackMessage("chat-1"); ok {
		t.Fatal("expected tracked tool feedback to be cleared after successful edit")
	}
}

func TestSendMedia_SendsCaptionFallbackAfterMedia(t *testing.T) {
	ch := &FeishuChannel{
		BaseChannel: channels.NewBaseChannel("feishu", nil, nil, nil),
		progress:    channels.NewToolFeedbackAnimator(nil),
	}
	ch.SetRunning(true)
	ch.SetMediaStore(media.NewFileMediaStore())

	var mediaOrder []string
	var textCalls []string
	ch.sendMediaPartFn = func(ctx context.Context, chatID string, part bus.MediaPart, store media.MediaStore) error {
		mediaOrder = append(mediaOrder, part.Type)
		return nil
	}
	ch.sendTextFn = func(ctx context.Context, chatID, text string) (string, error) {
		textCalls = append(textCalls, chatID+"|"+text)
		return "msg-1", nil
	}

	_, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "oc_123",
		Parts: []bus.MediaPart{
			{Type: "image", Caption: "shared caption"},
			{Type: "file"},
		},
	})
	if err != nil {
		t.Fatalf("SendMedia() error = %v", err)
	}
	if len(mediaOrder) != 2 {
		t.Fatalf("media sends = %v, want 2 sends", mediaOrder)
	}
	if len(textCalls) != 1 || textCalls[0] != "oc_123|shared caption" {
		t.Fatalf("textCalls = %v, want [oc_123|shared caption]", textCalls)
	}
}

func TestFinalizeTrackedToolFeedbackMessage_StopsTrackingBeforeEdit(t *testing.T) {
	ch := &FeishuChannel{
		progress: channels.NewToolFeedbackAnimator(nil),
	}
	ch.RecordToolFeedbackMessage("chat-1", "msg-1", "🔧 `read_file`")

	msgIDs, handled := ch.finalizeTrackedToolFeedbackMessage(
		context.Background(),
		"chat-1",
		"final reply",
		func(_ context.Context, chatID, messageID, content string) error {
			if _, ok := ch.currentToolFeedbackMessage(chatID); ok {
				t.Fatal("expected tracked tool feedback to be stopped before edit")
			}
			if chatID != "chat-1" || messageID != "msg-1" || content != "final reply" {
				t.Fatalf("unexpected edit args: %s %s %s", chatID, messageID, content)
			}
			return nil
		},
	)
	if !handled {
		t.Fatal("expected finalizeTrackedToolFeedbackMessage to handle tracked message")
	}
	if len(msgIDs) != 1 || msgIDs[0] != "msg-1" {
		t.Fatalf("unexpected msgIDs: %v", msgIDs)
	}
}

func TestFinalizeTrackedToolFeedbackMessage_EditFailureKeepsTrackedMessage(t *testing.T) {
	ch := &FeishuChannel{
		progress: channels.NewToolFeedbackAnimator(nil),
	}
	ch.RecordToolFeedbackMessage("chat-1", "msg-1", "🔧 `read_file`")

	msgIDs, handled := ch.finalizeTrackedToolFeedbackMessage(
		context.Background(),
		"chat-1",
		"final reply",
		func(context.Context, string, string, string) error {
			return errors.New("edit failed")
		},
	)
	if handled {
		t.Fatal("expected finalizeTrackedToolFeedbackMessage to report unhandled on edit failure")
	}
	if len(msgIDs) != 0 {
		t.Fatalf("unexpected msgIDs: %v", msgIDs)
	}
	if msgID, ok := ch.currentToolFeedbackMessage("chat-1"); !ok || msgID != "msg-1" {
		t.Fatalf("expected tracked tool feedback to remain after failed edit, got (%q, %v)", msgID, ok)
	}
}

func TestResetTrackedToolFeedbackAfterEditFailure_DismissesTrackedMessage(t *testing.T) {
	var (
		deletedChatID string
		deletedMsgID  string
	)

	ch := &FeishuChannel{
		progress: channels.NewToolFeedbackAnimator(nil),
		deleteMessageFn: func(_ context.Context, chatID, messageID string) error {
			deletedChatID = chatID
			deletedMsgID = messageID
			return nil
		},
	}
	ch.RecordToolFeedbackMessage("chat-1", "msg-1", "🔧 `read_file`")

	ch.resetTrackedToolFeedbackAfterEditFailure(context.Background(), "chat-1")

	if deletedChatID != "chat-1" || deletedMsgID != "msg-1" {
		t.Fatalf("unexpected delete target: chat=%q msg=%q", deletedChatID, deletedMsgID)
	}
	if _, ok := ch.currentToolFeedbackMessage("chat-1"); ok {
		t.Fatal("expected tracked tool feedback to be cleared after edit failure reset")
	}
}

func TestHandleMessageReceiveCapturesGroupHistoryOnEarlyReturn(t *testing.T) {
	store, err := grouphistory.Open(grouphistory.Options{Root: t.TempDir()})
	if err != nil {
		t.Fatalf("grouphistory.Open: %v", err)
	}
	prev := grouphistory.Default()
	grouphistory.SetDefault(store)
	t.Cleanup(func() {
		grouphistory.SetDefault(prev)
		_ = store.Close()
	})

	msgBus := bus.NewMessageBus()
	defer msgBus.Close()

	cfg := &config.FeishuSettings{}
	ch := &FeishuChannel{
		BaseChannel: channels.NewBaseChannel(
			"feishu",
			cfg,
			msgBus,
			nil,
			channels.WithGroupTrigger(config.GroupTriggerConfig{MentionOnly: true}),
		),
		config: cfg,
	}
	ch.SetName("feishu_team")
	ch.SetOwner(ch)
	ch.botOpenID.Store("ou_bot")

	otherUser := "ou_other"
	mentionKey := "@_user_1"
	event := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Message: &larkim.EventMessage{
				MessageId:   strPtr("om_group_1"),
				ChatId:      strPtr("oc_group"),
				ChatType:    strPtr("group"),
				MessageType: strPtr(larkim.MsgTypeText),
				Content:     strPtr(`{"text":"@_user_1 hello group"}`),
				ThreadId:    strPtr("omt_9"),
				ParentId:    strPtr("om_parent"),
				Mentions: []*larkim.MentionEvent{
					{
						Key: &mentionKey,
						Id:  &larkim.UserId{OpenId: &otherUser},
					},
				},
			},
			Sender: &larkim.EventSender{
				SenderId: &larkim.UserId{
					UserId: strPtr("u_alice"),
					OpenId: strPtr("ou_alice"),
				},
			},
		},
	}

	if err := ch.handleMessageReceive(context.Background(), event); err != nil {
		t.Fatalf("handleMessageReceive() error = %v", err)
	}

	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("unexpected inbound message when not mentioned: %+v", msg)
	default:
	}

	res, err := store.Query("feishu_team", "", "oc_group", grouphistory.Query{Kind: "messages"})
	if err != nil {
		t.Fatalf("store.Query() error = %v", err)
	}
	if len(res.Messages) != 1 {
		t.Fatalf("archived messages = %d, want 1", len(res.Messages))
	}
	got := res.Messages[0]
	if got.Text != "@_user_1 hello group" {
		t.Fatalf("archived Text = %q, want unstripped mention text", got.Text)
	}
	if got.ThreadID != "omt_9" {
		t.Fatalf("archived ThreadID = %q, want omt_9", got.ThreadID)
	}
	if got.ReplyTo != "om_parent" {
		t.Fatalf("archived ReplyTo = %q, want om_parent", got.ReplyTo)
	}
	if got.SenderID != "u_alice" {
		t.Fatalf("archived SenderID = %q, want u_alice", got.SenderID)
	}
}

func TestFeishuSendMediaResult(t *testing.T) {
	ch := &FeishuChannel{
		BaseChannel: channels.NewBaseChannel("feishu", nil, bus.NewMessageBus(), nil),
		progress:    channels.NewToolFeedbackAnimator(nil),
	}
	ch.SetRunning(true)
	ch.SetMediaStore(media.NewFileMediaStore())

	// 1. All parts + caption succeed with collected IDs.
	call := 0
	ch.sendMediaPartWithID = func(_ context.Context, _ string, _ bus.MediaPart, _ media.MediaStore) (string, error) {
		call++
		return "om_part_" + string(rune('0'+call)), nil
	}
	ch.sendTextFn = func(_ context.Context, _, _ string) (string, error) {
		return "om_cap", nil
	}
	res := ch.SendMediaResult(context.Background(), bus.OutboundMediaMessage{
		ChatID: "oc_1",
		Parts:  []bus.MediaPart{{Type: "image", Caption: "hi"}, {Type: "file"}},
	})
	if res.State != channels.DeliveryConfirmed || len(res.MessageIDs) != 3 {
		t.Fatalf("confirmed res = %+v", res)
	}

	// 2. Second part fails after first succeeded -> DeliveryPartial at index 1.
	call = 0
	ch.sendMediaPartWithID = func(_ context.Context, _ string, _ bus.MediaPart, _ media.MediaStore) (string, error) {
		call++
		if call == 2 {
			return "", errors.New("upload error")
		}
		return "om_ok", nil
	}
	res = ch.SendMediaResult(context.Background(), bus.OutboundMediaMessage{
		ChatID: "oc_1",
		Parts:  []bus.MediaPart{{Type: "image"}, {Type: "file"}},
	})
	if res.State != channels.DeliveryPartial || res.FailedPart != 1 || len(res.MessageIDs) != 1 {
		t.Fatalf("partial part res = %+v", res)
	}

	// 3. Caption fails after parts succeeded -> DeliveryPartial.
	ch.sendMediaPartWithID = func(_ context.Context, _ string, _ bus.MediaPart, _ media.MediaStore) (string, error) {
		return "om_ok", nil
	}
	ch.sendTextFn = func(_ context.Context, _, _ string) (string, error) {
		return "", errors.New("caption failed")
	}
	res = ch.SendMediaResult(context.Background(), bus.OutboundMediaMessage{
		ChatID: "oc_1",
		Parts:  []bus.MediaPart{{Type: "image", Caption: "hi"}},
	})
	if res.State != channels.DeliveryPartial || len(res.MessageIDs) != 1 {
		t.Fatalf("partial caption res = %+v", res)
	}

	// 4. Unresolvable ref is not silently skipped.
	ch.sendMediaPartWithID = ch.sendMediaPartID
	res = ch.SendMediaResult(context.Background(), bus.OutboundMediaMessage{
		ChatID: "oc_1",
		Parts:  []bus.MediaPart{{Ref: "media://missing", Type: "image"}},
	})
	if res.State != channels.DeliveryFailed || res.FailedPart != 0 {
		t.Fatalf("missing ref res = %+v", res)
	}
}
