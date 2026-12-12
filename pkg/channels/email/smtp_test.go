package email

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

type fakeSMTPServer struct {
	ln       net.Listener
	messages chan []byte

	mu       sync.Mutex
	authLine string
	mailFrom string
	rcptTo   string
}

func newFakeSMTPServer(t *testing.T) *fakeSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	s := &fakeSMTPServer{ln: ln, messages: make(chan []byte, 4)}
	go s.serve()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

func (s *fakeSMTPServer) port() int {
	return s.ln.Addr().(*net.TCPAddr).Port
}

func (s *fakeSMTPServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *fakeSMTPServer) handle(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)

	fmt.Fprint(writer, "220 fake ESMTP ready\r\n")
	writer.Flush()

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		upper := strings.ToUpper(strings.TrimSpace(line))

		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			fmt.Fprint(writer, "250-fake greets you\r\n250-AUTH PLAIN\r\n250-8BITMIME\r\n250 OK\r\n")
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			s.mu.Lock()
			s.authLine = strings.TrimSpace(line)
			s.mu.Unlock()
			fmt.Fprint(writer, "235 2.7.0 Authentication successful\r\n")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			s.mu.Lock()
			s.mailFrom = strings.TrimSpace(line)
			s.mu.Unlock()
			fmt.Fprint(writer, "250 2.1.0 OK\r\n")
		case strings.HasPrefix(upper, "RCPT TO:"):
			s.mu.Lock()
			s.rcptTo = strings.TrimSpace(line)
			s.mu.Unlock()
			fmt.Fprint(writer, "250 2.1.5 OK\r\n")
		case upper == "DATA":
			fmt.Fprint(writer, "354 End data with <CR><LF>.<CR><LF>\r\n")
			writer.Flush()
			data, readErr := readSMTPData(reader)
			if readErr != nil {
				return
			}
			s.messages <- data
			fmt.Fprint(writer, "250 2.0.0 OK: queued\r\n")
		case upper == "QUIT":
			fmt.Fprint(writer, "221 2.0.0 Bye\r\n")
			writer.Flush()
			return
		default:
			fmt.Fprint(writer, "250 OK\r\n")
		}
		writer.Flush()
	}
}

func readSMTPData(reader *bufio.Reader) ([]byte, error) {
	var buf bytes.Buffer
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if line == ".\r\n" || line == ".\n" {
			return buf.Bytes(), nil
		}
		if strings.HasPrefix(line, "..") {
			line = line[1:]
		}
		buf.WriteString(line)
	}
}

func waitSMTPMessage(t *testing.T, server *fakeSMTPServer) []byte {
	t.Helper()
	select {
	case data := <-server.messages:
		return data
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SMTP message")
		return nil
	}
}

func (s *fakeSMTPServer) envelope() (auth, from, rcpt string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.authLine, s.mailFrom, s.rcptTo
}

func newSMTPTestChannel(t *testing.T, server *fakeSMTPServer, settings *config.EmailSettings) *EmailChannel {
	t.Helper()
	settings.SMTPHost = "127.0.0.1"
	settings.SMTPPort = server.port()
	ch := newTestChannel(t, settings)
	ch.SetRunning(true)
	return ch
}

func TestSendBuildsTextEmail(t *testing.T) {
	server := newFakeSMTPServer(t)
	settings := passwordSettings("s3cret")
	settings.SubjectPrefix = "[PicoClaw]"
	ch := newSMTPTestChannel(t, server, settings)

	_, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:           "Alice <alice@example.com>",
		Content:          "hello\nworld",
		ReplyToMessageID: "<orig@example.com>",
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	raw := waitSMTPMessage(t, server)
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("ReadMessage() error = %v", err)
	}
	if got := msg.Header.Get("To"); got != "alice@example.com" {
		t.Fatalf("To = %q, want alice@example.com", got)
	}
	if got := msg.Header.Get("From"); got != "bot@example.com" {
		t.Fatalf("From = %q, want bot@example.com", got)
	}
	if got := msg.Header.Get("Subject"); got != "[PicoClaw] PicoClaw reply" {
		t.Fatalf("Subject = %q", got)
	}
	if got := msg.Header.Get("In-Reply-To"); got != "<orig@example.com>" {
		t.Fatalf("In-Reply-To = %q", got)
	}
	if got := msg.Header.Get("References"); got != "<orig@example.com>" {
		t.Fatalf("References = %q", got)
	}

	parsed, err := parseEmail(raw, 1<<20)
	if err != nil {
		t.Fatalf("parseEmail() error = %v", err)
	}
	if parsed.Text != "hello\nworld" {
		t.Fatalf("body = %q, want %q", parsed.Text, "hello\nworld")
	}

	auth, from, rcpt := server.envelope()
	if !strings.HasPrefix(auth, "AUTH PLAIN ") {
		t.Fatalf("auth = %q", auth)
	}
	if !strings.Contains(from, "<bot@example.com>") {
		t.Fatalf("MAIL FROM = %q", from)
	}
	if !strings.Contains(rcpt, "<alice@example.com>") {
		t.Fatalf("RCPT TO = %q", rcpt)
	}
}

func TestSendMediaSendsAttachment(t *testing.T) {
	server := newFakeSMTPServer(t)
	ch := newSMTPTestChannel(t, server, passwordSettings("s3cret"))

	store := media.NewFileMediaStore()
	path := filepath.Join(t.TempDir(), "photo.png")
	if err := os.WriteFile(path, []byte("PNGDATA"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	ref, err := store.Store(path, media.MediaMeta{
		Filename:    "photo.png",
		ContentType: "image/png",
	}, "scope-1")
	if err != nil {
		t.Fatalf("Store() error = %v", err)
	}
	ch.SetMediaStore(store)

	_, err = ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "alice@example.com",
		Parts: []bus.MediaPart{{
			Type:        "image",
			Ref:         ref,
			Caption:     "see attached",
			Filename:    "photo.png",
			ContentType: "image/png",
		}},
	})
	if err != nil {
		t.Fatalf("SendMedia() error = %v", err)
	}

	raw := waitSMTPMessage(t, server)
	parsed, err := parseEmail(raw, 1<<20)
	if err != nil {
		t.Fatalf("parseEmail() error = %v", err)
	}
	if parsed.Text != "see attached" {
		t.Fatalf("text = %q, want %q", parsed.Text, "see attached")
	}
	if len(parsed.Attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(parsed.Attachments))
	}
	attachment := parsed.Attachments[0]
	if attachment.Filename != "photo.png" {
		t.Fatalf("attachment filename = %q", attachment.Filename)
	}
	if attachment.ContentType != "image/png" {
		t.Fatalf("attachment content type = %q", attachment.ContentType)
	}
	if string(attachment.Data) != "PNGDATA" {
		t.Fatalf("attachment data = %q", string(attachment.Data))
	}
}

func TestSendMediaRejectsOversizedAttachment(t *testing.T) {
	server := newFakeSMTPServer(t)
	settings := passwordSettings("s3cret")
	settings.MaxAttachmentBytes = 4
	ch := newSMTPTestChannel(t, server, settings)

	store := media.NewFileMediaStore()
	path := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	ref, err := store.Store(path, media.MediaMeta{Filename: "big.bin"}, "scope-1")
	if err != nil {
		t.Fatalf("Store() error = %v", err)
	}
	ch.SetMediaStore(store)

	_, err = ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "alice@example.com",
		Parts:  []bus.MediaPart{{Type: "file", Ref: ref}},
	})
	if !errors.Is(err, channels.ErrSendFailed) {
		t.Fatalf("SendMedia() error = %v, want ErrSendFailed", err)
	}
}

func TestSendRequiresRunningAndValidRecipient(t *testing.T) {
	server := newFakeSMTPServer(t)
	settings := passwordSettings("s3cret")
	settings.SMTPHost = "127.0.0.1"
	settings.SMTPPort = server.port()
	ch := newTestChannel(t, settings)

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "alice@example.com",
		Content: "hello",
	}); !errors.Is(err, channels.ErrNotRunning) {
		t.Fatalf("Send() while stopped error = %v, want ErrNotRunning", err)
	}

	ch.SetRunning(true)
	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "alice@example.com\r\nBcc: evil@example.com",
		Content: "hello",
	}); err == nil {
		t.Fatal("Send() with CRLF recipient returned nil error")
	}
}

func TestComposeSubject(t *testing.T) {
	if got := composeSubject(""); got != "PicoClaw reply" {
		t.Fatalf("composeSubject(\"\") = %q", got)
	}
	if got := composeSubject(" [Support] "); got != "[Support] PicoClaw reply" {
		t.Fatalf("composeSubject() = %q", got)
	}
}

func TestCapabilities(t *testing.T) {
	ch := newTestChannel(t, passwordSettings(""))
	caps := ch.Capabilities()
	for _, capability := range []channels.Capability{
		channels.CapabilityMedia,
		channels.CapabilityFile,
		channels.CapabilityImage,
	} {
		if !caps[capability] {
			t.Fatalf("Capabilities() missing %q", capability)
		}
	}
}
