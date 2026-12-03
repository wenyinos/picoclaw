package qq

import (
	"context"
	"testing"
	"time"

	"github.com/tencent-connect/botgo/dto"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newVoiceASRTestChannel(t *testing.T, messageBus *bus.MessageBus) *QQChannel {
	t.Helper()
	ch := &QQChannel{
		BaseChannel: channels.NewBaseChannel("qq", nil, messageBus, nil),
		config:      &config.QQSettings{},
		api:         &fakeQQAPI{},
		dedup:       make(map[string]time.Time),
		done:        make(chan struct{}),
		ctx:         context.Background(),
	}
	ch.SetRunning(true)
	return ch
}

func TestQQGroupVoiceUsesPlatformASRText(t *testing.T) {
	t.Parallel()
	messageBus := bus.NewMessageBus()
	ch := newVoiceASRTestChannel(t, messageBus)

	data := &qqGroupMessageData{
		ID:          "group-voice-1",
		GroupOpenID: "group-1",
		Author:      &qqMessageAuthor{MemberOpenID: "member-1"},
		Attachments: []*qqMessageAttachment{{
			ContentType:  "voice",
			URL:          "https://example.com/voice.silk",
			ASRReferText: "你好",
			VoiceWavURL:  "https://example.com/voice.wav",
		}},
	}
	if err := ch.handleGroupMessageData(data, true); err != nil {
		t.Fatalf("handleGroupMessageData: %v", err)
	}
	inbound := waitInboundMessage(t, messageBus)
	if inbound.Content != "你好" {
		t.Fatalf("content = %q, want ASR text", inbound.Content)
	}
	if len(inbound.Media) != 0 {
		t.Fatalf("voice media must not be downloaded, got %d refs", len(inbound.Media))
	}
}

func TestQQGroupVoiceWithoutPlatformASRRepliesPrompt(t *testing.T) {
	t.Parallel()
	messageBus := bus.NewMessageBus()
	ch := newVoiceASRTestChannel(t, messageBus)
	api := &fakeQQAPI{}
	ch.api = api

	data := &qqGroupMessageData{
		ID:          "group-voice-2",
		GroupOpenID: "group-1",
		Author:      &qqMessageAuthor{MemberOpenID: "member-1"},
		Attachments: []*qqMessageAttachment{{
			ContentType:  "voice",
			URL:          "https://example.com/voice.silk",
			ASRReferText: "   ",
		}},
	}
	if err := ch.handleGroupMessageData(data, true); err != nil {
		t.Fatalf("handleGroupMessageData: %v", err)
	}
	select {
	case inbound := <-messageBus.InboundChan():
		t.Fatalf("unrecognized voice must not enter the agent: %+v", inbound)
	case <-time.After(50 * time.Millisecond):
	}
	if len(api.groupMessages) != 1 {
		t.Fatalf("group prompt messages = %d, want 1", len(api.groupMessages))
	}
	msg, ok := api.groupMessages[0].(*dto.MessageToCreate)
	if !ok || msg.Content != qqVoiceUnrecognizedReply {
		t.Fatalf("prompt message = %#v", api.groupMessages[0])
	}
}

func TestQQC2CVoiceUsesPlatformASRText(t *testing.T) {
	t.Parallel()
	messageBus := bus.NewMessageBus()
	ch := newVoiceASRTestChannel(t, messageBus)

	data := &qqC2CMessageData{
		ID:     "c2c-voice-1",
		Author: &qqMessageAuthor{UserOpenID: "user-1"},
		Attachments: []*qqMessageAttachment{{
			ContentType:  "voice",
			URL:          "https://example.com/voice.silk",
			ASRReferText: "晚安",
			VoiceWavURL:  "https://example.com/voice.wav",
		}},
	}
	if err := ch.handleC2CMessageData(data); err != nil {
		t.Fatalf("handleC2CMessageData: %v", err)
	}
	inbound := waitInboundMessage(t, messageBus)
	if inbound.Content != "晚安" {
		t.Fatalf("content = %q, want ASR text", inbound.Content)
	}
	if len(inbound.Media) != 0 {
		t.Fatalf("voice media must not be downloaded, got %d refs", len(inbound.Media))
	}
}

func TestQQC2CVoiceWithoutPlatformASRRepliesPrompt(t *testing.T) {
	t.Parallel()
	messageBus := bus.NewMessageBus()
	ch := newVoiceASRTestChannel(t, messageBus)
	api := &fakeQQAPI{}
	ch.api = api

	data := &qqC2CMessageData{
		ID:     "c2c-voice-2",
		Author: &qqMessageAuthor{UserOpenID: "user-1"},
		Attachments: []*qqMessageAttachment{{
			ContentType: "voice",
			URL:         "https://example.com/voice.silk",
		}},
	}
	if err := ch.handleC2CMessageData(data); err != nil {
		t.Fatalf("handleC2CMessageData: %v", err)
	}
	select {
	case inbound := <-messageBus.InboundChan():
		t.Fatalf("unrecognized voice must not enter the agent: %+v", inbound)
	case <-time.After(50 * time.Millisecond):
	}
	if len(api.c2cMessages) != 1 {
		t.Fatalf("c2c prompt messages = %d, want 1", len(api.c2cMessages))
	}
	msg, ok := api.c2cMessages[0].(*dto.MessageToCreate)
	if !ok || msg.Content != qqVoiceUnrecognizedReply {
		t.Fatalf("prompt message = %#v", api.c2cMessages[0])
	}
}

func TestQQNonVoiceAttachmentsFiltersVoice(t *testing.T) {
	t.Parallel()
	attachments := qqNonVoiceAttachments([]*qqMessageAttachment{
		{ContentType: "voice", URL: "voice.silk"},
		{ContentType: "image/jpeg", URL: "photo.jpg"},
	})
	if len(attachments) != 1 || attachments[0].ContentType != "image/jpeg" {
		t.Fatalf("attachments = %#v", attachments)
	}
}
