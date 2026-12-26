package identity

import (
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
)

func TestResolveLinkedID(t *testing.T) {
	links := map[string][]string{
		"alice": {"telegram:12345", "discord:67890", "wechat_user"},
		"bob":   {"feishu:ou_abc"},
	}

	cases := []struct {
		name     string
		channel  string
		senderID string
		want     string
	}{
		{"match channel+id", "telegram", "12345", "alice"},
		{"match canonical senderID", "", "DISCORD:67890", "alice"},
		{"match raw alias", "weixin", "wechat_user", "alice"},
		{"match stripped platform prefix", "telegram", "feishu:ou_abc", "bob"},
		{"no match", "telegram", "99999", ""},
		{"empty sender", "telegram", "   ", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolveLinkedID(tc.channel, tc.senderID, links); got != tc.want {
				t.Fatalf("ResolveLinkedID(%q, %q) = %q, want %q", tc.channel, tc.senderID, got, tc.want)
			}
		})
	}
	if got := ResolveLinkedID("telegram", "12345", nil); got != "" {
		t.Fatalf("ResolveLinkedID with nil links = %q, want empty", got)
	}
}

func TestMatchAllowedWithLinks(t *testing.T) {
	links := map[string][]string{
		"alice": {"telegram:12345", "discord:67890"},
		"bob":   {"telegram:54321"},
	}

	tgAlice := bus.SenderInfo{Platform: "telegram", PlatformID: "12345", CanonicalID: "telegram:12345"}
	dcAlice := bus.SenderInfo{Platform: "discord", PlatformID: "67890", CanonicalID: "discord:67890"}
	tgStranger := bus.SenderInfo{Platform: "telegram", PlatformID: "99999", CanonicalID: "telegram:99999"}

	if !MatchAllowedWithLinks(tgAlice, "12345", links) {
		t.Fatal("direct MatchAllowed should pass")
	}
	if !MatchAllowedWithLinks(dcAlice, "alice", links) {
		t.Fatal("canonical group name should match linked sender")
	}
	if !MatchAllowedWithLinks(dcAlice, "telegram:12345", links) {
		t.Fatal("cross-platform linked sender should match allowed alias")
	}
	if MatchAllowedWithLinks(tgStranger, "alice", links) {
		t.Fatal("unlinked stranger must not match alice")
	}
	if MatchAllowedWithLinks(tgAlice, "bob", links) {
		t.Fatal("alice must not match bob")
	}
}
