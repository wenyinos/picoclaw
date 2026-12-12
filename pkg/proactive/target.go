// Package proactive implements the stable botId+targetId outbound delivery API
// and the optional web/CLI session mirror.
//
// The package deliberately depends only on pkg/config and pkg/bus so it can be
// wired into the gateway or dashboard without importing channel
// implementations. Markdown capability is determined by the channel instance
// name, not by a channel package.
package proactive

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

const (
	// DefaultTargetsFilename is used when ProactiveDeliveryConfig.TargetsPath
	// is empty.
	DefaultTargetsFilename = "proactive-targets.json"

	// TargetIDPrefix is the stable prefix of every generated target ID.
	TargetIDPrefix = "tgt_"

	targetIDRandomBytes = 8
	targetIDHexLength   = targetIDRandomBytes * 2
)

// Target is one delivery destination. BotID+TargetID is the stable identity;
// TargetID is generated once and never changes after creation.
type Target struct {
	BotID     string    `json:"bot_id"`
	TargetID  string    `json:"target_id"`
	Channel   string    `json:"channel"` // channel instance name, e.g. "telegram_main"
	ChatID    string    `json:"chat_id"`
	ChatType  string    `json:"chat_type,omitempty"` // direct / group / channel
	ThreadID  string    `json:"thread_id,omitempty"`
	Label     string    `json:"label,omitempty"`
	CreatedAt time.Time `json:"created_at"`

	// SyncSession marks a target as eligible for host-driven session mirroring.
	// It is opt-in per target even when the global mirror switches are on.
	SyncSession bool `json:"sync_session,omitempty"`
}

// NewTargetID returns a fresh target ID in the form tgt_<16 lowercase hex>.
func NewTargetID() (string, error) {
	var raw [targetIDRandomBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("proactive: generate target id: %w", err)
	}
	return TargetIDPrefix + hex.EncodeToString(raw[:]), nil
}

// IsValidTargetID reports whether id matches the generated target ID shape.
func IsValidTargetID(id string) bool {
	if !strings.HasPrefix(id, TargetIDPrefix) {
		return false
	}
	body := id[len(TargetIDPrefix):]
	if len(body) != targetIDHexLength {
		return false
	}
	for _, r := range body {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// NormalizeTarget trims whitespace from all string fields and normalizes
// ChatType to lower case.
func NormalizeTarget(t Target) Target {
	t.BotID = strings.TrimSpace(t.BotID)
	t.TargetID = strings.TrimSpace(t.TargetID)
	t.Channel = strings.TrimSpace(t.Channel)
	t.ChatID = strings.TrimSpace(t.ChatID)
	t.ChatType = strings.ToLower(strings.TrimSpace(t.ChatType))
	t.ThreadID = strings.TrimSpace(t.ThreadID)
	t.Label = strings.TrimSpace(t.Label)
	return t
}

// ValidateTarget checks the required identity and routing fields. It never
// mutates the target; call NormalizeTarget first when trimming is desired.
func ValidateTarget(t Target) error {
	t = NormalizeTarget(t)
	if t.BotID == "" {
		return fmt.Errorf("%w: bot_id is required", ErrInvalidTarget)
	}
	if t.Channel == "" {
		return fmt.Errorf("%w: channel is required", ErrInvalidTarget)
	}
	if t.ChatID == "" {
		return fmt.Errorf("%w: chat_id is required", ErrInvalidTarget)
	}
	if t.TargetID != "" && !IsValidTargetID(t.TargetID) {
		return fmt.Errorf("%w: target_id must match %s followed by 16 lowercase hex characters",
			ErrInvalidTarget, TargetIDPrefix)
	}
	switch t.ChatType {
	case "", "direct", "group", "channel", "thread", "topic":
		// Accepted. Unknown values are rejected below.
	case "private":
		// Common alias for a one-to-one chat.
	default:
		// New channel families may introduce their own chat type names. Only
		// reject values that contain control characters, which would corrupt
		// logs and outbound metadata.
		if strings.ContainsAny(t.ChatType, "\r\n\x00") {
			return fmt.Errorf("%w: unsupported chat_type %q", ErrInvalidTarget, t.ChatType)
		}
	}
	return nil
}

// ResolveTargetsPath resolves the registry path from configuration. A relative
// TargetsPath is resolved against workspace, matching the rest of the runtime.
func ResolveTargetsPath(cfg config.ProactiveDeliveryConfig, workspace string) string {
	path := strings.TrimSpace(cfg.TargetsPath)
	if path == "" {
		path = DefaultTargetsFilename
	}
	path = expandHome(path)
	if filepath.IsAbs(path) || workspace == "" {
		return filepath.Clean(path)
	}
	return filepath.Join(workspace, path)
}

func expandHome(path string) string {
	if !strings.HasPrefix(path, "~") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[2:])
	}
	return path
}
