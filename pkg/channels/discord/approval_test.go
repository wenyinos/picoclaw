package discord

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
)

func approvalTestSession(t *testing.T) *discordgo.Session {
	t.Helper()
	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New: %v", err)
	}
	return session
}

func TestSendApprovalSendsButtonsAndSummary(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg-approval","channel_id":"chat-1"}`)
	}))
	defer server.Close()

	orig := discordgo.EndpointChannels
	discordgo.EndpointChannels = server.URL + "/channels/"
	defer func() { discordgo.EndpointChannels = orig }()

	session := approvalTestSession(t)
	session.Client = server.Client()
	msgBus := bus.NewMessageBus()
	ch := &DiscordChannel{
		BaseChannel: channels.NewBaseChannel("discord", nil, msgBus, nil),
		session:     session,
		typingStop:  make(map[string]chan struct{}),
	}
	ch.SetOwner(ch)
	ch.SetRunning(true)

	id, err := ch.SendApproval(context.Background(), "chat-1", "user-1", "ap_1", "exec", "ls -la /tmp")
	if err != nil {
		t.Fatalf("SendApproval: %v", err)
	}
	if id != "msg-approval" {
		t.Fatalf("message id = %q", id)
	}
	content, _ := body["content"].(string)
	if !strings.Contains(content, "**exec**") || !strings.Contains(content, "ls -la /tmp") {
		t.Fatalf("content = %q, want tool and summary", content)
	}
	components, _ := body["components"].([]any)
	if len(components) != 1 {
		t.Fatalf("components = %#v", body["components"])
	}
	raw, _ := json.Marshal(body)
	if !strings.Contains(string(raw), `"custom_id":"approval:ap_1:approve"`) ||
		!strings.Contains(string(raw), `"custom_id":"approval:ap_1:reject"`) {
		t.Fatalf("missing approval custom ids: %s", raw)
	}
	if !ch.approvals.Match("ap_1", "user-1") {
		t.Fatal("expected requester to be stored")
	}
}

func TestFormatApprovalContent_EmptyAndLongSummary(t *testing.T) {
	empty := formatApprovalContent("exec", "   ")
	wantEmpty := "Approval required for tool **exec**.\n" +
		"Only the requester can decide. This prompt expires automatically."
	if empty != wantEmpty {
		t.Fatalf("empty summary content = %q, want %q", empty, wantEmpty)
	}

	long := formatApprovalContent("exec", strings.Repeat("中", discordMaxMessageRunes+500))
	if got := len([]rune(long)); got > discordMaxMessageRunes {
		t.Fatalf("content rune len = %d, want <= %d", got, discordMaxMessageRunes)
	}
	if !strings.Contains(long, "Approval required for tool **exec**.") ||
		!strings.Contains(long, "Only the requester can decide. This prompt expires automatically.") ||
		!strings.Contains(long, "…") {
		t.Fatalf("truncated content missing header/footer/ellipsis: %q", long)
	}
}

func TestApprovalClearAndStopCleanup(t *testing.T) {
	ch := &DiscordChannel{
		BaseChannel: channels.NewBaseChannel("discord", nil, bus.NewMessageBus(), nil),
		session:     approvalTestSession(t),
		typingStop:  make(map[string]chan struct{}),
	}
	ch.approvals.Store("ap_clear", "user-1", 0)
	ch.ClearApproval("ap_clear")
	if ch.approvals.Match("ap_clear", "user-1") {
		t.Fatal("ClearApproval must delete entry")
	}

	ch.approvals.Store("ap_stop", "user-1", 0)
	_ = ch.Stop(context.Background())
	if ch.approvals.Match("ap_stop", "user-1") {
		t.Fatal("Stop must clear all approval entries")
	}
}

func TestApprovalInteractionOnlyRequesterAndSingleConsume(t *testing.T) {
	callbackCalled := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callbackCalled = true
		_, _ = io.WriteString(w, `{}`)
	}))
	defer server.Close()

	orig := discordgo.EndpointInteractionResponse
	discordgo.EndpointInteractionResponse = func(string, string) string {
		return server.URL + "/callback"
	}
	defer func() { discordgo.EndpointInteractionResponse = orig }()

	msgBus := bus.NewMessageBus()
	ch := &DiscordChannel{
		BaseChannel: channels.NewBaseChannel("discord", nil, msgBus, nil),
		session:     approvalTestSession(t),
		bus:         msgBus,
	}
	ch.session.Client = server.Client()
	ch.approvals.Store("ap_1", "user-1", 0)

	interaction := func(userID string) *discordgo.InteractionCreate {
		return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID:        "interaction-1",
			Token:     "token-1",
			Type:      discordgo.InteractionMessageComponent,
			ChannelID: "chat-1",
			GuildID:   "guild-1",
			Member:    &discordgo.Member{User: &discordgo.User{ID: userID}},
			Data:      discordgo.MessageComponentInteractionData{CustomID: "approval:ap_1:approve"},
		}}
	}

	ch.handleApprovalInteraction(ch.session, interaction("intruder"))
	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("non-requester interaction was forwarded: %+v", msg)
	case <-time.After(50 * time.Millisecond):
	}
	if !ch.approvals.Match("ap_1", "user-1") {
		t.Fatal("non-requester click must not consume the approval")
	}

	ch.handleApprovalInteraction(ch.session, interaction("user-1"))
	select {
	case msg := <-msgBus.InboundChan():
		if msg.Content != "/approval ap_1 approve" || msg.SenderID != "user-1" {
			t.Fatalf("inbound = %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("requester click was not forwarded")
	}
	if !callbackCalled {
		t.Fatal("interaction response was not sent")
	}
	if ch.approvals.Match("ap_1", "user-1") {
		t.Fatal("approval requester was not cleared")
	}

	// Double-click by requester must not forward a second decision.
	ch.handleApprovalInteraction(ch.session, interaction("user-1"))
	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("duplicate requester interaction was forwarded: %+v", msg)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestApprovalTTLExpiration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	}))
	defer server.Close()

	orig := discordgo.EndpointInteractionResponse
	discordgo.EndpointInteractionResponse = func(string, string) string {
		return server.URL + "/callback"
	}
	defer func() { discordgo.EndpointInteractionResponse = orig }()

	msgBus := bus.NewMessageBus()
	ch := &DiscordChannel{
		BaseChannel: channels.NewBaseChannel("discord", nil, msgBus, nil),
		session:     approvalTestSession(t),
		bus:         msgBus,
	}
	ch.session.Client = server.Client()
	ch.approvals.Store("ap_ttl", "user-1", 20*time.Millisecond)
	time.Sleep(40 * time.Millisecond)

	if ch.approvals.Match("ap_ttl", "user-1") {
		t.Fatal("expected approval entry to expire")
	}

	ch.handleApprovalInteraction(ch.session, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID:        "interaction-ttl",
		Token:     "token-ttl",
		Type:      discordgo.InteractionMessageComponent,
		ChannelID: "chat-1",
		GuildID:   "guild-1",
		Member:    &discordgo.Member{User: &discordgo.User{ID: "user-1"}},
		Data:      discordgo.MessageComponentInteractionData{CustomID: "approval:ap_ttl:approve"},
	}})
	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("expired approval interaction was forwarded: %+v", msg)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestApprovalInteractionDMReadOnlyAuth(t *testing.T) {
	channelMsgSent := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/channels/") {
			channelMsgSent = true
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer server.Close()

	origCallback := discordgo.EndpointInteractionResponse
	discordgo.EndpointInteractionResponse = func(string, string) string {
		return server.URL + "/callback"
	}
	defer func() { discordgo.EndpointInteractionResponse = origCallback }()

	origChannels := discordgo.EndpointChannels
	discordgo.EndpointChannels = server.URL + "/channels/"
	defer func() { discordgo.EndpointChannels = origChannels }()

	msgBus := bus.NewMessageBus()
	allowList := []string{"allowed-dm"}
	ch := &DiscordChannel{
		BaseChannel: channels.NewBaseChannel("discord", nil, msgBus, allowList),
		session:     approvalTestSession(t),
		bus:         msgBus,
	}
	ch.session.Client = server.Client()
	ch.approvals.Store("ap_dm_deny", "denied-dm", 0)
	ch.approvals.Store("ap_dm_ok", "allowed-dm", 0)

	dmInteraction := func(approvalID, userID string) *discordgo.InteractionCreate {
		return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID:        "interaction-dm",
			Token:     "token-dm",
			Type:      discordgo.InteractionMessageComponent,
			ChannelID: "dm-1",
			User:      &discordgo.User{ID: userID},
			Data:      discordgo.MessageComponentInteractionData{CustomID: "approval:" + approvalID + ":approve"},
		}}
	}

	ch.handleApprovalInteraction(ch.session, dmInteraction("ap_dm_deny", "denied-dm"))
	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("unauthorized DM interaction was forwarded: %+v", msg)
	case <-time.After(50 * time.Millisecond):
	}
	if channelMsgSent {
		t.Fatal("DM interaction must not send channel pairing messages")
	}
	if !ch.approvals.Match("ap_dm_deny", "denied-dm") {
		t.Fatal("unauthorized DM interaction must not consume approval")
	}

	ch.handleApprovalInteraction(ch.session, dmInteraction("ap_dm_ok", "allowed-dm"))
	select {
	case msg := <-msgBus.InboundChan():
		if msg.Content != "/approval ap_dm_ok approve" || msg.Context.ChatType != "direct" {
			t.Fatalf("dm inbound = %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("authorized DM interaction was not forwarded")
	}
}
