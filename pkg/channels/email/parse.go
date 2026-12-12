package email

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"
)

const maxMIMEDepth = 10

// emailAttachment is one decoded MIME attachment. Data is nil when the part
// exceeded the configured limit (TooLarge is set in that case).
type emailAttachment struct {
	Filename    string
	ContentType string
	Data        []byte
	TooLarge    bool
}

// parsedEmail is the subset of an RFC 5322 message the channel needs.
type parsedEmail struct {
	From        string
	FromName    string
	MessageID   string
	InReplyTo   string
	References  string
	Subject     string
	Text        string
	HTML        string
	Attachments []emailAttachment
}

// parseEmail parses a raw RFC 822 message. maxAttachmentBytes <= 0 means no
// per-attachment limit. The returned Text is plain text when the message
// contains a text/plain part; callers fall back to HTML stripping otherwise.
func parseEmail(raw []byte, maxAttachmentBytes int64) (*parsedEmail, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("email: parse message: %w", err)
	}

	p := &parsedEmail{
		MessageID:  strings.TrimSpace(msg.Header.Get("Message-ID")),
		InReplyTo:  strings.TrimSpace(msg.Header.Get("In-Reply-To")),
		References: strings.TrimSpace(msg.Header.Get("References")),
		Subject:    decodeMIMEHeader(msg.Header.Get("Subject")),
	}
	if from, parseErr := mail.ParseAddress(msg.Header.Get("From")); parseErr == nil {
		p.From = from.Address
		p.FromName = from.Name
	} else {
		p.From = strings.TrimSpace(msg.Header.Get("From"))
	}

	if err := walkMIMEPart(textproto.MIMEHeader(msg.Header), msg.Body, p, maxAttachmentBytes, 0); err != nil {
		return nil, err
	}
	return p, nil
}

func walkMIMEPart(
	header textproto.MIMEHeader,
	body io.Reader,
	p *parsedEmail,
	maxAttachmentBytes int64,
	depth int,
) error {
	if depth > maxMIMEDepth {
		return nil
	}

	mediaType, params, err := mime.ParseMediaType(header.Get("Content-Type"))
	if err != nil || mediaType == "" {
		mediaType = "text/plain"
		params = nil
	}
	mediaType = strings.ToLower(mediaType)

	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return nil
		}
		reader := multipart.NewReader(body, boundary)
		for {
			part, nextErr := reader.NextPart()
			if nextErr == io.EOF {
				return nil
			}
			if nextErr != nil {
				return fmt.Errorf("email: read mime part: %w", nextErr)
			}
			if walkErr := walkMIMEPart(part.Header, part, p, maxAttachmentBytes, depth+1); walkErr != nil {
				return walkErr
			}
		}
	}

	disposition := ""
	dispositionParams := map[string]string{}
	if rawDisposition := header.Get("Content-Disposition"); rawDisposition != "" {
		if d, dParams, parseErr := mime.ParseMediaType(rawDisposition); parseErr == nil {
			disposition = strings.ToLower(d)
			dispositionParams = dParams
		}
	}
	filename := dispositionParams["filename"]
	if filename == "" {
		filename = params["name"]
	}
	filename = decodeMIMEHeader(filename)

	isAttachment := disposition == "attachment" || filename != ""
	if isAttachment {
		data, tooLarge, readErr := readDecodedPart(body, header.Get("Content-Transfer-Encoding"), maxAttachmentBytes)
		if readErr != nil {
			return fmt.Errorf("email: decode attachment %q: %w", filename, readErr)
		}
		p.Attachments = append(p.Attachments, emailAttachment{
			Filename:    filename,
			ContentType: mediaType,
			Data:        data,
			TooLarge:    tooLarge,
		})
		return nil
	}

	switch mediaType {
	case "text/plain":
		if p.Text != "" {
			return nil
		}
		data, _, readErr := readDecodedPart(body, header.Get("Content-Transfer-Encoding"), 0)
		if readErr != nil {
			return nil
		}
		p.Text = normalizeBody(string(data))
	case "text/html":
		if p.HTML != "" {
			return nil
		}
		data, _, readErr := readDecodedPart(body, header.Get("Content-Transfer-Encoding"), 0)
		if readErr != nil {
			return nil
		}
		p.HTML = string(data)
	}
	return nil
}

func readDecodedPart(r io.Reader, transferEncoding string, limit int64) ([]byte, bool, error) {
	var reader io.Reader = r
	switch strings.ToLower(strings.TrimSpace(transferEncoding)) {
	case "base64":
		reader = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		reader = quotedprintable.NewReader(r)
	}

	if limit > 0 {
		data, err := io.ReadAll(io.LimitReader(reader, limit+1))
		if err != nil {
			return nil, false, err
		}
		if int64(len(data)) > limit {
			return nil, true, nil
		}
		return data, false, nil
	}

	data, err := io.ReadAll(reader)
	return data, false, err
}

func normalizeBody(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(s)
}

func decodeMIMEHeader(value string) string {
	if value == "" {
		return ""
	}
	decoded, err := new(mime.WordDecoder).DecodeHeader(value)
	if err != nil {
		return value
	}
	return decoded
}

var (
	htmlCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlScriptRe  = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>|<style[^>]*>.*?</style>`)
	htmlTagRe     = regexp.MustCompile(`(?s)<[^>]*>`)
	htmlSpaceRe   = regexp.MustCompile(`[ \t\r\f\v]+`)
	htmlBlankRe   = regexp.MustCompile(`\n{3,}`)
)

// stripHTML is a rough fallback for messages that only carry an HTML body.
// It intentionally avoids a full HTML parser (and the extra dependency).
func stripHTML(s string) string {
	s = htmlCommentRe.ReplaceAllString(s, " ")
	s = htmlScriptRe.ReplaceAllString(s, " ")
	s = htmlTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = htmlSpaceRe.ReplaceAllString(s, " ")
	s = htmlBlankRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
