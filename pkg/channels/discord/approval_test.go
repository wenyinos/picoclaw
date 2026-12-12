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

func TestSendApprovalSendsButtons(t *testing.T) {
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
	}
	ch.SetRunning(true)

	id, err := ch.SendApproval(context.Background(), "chat-1", "user-1", "ap_1", "exec")
	if err != nil {
		t.Fatalf("SendApproval: %v", err)
	}
	if id != "msg-approval" {
		t.Fatalf("message id = %q", id)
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
	if requester, ok := ch.approvalRequesters.Load("ap_1"); !ok || requester != "user-1" {
		t.Fatalf("requester = %v/%v", requester, ok)
	}
}

func TestApprovalInteractionOnlyRequester(t *testing.T) {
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
	ch.approvalRequesters.Store("ap_1", "user-1")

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
	if _, ok := ch.approvalRequesters.Load("ap_1"); !ok {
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
	if _, ok := ch.approvalRequesters.Load("ap_1"); ok {
		t.Fatal("approval requester was not cleared")
	}
}
