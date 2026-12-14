package email

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newTestChannel(t *testing.T, settings *config.EmailSettings) *EmailChannel {
	t.Helper()
	ch, _ := newTestChannelWithBus(t, settings)
	return ch
}

func newTestChannelWithBus(t *testing.T, settings *config.EmailSettings) (*EmailChannel, *bus.MessageBus) {
	t.Helper()
	if settings.IMAPHost == "" {
		settings.IMAPHost = "127.0.0.1"
	}
	if settings.SMTPHost == "" {
		settings.SMTPHost = "127.0.0.1"
	}
	if settings.Username == "" {
		settings.Username = "bot@example.com"
	}
	if settings.From == "" {
		settings.From = settings.Username
	}
	messageBus := bus.NewMessageBus()
	ch, err := newEmailChannel(&config.Channel{}, settings, messageBus)
	if err != nil {
		t.Fatalf("newEmailChannel() error = %v", err)
	}
	return ch, messageBus
}

func passwordSettings(password string) *config.EmailSettings {
	settings := &config.EmailSettings{AuthservID: "mx.example.com"}
	settings.Password.Set(password)
	return settings
}

func readInbound(t *testing.T, messageBus *bus.MessageBus) bus.InboundMessage {
	t.Helper()
	select {
	case msg := <-messageBus.InboundChan():
		return msg
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for inbound message")
		return bus.InboundMessage{}
	}
}

func noInbound(t *testing.T, messageBus *bus.MessageBus) {
	t.Helper()
	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("unexpected inbound message: %+v", msg)
	case <-time.After(100 * time.Millisecond):
	}
}

func rawPlainEmail(from, messageID, inReplyTo, subject, body string) []byte {
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("Authentication-Results: mx.example.com; dmarc=pass header.from=example.com; " +
		"dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@example.com\r\n")
	b.WriteString("To: bot@example.com\r\n")
	b.WriteString("Subject: " + subject + "\r\n")
	b.WriteString("Message-ID: " + messageID + "\r\n")
	if inReplyTo != "" {
		b.WriteString("In-Reply-To: " + inReplyTo + "\r\n")
	}
	b.WriteString("Date: Mon, 01 Jan 2024 00:00:00 +0000\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n")
	b.WriteString("\r\n")
	b.WriteString(body)
	b.WriteString("\r\n")
	return []byte(b.String())
}

func rawMultipartEmail() []byte {
	var b bytes.Buffer
	b.WriteString("From: Alice Example <alice@example.com>\r\n")
	b.WriteString("Authentication-Results: mx.example.com; dmarc=pass header.from=example.com; " +
		"dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@example.com\r\n")
	b.WriteString("To: bot@example.com\r\n")
	b.WriteString("Subject: =?utf-8?B?" + base64.StdEncoding.EncodeToString([]byte("你好")) + "?=\r\n")
	b.WriteString("Message-ID: <inbound-1@example.com>\r\n")
	b.WriteString("In-Reply-To: <parent-1@example.com>\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: multipart/mixed; boundary=\"BOUND\"\r\n")
	b.WriteString("\r\n")
	b.WriteString("--BOUND\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n")
	b.WriteString("\r\n")
	b.WriteString("Hello from the body.\r\n")
	b.WriteString("--BOUND\r\n")
	b.WriteString("Content-Type: image/png; name=\"photo.png\"\r\n")
	b.WriteString("Content-Disposition: attachment; filename=\"photo.png\"\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n")
	b.WriteString("\r\n")
	b.WriteString(base64.StdEncoding.EncodeToString([]byte("PNGDATA")))
	b.WriteString("\r\n")
	b.WriteString("--BOUND--\r\n")
	return b.Bytes()
}

func stripTag(line string) string {
	if idx := strings.IndexByte(line, ' '); idx >= 0 {
		return line[idx+1:]
	}
	return line
}
