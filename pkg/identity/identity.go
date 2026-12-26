// Package identity provides unified user identity utilities for PicoClaw.
// It introduces a canonical "platform:id" format and matching logic
// that is backward-compatible with all legacy allow-list formats.
package identity

import (
	"sort"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bus"
)

// BuildCanonicalID constructs a canonical "platform:id" identifier.
// Both platform and platformID are lowercased and trimmed.
func BuildCanonicalID(platform, platformID string) string {
	p := strings.ToLower(strings.TrimSpace(platform))
	id := strings.TrimSpace(platformID)
	if p == "" || id == "" {
		return ""
	}
	return p + ":" + id
}

// ParseCanonicalID splits a canonical ID ("platform:id") into its parts.
// Returns ok=false if the input does not contain a colon separator.
func ParseCanonicalID(canonical string) (platform, id string, ok bool) {
	canonical = strings.TrimSpace(canonical)
	idx := strings.Index(canonical, ":")
	if idx <= 0 || idx == len(canonical)-1 {
		return "", "", false
	}
	return canonical[:idx], canonical[idx+1:], true
}

// MatchAllowed checks whether the given sender matches a single allow-list entry.
// It is backward-compatible with all legacy formats:
//
//   - "123456"              → matches sender.PlatformID
//   - "@alice"              → matches sender.Username
//   - "123456|alice"        → matches PlatformID or Username
//   - "telegram:123456"     → exact match on sender.CanonicalID
func MatchAllowed(sender bus.SenderInfo, allowed string) bool {
	allowed = strings.TrimSpace(allowed)
	if allowed == "" {
		return false
	}

	// Try canonical match first: "platform:id" format
	if platform, id, ok := ParseCanonicalID(allowed); ok {
		// Only treat as canonical if the platform portion looks like a known platform name
		// (not a pure-numeric string, which could be a compound ID)
		if !isNumeric(platform) {
			candidate := BuildCanonicalID(platform, id)
			if candidate != "" && sender.CanonicalID != "" {
				return strings.EqualFold(sender.CanonicalID, candidate)
			}
			// If sender has no canonical ID, try matching platform + platformID
			return strings.EqualFold(platform, sender.Platform) &&
				sender.PlatformID == id
		}
	}

	// Keep track of explicit username format
	isAtUsername := strings.HasPrefix(allowed, "@")

	// Strip leading "@" for username matching
	trimmed := strings.TrimPrefix(allowed, "@")

	// Split compound "id|username" format
	allowedID := trimmed
	allowedUser := ""
	if idx := strings.Index(trimmed, "|"); idx > 0 {
		allowedID = trimmed[:idx]
		allowedUser = trimmed[idx+1:]
	}

	// Match against PlatformID
	if sender.PlatformID != "" && sender.PlatformID == allowedID {
		return true
	}

	// Match against Username only when explicitly requested via "@username"
	if isAtUsername && sender.Username != "" && sender.Username == trimmed {
		return true
	}

	// Match compound sender format against allowed parts
	if allowedUser != "" && sender.PlatformID != "" && sender.PlatformID == allowedID {
		return true
	}
	if allowedUser != "" && sender.Username != "" && sender.Username == allowedUser {
		return true
	}

	return false
}

// ResolveLinkedID collapses a channel/sender pair to its canonical linked
// identity name from links (map[canonicalName][]aliasID). It returns "" when
// no link matches. Canonical keys are checked in sorted order for determinism.
func ResolveLinkedID(channel, senderID string, links map[string][]string) string {
	if len(links) == 0 {
		return ""
	}
	peerID := strings.TrimSpace(senderID)
	if peerID == "" {
		return ""
	}

	candidates := make(map[string]bool, 3)
	rawCandidate := strings.ToLower(peerID)
	candidates[rawCandidate] = true
	normChannel := strings.ToLower(strings.TrimSpace(channel))
	if normChannel != "" {
		candidates[normChannel+":"+rawCandidate] = true
	}
	if idx := strings.Index(rawCandidate, ":"); idx > 0 && idx < len(rawCandidate)-1 {
		candidates[rawCandidate[idx+1:]] = true
	}

	canonicals := make([]string, 0, len(links))
	for canonical := range links {
		canonicals = append(canonicals, canonical)
	}
	sort.Strings(canonicals)

	for _, canonical := range canonicals {
		canonicalName := strings.TrimSpace(canonical)
		if canonicalName == "" {
			continue
		}
		for _, id := range links[canonical] {
			normalized := strings.ToLower(strings.TrimSpace(id))
			if normalized != "" && candidates[normalized] {
				return canonicalName
			}
		}
	}
	return ""
}

// MatchAllowedWithLinks checks whether sender matches allowed directly via
// MatchAllowed or through identity_links canonicalization.
func MatchAllowedWithLinks(sender bus.SenderInfo, allowed string, links map[string][]string) bool {
	if MatchAllowed(sender, allowed) {
		return true
	}
	allowed = strings.TrimSpace(allowed)
	if len(links) == 0 || allowed == "" {
		return false
	}

	platform := strings.TrimSpace(sender.Platform)
	rawID := strings.TrimSpace(sender.PlatformID)
	if rawID == "" && sender.CanonicalID != "" {
		if p, id, ok := ParseCanonicalID(sender.CanonicalID); ok {
			if platform == "" {
				platform = p
			}
			rawID = id
		} else {
			rawID = strings.TrimSpace(sender.CanonicalID)
		}
	}
	if rawID == "" {
		return false
	}

	senderLinked := ResolveLinkedID(platform, rawID, links)
	if senderLinked == "" {
		return false
	}
	if strings.EqualFold(senderLinked, allowed) {
		return true
	}
	allowedLinked := ResolveLinkedID("", allowed, links)
	return allowedLinked != "" && strings.EqualFold(senderLinked, allowedLinked)
}

// isNumeric returns true if s consists entirely of digits, allowing for an optional leading minus sign
// (required for Telegram group/channel IDs like -1001234567890).
func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	start := 0
	if s[0] == '-' && len(s) > 1 {
		start = 1
	}
	for i := start; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
