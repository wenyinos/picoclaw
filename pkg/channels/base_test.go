package channels

import (
	"context"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/grouphistory"
)

func TestBaseChannelIsAllowed(t *testing.T) {
	tests := []struct {
		name      string
		allowList []string
		senderID  string
		want      bool
	}{
		{
			name:      "empty allowlist allows all",
			allowList: nil,
			senderID:  "anyone",
			want:      true,
		},
		{
			name:      "compound sender matches numeric allowlist",
			allowList: []string{"123456"},
			senderID:  "123456|alice",
			want:      true,
		},
		{
			name:      "compound sender matches username allowlist",
			allowList: []string{"@alice"},
			senderID:  "123456|alice",
			want:      true,
		},
		{
			name:      "numeric sender matches legacy compound allowlist",
			allowList: []string{"123456|alice"},
			senderID:  "123456",
			want:      true,
		},
		{
			name:      "non matching sender is denied",
			allowList: []string{"123456"},
			senderID:  "654321|bob",
			want:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ch := NewBaseChannel("test", nil, nil, tt.allowList)
			if got := ch.IsAllowed(tt.senderID); got != tt.want {
				t.Fatalf("IsAllowed(%q) = %v, want %v", tt.senderID, got, tt.want)
			}
		})
	}
}

func TestShouldRespondInGroup(t *testing.T) {
	tests := []struct {
		name        string
		gt          config.GroupTriggerConfig
		isMentioned bool
		content     string
		wantRespond bool
		wantContent string
	}{
		{
			name:        "no config - permissive default",
			gt:          config.GroupTriggerConfig{},
			isMentioned: false,
			content:     "hello world",
			wantRespond: true,
			wantContent: "hello world",
		},
		{
			name:        "no config - mentioned",
			gt:          config.GroupTriggerConfig{},
			isMentioned: true,
			content:     "hello world",
			wantRespond: true,
			wantContent: "hello world",
		},
		{
			name:        "mention_only - not mentioned",
			gt:          config.GroupTriggerConfig{MentionOnly: true},
			isMentioned: false,
			content:     "hello world",
			wantRespond: false,
			wantContent: "hello world",
		},
		{
			name:        "mention_only - mentioned",
			gt:          config.GroupTriggerConfig{MentionOnly: true},
			isMentioned: true,
			content:     "hello world",
			wantRespond: true,
			wantContent: "hello world",
		},
		{
			name:        "prefix match",
			gt:          config.GroupTriggerConfig{Prefixes: []string{"/ask"}},
			isMentioned: false,
			content:     "/ask hello",
			wantRespond: true,
			wantContent: "hello",
		},
		{
			name:        "prefix no match - not mentioned",
			gt:          config.GroupTriggerConfig{Prefixes: []string{"/ask"}},
			isMentioned: false,
			content:     "hello world",
			wantRespond: false,
			wantContent: "hello world",
		},
		{
			name:        "prefix no match - but mentioned",
			gt:          config.GroupTriggerConfig{Prefixes: []string{"/ask"}},
			isMentioned: true,
			content:     "hello world",
			wantRespond: true,
			wantContent: "hello world",
		},
		{
			name:        "multiple prefixes - second matches",
			gt:          config.GroupTriggerConfig{Prefixes: []string{"/ask", "/bot"}},
			isMentioned: false,
			content:     "/bot help me",
			wantRespond: true,
			wantContent: "help me",
		},
		{
			name:        "mention_only with prefixes - mentioned overrides",
			gt:          config.GroupTriggerConfig{MentionOnly: true, Prefixes: []string{"/ask"}},
			isMentioned: true,
			content:     "hello",
			wantRespond: true,
			wantContent: "hello",
		},
		{
			name:        "mention_only with prefixes - not mentioned, no prefix",
			gt:          config.GroupTriggerConfig{MentionOnly: true, Prefixes: []string{"/ask"}},
			isMentioned: false,
			content:     "hello",
			wantRespond: false,
			wantContent: "hello",
		},
		{
			name:        "empty prefix in list is skipped",
			gt:          config.GroupTriggerConfig{Prefixes: []string{"", "/ask"}},
			isMentioned: false,
			content:     "/ask test",
			wantRespond: true,
			wantContent: "test",
		},
		{
			name:        "prefix strips leading whitespace after prefix",
			gt:          config.GroupTriggerConfig{Prefixes: []string{"/ask "}},
			isMentioned: false,
			content:     "/ask hello",
			wantRespond: true,
			wantContent: "hello",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ch := NewBaseChannel("test", nil, nil, nil, WithGroupTrigger(tt.gt))
			gotRespond, gotContent := ch.ShouldRespondInGroup(tt.isMentioned, tt.content)
			if gotRespond != tt.wantRespond {
				t.Errorf("ShouldRespondInGroup() respond = %v, want %v", gotRespond, tt.wantRespond)
			}
			if gotContent != tt.wantContent {
				t.Errorf("ShouldRespondInGroup() content = %q, want %q", gotContent, tt.wantContent)
			}
		})
	}
}

func TestIsAllowedSender(t *testing.T) {
	tests := []struct {
		name      string
		allowList []string
		sender    bus.SenderInfo
		want      bool
	}{
		{
			name:      "empty allowlist allows all",
			allowList: nil,
			sender:    bus.SenderInfo{PlatformID: "anyone"},
			want:      true,
		},
		{
			name:      "numeric ID matches PlatformID",
			allowList: []string{"123456"},
			sender: bus.SenderInfo{
				Platform:    "telegram",
				PlatformID:  "123456",
				CanonicalID: "telegram:123456",
			},
			want: true,
		},
		{
			name:      "canonical format matches",
			allowList: []string{"telegram:123456"},
			sender: bus.SenderInfo{
				Platform:    "telegram",
				PlatformID:  "123456",
				CanonicalID: "telegram:123456",
			},
			want: true,
		},
		{
			name:      "canonical format wrong platform",
			allowList: []string{"discord:123456"},
			sender: bus.SenderInfo{
				Platform:    "telegram",
				PlatformID:  "123456",
				CanonicalID: "telegram:123456",
			},
			want: false,
		},
		{
			name:      "@username matches",
			allowList: []string{"@alice"},
			sender: bus.SenderInfo{
				Platform:    "telegram",
				PlatformID:  "123456",
				CanonicalID: "telegram:123456",
				Username:    "alice",
			},
			want: true,
		},
		{
			name:      "compound id|username matches by ID",
			allowList: []string{"123456|alice"},
			sender: bus.SenderInfo{
				Platform:    "telegram",
				PlatformID:  "123456",
				CanonicalID: "telegram:123456",
				Username:    "alice",
			},
			want: true,
		},
		{
			name:      "non matching sender denied",
			allowList: []string{"654321"},
			sender: bus.SenderInfo{
				Platform:    "telegram",
				PlatformID:  "123456",
				CanonicalID: "telegram:123456",
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ch := NewBaseChannel("test", nil, nil, tt.allowList)
			if got := ch.IsAllowedSender(tt.sender); got != tt.want {
				t.Fatalf("IsAllowedSender(%+v) = %v, want %v", tt.sender, got, tt.want)
			}
		})
	}
}

func TestHandleInboundContext_PublishesNormalizedContext(t *testing.T) {
	tests := []struct {
		name       string
		inbound    bus.InboundContext
		wantChat   string
		wantSender string
	}{
		{
			name: "direct uses sender as peer",
			inbound: bus.InboundContext{
				Channel:   "test",
				ChatID:    "chat-1",
				ChatType:  "direct",
				SenderID:  "user-1",
				MessageID: "msg-1",
			},
			wantChat:   "chat-1",
			wantSender: "user-1",
		},
		{
			name: "group uses chat as peer",
			inbound: bus.InboundContext{
				Channel:   "test",
				ChatID:    "group-1",
				ChatType:  "group",
				SenderID:  "user-2",
				MessageID: "msg-2",
			},
			wantChat:   "group-1",
			wantSender: "user-2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgBus := bus.NewMessageBus()
			defer msgBus.Close()

			ch := NewBaseChannel("test", nil, msgBus, nil)
			ch.HandleInboundContext(context.Background(), tt.inbound.ChatID, "hello", nil, tt.inbound)

			msg := <-msgBus.InboundChan()
			if msg.ChatID != tt.wantChat {
				t.Fatalf("ChatID = %q, want %q", msg.ChatID, tt.wantChat)
			}
			if msg.SenderID != tt.wantSender {
				t.Fatalf("SenderID = %q, want %q", msg.SenderID, tt.wantSender)
			}
			if msg.Context.ChatType != tt.inbound.ChatType {
				t.Fatalf("ChatType = %q, want %q", msg.Context.ChatType, tt.inbound.ChatType)
			}
		})
	}
}

func TestBaseChannelAuthorizeDM(t *testing.T) {
	home := t.TempDir()
	store := NewPairingStore(home)
	sender := bus.SenderInfo{
		Platform:    "telegram",
		PlatformID:  "999",
		CanonicalID: "telegram:999",
	}

	t.Run("pairing denies empty allowlist and sends localized prompt", func(t *testing.T) {
		ch := NewBaseChannel("tg_main", nil, nil, nil, WithBotLanguage("zh"))
		ch.SetPairingConfig("tg_main", config.DMPolicyPairing, store)

		var replied string
		allowed := ch.AuthorizeDM(context.Background(), sender, func(_ context.Context, text string) error {
			replied = text
			return nil
		})
		if allowed {
			t.Fatal("expected unpaired DM to be denied")
		}
		if !strings.Contains(replied, "配对码：") || !strings.Contains(replied, "tg_main") {
			t.Fatalf("unexpected pairing prompt: %q", replied)
		}
	})

	t.Run("allowlist denies silently", func(t *testing.T) {
		ch := NewBaseChannel("tg_strict", nil, nil, nil)
		ch.SetPairingConfig("tg_strict", config.DMPolicyAllowlist, store)

		called := false
		allowed := ch.AuthorizeDM(context.Background(), sender, func(_ context.Context, _ string) error {
			called = true
			return nil
		})
		if allowed || called {
			t.Fatalf("expected silent deny, got allowed=%v called=%v", allowed, called)
		}
	})

	t.Run("open allows empty allowlist", func(t *testing.T) {
		ch := NewBaseChannel("tg_open", nil, nil, nil)
		ch.SetPairingConfig("tg_open", config.DMPolicyOpen, store)

		if !ch.AuthorizeDM(context.Background(), sender, nil) {
			t.Fatal("expected open policy to allow DM")
		}
	})
}

func TestBaseChannel_HandleMessageWithContext_DMAllowList(t *testing.T) {
	home := t.TempDir()
	store := NewPairingStore(home)
	msgBus := bus.NewMessageBus()
	ch := NewBaseChannel("telegram", nil, msgBus, nil, WithDMAllowList([]string{"200"}))
	ch.SetPairingConfig("telegram", config.DMPolicyPairing, store)

	allowedSender := bus.SenderInfo{
		Platform:    "telegram",
		PlatformID:  "200",
		CanonicalID: "telegram:200",
	}
	if err := ch.HandleMessageWithContext(
		context.Background(),
		"200",
		"hello",
		nil,
		bus.InboundContext{ChatID: "200", ChatType: "direct", SenderID: "200"},
		allowedSender,
	); err != nil {
		t.Fatalf("HandleMessageWithContext(allowed) error = %v", err)
	}
	select {
	case msg := <-msgBus.InboundChan():
		if msg.SenderID != "200" {
			t.Fatalf("SenderID = %q, want %q", msg.SenderID, "200")
		}
		if msg.Sender.CanonicalID != "telegram:200" {
			t.Fatalf("Sender.CanonicalID = %q, want %q", msg.Sender.CanonicalID, "telegram:200")
		}
	default:
		t.Fatal("expected DM from dm_allow_from sender to be published")
	}

	deniedSender := bus.SenderInfo{
		Platform:    "telegram",
		PlatformID:  "999",
		CanonicalID: "telegram:999",
	}
	if err := ch.HandleMessageWithContext(
		context.Background(),
		"999",
		"blocked",
		nil,
		bus.InboundContext{ChatID: "999", ChatType: "direct", SenderID: "999"},
		deniedSender,
	); err != nil {
		t.Fatalf("HandleMessageWithContext(denied) error = %v", err)
	}
	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("unexpected DM published for unauthorized sender: %+v", msg)
	default:
	}
}

type capTestChannel struct {
	*BaseChannel
	caps        CapabilitySet
	typingCount int
	reactCount  int
	phCount     int
}

func (c *capTestChannel) Start(context.Context) error { return nil }
func (c *capTestChannel) Stop(context.Context) error  { return nil }
func (c *capTestChannel) Send(context.Context, bus.OutboundMessage) ([]string, error) {
	return nil, nil
}
func (c *capTestChannel) Capabilities() CapabilitySet { return c.caps }
func (c *capTestChannel) StartTyping(context.Context, string) (func(), error) {
	c.typingCount++
	return func() {}, nil
}

func (c *capTestChannel) ReactToMessage(context.Context, string, string) (func(), error) {
	c.reactCount++
	return func() {}, nil
}

func (c *capTestChannel) SendPlaceholder(context.Context, string) (string, error) {
	c.phCount++
	return "ph-1", nil
}

type noopPlaceholderRecorder struct{}

func (noopPlaceholderRecorder) RecordPlaceholder(string, string, string)  {}
func (noopPlaceholderRecorder) RecordTypingStop(string, string, func())   {}
func (noopPlaceholderRecorder) RecordReactionUndo(string, string, func()) {}

func TestBaseChannelPublishDirectInbound(t *testing.T) {
	nilBusCh := NewBaseChannel("custom_bot", nil, nil, nil)
	if err := nilBusCh.PublishDirectInbound(context.Background(), bus.InboundMessage{
		Context: bus.InboundContext{Channel: "custom_bot", ChatID: "g1", ChatType: "group"},
		Content: "direct",
	}); err != nil {
		t.Fatalf("PublishDirectInbound with nil bus returned error: %v", err)
	}

	store, err := grouphistory.Open(grouphistory.Options{Root: t.TempDir()})
	if err != nil {
		t.Fatalf("open grouphistory: %v", err)
	}
	defer func() { _ = store.Close() }()
	grouphistory.SetDefault(store)
	t.Cleanup(func() { grouphistory.SetDefault(nil) })

	msgBus := bus.NewMessageBus()
	defer msgBus.Close()
	bc := NewBaseChannel("custom_bot", nil, msgBus, nil)
	owner := &capTestChannel{
		BaseChannel: bc,
		caps:        CapabilitySet{CapabilityGroupHistory: true},
	}
	bc.SetOwner(owner)
	bc.SetPlaceholderRecorder(noopPlaceholderRecorder{})

	if err := bc.PublishDirectInbound(context.Background(), bus.InboundMessage{
		Context: bus.InboundContext{
			Channel:   "custom_bot",
			ChatID:    "g1",
			ChatType:  "group",
			SenderID:  "u1",
			MessageID: "m-direct",
		},
		Content: "/approval ap_1 approve",
	}); err != nil {
		t.Fatalf("PublishDirectInbound: %v", err)
	}

	msg := <-msgBus.InboundChan()
	if msg.ChatID != "g1" || msg.SenderID != "u1" || msg.Content != "/approval ap_1 approve" {
		t.Fatalf("unexpected direct message: %+v", msg)
	}
	if owner.typingCount != 0 || owner.reactCount != 0 || owner.phCount != 0 {
		t.Fatalf("direct inbound must not trigger indicators: typing=%d react=%d ph=%d",
			owner.typingCount, owner.reactCount, owner.phCount)
	}
	res, err := store.Query("custom_bot", "", "g1", grouphistory.Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("query grouphistory: %v", err)
	}
	if len(res.Messages) != 0 {
		t.Fatalf("direct inbound must not write group history, got %+v", res.Messages)
	}
}

func TestBaseChannelCaptureGroupHistoryAndCapabilityGate(t *testing.T) {
	store, err := grouphistory.Open(grouphistory.Options{Root: t.TempDir()})
	if err != nil {
		t.Fatalf("open grouphistory: %v", err)
	}
	defer func() { _ = store.Close() }()
	grouphistory.SetDefault(store)
	t.Cleanup(func() { grouphistory.SetDefault(nil) })

	msgBus := bus.NewMessageBus()
	defer msgBus.Close()

	// Enabled via CapabilityProvider even for custom instance name.
	enabledBC := NewBaseChannel("dt_team_bot", nil, msgBus, nil)
	enabledOwner := &capTestChannel{
		BaseChannel: enabledBC,
		caps:        CapabilitySet{CapabilityGroupHistory: true},
	}
	enabledBC.SetOwner(enabledOwner)
	enabledBC.SetPlaceholderRecorder(noopPlaceholderRecorder{})

	enabledBC.CaptureGroupHistory("group-1", "passive note", nil, bus.InboundContext{
		ChatID:    "group-1",
		ChatType:  "group",
		SenderID:  "u1",
		MessageID: "m-cap-1",
	})
	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("CaptureGroupHistory must not publish to bus: %+v", msg)
	default:
	}
	if enabledOwner.typingCount != 0 || enabledOwner.reactCount != 0 || enabledOwner.phCount != 0 {
		t.Fatal("CaptureGroupHistory must not trigger typing/reaction/placeholder")
	}

	res, err := store.Query("dt_team_bot", "", "group-1", grouphistory.Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("query dt_team_bot: %v", err)
	}
	if len(res.Messages) != 1 || res.Messages[0].Text != "passive note" {
		t.Fatalf("dt_team_bot messages = %+v", res.Messages)
	}

	// Disabled explicitly via CapabilityProvider even when name is in static allowlist.
	disabledBC := NewBaseChannel("telegram", nil, msgBus, nil)
	disabledOwner := &capTestChannel{
		BaseChannel: disabledBC,
		caps:        CapabilitySet{CapabilityGroupHistory: false},
	}
	disabledBC.SetOwner(disabledOwner)
	disabledBC.CaptureGroupHistory("group-2", "should skip", nil, bus.InboundContext{
		ChatID:    "group-2",
		ChatType:  "group",
		SenderID:  "u2",
		MessageID: "m-cap-2",
	})
	if err := disabledBC.HandleMessageWithContext(
		context.Background(),
		"group-2",
		"still skip archive",
		nil,
		bus.InboundContext{ChatID: "group-2", ChatType: "group", SenderID: "u2", MessageID: "m-cap-3"},
	); err != nil {
		t.Fatalf("HandleMessageWithContext: %v", err)
	}
	skipped, err := store.Query("telegram", "", "group-2", grouphistory.Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("query telegram: %v", err)
	}
	if len(skipped.Messages) != 0 {
		t.Fatalf("expected CapabilityGroupHistory=false to block capture, got %+v", skipped.Messages)
	}
}

func TestBaseChannelWithIdentityLinks(t *testing.T) {
	msgBus := bus.NewMessageBus()
	defer msgBus.Close()

	links := map[string][]string{
		"alice": {"telegram:123", "discord:456"},
	}
	bc := NewBaseChannel(
		"discord",
		nil,
		msgBus,
		[]string{"alice"},
		WithIdentityLinks(links),
	)
	bc.SetPairingConfig("discord", config.DMPolicyAllowlist, nil)

	dcAlice := bus.SenderInfo{Platform: "discord", PlatformID: "456", CanonicalID: "discord:456"}
	dcOther := bus.SenderInfo{Platform: "discord", PlatformID: "999", CanonicalID: "discord:999"}

	if !bc.IsAllowedSender(dcAlice) {
		t.Fatal("expected linked sender to pass IsAllowedSender")
	}
	if bc.IsAllowedSender(dcOther) {
		t.Fatal("expected unlinked sender to be rejected by IsAllowedSender")
	}
	if !bc.IsDMAllowed(dcAlice) {
		t.Fatal("expected linked sender to pass IsDMAllowed")
	}
	if bc.IsDMAllowed(dcOther) {
		t.Fatal("expected unlinked sender to be rejected by IsDMAllowed")
	}
}
