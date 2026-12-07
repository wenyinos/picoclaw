// PicoClaw - Ultra-lightweight personal AI agent

package agent

import (
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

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
