package dingtalk

import (
	"context"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func cardSettings() config.DingTalkSettings {
	return config.DingTalkSettings{
		CardTemplateID: "tpl-1",
		RobotCode:      "robot-1",
		Streaming: config.StreamingConfig{
			Enabled:         true,
			ThrottleSeconds: 1,
			MinGrowthChars:  20,
		},
	}
}

func TestBeginStream_RequiresCardConfiguration(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})

	if _, err := ch.BeginStream(context.Background(), "chat-1"); err == nil {
		t.Fatal("BeginStream() error = nil, want configuration error")
	}
}

func TestBeginStream_CreateFailureIsReported(t *testing.T) {
	fake := &fakeDingTalkServer{createFail: true}
	ch, _ := fake.newChannel(t, cardSettings())

	streamer, err := ch.BeginStream(context.Background(), "chat-1")
	if err == nil {
		t.Fatal("BeginStream() error = nil, want card create failure")
	}
	if streamer != nil {
		t.Fatalf("streamer = %v, want nil", streamer)
	}
}

func TestBeginStream_CreateFailureWithoutRunning(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, cardSettings())
	ch.SetRunning(false)

	if _, err := ch.BeginStream(context.Background(), "chat-1"); err == nil {
		t.Fatal("BeginStream() error = nil, want ErrNotRunning")
	}
}

func TestCardStreamer_ThrottleGrowthAndFinalize(t *testing.T) {
	fake := &fakeDingTalkServer{cardID: "card-1"}
	ch, _ := fake.newChannel(t, cardSettings())

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ch.now = func() time.Time { return now }

	streamer, err := ch.BeginStream(context.Background(), "chat-1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}

	if err := streamer.Update(context.Background(), "hello"); err != nil {
		t.Fatalf("first Update() error = %v", err)
	}
	// Too soon and too small: skipped.
	if err := streamer.Update(context.Background(), "hello world"); err != nil {
		t.Fatalf("second Update() error = %v", err)
	}
	// Throttle elapsed and growth >= 20: sent.
	now = now.Add(2 * time.Second)
	if err := streamer.Update(context.Background(), "hello world, this is a longer draft"); err != nil {
		t.Fatalf("third Update() error = %v", err)
	}
	// Growth below the minimum: skipped.
	if err := streamer.Update(context.Background(), "hello world, this is a longer draft!!"); err != nil {
		t.Fatalf("fourth Update() error = %v", err)
	}

	if err := streamer.Finalize(context.Background(), "final answer"); err != nil {
		t.Fatalf("Finalize() error = %v", err)
	}
	// Late updates after close are no-ops.
	if err := streamer.Update(context.Background(), "late update that should be ignored"); err != nil {
		t.Fatalf("post-finalize Update() error = %v", err)
	}

	_, _, updates, _, _, _ := fake.snapshot()
	if len(updates) != 3 {
		t.Fatalf("card updates = %d, want 3: %+v", len(updates), updates)
	}
	want := []string{
		"hello",
		"hello world, this is a longer draft",
		"final answer",
	}
	for i, content := range want {
		if updates[i].Content != content {
			t.Fatalf("update[%d] content = %q, want %q", i, updates[i].Content, content)
		}
		if updates[i].CardID != "card-1" {
			t.Fatalf("update[%d] card id = %q", i, updates[i].CardID)
		}
	}
}

func TestCardStreamer_UpdateFailureFallsBackToWebhook(t *testing.T) {
	fake := &fakeDingTalkServer{updateFail: true}
	ch, srv := fake.newChannel(t, cardSettings())
	ch.sessionWebhooks.Store("chat-1", srv.URL+"/webhook")

	streamer, err := ch.BeginStream(context.Background(), "chat-1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}
	if err := streamer.Update(context.Background(), "draft"); err != nil {
		t.Fatalf("Update() error = %v, want nil (degraded)", err)
	}
	if err := streamer.Finalize(context.Background(), "final answer"); err != nil {
		t.Fatalf("Finalize() error = %v", err)
	}

	_, _, updates, _, webhooks, _ := fake.snapshot()
	if len(updates) != 1 {
		t.Fatalf("card updates = %d, want 1", len(updates))
	}
	if len(webhooks) != 1 {
		t.Fatalf("webhook calls = %d, want 1", len(webhooks))
	}
	markdown := webhookMarkdownText(t, webhooks[0])
	if markdown != "final answer" {
		t.Fatalf("webhook markdown = %q, want final answer", markdown)
	}
}

func TestCardStreamer_FinalizeUpdateFailureFallsBackToText(t *testing.T) {
	fake := &fakeDingTalkServer{updateFail: true}
	ch, srv := fake.newChannel(t, cardSettings())
	ch.sessionWebhooks.Store("chat-1", srv.URL+"/webhook")

	streamer, err := ch.BeginStream(context.Background(), "chat-1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}
	if err := streamer.Finalize(context.Background(), "final answer"); err != nil {
		t.Fatalf("Finalize() error = %v", err)
	}

	_, _, updates, _, webhooks, _ := fake.snapshot()
	if len(updates) != 1 {
		t.Fatalf("card updates = %d, want 1 final attempt", len(updates))
	}
	if len(webhooks) != 1 {
		t.Fatalf("webhook calls = %d, want 1 fallback", len(webhooks))
	}
}

func TestCapabilities_StreamingOnlyWithCard(t *testing.T) {
	fake := &fakeDingTalkServer{}

	plain, _ := fake.newChannel(t, config.DingTalkSettings{})
	plainCaps := plain.Capabilities()
	if plainCaps[channels.CapabilityStreaming] {
		t.Fatal("streaming advertised without card configuration")
	}
	for _, capability := range []channels.Capability{
		channels.CapabilityMedia,
		channels.CapabilityFile,
		channels.CapabilityImage,
		channels.CapabilityGroupHistory,
	} {
		if !plainCaps[capability] {
			t.Fatalf("capability %q missing", capability)
		}
	}

	carded, _ := fake.newChannel(t, cardSettings())
	if !carded.Capabilities()[channels.CapabilityStreaming] {
		t.Fatal("streaming not advertised with card configuration")
	}
}

func webhookMarkdownText(t *testing.T, body map[string]any) string {
	t.Helper()
	markdown, ok := body["markdown"].(map[string]any)
	if !ok {
		t.Fatalf("webhook body missing markdown: %+v", body)
	}
	text, _ := markdown["text"].(string)
	return text
}
