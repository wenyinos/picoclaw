package email

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

type commandRecorder struct {
	mu    sync.Mutex
	lines []string
}

func (r *commandRecorder) add(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, line)
}

func (r *commandRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.lines))
	copy(out, r.lines)
	return out
}

type fakeIMAPServer struct {
	ln      net.Listener
	raw     []byte
	uidNext uint32
	uids    []uint32

	recorder commandRecorder
}

func newFakeIMAPServer(t *testing.T, raw []byte, uidNext uint32, uids []uint32) *fakeIMAPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	s := &fakeIMAPServer{ln: ln, raw: raw, uidNext: uidNext, uids: uids}
	go s.serve()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

func (s *fakeIMAPServer) port() int {
	return s.ln.Addr().(*net.TCPAddr).Port
}

func (s *fakeIMAPServer) commands() []string {
	return s.recorder.snapshot()
}

func (s *fakeIMAPServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *fakeIMAPServer) handle(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)

	fmt.Fprint(writer, "* OK fake imap ready\r\n")
	writer.Flush()

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.recorder.add(line)

		fields := strings.SplitN(line, " ", 2)
		if len(fields) != 2 {
			fmt.Fprintf(writer, "%s BAD malformed\r\n", fields[0])
			writer.Flush()
			continue
		}
		tag, command := fields[0], fields[1]
		upper := strings.ToUpper(command)

		switch {
		case strings.HasPrefix(upper, "CAPABILITY"):
			fmt.Fprintf(writer, "* CAPABILITY IMAP4rev1\r\n%s OK CAPABILITY completed\r\n", tag)
		case strings.HasPrefix(upper, "LOGIN"):
			fmt.Fprintf(writer, "%s OK LOGIN completed\r\n", tag)
		case strings.HasPrefix(upper, "SELECT"):
			fmt.Fprintf(writer,
				"* 1 EXISTS\r\n* OK [UIDNEXT %d] Predicted next UID\r\n%s OK [READ-WRITE] SELECT completed\r\n",
				s.uidNext, tag)
		case strings.HasPrefix(upper, "UID SEARCH"):
			fmt.Fprintf(writer, "* SEARCH%s\r\n%s OK SEARCH completed\r\n", formatUIDs(s.uids), tag)
		case strings.HasPrefix(upper, "UID FETCH"):
			uid := commandUID(command)
			fmt.Fprintf(writer, "* 1 FETCH (UID %d BODY[] {%d}\r\n", uid, len(s.raw))
			if _, err := writer.Write(s.raw); err != nil {
				return
			}
			fmt.Fprintf(writer, ")\r\n%s OK FETCH completed\r\n", tag)
		case strings.HasPrefix(upper, "UID STORE"):
			uid := commandUID(command)
			fmt.Fprintf(writer, "* 1 FETCH (UID %d FLAGS (\\Seen))\r\n%s OK STORE completed\r\n", uid, tag)
		case strings.HasPrefix(upper, "LOGOUT"):
			fmt.Fprintf(writer, "* BYE fake imap closing\r\n%s OK LOGOUT completed\r\n", tag)
			writer.Flush()
			return
		default:
			fmt.Fprintf(writer, "%s BAD unknown command\r\n", tag)
		}
		writer.Flush()
	}
}

func formatUIDs(uids []uint32) string {
	var b strings.Builder
	for _, uid := range uids {
		b.WriteByte(' ')
		b.WriteString(strconv.FormatUint(uint64(uid), 10))
	}
	return b.String()
}

// commandUID extracts the UID from "UID FETCH <uid> ..." / "UID STORE <uid> ...".
func commandUID(command string) uint32 {
	fields := strings.Fields(command)
	if len(fields) < 3 {
		return 0
	}
	uid, err := strconv.ParseUint(fields[2], 10, 32)
	if err != nil {
		return 0
	}
	return uint32(uid)
}

func TestIMAPClientCommandSequenceAndFetchLiteral(t *testing.T) {
	raw := rawPlainEmail(
		"Alice <alice@example.com>",
		"<inbound-1@example.com>",
		"",
		"Hello",
		"body with ) parenthesis and\r\n.\r\nliteral dot line",
	)
	server := newFakeIMAPServer(t, raw, 101, []uint32{101})

	client, err := dialIMAP("127.0.0.1", server.port(), false)
	if err != nil {
		t.Fatalf("dialIMAP() error = %v", err)
	}
	if err := client.capability(); err != nil {
		t.Fatalf("capability() error = %v", err)
	}
	if err := client.login("user@example.com", "s3cret"); err != nil {
		t.Fatalf("login() error = %v", err)
	}
	uidNext, err := client.selectFolder("INBOX")
	if err != nil {
		t.Fatalf("selectFolder() error = %v", err)
	}
	if uidNext != 101 {
		t.Fatalf("selectFolder() uidNext = %d, want 101", uidNext)
	}
	uids, err := client.searchUnseen(101)
	if err != nil {
		t.Fatalf("searchUnseen() error = %v", err)
	}
	if len(uids) != 1 || uids[0] != 101 {
		t.Fatalf("searchUnseen() = %v, want [101]", uids)
	}
	body, err := client.fetchMessage(101)
	if err != nil {
		t.Fatalf("fetchMessage() error = %v", err)
	}
	if string(body) != string(raw) {
		t.Fatalf("fetchMessage() returned %d bytes, want %d", len(body), len(raw))
	}
	if err := client.markSeen(101); err != nil {
		t.Fatalf("markSeen() error = %v", err)
	}
	client.close()

	got := make([]string, 0, len(server.commands()))
	for _, line := range server.commands() {
		got = append(got, stripTag(line))
	}
	want := []string{
		"CAPABILITY",
		`LOGIN "user@example.com" "s3cret"`,
		`SELECT "INBOX"`,
		"UID SEARCH UID 101:* UNSEEN",
		"UID FETCH 101 (BODY.PEEK[])",
		"UID STORE 101 +FLAGS (\\Seen)",
		"LOGOUT",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("command sequence mismatch:\n got: %q\nwant: %q", got, want)
	}
}

func TestPollOnceSkipsExistingMailThenProcessesNewUID(t *testing.T) {
	raw := rawPlainEmail(
		"Alice <alice@example.com>",
		"<inbound-1@example.com>",
		"<parent-1@example.com>",
		"Hello",
		"hello body",
	)
	server := newFakeIMAPServer(t, raw, 101, []uint32{101})

	settings := passwordSettings("s3cret")
	settings.IMAPPort = server.port()
	settings.PollIntervalSecs = 3600
	ch, messageBus := newTestChannelWithBus(t, settings)

	// First poll records UIDNEXT=101 and must not emit anything.
	if err := ch.pollOnce(context.Background()); err != nil {
		t.Fatalf("first pollOnce() error = %v", err)
	}
	noInbound(t, messageBus)

	// Second poll sees UID 101 (>= 101) and publishes it.
	if err := ch.pollOnce(context.Background()); err != nil {
		t.Fatalf("second pollOnce() error = %v", err)
	}
	msg := readInbound(t, messageBus)
	if msg.ChatID != "alice@example.com" {
		t.Fatalf("ChatID = %q, want alice@example.com", msg.ChatID)
	}
	if msg.MessageID != "<inbound-1@example.com>" {
		t.Fatalf("MessageID = %q", msg.MessageID)
	}
	if msg.Context.ReplyToMessageID != "<parent-1@example.com>" {
		t.Fatalf("ReplyToMessageID = %q", msg.Context.ReplyToMessageID)
	}
	if msg.Content != "hello body" {
		t.Fatalf("Content = %q, want %q", msg.Content, "hello body")
	}
	if msg.Context.ChatType != "direct" {
		t.Fatalf("ChatType = %q, want direct", msg.Context.ChatType)
	}
	if msg.SenderID != "alice@example.com" {
		t.Fatalf("SenderID = %q", msg.SenderID)
	}
}

func TestStartStop(t *testing.T) {
	raw := rawPlainEmail("alice@example.com", "<m@example.com>", "", "Hi", "hello")
	server := newFakeIMAPServer(t, raw, 101, nil)

	settings := passwordSettings("s3cret")
	settings.IMAPPort = server.port()
	settings.PollIntervalSecs = 3600
	ch := newTestChannel(t, settings)

	if err := ch.Start(context.Background()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if !ch.IsRunning() {
		t.Fatal("IsRunning() = false after Start")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := ch.Stop(ctx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if ch.IsRunning() {
		t.Fatal("IsRunning() = true after Stop")
	}
}

func TestIMAPQuoteAndUIDNextParsing(t *testing.T) {
	if got := imapQuote(`a"b\c`); got != `"a\"b\\c"` {
		t.Fatalf("imapQuote() = %q", got)
	}
	if got := uidNextFromResponse("* OK [UIDNEXT 42] Predicted next UID"); got != 42 {
		t.Fatalf("uidNextFromResponse() = %d, want 42", got)
	}
	if got := uidNextFromResponse("no uidnext here"); got != 0 {
		t.Fatalf("uidNextFromResponse() = %d, want 0", got)
	}
}

func TestSettingsDefaultsAndPorts(t *testing.T) {
	settings := &config.EmailSettings{
		IMAPHost: "imap.example.com",
		SMTPHost: "smtp.example.com",
		From:     "bot@example.com",
	}
	ch := newTestChannel(t, settings)

	if got := ch.folder(); got != "INBOX" {
		t.Fatalf("folder() = %q, want INBOX", got)
	}
	if got := ch.pollInterval(); got != 30*time.Second {
		t.Fatalf("pollInterval() = %v, want 30s", got)
	}
	if got := ch.imapPort(); got != 143 {
		t.Fatalf("imapPort() = %d, want 143", got)
	}
	if got := ch.smtpPort(); got != 25 {
		t.Fatalf("smtpPort() = %d, want 25", got)
	}
	if got := ch.maxAttachmentBytes(); got != defaultMaxAttachmentBytes {
		t.Fatalf("maxAttachmentBytes() = %d", got)
	}

	settings.IMAPTLS = true
	settings.SMTPSsl = true
	settings.IMAPPort = 0
	settings.SMTPPort = 0
	if got := ch.imapPort(); got != 993 {
		t.Fatalf("imapPort() with TLS = %d, want 993", got)
	}
	if got := ch.smtpPort(); got != 465 {
		t.Fatalf("smtpPort() with SSL = %d, want 465", got)
	}
}
