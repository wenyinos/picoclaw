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

const (
	maxMIMEDepth      = 10
	maxEmailPartBytes = 32 << 20 // 32 MiB
)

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
	AuthResults []string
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
		MessageID:   strings.TrimSpace(msg.Header.Get("Message-ID")),
		InReplyTo:   strings.TrimSpace(msg.Header.Get("In-Reply-To")),
		References:  strings.TrimSpace(msg.Header.Get("References")),
		Subject:     decodeMIMEHeader(msg.Header.Get("Subject")),
		AuthResults: append([]string(nil), msg.Header["Authentication-Results"]...),
	}
	// Only a single well-formed mailbox is a valid From header. Never fall
	// back to the raw header: display names are untrusted decoration and the
	// identity must come from the parsed address.
	if fromList, parseErr := mail.ParseAddressList(msg.Header.Get("From")); parseErr == nil && len(fromList) == 1 {
		p.From = canonicalEmailAddress(fromList[0].Address)
		p.FromName = strings.TrimSpace(fromList[0].Name)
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
		limit := maxAttachmentBytes
		if limit <= 0 {
			limit = maxEmailPartBytes
		}
		data, tooLarge, readErr := readDecodedPart(body, header.Get("Content-Transfer-Encoding"), limit)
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
		data, tooLarge, readErr := readDecodedPart(body, header.Get("Content-Transfer-Encoding"), maxEmailPartBytes)
		if readErr != nil {
			return nil
		}
		if tooLarge {
			return fmt.Errorf("email: text/plain part exceeds %d bytes", maxEmailPartBytes)
		}
		p.Text = normalizeBody(string(data))
	case "text/html":
		if p.HTML != "" {
			return nil
		}
		data, tooLarge, readErr := readDecodedPart(body, header.Get("Content-Transfer-Encoding"), maxEmailPartBytes)
		if readErr != nil {
			return nil
		}
		if tooLarge {
			return fmt.Errorf("email: text/html part exceeds %d bytes", maxEmailPartBytes)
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

func canonicalEmailAddress(address string) string {
	return strings.ToLower(strings.TrimSpace(address))
}

func emailDomain(address string) string {
	address = canonicalEmailAddress(address)
	at := strings.LastIndexByte(address, '@')
	if at <= 0 || at == len(address)-1 {
		return ""
	}
	return strings.TrimSpace(address[at+1:])
}

var authCommentRe = regexp.MustCompile(`\([^()]*\)`)

// verifyEmailAuthentication checks Authentication-Results headers against the
// configured trusted authserv-id. Every required method must report pass and
// its authenticated domain must align with the canonical From domain.
func verifyEmailAuthentication(
	results []string,
	fromAddress string,
	authservID string,
	required []string,
) error {
	authservID = strings.TrimSpace(authservID)
	if authservID == "" {
		return fmt.Errorf("trusted authserv_id is not configured")
	}
	fromDomain := emailDomain(fromAddress)
	if fromDomain == "" {
		return fmt.Errorf("invalid sender address")
	}
	if len(required) == 0 {
		required = []string{"dmarc", "dkim", "spf"}
	}
	requiredMethods := make([]string, 0, len(required))
	for _, method := range required {
		method = strings.ToLower(strings.TrimSpace(method))
		if method == "" {
			continue
		}
		switch method {
		case "dmarc", "dkim", "spf":
			requiredMethods = append(requiredMethods, method)
		default:
			return fmt.Errorf("unsupported authentication method %q", method)
		}
	}
	if len(requiredMethods) == 0 {
		return fmt.Errorf("no authentication methods configured")
	}

	trustedHeader := false
	passed := map[string]bool{}
	seenNonPass := map[string]bool{}
	for _, raw := range results {
		clauses := strings.Split(raw, ";")
		if len(clauses) == 0 {
			continue
		}
		serv := strings.Fields(authCommentRe.ReplaceAllString(clauses[0], " "))
		if len(serv) == 0 {
			continue
		}
		if !strings.EqualFold(strings.Trim(serv[0], `"`), authservID) {
			continue
		}
		trustedHeader = true
		for _, clause := range clauses[1:] {
			clause = strings.TrimSpace(authCommentRe.ReplaceAllString(clause, " "))
			if clause == "" {
				continue
			}
			method, result, params := parseAuthResultClause(clause)
			if method == "" {
				continue
			}
			switch method {
			case "dmarc", "dkim", "spf":
			default:
				continue
			}
			if !strings.EqualFold(result, "pass") {
				seenNonPass[method] = true
				continue
			}
			if authResultAligned(method, params, fromDomain) {
				passed[method] = true
			}
		}
	}
	if !trustedHeader {
		return fmt.Errorf("missing Authentication-Results from trusted authserv-id %q", authservID)
	}
	for _, method := range requiredMethods {
		if seenNonPass[method] {
			return fmt.Errorf("%s authentication did not pass", method)
		}
		if !passed[method] {
			return fmt.Errorf("%s authentication missing or not aligned", method)
		}
	}
	return nil
}

var (
	authResultHeadRe = regexp.MustCompile(`(?i)^\s*([a-z0-9-]+)\s*=\s*([a-z0-9_-]+)`)
	authParamRe      = regexp.MustCompile(`(?i)([a-z0-9_.-]+)\s*=\s*"?([^"\s;()]+)"?`)
)

func parseAuthResultClause(clause string) (method, result string, params map[string]string) {
	match := authResultHeadRe.FindStringSubmatch(clause)
	if match == nil {
		return "", "", nil
	}
	method = strings.ToLower(match[1])
	result = strings.ToLower(match[2])
	params = map[string]string{}
	rest := clause[len(match[0]):]
	for _, param := range authParamRe.FindAllStringSubmatch(rest, -1) {
		params[strings.ToLower(param[1])] = strings.TrimSpace(param[2])
	}
	return method, result, params
}

func authResultAligned(method string, params map[string]string, fromDomain string) bool {
	switch method {
	case "dmarc":
		return domainParamAligned(params["header.from"], fromDomain)
	case "dkim":
		if domainParamAligned(params["header.d"], fromDomain) {
			return true
		}
		return domainParamAligned(params["header.i"], fromDomain)
	case "spf":
		return domainParamAligned(params["smtp.mailfrom"], fromDomain)
	default:
		return false
	}
}

func domainParamAligned(value, fromDomain string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.Trim(value, `<>"`)
	if value == "" {
		return false
	}
	if at := strings.LastIndexByte(value, '@'); at >= 0 {
		value = value[at+1:]
	}
	value = strings.TrimPrefix(value, ".")
	value = strings.TrimSuffix(value, ".")
	return value != "" && value == strings.ToLower(fromDomain)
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
