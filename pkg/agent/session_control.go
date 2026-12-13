package agent

import (
	"fmt"
	"strings"
	"sync"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/session"
)

// chatBinding stores per-chat control-plane overrides. It deliberately does
// not persist: a restart falls back to the deterministic route allocation,
// which is the safe default for an opaque session key.
type chatBinding struct {
	AgentID    string
	SessionKey string
	Epoch      int
}

type chatBindingStore struct {
	mu sync.Mutex
	m  map[string]chatBinding
}

func newChatBindingStore() *chatBindingStore {
	return &chatBindingStore{m: make(map[string]chatBinding)}
}

func chatBindingKey(msg bus.InboundMessage) string {
	return strings.ToLower(strings.TrimSpace(msg.Channel)) + "\x00" + strings.TrimSpace(msg.ChatID)
}

func (s *chatBindingStore) get(key string) chatBinding {
	if s == nil {
		return chatBinding{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[key]
}

func (s *chatBindingStore) update(key string, fn func(*chatBinding)) chatBinding {
	if s == nil {
		return chatBinding{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.m[key]
	fn(&b)
	s.m[key] = b
	return b
}

func (al *AgentLoop) getChatBinding(msg bus.InboundMessage) chatBinding {
	if al == nil || al.chatBindings == nil {
		return chatBinding{}
	}
	return al.chatBindings.get(chatBindingKey(msg))
}

// channelAgentID returns the per-bot agent_id configured on the channel
// instance. Empty keeps the existing route resolution.
func (al *AgentLoop) channelAgentID(channel string) string {
	if al == nil || strings.TrimSpace(channel) == "" {
		return ""
	}
	cfg := al.GetConfig()
	if cfg == nil {
		return ""
	}
	bc := cfg.Channels.Get(channel)
	if bc == nil {
		return ""
	}
	return strings.TrimSpace(bc.AgentID)
}

// applyChatBinding resolves the effective agent and session key for this
// message. Agent overrides only affect future messages from the same chat.
func (al *AgentLoop) applyChatBinding(
	msg bus.InboundMessage,
	routeAgentID string,
	baseSessionKey string,
) (agentID, sessionKey string) {
	binding := al.getChatBinding(msg)
	agentID = routeAgentID
	sessionKey = baseSessionKey
	if binding.AgentID != "" {
		agentID = binding.AgentID
	} else if channelAgent := al.channelAgentID(msg.Channel); channelAgent != "" {
		if _, ok := al.registry.GetAgent(channelAgent); ok {
			agentID = channelAgent
		}
	}
	if binding.SessionKey != "" {
		return agentID, binding.SessionKey
	}
	if binding.Epoch > 0 {
		return agentID, fmt.Sprintf("%s#e%d", baseSessionKey, binding.Epoch)
	}
	return agentID, sessionKey
}

func (al *AgentLoop) setChatSession(msg bus.InboundMessage, key string) {
	if al == nil || al.chatBindings == nil {
		return
	}
	al.chatBindings.update(chatBindingKey(msg), func(b *chatBinding) {
		b.SessionKey = key
	})
}

func (al *AgentLoop) newChatSession(msg bus.InboundMessage, baseKey string) string {
	if al == nil || al.chatBindings == nil {
		return baseKey
	}
	var next chatBinding
	al.chatBindings.update(chatBindingKey(msg), func(b *chatBinding) {
		b.SessionKey = ""
		b.Epoch++
		if b.Epoch <= 0 {
			b.Epoch = 1
		}
		next = *b
	})
	return fmt.Sprintf("%s#e%d", baseKey, next.Epoch)
}

func (al *AgentLoop) setChatAgent(msg bus.InboundMessage, agentID string) {
	if al == nil || al.chatBindings == nil {
		return
	}
	al.chatBindings.update(chatBindingKey(msg), func(b *chatBinding) {
		b.AgentID = agentID
		b.SessionKey = ""
	})
}

// validateSessionKey rejects arbitrary strings so /session cannot point a chat
// at a non-session value.
func validateSessionKey(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("session id is required")
	}
	if !session.IsExplicitSessionKey(key) {
		return fmt.Errorf("%q is not a valid session id", key)
	}
	return nil
}
