// PicoClaw - Ultra-lightweight personal AI agent

package agent

import (
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

// resolveActorID returns the canonical actor identifier for memory operations.
// When identity links match channel+senderID, the linked canonical name is
// returned; otherwise it falls back to "platform:id" (or raw senderID).
func resolveActorID(channel, senderID string, links map[string][]string) string {
	senderID = strings.TrimSpace(senderID)
	if senderID == "" {
		return ""
	}
	if linked := identity.ResolveLinkedID(channel, senderID, links); linked != "" {
		return strings.ToLower(linked)
	}
	if canonical := identity.BuildCanonicalID(channel, senderID); canonical != "" {
		return canonical
	}
	return senderID
}

// resolveDomainRoute picks the memory domain for one inbound request from the
// owner-configured routes. Precedence: exact channel+chat_id, then a
// channel-wide route, then the isolated legacy_unassigned partition. The
// model never supplies a domain: routing is host configuration only.
func resolveDomainRoute(routes []config.DomainRoute, channel, chatID string) string {
	channel = strings.TrimSpace(channel)
	chatID = strings.TrimSpace(chatID)
	if channel == "" {
		return memstore.DomainLegacyUnassigned
	}
	channelWide := ""
	for _, route := range routes {
		if !strings.EqualFold(strings.TrimSpace(route.Channel), channel) {
			continue
		}
		domain := strings.TrimSpace(route.DomainID)
		if domain == "" {
			continue
		}
		routeChat := strings.TrimSpace(route.ChatID)
		switch {
		case routeChat == "":
			if channelWide == "" {
				channelWide = domain
			}
		case chatID != "" && routeChat == chatID:
			// Exact match wins immediately.
			return domain
		}
	}
	if channelWide != "" {
		return channelWide
	}
	return memstore.DomainLegacyUnassigned
}
