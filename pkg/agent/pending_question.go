package agent

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/tools"
)

const pendingQuestionTTL = 15 * time.Minute

var questionAnswerNumberPattern = regexp.MustCompile(`^\s*(\d+)`)

type pendingQuestion struct {
	SessionKey string
	Channel    string
	ChatID     string
	Question   string
	Options    []string
	CreatedAt  time.Time
}

func (al *AgentLoop) storePendingQuestion(_ context.Context, req tools.QuestionRequest) error {
	if strings.TrimSpace(req.SessionKey) == "" ||
		strings.TrimSpace(req.Channel) == "" ||
		strings.TrimSpace(req.ChatID) == "" {
		return fmt.Errorf("question requires an active session, channel, and chat")
	}
	al.pendingQuestions.Store(req.SessionKey, pendingQuestion{
		SessionKey: req.SessionKey,
		Channel:    req.Channel,
		ChatID:     req.ChatID,
		Question:   req.Question,
		Options:    append([]string(nil), req.Options...),
		CreatedAt:  time.Now(),
	})
	return nil
}

func (al *AgentLoop) takePendingQuestion(sessionKey, channel, chatID string) (pendingQuestion, bool) {
	value, ok := al.pendingQuestions.Load(sessionKey)
	if !ok {
		return pendingQuestion{}, false
	}
	pending, ok := value.(pendingQuestion)
	if !ok {
		al.pendingQuestions.Delete(sessionKey)
		return pendingQuestion{}, false
	}
	if time.Since(pending.CreatedAt) > pendingQuestionTTL {
		al.pendingQuestions.Delete(sessionKey)
		return pendingQuestion{}, false
	}
	if pending.Channel != channel || pending.ChatID != chatID {
		return pendingQuestion{}, false
	}
	al.pendingQuestions.Delete(sessionKey)
	return pending, true
}

func (al *AgentLoop) applyPendingQuestionAnswer(msg bus.InboundMessage, sessionKey string) bus.InboundMessage {
	raw := strings.TrimSpace(msg.Content)
	if raw == "" || strings.HasPrefix(raw, "/") {
		return msg
	}
	pending, ok := al.takePendingQuestion(sessionKey, msg.Channel, msg.ChatID)
	if !ok {
		return msg
	}
	msg.Content = formatPendingQuestionAnswer(pending, raw)
	return msg
}

func formatPendingQuestionAnswer(pending pendingQuestion, raw string) string {
	var b strings.Builder
	b.WriteString("[Answer to previous question]\n")
	b.WriteString("Question: ")
	b.WriteString(pending.Question)
	b.WriteString("\n")

	if match := questionAnswerNumberPattern.FindStringSubmatch(raw); len(match) == 2 {
		if number, err := strconv.Atoi(match[1]); err == nil &&
			number >= 1 && number <= len(pending.Options) {
			fmt.Fprintf(&b, "Selected option %d: %s\n", number, pending.Options[number-1])
			if rest := strings.TrimSpace(strings.TrimLeft(raw[len(match[0]):], " \t\r\n,，.;；:：、")); rest != "" {
				b.WriteString("Additional user text: ")
				b.WriteString(rest)
				b.WriteString("\n")
			}
			b.WriteString("Continue the task using this answer.")
			return b.String()
		}
	}

	b.WriteString("User reply: ")
	b.WriteString(raw)
	b.WriteString("\nContinue the task using this answer.")
	return b.String()
}
