package dingtalk

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

func storeTestMediaRef(t *testing.T, ch *DingTalkChannel, path, filename string) string {
	t.Helper()
	store := media.NewFileMediaStore()
	ch.SetMediaStore(store)
	ref, err := store.Store(path, media.MediaMeta{Filename: filename}, "dingtalk-test")
	if err != nil {
		t.Fatalf("store.Store(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = store.ReleaseAll("dingtalk-test") })
	return ref
}

func TestSendMedia_ImageUploadsAndUsesMarkdown(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, srv := fake.newChannel(t, config.DingTalkSettings{})
	ch.sessionWebhooks.Store("chat-1", srv.URL+"/webhook")

	path := writeTempFile(t, "pic.png", []byte("fake-png-bytes"))
	ref := storeTestMediaRef(t, ch, path, "pic.png")
	_, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Parts: []bus.MediaPart{{
			Type:     "image",
			Ref:      ref,
			Filename: "pic.png",
		}},
	})
	if err != nil {
		t.Fatalf("SendMedia() error = %v", err)
	}

	uploads, _, _, _, webhooks, _ := fake.snapshot()
	if len(uploads) != 1 {
		t.Fatalf("uploads = %d, want 1", len(uploads))
	}
	if uploads[0].MediaType != "image" {
		t.Fatalf("upload type = %q, want image", uploads[0].MediaType)
	}
	if len(webhooks) != 1 {
		t.Fatalf("webhook calls = %d, want 1", len(webhooks))
	}
	markdown := webhookMarkdownText(t, webhooks[0])
	if markdown != "![image](media-123)" {
		t.Fatalf("markdown = %q, want media image reference", markdown)
	}
}

func TestSendMedia_ImageMarkdownErrCodeFallsBackToRobot(t *testing.T) {
	fake := &fakeDingTalkServer{webhookMarkdownErrcode: true}
	ch, srv := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})
	ch.sessionWebhooks.Store("chat-1", srv.URL+"/webhook")

	path := writeTempFile(t, "pic.png", []byte("fake-png-bytes"))
	ref := storeTestMediaRef(t, ch, path, "pic.png")
	_, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Context: bus.InboundContext{ChatType: "group"},
		Parts: []bus.MediaPart{{
			Type:     "image",
			Ref:      ref,
			Filename: "pic.png",
		}},
	})
	if err != nil {
		t.Fatalf("SendMedia() error = %v", err)
	}

	_, _, _, robots, webhooks, _ := fake.snapshot()
	if len(webhooks) != 1 {
		t.Fatalf("webhook calls = %d, want 1 markdown attempt", len(webhooks))
	}
	if len(robots) != 1 || robots[0].MsgKey != "sampleImageMsg" {
		t.Fatalf("robot calls = %+v, want sampleImageMsg fallback", robots)
	}
}

func TestSendMedia_FileUsesRobotMessage(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})

	path := writeTempFile(t, "note.txt", []byte("file contents"))
	ref := storeTestMediaRef(t, ch, path, "note.txt")
	_, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		Channel: "dingtalk",
		ChatID:  "cid-group",
		Context: bus.InboundContext{ChatType: "group"},
		Parts: []bus.MediaPart{{
			Type:     "file",
			Ref:      ref,
			Filename: "note.txt",
		}},
	})
	if err != nil {
		t.Fatalf("SendMedia() error = %v", err)
	}

	uploads, _, _, robots, _, _ := fake.snapshot()
	if len(uploads) != 1 || uploads[0].MediaType != "file" {
		t.Fatalf("uploads = %+v, want one file upload", uploads)
	}
	if len(robots) != 1 {
		t.Fatalf("robot calls = %d, want 1", len(robots))
	}
	if robots[0].MsgKey != "sampleFileMsg" {
		t.Fatalf("msgKey = %q, want sampleFileMsg", robots[0].MsgKey)
	}
	if robots[0].Path != "/v1.0/robot/groupMessages/send" {
		t.Fatalf("robot path = %q, want group send", robots[0].Path)
	}
	if !strings.Contains(robots[0].MsgParam, "media-123") ||
		!strings.Contains(robots[0].MsgParam, "note.txt") {
		t.Fatalf("msgParam = %q, want media id and filename", robots[0].MsgParam)
	}
}

func TestSendMedia_ImageUploadFailureRetriesAsFile(t *testing.T) {
	fake := &fakeDingTalkServer{uploadFailType: "image"}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})

	path := writeTempFile(t, "pic.png", []byte("fake-png-bytes"))
	ref := storeTestMediaRef(t, ch, path, "pic.png")
	_, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		Channel: "dingtalk",
		ChatID:  "cid-group",
		Context: bus.InboundContext{ChatType: "group"},
		Parts: []bus.MediaPart{{
			Type:     "image",
			Ref:      ref,
			Filename: "pic.png",
		}},
	})
	if err != nil {
		t.Fatalf("SendMedia() error = %v", err)
	}

	uploads, _, _, robots, _, _ := fake.snapshot()
	if len(uploads) != 2 {
		t.Fatalf("uploads = %d, want image attempt then file attempt", len(uploads))
	}
	if uploads[0].MediaType != "image" || uploads[1].MediaType != "file" {
		t.Fatalf("upload types = %q, %q", uploads[0].MediaType, uploads[1].MediaType)
	}
	if len(robots) != 1 || robots[0].MsgKey != "sampleFileMsg" {
		t.Fatalf("robot calls = %+v, want sampleFileMsg", robots)
	}
}

func TestSendMedia_ImageRobotFallbackWithoutWebhook(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})

	path := writeTempFile(t, "pic.png", []byte("fake-png-bytes"))
	ref := storeTestMediaRef(t, ch, path, "pic.png")
	_, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		Channel: "dingtalk",
		ChatID:  "user-1",
		Context: bus.InboundContext{ChatType: "direct"},
		Parts: []bus.MediaPart{{
			Type:     "image",
			Ref:      ref,
			Filename: "pic.png",
		}},
	})
	if err != nil {
		t.Fatalf("SendMedia() error = %v", err)
	}

	_, _, _, robots, webhooks, _ := fake.snapshot()
	if len(webhooks) != 0 {
		t.Fatalf("webhook calls = %d, want 0", len(webhooks))
	}
	if len(robots) != 1 || robots[0].MsgKey != "sampleImageMsg" {
		t.Fatalf("robot calls = %+v, want sampleImageMsg", robots)
	}
	if !strings.Contains(robots[0].MsgParam, "media-123") {
		t.Fatalf("msgParam = %q, want media id fallback", robots[0].MsgParam)
	}
	if robots[0].Path != "/v1.0/robot/oToMessages/batchSend" {
		t.Fatalf("robot path = %q, want direct send", robots[0].Path)
	}
}

func TestSendMedia_RemoteImageUsesURLForRobotImage(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, srv := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})
	ch.remoteMediaClient = srv.Client()

	assetURL := srv.URL + "/assets/pic.png"
	_, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		Channel: "dingtalk",
		ChatID:  "cid-group",
		Context: bus.InboundContext{ChatType: "group"},
		Parts: []bus.MediaPart{{
			Type:        "image",
			Ref:         assetURL,
			ContentType: "image/png",
		}},
	})
	if err != nil {
		t.Fatalf("SendMedia() error = %v", err)
	}

	_, _, _, robots, _, _ := fake.snapshot()
	if len(robots) != 1 {
		t.Fatalf("robot calls = %d, want 1", len(robots))
	}
	if !strings.Contains(robots[0].MsgParam, assetURL) {
		t.Fatalf("msgParam = %q, want original photo URL", robots[0].MsgParam)
	}
}

func TestSendMedia_UploadFailureIsExplicit(t *testing.T) {
	fake := &fakeDingTalkServer{uploadFail: true}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})

	path := writeTempFile(t, "note.txt", []byte("file contents"))
	ref := storeTestMediaRef(t, ch, path, "note.txt")
	_, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Parts:   []bus.MediaPart{{Type: "file", Ref: ref, Filename: "note.txt"}},
	})
	if err == nil {
		t.Fatal("SendMedia() error = nil, want upload failure")
	}
	if !errors.Is(err, channels.ErrSendFailed) {
		t.Fatalf("error = %v, want ErrSendFailed", err)
	}
	if !strings.Contains(err.Error(), "dingtalk media upload") {
		t.Fatalf("error = %v, want explicit upload context", err)
	}
}

func TestSendMedia_RejectsOversizedFile(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})

	path := t.TempDir() + "/big.bin"
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create sparse file: %v", err)
	}
	if err := file.Truncate(dingTalkMediaMaxBytes + 1); err != nil {
		_ = file.Close()
		t.Fatalf("truncate sparse file: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close sparse file: %v", err)
	}

	ref := storeTestMediaRef(t, ch, path, "big.bin")
	_, err = ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Parts:   []bus.MediaPart{{Type: "file", Ref: ref, Filename: "big.bin"}},
	})
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("SendMedia() error = %v, want too large", err)
	}

	uploads, _, _, _, _, _ := fake.snapshot()
	if len(uploads) != 0 {
		t.Fatalf("uploads = %d, want 0", len(uploads))
	}
}

func TestSendMedia_CaptionOnlyUsesSend(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, srv := fake.newChannel(t, config.DingTalkSettings{})
	ch.sessionWebhooks.Store("chat-1", srv.URL+"/webhook")

	_, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Parts:   []bus.MediaPart{{Caption: "caption text"}},
	})
	if err != nil {
		t.Fatalf("SendMedia() error = %v", err)
	}

	_, _, _, _, webhooks, _ := fake.snapshot()
	if len(webhooks) != 1 {
		t.Fatalf("webhook calls = %d, want 1", len(webhooks))
	}
	if got := webhookMarkdownText(t, webhooks[0]); got != "caption text" {
		t.Fatalf("caption = %q, want caption text", got)
	}
}

func TestSendMedia_RequiresRunningChannel(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})
	ch.SetRunning(false)

	_, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "chat-1",
		Parts:  []bus.MediaPart{{Type: "file", Ref: "x"}},
	})
	if !errors.Is(err, channels.ErrNotRunning) {
		t.Fatalf("SendMedia() error = %v, want ErrNotRunning", err)
	}
}

func TestLoadMediaPart_RejectsUnsafeRefs(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})
	cases := []string{
		"file:///etc/passwd",
		"/etc/passwd",
		"http://127.0.0.1:8080/secret.png",
		"http://169.254.169.254/latest/meta-data",
	}
	for _, ref := range cases {
		t.Run(ref, func(t *testing.T) {
			if _, _, _, err := ch.loadMediaPart(context.Background(), bus.MediaPart{Ref: ref}); err == nil {
				t.Fatalf("loadMediaPart(%q) expected error", ref)
			}
		})
	}
}
