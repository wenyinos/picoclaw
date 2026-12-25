package agent

import (
	"strings"
	"sync"

	"github.com/sipeed/picoclaw/pkg/bottext"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/commands"
)

const batchInputLimit = 10

type batchInputStore struct {
	mu         sync.Mutex
	collecting map[string]bool
	messages   map[string][]string
}

func newBatchInputStore() *batchInputStore {
	return &batchInputStore{
		collecting: make(map[string]bool),
		messages:   make(map[string][]string),
	}
}

// handleBatchInput intercepts /batch, /send and /cancel and collects plain
// private-chat text. It returns handled=true when it produced the reply; for
// /send it returns false after replacing msg.Content with the joined batch so
// the normal agent turn continues.
func (al *AgentLoop) handleBatchInput(msg *bus.InboundMessage, sessionKey string) (bool, string) {
	if al == nil || al.batchInput == nil || msg == nil {
		return false, ""
	}
	content := strings.TrimSpace(msg.Content)
	if content == "" {
		return false, ""
	}
	// A pending-question answer must win over batch collection.
	if strings.HasPrefix(content, "[Answer to previous question]") {
		return false, ""
	}
	name, isCommand := commands.CommandName(content)
	store := al.batchInput
	key := sessionKey

	store.mu.Lock()
	collecting := store.collecting[key]
	store.mu.Unlock()

	switch {
	case isCommand && name == "batch":
		if !bus.IsPrivateChatType(msg.Context.ChatType) {
			return true, bottext.T(al.botLanguage(), "command.direct_only")
		}
		store.mu.Lock()
		store.collecting[key] = true
		store.messages[key] = nil
		store.mu.Unlock()
		return true, "Batch input started. Send up to 10 text messages, then /send to submit or /cancel to discard."

	case isCommand && name == "cancel":
		if !bus.IsPrivateChatType(msg.Context.ChatType) {
			return true, bottext.T(al.botLanguage(), "command.direct_only")
		}
		store.mu.Lock()
		active := store.collecting[key]
		delete(store.collecting, key)
		delete(store.messages, key)
		store.mu.Unlock()
		if active {
			return true, "Batch input canceled and collected messages discarded."
		}
		return true, "There is no active batch input."

	case isCommand && name == "send":
		if !bus.IsPrivateChatType(msg.Context.ChatType) {
			return true, bottext.T(al.botLanguage(), "command.direct_only")
		}
		if !collecting {
			return true, "There is no active batch input. Start one with /batch."
		}
		store.mu.Lock()
		items := append([]string(nil), store.messages[key]...)
		delete(store.collecting, key)
		delete(store.messages, key)
		store.mu.Unlock()
		if len(items) == 0 {
			return true, "No messages were collected."
		}
		msg.Content = strings.Join(items, "\n")
		return false, ""
	}

	if !collecting {
		return false, ""
	}
	// Commands other than batch/send/cancel execute normally and do not join
	// the batch.
	if isCommand {
		return false, ""
	}
	if !bus.IsPrivateChatType(msg.Context.ChatType) {
		return true, bottext.T(al.botLanguage(), "command.direct_only")
	}
	store.mu.Lock()
	if len(store.messages[key]) >= batchInputLimit {
		store.mu.Unlock()
		return true, "Batch is full (10 messages). Use /send to submit or /cancel to discard."
	}
	store.messages[key] = append(store.messages[key], content)
	count := len(store.messages[key])
	store.mu.Unlock()
	return true, "Collected (" + itoa(count) + "/10). Use /send to submit or /cancel to discard."
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
