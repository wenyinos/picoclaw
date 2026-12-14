package line

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestWebhookRejectsOversizedBody(t *testing.T) {
	ch := &LINEChannel{config: &config.LINESettings{}}

	oversized := bytes.Repeat([]byte("A"), maxWebhookBodySize+1)
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(oversized))
	rec := httptest.NewRecorder()

	ch.webhookHandler(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
}

func TestWebhookAcceptsMaxBodySize(t *testing.T) {
	ch := &LINEChannel{config: &config.LINESettings{}}

	body := bytes.Repeat([]byte("A"), maxWebhookBodySize)
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
	rec := httptest.NewRecorder()

	ch.webhookHandler(rec, req)

	// Missing signature should be rejected, but the body size should not trigger 413.
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestWebhookRejectsOversizedBodyBeforeSignatureCheck(t *testing.T) {
	ch := &LINEChannel{config: &config.LINESettings{}}

	oversized := bytes.Repeat([]byte("A"), maxWebhookBodySize+1)
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(oversized))
	req.Header.Set("X-Line-Signature", "invalidsignature")
	rec := httptest.NewRecorder()

	ch.webhookHandler(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
}

func TestWebhookRejectsNonPostMethod(t *testing.T) {
	ch := &LINEChannel{config: &config.LINESettings{}}

	req := httptest.NewRequest(http.MethodGet, "/webhook", nil)
	rec := httptest.NewRecorder()

	ch.webhookHandler(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestWebhookRejectsInvalidSignature(t *testing.T) {
	ch := &LINEChannel{
		config: &config.LINESettings{},
	}

	body := `{"events":[]}`
	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(body))
	req.Header.Set("X-Line-Signature", "invalidsignature")
	rec := httptest.NewRecorder()

	ch.webhookHandler(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func newLINEChannelForMediaTest(t *testing.T) *LINEChannel {
	t.Helper()
	settings := &config.LINESettings{}
	settings.ChannelSecret.Set("secret")
	settings.ChannelAccessToken.Set("token")
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)
	base := channels.NewBaseChannel("line", settings, messageBus, nil)
	ch := &LINEChannel{BaseChannel: base, config: settings}
	ch.SetRunning(true)
	return ch
}

func TestLINECapabilitiesDoNotClaimMedia(t *testing.T) {
	ch := newLINEChannelForMediaTest(t)
	caps := channels.DetectCapabilities(ch)
	for _, capability := range []channels.Capability{
		channels.CapabilityMedia,
		channels.CapabilityImage,
		channels.CapabilityVoice,
	} {
		if caps[capability] {
			t.Fatalf("LINE unexpectedly advertises %q", capability)
		}
	}
	voice := ch.VoiceCapabilities()
	if voice.TTS {
		t.Fatal("LINE TTS capability must be false (text placeholder only)")
	}
}

func TestLINESendMediaRejectsUnsupportedMedia(t *testing.T) {
	ch := newLINEChannelForMediaTest(t)
	ids, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "u1",
		Parts: []bus.MediaPart{{
			Type:        "image",
			Ref:         "media://test",
			Filename:    "photo.png",
			ContentType: "image/png",
		}},
	})
	if err == nil {
		t.Fatal("SendMedia() returned nil error for unsupported media")
	}
	if !errors.Is(err, channels.ErrSendFailed) {
		t.Fatalf("SendMedia() error = %v, want ErrSendFailed", err)
	}
	if len(ids) != 0 {
		t.Fatalf("SendMedia() ids = %v, want none", ids)
	}
}
