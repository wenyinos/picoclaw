package qq

import (
	"context"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestNormalizeOutboundChatID(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		wantID   string
		wantKind string
		wantErr  bool
	}{
		{name: "raw group openid", raw: "6A1B2C", wantID: "6A1B2C"},
		{name: "scoped group", raw: "group:6A1B2C", wantID: "6A1B2C", wantKind: "group"},
		{name: "scoped group uppercase prefix", raw: "GROUP:6A1B2C", wantID: "6A1B2C", wantKind: "group"},
		{name: "scoped direct", raw: "direct:UserOpenID", wantID: "UserOpenID", wantKind: "direct"},
		{name: "empty", raw: "", wantErr: true},
		{name: "empty scoped group", raw: "group:", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotID, gotKind, err := normalizeOutboundChatID(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeOutboundChatID() error = %v", err)
			}
			if gotID != tt.wantID || gotKind != tt.wantKind {
				t.Fatalf("got (%q, %q), want (%q, %q)", gotID, gotKind, tt.wantID, tt.wantKind)
			}
		})
	}
}

func TestQQSendNormalizesScopedGroupID(t *testing.T) {
	api := &fakeQQAPI{}
	ch := &QQChannel{
		BaseChannel: channels.NewBaseChannel("qq", nil, bus.NewMessageBus(), nil),
		config:      &config.QQSettings{},
		api:         api,
		dedup:       make(map[string]time.Time),
		done:        make(chan struct{}),
		ctx:         context.Background(),
	}
	ch.SetRunning(true)

	_, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "group:6A1B2C",
		Context: bus.NewOutboundContext("qq", "group:6A1B2C", ""),
		Content: "hello",
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if len(api.groupTargets) != 1 || api.groupTargets[0] != "6A1B2C" {
		t.Fatalf("group targets = %v, want [6A1B2C]", api.groupTargets)
	}
	if kind := ch.getChatKind("6A1B2C"); kind != "group" {
		t.Fatalf("cached chat kind = %q, want group", kind)
	}
}

func TestQQSendUsesContextChatTypeForDirect(t *testing.T) {
	api := &fakeQQAPI{}
	ch := &QQChannel{
		BaseChannel: channels.NewBaseChannel("qq", nil, bus.NewMessageBus(), nil),
		config:      &config.QQSettings{},
		api:         api,
		dedup:       make(map[string]time.Time),
		done:        make(chan struct{}),
		ctx:         context.Background(),
	}
	ch.SetRunning(true)

	ctx := bus.NewOutboundContext("qq", "UserOpenID", "")
	ctx.ChatType = "direct"
	_, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "UserOpenID",
		Context: ctx,
		Content: "hello",
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if len(api.c2cTargets) != 1 || api.c2cTargets[0] != "UserOpenID" {
		t.Fatalf("c2c targets = %v, want [UserOpenID]", api.c2cTargets)
	}
}

func TestQQSettingsIsGroupAllowed(t *testing.T) {
	settings := &config.QQSettings{}
	if !settings.IsGroupAllowed("any-group") {
		t.Fatal("empty allowlist should allow all groups")
	}

	settings.AllowedGroups = config.FlexibleStringSlice{"6A1B2C", "group:OTHER"}
	tests := []struct {
		group string
		want  bool
	}{
		{group: "6A1B2C", want: true},
		{group: "group:6A1B2C", want: true},
		{group: "other", want: true},
		{group: "GROUP:OTHER", want: true},
		{group: "unknown", want: false},
		{group: "", want: false},
	}
	for _, tt := range tests {
		if got := settings.IsGroupAllowed(tt.group); got != tt.want {
			t.Errorf("IsGroupAllowed(%q) = %v, want %v", tt.group, got, tt.want)
		}
	}
}

func TestHandleGroupMessageDataDropsDisallowedGroup(t *testing.T) {
	messageBus := bus.NewMessageBus()
	ch := &QQChannel{
		BaseChannel: channels.NewBaseChannel("qq", nil, messageBus, nil),
		config:      &config.QQSettings{AllowedGroups: config.FlexibleStringSlice{"allowed-group"}},
		dedup:       make(map[string]time.Time),
		done:        make(chan struct{}),
		ctx:         context.Background(),
	}

	err := ch.handleGroupMessageData(&qqGroupMessageData{
		ID:          "msg-1",
		Content:     "<@bot> hello",
		GroupOpenID: "other-group",
		Author:      &qqMessageAuthor{MemberOpenID: "member-1"},
		Mentions:    []*qqMessageAuthor{{IsYou: true}},
	}, true)
	if err != nil {
		t.Fatalf("handleGroupMessageData() error = %v", err)
	}

	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("unexpected inbound message: %+v", msg)
	case <-time.After(50 * time.Millisecond):
	}
}
