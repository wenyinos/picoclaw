package routing

import (
	"strings"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/providers"
)

// lookbackWindow is the number of recent history entries scanned for tool calls.
// Six entries covers roughly one full tool-use round-trip (user → assistant+tool_call → tool_result → assistant).
const lookbackWindow = 6

// Features holds the structural signals extracted from a message and its session context.
// Every dimension is language-agnostic by construction — no keyword or pattern matching
// against natural-language content. This ensures consistent routing for all locales.
type Features struct {
	// TokenEstimate is a proxy for token count.
	// CJK runes count as 1 token each; non-CJK runes as 0.25 tokens each.
	// This avoids API calls while giving accurate estimates for all scripts.
	TokenEstimate int

	// CodeBlockCount is the number of fenced code blocks (``` pairs) in the message.
	// Coding tasks almost always require the heavy model.
	CodeBlockCount int

	// RecentToolCalls is the count of tool_call messages in the last lookbackWindow
	// history entries. A high density indicates an active agentic workflow.
	RecentToolCalls int

	// ConversationDepth is the total number of messages in the session history.
	// Deep sessions tend to carry implicit complexity built up over many turns.
	ConversationDepth int

	// HasAttachments is true when the message appears to contain media (images,
	// audio, video). Multi-modal inputs require vision-capable heavy models.
	HasAttachments bool

	// EmotionalIntensity is a lightweight [0,1] estimate of emotional or
	// vulnerable/relationship-depth phrasing in the current message. It is only
	// scored when RuleClassifier.IntentRoutingEnabled is true.
	EmotionalIntensity float64

	// ComplexIntent is true when the message signals deep analysis, architecture
	// design, trade-off evaluation, or root-cause debugging. It is only scored
	// when RuleClassifier.IntentRoutingEnabled is true.
	ComplexIntent bool
}

// MessageInput bundles the structured inputs for the current turn so routing
// does not have to rely solely on flattened text content.
type MessageInput struct {
	Text          string
	Media         []string
	Attachments   []providers.Attachment
	HasReplyMedia bool
}

// ExtractFeatures computes the structural feature vector for a message.
// It is a pure function with no side effects and zero allocations beyond
// the returned struct.
func ExtractFeatures(msg string, history []providers.Message) Features {
	return ExtractFeaturesForInput(MessageInput{Text: msg}, history)
}

// ExtractFeaturesForInput computes the feature vector from structured turn
// input plus the real conversation history (without system prompt or current
// turn message).
func ExtractFeaturesForInput(in MessageInput, history []providers.Message) Features {
	hasMedia := in.HasReplyMedia || hasNonEmptyStrings(in.Media) || len(in.Attachments) > 0 || hasAttachments(in.Text)
	return Features{
		TokenEstimate:      estimateTokens(in.Text),
		CodeBlockCount:     countCodeBlocks(in.Text),
		RecentToolCalls:    countRecentToolCalls(history),
		ConversationDepth:  len(history),
		HasAttachments:     hasMedia,
		EmotionalIntensity: estimateEmotionalIntensity(in.Text),
		ComplexIntent:      detectComplexIntent(in.Text),
	}
}

func hasNonEmptyStrings(items []string) bool {
	for _, s := range items {
		if strings.TrimSpace(s) != "" {
			return true
		}
	}
	return false
}

// estimateTokens returns a token count proxy that handles both CJK and Latin text.
// CJK runes (U+2E80–U+9FFF, U+F900–U+FAFF, U+AC00–U+D7AF) map to roughly one
// token each, while non-CJK runes average ~0.25 tokens/rune (≈4 chars per token
// for English). Splitting the count this way avoids the 3x underestimation that a
// flat rune_count/3 would produce for Chinese, Japanese, and Korean text.
func estimateTokens(msg string) int {
	total := utf8.RuneCountInString(msg)
	if total == 0 {
		return 0
	}
	cjk := 0
	for _, r := range msg {
		if r >= 0x2E80 && r <= 0x9FFF || r >= 0xF900 && r <= 0xFAFF || r >= 0xAC00 && r <= 0xD7AF {
			cjk++
		}
	}
	return cjk + (total-cjk)/4
}

// countCodeBlocks counts the number of complete fenced code blocks.
// Each ``` delimiter increments a counter; pairs of delimiters form one block.
// An unclosed opening fence (odd count) is treated as zero complete blocks
// since it may just be an inline code span or a typo.
func countCodeBlocks(msg string) int {
	n := strings.Count(msg, "```")
	return n / 2
}

// countRecentToolCalls counts messages with tool calls in the last lookbackWindow
// entries of history. It examines the ToolCalls field rather than parsing
// the content string, so it is robust to any message format.
func countRecentToolCalls(history []providers.Message) int {
	start := len(history) - lookbackWindow
	if start < 0 {
		start = 0
	}

	count := 0
	for _, msg := range history[start:] {
		if len(msg.ToolCalls) > 0 {
			count += len(msg.ToolCalls)
		}
	}
	return count
}

// hasAttachments returns true when the message content contains embedded media.
// It checks for base64 data URIs (data:image/, data:audio/, data:video/) and
// common image/audio URL extensions. This is intentionally conservative —
// false negatives (missing an attachment) just mean the routing falls back to
// the primary model anyway.
func hasAttachments(msg string) bool {
	lower := strings.ToLower(msg)

	// Base64 data URIs or media references embedded directly in the message
	if strings.Contains(lower, "data:image/") ||
		strings.Contains(lower, "data:audio/") ||
		strings.Contains(lower, "data:video/") ||
		strings.Contains(lower, "media://") ||
		strings.Contains(lower, "[image:") {
		return true
	}

	// Common image/audio extensions in URLs or file references
	mediaExts := []string{
		".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp",
		".mp3", ".wav", ".ogg", ".m4a", ".flac",
		".mp4", ".avi", ".mov", ".webm",
	}
	for _, ext := range mediaExts {
		if strings.Contains(lower, ext) {
			return true
		}
	}

	return false
}

var emotionalStrongSignals = []string{
	"难过", "伤心", "崩溃", "绝望", "好累", "撑不住", "委屈", "焦虑", "害怕", "孤独", "想哭",
	"失眠", "抑郁", "痛苦", "受伤", "内疚", "后悔", "心疼", "抱抱", "陪陪我", "我需要你",
	"depressed", "heartbroken", "overwhelmed", "anxious", "lonely", "scared", "crying",
	"hopeless", "broken", "hurt", "exhausted", "can't cope", "need you", "hold me",
}

var emotionalModerateSignals = []string{
	"开心", "难受", "紧张", "担心", "生气", "烦", "迷茫", "想你", "爱你", "在乎", "信任",
	"关系", "吵架", "分手", "告白", "安慰", "倾诉", "心事", "秘密",
	"sad", "upset", "worried", "angry", "stressed", "stressed out", "miss you",
	"love you", "trust", "relationship", "argument", "breakup", "comfort", "confide",
}

var complexIntentSignals = []string{
	"架构设计", "系统设计", "深入分析", "深度分析", "对比分析", "权衡", "取舍",
	"根因", "排查", "排障", "死锁", "竞态", "并发问题", "性能优化", "重构方案",
	"迁移方案", "安全性分析", "威胁建模", "制定计划", "分步骤设计", "为什么会",
	"architecture", "system design", "deep dive", "deep analysis", "trade-off", "tradeoff",
	"root cause", "debug", "troubleshoot", "deadlock", "race condition", "concurrency",
	"performance bottleneck", "refactor plan", "migration plan", "threat model",
	"step-by-step design", "compare and contrast", "pros and cons",
}

func estimateEmotionalIntensity(msg string) float64 {
	lower := strings.ToLower(strings.TrimSpace(msg))
	if lower == "" {
		return 0
	}
	score := 0.0
	for _, s := range emotionalStrongSignals {
		if strings.Contains(lower, s) {
			score += 0.6
			if score >= 1.0 {
				return 1.0
			}
		}
	}
	for _, s := range emotionalModerateSignals {
		if strings.Contains(lower, s) {
			score += 0.35
			if score >= 1.0 {
				return 1.0
			}
		}
	}
	return score
}

func detectComplexIntent(msg string) bool {
	lower := strings.ToLower(strings.TrimSpace(msg))
	if lower == "" {
		return false
	}
	for _, s := range complexIntentSignals {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}
