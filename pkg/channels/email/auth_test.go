package email

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func rawEmailWithHeaders(from, authHeader, body string) []byte {
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	if authHeader != "" {
		b.WriteString("Authentication-Results: " + authHeader + "\r\n")
	}
	b.WriteString("To: bot@example.com\r\n")
	b.WriteString("Subject: Auth test\r\n")
	b.WriteString("Message-ID: <auth-test@example.com>\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(body)
	b.WriteString("\r\n")
	return []byte(b.String())
}

func TestHandleInboundRejectsUntrustedAuthentication(t *testing.T) {
	cases := []struct {
		name   string
		from   string
		header string
	}{
		{
			name:   "missing header",
			from:   "alice@example.com",
			header: "",
		},
		{
			name:   "forged wrong authserv id",
			from:   "alice@example.com",
			header: "evil.example; dmarc=pass header.from=example.com; dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@example.com",
		},
		{
			name:   "failed dmarc",
			from:   "alice@example.com",
			header: "mx.example.com; dmarc=fail header.from=example.com; dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@example.com",
		},
		{
			name:   "failed dkim",
			from:   "alice@example.com",
			header: "mx.example.com; dmarc=pass header.from=example.com; dkim=fail header.d=example.com; spf=pass smtp.mailfrom=alice@example.com",
		},
		{
			name:   "failed spf",
			from:   "alice@example.com",
			header: "mx.example.com; dmarc=pass header.from=example.com; dkim=pass header.d=example.com; spf=fail smtp.mailfrom=alice@example.com",
		},
		{
			name:   "misaligned dkim",
			from:   "alice@example.com",
			header: "mx.example.com; dmarc=pass header.from=example.com; dkim=pass header.d=other.example; spf=pass smtp.mailfrom=alice@example.com",
		},
		{
			name:   "misaligned spf",
			from:   "alice@example.com",
			header: "mx.example.com; dmarc=pass header.from=example.com; dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@other.example",
		},
		{
			name:   "misaligned dmarc",
			from:   "alice@example.com",
			header: "mx.example.com; dmarc=pass header.from=other.example; dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@example.com",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := passwordSettings("")
			ch, messageBus := newTestChannelWithBus(t, settings)
			if err := ch.handleInbound(context.Background(), rawEmailWithHeaders(tc.from, tc.header, "hello")); err != nil {
				t.Fatalf("handleInbound() error = %v", err)
			}
			noInbound(t, messageBus)
		})
	}
}

func TestHandleInboundRejectsWhenAuthservIDMissing(t *testing.T) {
	settings := passwordSettings("")
	settings.AuthservID = ""
	ch, messageBus := newTestChannelWithBus(t, settings)
	header := "mx.example.com; dmarc=pass header.from=example.com; dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@example.com"
	if err := ch.handleInbound(context.Background(), rawEmailWithHeaders("alice@example.com", header, "hello")); err != nil {
		t.Fatalf("handleInbound() error = %v", err)
	}
	noInbound(t, messageBus)
}

func TestHandleInboundAuthenticatedSenderAndAllowList(t *testing.T) {
	settings := passwordSettings("")
	ch, messageBus := newTestChannelWithBus(t, settings)
	header := "mx.example.com; dmarc=pass header.from=example.com; dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@example.com"
	if err := ch.handleInbound(context.Background(), rawEmailWithHeaders("Alice Example <Alice@Example.com>", header, "hello")); err != nil {
		t.Fatalf("handleInbound() error = %v", err)
	}
	msg := readInbound(t, messageBus)
	if msg.ChatID != "alice@example.com" || msg.SenderID != "alice@example.com" {
		t.Fatalf("identity = chat %q sender %q", msg.ChatID, msg.SenderID)
	}
	if msg.Sender.CanonicalID != "email:alice@example.com" {
		t.Fatalf("canonical = %q", msg.Sender.CanonicalID)
	}
	if msg.Sender.DisplayName != "Alice Example" {
		t.Fatalf("display name = %q", msg.Sender.DisplayName)
	}
	if msg.Context.ChatType != "direct" {
		t.Fatalf("chat type = %q", msg.Context.ChatType)
	}
}

func allowListTestSettings() *config.EmailSettings {
	settings := passwordSettings("")
	settings.IMAPHost = "127.0.0.1"
	settings.SMTPHost = "127.0.0.1"
	settings.Username = "bot@example.com"
	settings.From = "bot@example.com"
	return settings
}

func TestHandleInboundDisplayNameCannotSpoofAllowList(t *testing.T) {
	settings := allowListTestSettings()
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)
	ch, err := newEmailChannel(&config.Channel{AllowFrom: []string{"boss@example.com"}}, settings, messageBus)
	if err != nil {
		t.Fatalf("newEmailChannel: %v", err)
	}
	// The display name claims the allow-listed address, while the actual From
	// is an attacker with valid authentication for its own domain.
	header := "mx.example.com; dmarc=pass header.from=evil.example; dkim=pass header.d=evil.example; spf=pass smtp.mailfrom=attacker@evil.example"
	raw := rawEmailWithHeaders(`"boss@example.com" <attacker@evil.example>`, header, "spoofed")
	if err := ch.handleInbound(context.Background(), raw); err != nil {
		t.Fatalf("handleInbound() error = %v", err)
	}
	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("spoofed sender produced inbound message: %+v", msg)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestHandleInboundAuthenticatedAllowListedSender(t *testing.T) {
	settings := allowListTestSettings()
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)
	ch, err := newEmailChannel(&config.Channel{AllowFrom: []string{"alice@example.com"}}, settings, messageBus)
	if err != nil {
		t.Fatalf("newEmailChannel: %v", err)
	}
	header := "mx.example.com; dmarc=pass header.from=example.com; dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@example.com"
	if err := ch.handleInbound(context.Background(), rawEmailWithHeaders("alice@example.com", header, "allowed")); err != nil {
		t.Fatalf("handleInbound() error = %v", err)
	}
	msg := readInbound(t, messageBus)
	if msg.Content != "allowed" {
		t.Fatalf("content = %q", msg.Content)
	}
}

func TestHandleInboundUnauthenticatedAllowListedSenderRejected(t *testing.T) {
	settings := allowListTestSettings()
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)
	ch, err := newEmailChannel(&config.Channel{AllowFrom: []string{"alice@example.com"}}, settings, messageBus)
	if err != nil {
		t.Fatalf("newEmailChannel: %v", err)
	}
	if err := ch.handleInbound(context.Background(), rawEmailWithHeaders("alice@example.com", "", "forged")); err != nil {
		t.Fatalf("handleInbound() error = %v", err)
	}
	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("unauthenticated sender produced inbound message: %+v", msg)
	case <-time.After(100 * time.Millisecond):
	}
}
