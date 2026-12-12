package proactive

import (
	"fmt"
	"regexp"
	"strings"
)

// Supported message formats for Service.Send.
const (
	FormatPlain    = "plain"
	FormatMarkdown = "markdown"
)

// markdownChannels maps channel instance names (and channel type aliases) that
// render Markdown natively. The map is intentionally local: pkg/proactive must
// not import channel packages.
var markdownChannels = map[string]bool{
	"feishu":        true,
	"lark":          true,
	"telegram":      true,
	"qq":            true,
	"slack":         true,
	"wecom":         true,
	"wecom_app":     true,
	"slack_webhook": true,
	"markdown":      true,
}

// normalizeFormat maps accepted aliases to the canonical format name.
func normalizeFormat(format string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "plain", "text":
		return FormatPlain, nil
	case "markdown", "md":
		return FormatMarkdown, nil
	default:
		return "", fmt.Errorf("%w: unsupported format %q", ErrInvalidRequest, format)
	}
}

// SupportsMarkdown reports whether the channel instance renders Markdown as-is.
// Channel instance names are often "<custom>_<type>", so a trailing type segment
// after '_' or '-' is also recognized.
func SupportsMarkdown(channel string) bool {
	name := strings.ToLower(strings.TrimSpace(channel))
	if name == "" {
		return false
	}
	if markdownChannels[name] {
		return true
	}
	for idx, r := range name {
		if r != '_' && r != '-' && r != '.' {
			continue
		}
		if idx > 0 && markdownChannels[name[:idx]] {
			return true
		}
		if idx < len(name)-1 && markdownChannels[name[idx+1:]] {
			return true
		}
	}
	return false
}

// renderContent applies the format fallback. Markdown is passed through on
// capable channels and downgraded to readable plain text elsewhere.
func renderContent(text, format, channel string) (string, error) {
	canonical, err := normalizeFormat(format)
	if err != nil {
		return "", err
	}
	if canonical == FormatMarkdown && !SupportsMarkdown(channel) {
		return markdownToPlain(text), nil
	}
	return text, nil
}

var (
	mdCodeFence    = regexp.MustCompile("(?m)^[ \t]*```[^\n]*$")
	mdImage        = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	mdLink         = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	mdHeading      = regexp.MustCompile(`(?m)^[ \t]*#{1,6}[ \t]+`)
	mdBlockquote   = regexp.MustCompile(`(?m)^[ \t]*>[ \t]?`)
	mdBoldStar     = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	mdBoldUnder    = regexp.MustCompile(`__([^_\n]+)__`)
	mdItalicStar   = regexp.MustCompile(`\*([^*\n]+)\*`)
	mdHorizontal   = regexp.MustCompile(`(?m)^[ \t]*(?:[-*_][ \t]*){3,}$`)
	mdMultiNewline = regexp.MustCompile(`\n{3,}`)
)

// markdownToPlain performs a conservative Markdown-to-text downgrade for
// channels without native Markdown rendering. It keeps code and link targets
// readable instead of trying to be a full CommonMark parser.
func markdownToPlain(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = mdCodeFence.ReplaceAllString(text, "")
	text = mdImage.ReplaceAllString(text, "$1")
	text = mdLink.ReplaceAllString(text, "$1 ($2)")
	text = mdHeading.ReplaceAllString(text, "")
	text = mdBlockquote.ReplaceAllString(text, "")
	text = mdBoldStar.ReplaceAllString(text, "$1")
	text = mdBoldUnder.ReplaceAllString(text, "$1")
	text = mdItalicStar.ReplaceAllString(text, "$1")
	text = mdHorizontal.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "`", "")
	text = mdMultiNewline.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}
