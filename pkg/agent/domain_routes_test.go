package agent

import (
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

func TestResolveDomainRoute(t *testing.T) {
	routes := []config.DomainRoute{
		{Channel: "telegram", DomainID: "dom_friends"},
		{Channel: "telegram", ChatID: "42", DomainID: "dom_lover"},
		{Channel: "qq", ChatID: "99", DomainID: "dom_work"},
		{Channel: "discord", DomainID: ""}, // ignored: empty domain
	}
	cases := []struct {
		name    string
		channel string
		chatID  string
		want    string
	}{
		{"exact beats channel-wide", "telegram", "42", "dom_lover"},
		{"channel-wide fallback", "telegram", "7", "dom_friends"},
		{"channel case-insensitive", "Telegram", "7", "dom_friends"},
		{"exact on other channel", "qq", "99", "dom_work"},
		{"unrouted channel", "slack", "1", memstore.DomainLegacyUnassigned},
		{"empty channel", "", "42", memstore.DomainLegacyUnassigned},
		{"empty-domain route ignored", "discord", "1", memstore.DomainLegacyUnassigned},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveDomainRoute(routes, tc.channel, tc.chatID); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestResolveDomainRoute_NoRoutes(t *testing.T) {
	if got := resolveDomainRoute(nil, "telegram", "1"); got != memstore.DomainLegacyUnassigned {
		t.Fatalf("got %q want legacy", got)
	}
}

func TestResolveActorID(t *testing.T) {
	links := map[string][]string{
		"Alice": {"telegram:123", "discord:456"},
	}
	if got := resolveActorID("telegram", "123", links); got != "alice" {
		t.Fatalf("linked actor = %q, want alice", got)
	}
	if got := resolveActorID("discord", "456", links); got != "alice" {
		t.Fatalf("cross-platform linked actor = %q, want alice", got)
	}
	if got := resolveActorID("telegram", "999", links); got != "telegram:999" {
		t.Fatalf("unlinked actor = %q, want telegram:999", got)
	}
	if got := resolveActorID("telegram", "   ", links); got != "" {
		t.Fatalf("empty sender actor = %q, want empty", got)
	}
}
