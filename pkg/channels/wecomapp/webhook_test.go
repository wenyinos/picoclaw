package wecomapp

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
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
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	signature := computeWeComSignature(knownToken, timestamp, "nonce", encrypted)

	target := ch.WebhookPath() + "?msg_signature=" + signature +
		"&timestamp=" + timestamp + "&nonce=nonce&echostr=" + url.QueryEscape(encrypted)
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

func encryptedCallbackBodyWith(t *testing.T, innerXML, timestamp, nonce, corpID string) (string, string) {
	t.Helper()
	key, err := decodeEncodingAESKey(knownAESKey)
	if err != nil {
		t.Fatalf("decode key: %v", err)
	}
	encrypted, err := encryptWeComMessage(key, []byte(innerXML), corpID, bytes.Repeat([]byte{0x02}, 16))
	if err != nil {
		t.Fatalf("encrypt callback: %v", err)
	}
	body := "<xml><ToUserName><![CDATA[" + knownCorpID + "]]></ToUserName><Encrypt><![CDATA[" +
		encrypted + "]]></Encrypt><AgentID><![CDATA[1000002]]></AgentID></xml>"
	signature := computeWeComSignature(knownToken, timestamp, nonce, encrypted)
	return body, signature
}

func encryptedCallbackBodyAt(t *testing.T, innerXML, timestamp, corpID string) (string, string) {
	t.Helper()
	return encryptedCallbackBodyWith(t, innerXML, timestamp, "nonce", corpID)
}

func encryptedCallbackBody(t *testing.T, innerXML string) (string, string) {
	t.Helper()
	now := time.Now().Unix()
	return encryptedCallbackBodyAt(t, innerXML, fmt.Sprintf("%d", now), knownCorpID)
}

func wecomTextInner(from, msgID, content string) string {
	return "<xml>" +
		"<ToUserName><![CDATA[" + knownCorpID + "]]></ToUserName>" +
		"<FromUserName><![CDATA[" + from + "]]></FromUserName>" +
		"<CreateTime>1700000000</CreateTime>" +
		"<MsgType><![CDATA[text]]></MsgType>" +
		"<Content><![CDATA[" + content + "]]></Content>" +
		"<MsgId>" + msgID + "</MsgId>" +
		"<AgentID>1000002</AgentID>" +
		"</xml>"
}

func postWeComCallback(t *testing.T, ch *WeComAppChannel, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/xml")
	ch.ServeHTTP(rec, req)
	return rec
}

func assertNoInbound(t *testing.T, messageBus *bus.MessageBus) {
	t.Helper()
	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("unexpected inbound message: %+v", msg)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestWebhookCallbackPublishesInbound(t *testing.T) {
	ch, messageBus := newTestChannel(t, testSettings())
	inner := wecomTextInner("zhangsan", "1234567890123456", "hello wecom app")
	body, signature := encryptedCallbackBody(t, inner)
	timestamp := fmt.Sprintf("%d", time.Now().Unix())

	target := ch.WebhookPath() + "?msg_signature=" + signature +
		"&timestamp=" + timestamp + "&nonce=nonce&openid=zhangsan"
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
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	target := ch.WebhookPath() + "?msg_signature=deadbeef&timestamp=" + timestamp + "&nonce=2"
	rec := postWeComCallback(t, ch, target, body)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	assertNoInbound(t, messageBus)
}

func TestWebhookCallbackRejectsPlaintext(t *testing.T) {
	ch, messageBus := newTestChannel(t, testSettings())
	body := "<xml>" +
		"<ToUserName><![CDATA[" + knownCorpID + "]]></ToUserName>" +
		"<FromUserName><![CDATA[zhangsan]]></FromUserName>" +
		"<MsgType><![CDATA[text]]></MsgType>" +
		"<Content><![CDATA[plaintext]]></Content>" +
		"<MsgId>plain-1</MsgId>" +
		"</xml>"
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	target := ch.WebhookPath() + "?msg_signature=x&timestamp=" + timestamp + "&nonce=n"
	rec := postWeComCallback(t, ch, target, body)
	if rec.Code < 400 || rec.Code >= 500 {
		t.Fatalf("status = %d, want 4xx", rec.Code)
	}
	if rec.Body.String() == "success" {
		t.Fatal("plaintext callback must not be acknowledged")
	}
	assertNoInbound(t, messageBus)
}

func TestWebhookCallbackRejectsWrongCorpID(t *testing.T) {
	ch, messageBus := newTestChannel(t, testSettings())
	inner := wecomTextInner("zhangsan", "wrong-corp-1", "hello")
	body, signature := encryptedCallbackBodyAt(t, inner, fmt.Sprintf("%d", time.Now().Unix()), "wx-other-corp")
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	target := ch.WebhookPath() + "?msg_signature=" + signature +
		"&timestamp=" + timestamp + "&nonce=nonce"
	rec := postWeComCallback(t, ch, target, body)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	assertNoInbound(t, messageBus)
}

func TestWebhookCallbackRejectsMissingParams(t *testing.T) {
	ch, messageBus := newTestChannel(t, testSettings())
	inner := wecomTextInner("zhangsan", "missing-params-1", "hello")
	body, signature := encryptedCallbackBody(t, inner)
	target := ch.WebhookPath() + "?msg_signature=" + signature
	rec := postWeComCallback(t, ch, target, body)
	if rec.Code < 400 || rec.Code >= 500 {
		t.Fatalf("status = %d, want 4xx", rec.Code)
	}
	assertNoInbound(t, messageBus)
}

func TestWebhookCallbackRejectsExpiredTimestamp(t *testing.T) {
	ch, messageBus := newTestChannel(t, testSettings())
	expired := fmt.Sprintf("%d", time.Now().Add(-10*time.Minute).Unix())
	inner := wecomTextInner("zhangsan", "expired-1", "hello")
	body, signature := encryptedCallbackBodyAt(t, inner, expired, knownCorpID)
	target := ch.WebhookPath() + "?msg_signature=" + signature +
		"&timestamp=" + expired + "&nonce=nonce"
	rec := postWeComCallback(t, ch, target, body)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	assertNoInbound(t, messageBus)
}

func TestWebhookCallbackRejectsReplay(t *testing.T) {
	ch, messageBus := newTestChannel(t, testSettings())
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	inner := wecomTextInner("zhangsan", "replay-msg-1", "hello")
	body, signature := encryptedCallbackBodyWith(t, inner, timestamp, "replay-nonce", knownCorpID)
	target := ch.WebhookPath() + "?msg_signature=" + signature +
		"&timestamp=" + timestamp + "&nonce=replay-nonce"
	rec := postWeComCallback(t, ch, target, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("first status = %d, want 200", rec.Code)
	}
	select {
	case <-messageBus.InboundChan():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first inbound message")
	}

	// Duplicate MsgId with a fresh nonce and timestamp must be rejected.
	body2, signature2 := encryptedCallbackBodyWith(t, inner, timestamp, "fresh-nonce", knownCorpID)
	target2 := ch.WebhookPath() + "?msg_signature=" + signature2 +
		"&timestamp=" + timestamp + "&nonce=fresh-nonce"
	rec2 := postWeComCallback(t, ch, target2, body2)
	if rec2.Code != http.StatusConflict {
		t.Fatalf("duplicate MsgId status = %d, want 409", rec2.Code)
	}
	assertNoInbound(t, messageBus)
}

func TestWebhookCallbackEnforcesAllowList(t *testing.T) {
	var apiCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls.Add(1)
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer server.Close()

	settings := testSettings()
	settings.SendThinkingMessage = true
	settings.APIBaseURL = server.URL
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)
	ch, err := NewWeComAppChannel(&config.Channel{AllowFrom: []string{"allowed-user"}}, settings, messageBus)
	if err != nil {
		t.Fatalf("NewWeComAppChannel: %v", err)
	}
	t.Cleanup(func() { _ = ch.Stop(context.Background()) })

	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	inner := wecomTextInner("intruder", "allowlist-1", "hello")
	body, signature := encryptedCallbackBodyWith(t, inner, timestamp, "allowlist-nonce", knownCorpID)
	target := ch.WebhookPath() + "?msg_signature=" + signature +
		"&timestamp=" + timestamp + "&nonce=allowlist-nonce"
	rec := postWeComCallback(t, ch, target, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 ack", rec.Code)
	}
	assertNoInbound(t, messageBus)
	if calls := apiCalls.Load(); calls != 0 {
		t.Fatalf("unauthorized callback triggered %d API calls, want 0", calls)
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

func TestChannelNameFallbackAndSetName(t *testing.T) {
	t.Run("empty bc name falls back to default", func(t *testing.T) {
		ch, _ := newTestChannel(t, testSettings())
		if got := ch.Name(); got != config.ChannelWeComApp {
			t.Fatalf("Name() = %q, want %q", got, config.ChannelWeComApp)
		}
	})

	t.Run("nil bc falls back to default", func(t *testing.T) {
		messageBus := bus.NewMessageBus()
		t.Cleanup(messageBus.Close)
		ch, err := NewWeComAppChannel(nil, testSettings(), messageBus)
		if err != nil {
			t.Fatalf("NewWeComAppChannel: %v", err)
		}
		t.Cleanup(func() { _ = ch.Stop(context.Background()) })
		if got := ch.Name(); got != config.ChannelWeComApp {
			t.Fatalf("Name() = %q, want %q", got, config.ChannelWeComApp)
		}
	})

	t.Run("inherits BaseChannel SetName for multi-instance", func(t *testing.T) {
		ch1, _ := newTestChannel(t, testSettings())
		ch2, _ := newTestChannel(t, testSettings())
		ch1.SetName("wecom_app_corp1")
		ch2.SetName("wecom_app_corp2")
		if got := ch1.Name(); got != "wecom_app_corp1" {
			t.Fatalf("ch1.Name() = %q, want %q", got, "wecom_app_corp1")
		}
		if got := ch2.Name(); got != "wecom_app_corp2" {
			t.Fatalf("ch2.Name() = %q, want %q", got, "wecom_app_corp2")
		}
	})
}
