package agent

import (
	"context"
	"testing"

	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/routing"
)

func TestMessagesContainMedia_AndStripAttachments(t *testing.T) {
	msgs := []providers.Message{
		{
			Role:    "user",
			Content: "see attached",
			Attachments: []providers.Attachment{
				{Type: "image", ContentType: "image/png", Filename: "pic.png"},
				{Type: "file", ContentType: "application/pdf", Filename: "doc.pdf"},
			},
		},
	}

	if !messagesContainMedia(msgs) {
		t.Fatal("expected image attachment to be detected by messagesContainMedia")
	}
	if !messagesContainCurrentTurnMediaTurn(msgs) {
		t.Fatal("expected image attachment to be detected by messagesContainCurrentTurnMediaTurn")
	}

	stripped := stripMessageMedia(msgs)
	if len(stripped[0].Attachments) != 1 || stripped[0].Attachments[0].Filename != "doc.pdf" {
		t.Fatalf("expected non-media attachment preserved, got %+v", stripped[0].Attachments)
	}

	if !messagesContainMedia([]providers.Message{{Role: "user", Content: "check media://item1"}}) {
		t.Fatal("expected media:// reference to be detected")
	}
	if !messagesContainMedia([]providers.Message{{Role: "user", Content: "[image:/tmp/test.jpg]"}}) {
		t.Fatal("expected [image:...] tag to be detected")
	}
}

func TestPipeline_SetupTurn_UsesStructuredMediaAndRealHistoryDepth(t *testing.T) {
	al, agent, cleanup := newTurnCoordTestLoop(t, &simpleConvProvider{})
	defer cleanup()

	agent.Model = "primary-model"
	agent.Candidates = []providers.FallbackCandidate{
		{Provider: "openai", Model: "gpt-5.4", IdentityKey: "model_name:primary", DisplayName: "primary-model"},
	}
	agent.LightCandidates = []providers.FallbackCandidate{
		{Provider: "openai", Model: "gpt-5.4-mini", IdentityKey: "model_name:light-model", DisplayName: "light-model"},
	}
	agent.Router = routing.New(routing.RouterConfig{LightModel: "light-model", Threshold: 0.35})

	pipeline := NewPipeline(al)
	opts := makeTestProcessOpts("test-media-session")
	opts.Dispatch.UserMessage = ""
	opts.Dispatch.Media = []string{"media://pure-image-1"}
	ts := newTurnState(agent, opts, turnEventScope{
		turnID:  "turn-media-1",
		context: newTurnContext(nil, nil, nil),
	})

	exec, err := pipeline.SetupTurn(context.Background(), ts)
	if err != nil {
		t.Fatalf("SetupTurn failed: %v", err)
	}
	if exec.usedLight {
		t.Fatal("expected pure image turn to bypass light model")
	}
	if exec.llmModelName != "primary-model" {
		t.Fatalf("exec.llmModelName = %q, want %q", exec.llmModelName, "primary-model")
	}
}

func TestSelectCandidatesForInput_MediaAttachmentBypassesLight(t *testing.T) {
	al, agent, cleanup := newTurnCoordTestLoop(t, &simpleConvProvider{})
	defer cleanup()

	agent.Model = "primary-model"
	agent.Candidates = []providers.FallbackCandidate{
		{Provider: "openai", Model: "gpt-5.4", IdentityKey: "model_name:primary", DisplayName: "primary-model"},
	}
	agent.LightCandidates = []providers.FallbackCandidate{
		{Provider: "openai", Model: "gpt-5.4-mini", IdentityKey: "model_name:light-model", DisplayName: "light-model"},
	}
	agent.Router = routing.New(routing.RouterConfig{LightModel: "light-model", Threshold: 0.35})

	_, _, usedLight := al.selectCandidatesForInput(agent, routing.MessageInput{
		Text:        "",
		Attachments: []providers.Attachment{{Type: "image", ContentType: "image/jpeg"}},
	}, nil)
	if usedLight {
		t.Fatal("expected image attachment to bypass light model")
	}
}
