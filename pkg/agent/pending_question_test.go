package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/tools"
)

func TestFormatPendingQuestionAnswerNumber(t *testing.T) {
	t.Parallel()
	pending := pendingQuestion{
		Question: "Which style?",
		Options:  []string{"warm", "clean", "playful"},
	}
	got := formatPendingQuestionAnswer(pending, "2，要简洁一点")
	if !strings.Contains(got, "Selected option 2: clean") {
		t.Fatalf("answer = %q", got)
	}
	if !strings.Contains(got, "Additional user text: 要简洁一点") {
		t.Fatalf("answer = %q", got)
	}
}

func TestFormatPendingQuestionAnswerFreeText(t *testing.T) {
	t.Parallel()
	pending := pendingQuestion{
		Question: "Which style?",
		Options:  []string{"warm", "clean"},
	}
	got := formatPendingQuestionAnswer(pending, "都可以")
	if !strings.Contains(got, "User reply: 都可以") {
		t.Fatalf("answer = %q", got)
	}
}

func TestApplyPendingQuestionAnswerOnlySameChat(t *testing.T) {
	t.Parallel()
	al := &AgentLoop{}
	if err := al.storePendingQuestion(context.Background(), tools.QuestionRequest{
		SessionKey: "session-1",
		Channel:    "telegram",
		ChatID:     "chat-1",
		Question:   "Pick one",
		Options:    []string{"a", "b"},
	}); err != nil {
		t.Fatalf("storePendingQuestion: %v", err)
	}

	other := al.applyPendingQuestionAnswer(bus.InboundMessage{
		Context: bus.InboundContext{Channel: "telegram", ChatID: "other"},
		Channel: "telegram",
		ChatID:  "other",
		Content: "1",
	}, "session-1")
	if other.Content != "1" {
		t.Fatalf("other chat should not consume pending question: %q", other.Content)
	}

	matched := al.applyPendingQuestionAnswer(bus.InboundMessage{
		Context: bus.InboundContext{Channel: "telegram", ChatID: "chat-1"},
		Channel: "telegram",
		ChatID:  "chat-1",
		Content: "1",
	}, "session-1")
	if !strings.Contains(matched.Content, "Selected option 1: a") {
		t.Fatalf("matched answer = %q", matched.Content)
	}
	if _, ok := al.takePendingQuestion("session-1", "telegram", "chat-1"); ok {
		t.Fatal("pending question should be consumed")
	}
}

func TestPendingQuestionExpires(t *testing.T) {
	t.Parallel()
	al := &AgentLoop{}
	al.pendingQuestions.Store("session-1", pendingQuestion{
		SessionKey: "session-1",
		Channel:    "pico",
		ChatID:     "chat-1",
		Question:   "Pick",
		Options:    []string{"a", "b"},
		CreatedAt:  time.Now().Add(-pendingQuestionTTL - time.Minute),
	})
	if _, ok := al.takePendingQuestion("session-1", "pico", "chat-1"); ok {
		t.Fatal("expired pending question should not be returned")
	}
}
