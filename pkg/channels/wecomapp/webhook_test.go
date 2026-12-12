package wecomapp

import (
	"bytes"
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func testSettings() *config.WeComAppSettings {
	return &config.WeComAppSettings{
		CorpID:         knownCorpID,
		AgentID:        "1000002",
		Secret:         *config.NewSecureString("test-secret"),
		Token:          *config.NewSecureString(knownToken),
		EncodingAESKey: *config.NewSecureString(knownAESKey),
	}
}

func newTestChannel(t *testing.T, settings *config.WeComAppSettings) (*WeComAppChannel, *bus.MessageBus) {
	t.Helper()
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)

	ch, err := NewWeComAppChannel(&config.Channel{}, settings, messageBus)
	if err != nil {
		t.Fatalf("NewWeComAppChannel: %v", err)
	}
	t.Cleanup(func() { _ = ch.Stop(context.Background()) })
	return ch, messageBus
}

func TestWebhookPath(t *testing.T) {
	settings := testSettings()
	ch, _ := newTestChannel(t, settings)
	if got := ch.WebhookPath(); got != defaultWebhookPath {
		t.Fatalf("default WebhookPath = %q, want %q", got, defaultWebhookPath)
	}

	settings.WebhookPath = "/custom/wecom"
	ch, _ = newTestChannel(t, settings)
	if got := ch.WebhookPath(); got != "/custom/wecom" {
		t.Fatalf("WebhookPath = %q, want /custom/wecom", got)
	}
}

func TestWebhookVerification(t *testing.T) {
	ch, _ := newTestChannel(t, testSettings())
	key, err := decodeEncodingAESKey(knownAESKey)
	if err != nil {
		t.Fatalf("decode key: %v", err)
	}
	echo := "echo-token-123"
	encrypted, err := encryptWeComMessage(key, []byte(echo), knownCorpID, bytes.Repeat([]byte{0x01}, 16))
	if err != nil {
		t.Fatalf("encrypt echo: %v", err)
	}
	signature := computeWeComSignature(knownToken, "1700000000", "nonce", encrypted)

	target := ch.WebhookPath() + "?msg_signature=" + signature +
		"&timestamp=1700000000&nonce=nonce&echostr=" + url.QueryEscape(encrypted)
	rec := httptest.NewRecorder()
	ch.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != echo {
		t.Fatalf("body = %q, want %q", rec.Body.String(), echo)
	}
}

func TestWebhookVerificationRejectsBadSignature(t *testing.T) {
	ch, _ := newTestChannel(t, testSettings())
	target := ch.WebhookPath() + "?msg_signature=deadbeef&timestamp=1&nonce=2&echostr=abc"
	rec := httptest.NewRecorder()
	ch.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func encryptedCallbackBody(t *testing.T, innerXML string) (string, string) {
	t.Helper()
	key, err := decodeEncodingAESKey(knownAESKey)
	if err != nil {
		t.Fatalf("decode key: %v", err)
	}
	encrypted, err := encryptWeComMessage(key, []byte(innerXML), knownCorpID, bytes.Repeat([]byte{0x02}, 16))
	if err != nil {
		t.Fatalf("encrypt callback: %v", err)
	}
	body := "<xml><ToUserName><![CDATA[corp]]></ToUserName><Encrypt><![CDATA[" +
		encrypted + "]]></Encrypt><AgentID><![CDATA[1000002]]></AgentID></xml>"
	signature := computeWeComSignature(knownToken, "1700000000", "nonce", encrypted)
	return body, signature
}

func TestWebhookCallbackPublishesInbound(t *testing.T) {
	ch, messageBus := newTestChannel(t, testSettings())
	inner := "<xml>" +
		"<ToUserName><![CDATA[corp]]></ToUserName>" +
		"<FromUserName><![CDATA[zhangsan]]></FromUserName>" +
		"<CreateTime>1700000000</CreateTime>" +
		"<MsgType><![CDATA[text]]></MsgType>" +
		"<Content><![CDATA[hello wecom app]]></Content>" +
		"<MsgId>1234567890123456</MsgId>" +
		"<AgentID>1000002</AgentID>" +
		"</xml>"
	body, signature := encryptedCallbackBody(t, inner)

	target := ch.WebhookPath() + "?msg_signature=" + signature +
		"&timestamp=1700000000&nonce=nonce&openid=zhangsan"
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/xml")
	ch.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "success" {
		t.Fatalf("body = %q, want success", rec.Body.String())
	}

	select {
	case msg := <-messageBus.InboundChan():
		if msg.Content != "hello wecom app" {
			t.Fatalf("content = %q", msg.Content)
		}
		if msg.Context.ChatID != "zhangsan" {
			t.Fatalf("chat id = %q, want zhangsan", msg.Context.ChatID)
		}
		if msg.Context.ChatType != "direct" {
			t.Fatalf("chat type = %q, want direct", msg.Context.ChatType)
		}
		if msg.Context.MessageID != "1234567890123456" {
			t.Fatalf("message id = %q", msg.Context.MessageID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for inbound message")
	}
}

func TestWebhookCallbackRejectsBadSignature(t *testing.T) {
	ch, messageBus := newTestChannel(t, testSettings())
	body, _ := encryptedCallbackBody(t, "<xml><MsgType>text</MsgType></xml>")
	target := ch.WebhookPath() + "?msg_signature=deadbeef&timestamp=1&nonce=2"
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/xml")
	ch.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("unexpected inbound message: %+v", msg)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestParseCallbackXML(t *testing.T) {
	raw := `<xml><FromUserName><![CDATA[user]]></FromUserName><MsgType><![CDATA[voice]]></MsgType><MediaId><![CDATA[mid]]></MediaId><Recognition><![CDATA[你好]]></Recognition><MsgId>42</MsgId></xml>`
	var msg wecomAppXMLMessage
	if err := xml.Unmarshal([]byte(raw), &msg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if msg.MsgType != "voice" || msg.MediaID != "mid" || msg.Recognition != "你好" {
		t.Fatalf("unexpected message: %+v", msg)
	}
}
