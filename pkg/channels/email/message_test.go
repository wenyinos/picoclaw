package email

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/media"
)

func TestParseEmailMultipart(t *testing.T) {
	parsed, err := parseEmail(rawMultipartEmail(), 1<<20)
	if err != nil {
		t.Fatalf("parseEmail() error = %v", err)
	}
	if parsed.From != "alice@example.com" {
		t.Fatalf("From = %q", parsed.From)
	}
	if parsed.FromName != "Alice Example" {
		t.Fatalf("FromName = %q", parsed.FromName)
	}
	if parsed.Subject != "你好" {
		t.Fatalf("Subject = %q, want 你好", parsed.Subject)
	}
	if parsed.MessageID != "<inbound-1@example.com>" {
		t.Fatalf("MessageID = %q", parsed.MessageID)
	}
	if parsed.InReplyTo != "<parent-1@example.com>" {
		t.Fatalf("InReplyTo = %q", parsed.InReplyTo)
	}
	if parsed.Text != "Hello from the body." {
		t.Fatalf("Text = %q", parsed.Text)
	}
	if len(parsed.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want 1", len(parsed.Attachments))
	}
	attachment := parsed.Attachments[0]
	if attachment.Filename != "photo.png" {
		t.Fatalf("attachment filename = %q", attachment.Filename)
	}
	if attachment.ContentType != "image/png" {
		t.Fatalf("attachment type = %q", attachment.ContentType)
	}
	if attachment.TooLarge {
		t.Fatal("attachment TooLarge = true")
	}
	if string(attachment.Data) != "PNGDATA" {
		t.Fatalf("attachment data = %q", string(attachment.Data))
	}
}

func TestParseEmailAttachmentLimit(t *testing.T) {
	parsed, err := parseEmail(rawMultipartEmail(), 3)
	if err != nil {
		t.Fatalf("parseEmail() error = %v", err)
	}
	if len(parsed.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want 1", len(parsed.Attachments))
	}
	if !parsed.Attachments[0].TooLarge {
		t.Fatal("attachment TooLarge = false, want true")
	}
	if parsed.Attachments[0].Data != nil {
		t.Fatal("oversized attachment kept data")
	}
}

func TestParseEmailHTMLAndStripTags(t *testing.T) {
	raw := []byte("From: alice@example.com\r\n" +
		"To: bot@example.com\r\n" +
		"Subject: HTML only\r\n" +
		"Message-ID: <html-1@example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/html; charset=UTF-8\r\n" +
		"\r\n" +
		"<html><head><style>.x{color:red}</style></head>" +
		"<body><p>Hello&nbsp;<b>World</b></p><script>bad()</script></body></html>")

	parsed, err := parseEmail(raw, 1<<20)
	if err != nil {
		t.Fatalf("parseEmail() error = %v", err)
	}
	if parsed.Text != "" {
		t.Fatalf("Text = %q, want empty", parsed.Text)
	}
	cleaned := stripHTML(parsed.HTML)
	if !strings.Contains(cleaned, "Hello") || !strings.Contains(cleaned, "World") {
		t.Fatalf("stripHTML() = %q, want Hello World", cleaned)
	}
	if strings.Contains(cleaned, "bad") || strings.Contains(cleaned, "<") {
		t.Fatalf("stripHTML() leaked markup/script: %q", cleaned)
	}
}

func TestHandleInboundStoresAttachmentAndMapsFields(t *testing.T) {
	ch, messageBus := newTestChannelWithBus(t, passwordSettings(""))
	store := media.NewFileMediaStore()
	ch.SetMediaStore(store)

	if err := ch.handleInbound(context.Background(), rawMultipartEmail()); err != nil {
		t.Fatalf("handleInbound() error = %v", err)
	}
	msg := readInbound(t, messageBus)

	if msg.Channel != "email" {
		t.Fatalf("Channel = %q", msg.Channel)
	}
	if msg.ChatID != "alice@example.com" {
		t.Fatalf("ChatID = %q", msg.ChatID)
	}
	if msg.SenderID != "alice@example.com" {
		t.Fatalf("SenderID = %q", msg.SenderID)
	}
	if msg.Context.ChatType != "direct" {
		t.Fatalf("ChatType = %q", msg.Context.ChatType)
	}
	if msg.Context.MessageID != "<inbound-1@example.com>" {
		t.Fatalf("MessageID = %q", msg.Context.MessageID)
	}
	if msg.Context.ReplyToMessageID != "<parent-1@example.com>" {
		t.Fatalf("ReplyToMessageID = %q", msg.Context.ReplyToMessageID)
	}
	if msg.Content != "Hello from the body." {
		t.Fatalf("Content = %q", msg.Content)
	}
	if msg.Sender.CanonicalID != "email:alice@example.com" {
		t.Fatalf("CanonicalID = %q", msg.Sender.CanonicalID)
	}
	if len(msg.Media) != 1 {
		t.Fatalf("Media = %v, want one ref", msg.Media)
	}

	path, meta, err := store.ResolveWithMeta(msg.Media[0])
	if err != nil {
		t.Fatalf("ResolveWithMeta() error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(data) != "PNGDATA" {
		t.Fatalf("stored attachment = %q", string(data))
	}
	if meta.Filename != "photo.png" {
		t.Fatalf("stored filename = %q", meta.Filename)
	}
}

func TestHandleInboundHTMLOnlyUsesStrippedText(t *testing.T) {
	ch, messageBus := newTestChannelWithBus(t, passwordSettings(""))

	raw := []byte("From: alice@example.com\r\n" +
		"Authentication-Results: mx.example.com; dmarc=pass header.from=example.com; " +
		"dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@example.com\r\n" +
		"To: bot@example.com\r\n" +
		"Subject: HTML only\r\n" +
		"Message-ID: <html-1@example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/html; charset=UTF-8\r\n" +
		"\r\n" +
		"<html><body><p>Hello <b>World</b></p></body></html>")

	if err := ch.handleInbound(context.Background(), raw); err != nil {
		t.Fatalf("handleInbound() error = %v", err)
	}
	msg := readInbound(t, messageBus)
	if !strings.Contains(msg.Content, "Hello") || !strings.Contains(msg.Content, "World") {
		t.Fatalf("Content = %q", msg.Content)
	}
	if strings.Contains(msg.Content, "<") {
		t.Fatalf("Content contains raw HTML: %q", msg.Content)
	}
}

func TestHandleInboundFallsBackToSubject(t *testing.T) {
	ch, messageBus := newTestChannelWithBus(t, passwordSettings(""))

	raw := []byte("From: alice@example.com\r\n" +
		"Authentication-Results: mx.example.com; dmarc=pass header.from=example.com; " +
		"dkim=pass header.d=example.com; spf=pass smtp.mailfrom=alice@example.com\r\n" +
		"To: bot@example.com\r\n" +
		"Subject: Only a subject\r\n" +
		"Message-ID: <subject-1@example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"\r\n\r\n")

	if err := ch.handleInbound(context.Background(), raw); err != nil {
		t.Fatalf("handleInbound() error = %v", err)
	}
	msg := readInbound(t, messageBus)
	if msg.Content != "Only a subject" {
		t.Fatalf("Content = %q, want subject fallback", msg.Content)
	}
}
