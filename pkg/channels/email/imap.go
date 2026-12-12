package email

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// imapIODeadline bounds every IMAP command so a stalled server cannot make
// Stop wait forever.
const imapIODeadline = 2 * time.Minute

var literalSuffixRe = regexp.MustCompile(`\{(\d+)\+?\}$`)

// imapItem is one untagged response line. Literal payloads (for example the
// RFC822 body returned by BODY.PEEK[]) are kept separate from the textual
// response so callers can tell data from protocol framing.
type imapItem struct {
	text    string
	literal []byte
}

// imapClient is a deliberately small IMAP4rev1 client: connect, LOGIN,
// SELECT, UID SEARCH, UID FETCH and UID STORE are the only commands the email
// channel needs. It intentionally does not implement IDLE or mailbox mutation
// beyond flag updates.
type imapClient struct {
	conn net.Conn
	r    *bufio.Reader
	tag  int
}

func dialIMAP(host string, port int, useTLS bool, startTLS ...bool) (*imapClient, error) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	var (
		conn net.Conn
		err  error
	)
	if useTLS {
		dialer := &net.Dialer{Timeout: 30 * time.Second}
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		})
	} else {
		conn, err = net.DialTimeout("tcp", addr, 30*time.Second)
	}
	if err != nil {
		return nil, fmt.Errorf("email: imap dial %s: %w", addr, err)
	}

	c := &imapClient{conn: conn, r: bufio.NewReader(conn)}
	if err := c.readGreeting(); err != nil {
		conn.Close()
		return nil, err
	}
	if !useTLS && len(startTLS) > 0 && startTLS[0] {
		if err := c.upgradeTLS(host); err != nil {
			conn.Close()
			return nil, err
		}
	}
	return c, nil
}

func (c *imapClient) upgradeTLS(host string) error {
	if _, err := c.command("STARTTLS"); err != nil {
		return fmt.Errorf("email: imap starttls: %w", err)
	}
	tlsConn := tls.Client(c.conn, &tls.Config{
		ServerName: host,
		MinVersion: tls.VersionTLS12,
	})
	if err := tlsConn.Handshake(); err != nil {
		return fmt.Errorf("email: imap starttls handshake: %w", err)
	}
	c.conn = tlsConn
	c.r = bufio.NewReader(tlsConn)
	return nil
}

func (c *imapClient) readGreeting() error {
	line, err := c.readLine()
	if err != nil {
		return fmt.Errorf("email: imap greeting: %w", err)
	}
	upper := strings.ToUpper(line)
	if strings.HasPrefix(upper, "* OK") || strings.HasPrefix(upper, "* PREAUTH") {
		return nil
	}
	return fmt.Errorf("email: imap greeting rejected: %s", line)
}

func (c *imapClient) close() {
	_ = c.logout()
	_ = c.conn.Close()
}

// command sends a tagged command and returns all untagged response items up to
// the tagged completion. A non-OK completion is returned as an error.
func (c *imapClient) command(line string) ([]imapItem, error) {
	c.tag++
	tag := fmt.Sprintf("A%03d", c.tag)
	if err := c.conn.SetDeadline(time.Now().Add(imapIODeadline)); err != nil {
		return nil, fmt.Errorf("email: imap set deadline: %w", err)
	}
	if _, err := io.WriteString(c.conn, tag+" "+line+"\r\n"); err != nil {
		return nil, fmt.Errorf("email: imap write: %w", err)
	}
	return c.readUntilTagged(tag)
}

func (c *imapClient) readUntilTagged(tag string) ([]imapItem, error) {
	var items []imapItem
	for {
		line, err := c.readLine()
		if err != nil {
			return items, err
		}
		if strings.HasPrefix(line, tag+" ") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				return items, fmt.Errorf("email: imap malformed tagged response")
			}
			if !strings.EqualFold(fields[1], "OK") {
				return items, fmt.Errorf("email: imap %s: %s",
					strings.ToUpper(fields[1]), strings.Join(fields[2:], " "))
			}
			return items, nil
		}

		item := imapItem{}
		for {
			m := literalSuffixRe.FindStringSubmatch(line)
			if m == nil {
				item.text += line
				break
			}
			size, convErr := strconv.Atoi(m[1])
			if convErr != nil || size < 0 {
				return items, fmt.Errorf("email: imap invalid literal size")
			}
			idx := strings.LastIndex(line, m[0])
			item.text += line[:idx]

			literal := make([]byte, size)
			if _, err := io.ReadFull(c.r, literal); err != nil {
				return items, fmt.Errorf("email: imap read literal: %w", err)
			}
			item.literal = append(item.literal, literal...)

			line, err = c.readLine()
			if err != nil {
				return items, err
			}
		}
		items = append(items, item)
	}
}

func (c *imapClient) readLine() (string, error) {
	line, err := c.r.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("email: imap read: %w", err)
	}
	line = strings.TrimSuffix(line, "\n")
	line = strings.TrimSuffix(line, "\r")
	return line, nil
}

func (c *imapClient) capability() error {
	_, err := c.command("CAPABILITY")
	return err
}

func (c *imapClient) login(username, password string) error {
	if strings.ContainsAny(username, "\r\n") || strings.ContainsAny(password, "\r\n") {
		return fmt.Errorf("email: imap credentials contain CR/LF")
	}
	_, err := c.command("LOGIN " + imapQuote(username) + " " + imapQuote(password))
	return err
}

// selectFolder selects the mailbox and returns its UIDNEXT value (0 when the
// server does not report it).
func (c *imapClient) selectFolder(folder string) (uint32, error) {
	items, err := c.command("SELECT " + imapQuote(folder))
	if err != nil {
		return 0, err
	}
	for _, item := range items {
		if uidNext := uidNextFromResponse(item.text); uidNext > 0 {
			return uidNext, nil
		}
	}
	return 0, nil
}

func (c *imapClient) searchUnseen(fromUID uint32) ([]uint32, error) {
	items, err := c.command(fmt.Sprintf("UID SEARCH UID %d:* UNSEEN", fromUID))
	if err != nil {
		return nil, err
	}
	var uids []uint32
	for _, item := range items {
		fields := strings.Fields(item.text)
		if len(fields) < 2 || !strings.EqualFold(fields[0], "*") || !strings.EqualFold(fields[1], "SEARCH") {
			continue
		}
		for _, field := range fields[2:] {
			uid, parseErr := strconv.ParseUint(field, 10, 32)
			if parseErr != nil {
				continue
			}
			// IMAP ranges such as "5:*" always include the highest UID, even
			// when it is below 5. Filtering here keeps old mail out.
			if uint32(uid) >= fromUID {
				uids = append(uids, uint32(uid))
			}
		}
	}
	return uids, nil
}

func (c *imapClient) searchAllUIDs() ([]uint32, error) {
	items, err := c.command("UID SEARCH ALL")
	if err != nil {
		return nil, err
	}
	var uids []uint32
	for _, item := range items {
		fields := strings.Fields(item.text)
		if len(fields) < 2 || !strings.EqualFold(fields[0], "*") || !strings.EqualFold(fields[1], "SEARCH") {
			continue
		}
		for _, field := range fields[2:] {
			uid, parseErr := strconv.ParseUint(field, 10, 32)
			if parseErr == nil {
				uids = append(uids, uint32(uid))
			}
		}
	}
	return uids, nil
}

func (c *imapClient) fetchMessage(uid uint32) ([]byte, error) {
	items, err := c.command(fmt.Sprintf("UID FETCH %d (BODY.PEEK[])", uid))
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.literal != nil {
			return item.literal, nil
		}
	}
	return nil, nil
}

func (c *imapClient) markSeen(uid uint32) error {
	_, err := c.command(fmt.Sprintf("UID STORE %d +FLAGS (\\Seen)", uid))
	return err
}

func (c *imapClient) logout() error {
	if c.conn == nil {
		return nil
	}
	_, err := c.command("LOGOUT")
	return err
}

func imapQuote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\', '"':
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	b.WriteByte('"')
	return b.String()
}

func uidNextFromResponse(text string) uint32 {
	upper := strings.ToUpper(text)
	const marker = "[UIDNEXT "
	idx := strings.Index(upper, marker)
	if idx < 0 {
		return 0
	}
	rest := upper[idx+len(marker):]
	end := strings.IndexByte(rest, ']')
	if end < 0 {
		return 0
	}
	uid, err := strconv.ParseUint(strings.TrimSpace(rest[:end]), 10, 32)
	if err != nil {
		return 0
	}
	return uint32(uid)
}
