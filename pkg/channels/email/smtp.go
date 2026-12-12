package email

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/channels"
)

const (
	defaultReplySubject = "PicoClaw reply"
	smtpDialTimeout     = 30 * time.Second
)

// outboundAttachment is one file to attach to an outbound message.
type outboundAttachment struct {
	Filename    string
	ContentType string
	Data        []byte
}

// sendMail builds the MIME message and hands it to SMTP. to is the recipient
// address, body the plain-text content and inReplyTo the inbound Message-ID
// used for threading.
func (c *EmailChannel) sendMail(
	ctx context.Context,
	to, body string,
	attachments []outboundAttachment,
	inReplyTo string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	recipient, err := normaliseAddress(to)
	if err != nil {
		return fmt.Errorf("email: invalid recipient %q: %w", to, err)
	}
	from := c.fromAddress()
	if _, err := normaliseAddress(from); err != nil {
		return fmt.Errorf("email: invalid sender %q: %w", from, err)
	}

	subject := composeSubject(c.settings.SubjectPrefix)
	data, err := c.buildMIMEMessage(from, recipient, subject, body, attachments, strings.TrimSpace(inReplyTo))
	if err != nil {
		return err
	}

	if err := c.sendSMTP(recipient, data); err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) {
			return fmt.Errorf("email: smtp send: %w: %w", channels.ErrTemporary, err)
		}
		return fmt.Errorf("email: smtp send: %w: %w", channels.ErrSendFailed, err)
	}
	return nil
}

func (c *EmailChannel) buildMIMEMessage(
	from, to, subject, body string,
	attachments []outboundAttachment,
	inReplyTo string,
) ([]byte, error) {
	var buf bytes.Buffer

	writeHeader(&buf, "From", formatAddress(from))
	writeHeader(&buf, "To", formatAddress(to))
	writeHeader(&buf, "Subject", encodeMIMEHeader(subject))
	writeHeader(&buf, "Date", time.Now().Format(time.RFC1123Z))
	writeHeader(&buf, "MIME-Version", "1.0")
	writeHeader(&buf, "Message-ID", generateMessageID(from))
	if inReplyTo != "" {
		writeHeader(&buf, "In-Reply-To", inReplyTo)
		writeHeader(&buf, "References", inReplyTo)
	}

	if len(attachments) == 0 {
		writeHeader(&buf, "Content-Type", `text/plain; charset="UTF-8"`)
		writeHeader(&buf, "Content-Transfer-Encoding", "quoted-printable")
		buf.WriteString("\r\n")
		writeQuotedPrintable(&buf, body)
		return buf.Bytes(), nil
	}

	writer := multipart.NewWriter(&buf)
	writeHeader(&buf, "Content-Type", "multipart/mixed; boundary="+writer.Boundary())
	buf.WriteString("\r\n")

	textHeader := textproto.MIMEHeader{
		"Content-Type":              {`text/plain; charset="UTF-8"`},
		"Content-Transfer-Encoding": {"quoted-printable"},
	}
	textPart, err := writer.CreatePart(textHeader)
	if err != nil {
		return nil, fmt.Errorf("email: create text part: %w", err)
	}
	writeQuotedPrintable(textPart, body)

	for _, attachment := range attachments {
		filename := strings.TrimSpace(attachment.Filename)
		if filename == "" {
			filename = "attachment"
		}
		contentType := strings.TrimSpace(attachment.ContentType)
		if contentType == "" {
			contentType = "application/octet-stream"
		}

		partHeader := textproto.MIMEHeader{
			"Content-Type":              {mime.FormatMediaType(contentType, map[string]string{"name": filename})},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": filename})},
			"Content-Transfer-Encoding": {"base64"},
		}
		part, partErr := writer.CreatePart(partHeader)
		if partErr != nil {
			return nil, fmt.Errorf("email: create attachment part: %w", partErr)
		}
		encoder := base64.NewEncoder(base64.StdEncoding, part)
		if _, partErr = encoder.Write(attachment.Data); partErr != nil {
			encoder.Close()
			return nil, fmt.Errorf("email: encode attachment: %w", partErr)
		}
		if partErr = encoder.Close(); partErr != nil {
			return nil, fmt.Errorf("email: encode attachment: %w", partErr)
		}
	}

	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("email: close mime message: %w", err)
	}
	return buf.Bytes(), nil
}

func (c *EmailChannel) sendSMTP(recipient string, data []byte) error {
	host := strings.TrimSpace(c.settings.SMTPHost)
	port := c.smtpPort()
	addr := net.JoinHostPort(host, strconv.Itoa(port))

	var (
		client *smtp.Client
		err    error
	)
	if c.settings.SMTPSsl {
		dialer := &net.Dialer{Timeout: smtpDialTimeout}
		conn, dialErr := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		})
		if dialErr != nil {
			return dialErr
		}
		client, err = smtp.NewClient(conn, host)
		if err != nil {
			conn.Close()
			return err
		}
	} else {
		client, err = smtp.Dial(addr)
		if err != nil {
			return err
		}
		if c.settings.SMTPStartTLS {
			if ok, _ := client.Extension("STARTTLS"); !ok {
				client.Close()
				return fmt.Errorf("email: smtp server does not advertise STARTTLS")
			}
			if err := client.StartTLS(&tls.Config{
				ServerName: host,
				MinVersion: tls.VersionTLS12,
			}); err != nil {
				client.Close()
				return err
			}
		}
	}
	defer client.Close()

	if username := strings.TrimSpace(c.settings.Username); username != "" {
		auth := smtp.PlainAuth("", username, c.settings.Password.String(), host)
		if err := client.Auth(auth); err != nil {
			return err
		}
	}

	if err := client.Mail(c.envelopeFrom()); err != nil {
		return err
	}
	if err := client.Rcpt(recipient); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write(data); err != nil {
		writer.Close()
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func (c *EmailChannel) fromAddress() string {
	if from := strings.TrimSpace(c.settings.From); from != "" {
		return from
	}
	return strings.TrimSpace(c.settings.Username)
}

func (c *EmailChannel) envelopeFrom() string {
	address, err := normaliseAddress(c.fromAddress())
	if err != nil {
		return strings.TrimSpace(c.settings.Username)
	}
	return address
}

func normaliseAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("empty address")
	}
	if strings.ContainsAny(raw, "\r\n") {
		return "", fmt.Errorf("address contains CR/LF")
	}
	address, err := mail.ParseAddress(raw)
	if err != nil {
		return "", err
	}
	if address.Address == "" {
		return "", fmt.Errorf("missing address")
	}
	return address.Address, nil
}

func formatAddress(raw string) string {
	address, err := mail.ParseAddress(raw)
	if err != nil {
		return raw
	}
	if address.Name == "" {
		return address.Address
	}
	return address.String()
}

func composeSubject(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return defaultReplySubject
	}
	return prefix + " " + defaultReplySubject
}

func encodeMIMEHeader(value string) string {
	return mime.QEncoding.Encode("utf-8", value)
}

func writeHeader(buf *bytes.Buffer, name, value string) {
	buf.WriteString(name)
	buf.WriteString(": ")
	buf.WriteString(value)
	buf.WriteString("\r\n")
}

func writeQuotedPrintable(w io.Writer, body string) {
	writer := quotedprintable.NewWriter(w)
	_, _ = writer.Write([]byte(strings.ReplaceAll(body, "\r\n", "\n")))
	_ = writer.Close()
}

func generateMessageID(from string) string {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return fmt.Sprintf("<%d@picoclaw>", time.Now().UnixNano())
	}
	domain := "picoclaw"
	if address, err := mail.ParseAddress(from); err == nil {
		if at := strings.LastIndexByte(address.Address, '@'); at >= 0 && at+1 < len(address.Address) {
			domain = address.Address[at+1:]
		}
	}
	return fmt.Sprintf("<%s.%s@%s>", strconv.FormatInt(time.Now().UnixNano(), 10), hex.EncodeToString(random[:]), domain)
}

func attachmentExtension(filename, contentType string) string {
	if ext := strings.ToLower(filepath.Ext(filename)); ext != "" && len(ext) <= 10 {
		safe := true
		for _, r := range ext {
			if !(r == '.' || r == '-' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z')) {
				safe = false
				break
			}
		}
		if safe {
			return ext
		}
	}
	switch contentType {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "application/pdf":
		return ".pdf"
	case "text/plain":
		return ".txt"
	}
	return ".bin"
}

// saveAttachment writes decoded attachment bytes to a temp file that the
// MediaStore can own. It returns the path; callers must remove it when the
// store rejects the file.
func saveAttachment(attachment emailAttachment) (string, error) {
	file, err := os.CreateTemp("", "picoclaw-email-*"+attachmentExtension(attachment.Filename, attachment.ContentType))
	if err != nil {
		return "", err
	}
	path := file.Name()
	if _, err := file.Write(attachment.Data); err != nil {
		file.Close()
		os.Remove(path)
		return "", err
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}
