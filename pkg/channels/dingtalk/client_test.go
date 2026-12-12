package dingtalk

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestAPIClient_AccessTokenIsCached(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})

	for i := 0; i < 2; i++ {
		if _, err := ch.api.uploadMedia(context.Background(), "file", "note.txt", []byte("hello")); err != nil {
			t.Fatalf("uploadMedia() error = %v", err)
		}
	}

	uploads, _, _, _, _, tokenCalls := fake.snapshot()
	if tokenCalls != 1 {
		t.Fatalf("gettoken calls = %d, want 1 (token should be cached)", tokenCalls)
	}
	if len(uploads) != 2 {
		t.Fatalf("uploads = %d, want 2", len(uploads))
	}
	if uploads[0].Token != "token-abc" {
		t.Fatalf("upload token = %q, want token-abc", uploads[0].Token)
	}
	if uploads[0].Size != len("hello") {
		t.Fatalf("upload size = %d, want %d", uploads[0].Size, len("hello"))
	}
	if uploads[0].Filename != "note.txt" {
		t.Fatalf("upload filename = %q, want note.txt", uploads[0].Filename)
	}
}

func TestAPIClient_AccessTokenFailure(t *testing.T) {
	fake := &fakeDingTalkServer{tokenFail: true}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})

	if _, err := ch.api.uploadMedia(context.Background(), "file", "a.txt", []byte("x")); err == nil {
		t.Fatal("uploadMedia() error = nil, want token failure")
	}
}

func TestAPIClient_UploadRejectsOversizedPayload(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})

	data := make([]byte, dingTalkMediaMaxBytes+1)
	_, err := ch.api.uploadMedia(context.Background(), "file", "big.bin", data)
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("uploadMedia() error = %v, want too large", err)
	}

	_, _, _, _, _, tokenCalls := fake.snapshot()
	if tokenCalls != 0 {
		t.Fatalf("gettoken calls = %d, want 0", tokenCalls)
	}
}

func TestAPIClient_CreateAndUpdateCard(t *testing.T) {
	fake := &fakeDingTalkServer{cardID: "card-xyz"}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})

	cardID, err := ch.api.createCard(context.Background(), cardCreateRequest{
		CardTemplateID:     "tpl-1",
		OutTrackID:         "track-1",
		RobotCode:          "robot-1",
		OpenConversationID: "chat-1",
		CardData:           cardParamMap{CardParamMap: map[string]string{"content": ""}},
	})
	if err != nil {
		t.Fatalf("createCard() error = %v", err)
	}
	if cardID != "card-xyz" {
		t.Fatalf("card id = %q, want card-xyz", cardID)
	}

	if err := ch.api.updateCard(context.Background(), cardID, "PicoClaw", "draft text"); err != nil {
		t.Fatalf("updateCard() error = %v", err)
	}

	_, creates, updates, _, _, _ := fake.snapshot()
	if len(creates) != 1 {
		t.Fatalf("card creates = %d, want 1", len(creates))
	}
	if got := creates[0]["cardTemplateId"]; got != "tpl-1" {
		t.Fatalf("cardTemplateId = %v, want tpl-1", got)
	}
	if got := creates[0]["robotCode"]; got != "robot-1" {
		t.Fatalf("robotCode = %v, want robot-1", got)
	}
	if got := creates[0]["openConversationId"]; got != "chat-1" {
		t.Fatalf("openConversationId = %v, want chat-1", got)
	}
	if got := creates[0]["outTrackId"]; got == "" || got == nil {
		t.Fatal("outTrackId is empty")
	}

	if len(updates) != 1 {
		t.Fatalf("card updates = %d, want 1", len(updates))
	}
	if updates[0].CardID != "card-xyz" {
		t.Fatalf("update card id = %q, want card-xyz", updates[0].CardID)
	}
	if updates[0].Content != "draft text" || updates[0].Title != "PicoClaw" {
		t.Fatalf("update = %+v, want title=PicoClaw content=draft text", updates[0])
	}
}

func TestAPIClient_CardCreateFailure(t *testing.T) {
	fake := &fakeDingTalkServer{createFail: true}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})

	_, err := ch.api.createCard(context.Background(), cardCreateRequest{
		CardTemplateID: "tpl-1",
		OutTrackID:     "track-1",
	})
	if err == nil {
		t.Fatal("createCard() error = nil, want HTTP failure")
	}
}

func TestAPIClient_RobotMessageRoutes(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})

	if err := ch.api.sendRobotMessage(
		context.Background(), "robot-1", "cid-group", "group", "sampleMarkdown",
		map[string]any{"title": "t", "text": "body"},
	); err != nil {
		t.Fatalf("group send error = %v", err)
	}
	if err := ch.api.sendRobotMessage(
		context.Background(), "robot-1", "user-1", "direct", "sampleText",
		map[string]any{"content": "hi"},
	); err != nil {
		t.Fatalf("direct send error = %v", err)
	}

	_, _, _, calls, _, _ := fake.snapshot()
	if len(calls) != 2 {
		t.Fatalf("robot calls = %d, want 2", len(calls))
	}
	if calls[0].Path != "/v1.0/robot/groupMessages/send" {
		t.Fatalf("group path = %q", calls[0].Path)
	}
	if calls[0].ChatID != "cid-group" {
		t.Fatalf("group chat = %q", calls[0].ChatID)
	}
	if calls[1].Path != "/v1.0/robot/oToMessages/batchSend" {
		t.Fatalf("direct path = %q", calls[1].Path)
	}
	if calls[1].ChatID != "user-1" {
		t.Fatalf("direct user = %q", calls[1].ChatID)
	}

	var params map[string]any
	if err := json.Unmarshal([]byte(calls[0].MsgParam), &params); err != nil {
		t.Fatalf("decode msgParam: %v", err)
	}
	if params["text"] != "body" {
		t.Fatalf("msgParam text = %v, want body", params["text"])
	}
}

func TestAPIClient_RobotMessageFailure(t *testing.T) {
	fake := &fakeDingTalkServer{robotFail: true}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})

	err := ch.api.sendRobotMessage(
		context.Background(), "robot-1", "chat-1", "group", "sampleText",
		map[string]any{"content": "hi"},
	)
	if err == nil {
		t.Fatal("sendRobotMessage() error = nil, want failure")
	}
}

func TestAPIClient_RobotMessageRequiresRobotCode(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})

	if err := ch.api.sendRobotMessage(
		context.Background(), "", "chat-1", "group", "sampleText", map[string]any{},
	); err == nil {
		t.Fatal("sendRobotMessage() error = nil, want robot_code error")
	}
}
