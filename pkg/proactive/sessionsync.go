package proactive

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/sipeed/picoclaw/pkg/config"
)

// SessionBinding maps one host session key to a proactive target.
type SessionBinding struct {
	BotID    string `json:"bot_id"`
	TargetID string `json:"target_id"`
}

// SessionSync mirrors web/CLI session text to a bound private chat. The host
// calls OnUserMessage when a user turn begins and OnTurnEnd when the model
// answer is final. Mirroring is opt-in: the global switches must be enabled and
// the target must carry SyncSession=true.
type SessionSync struct {
	service             *Service
	mirrorUserInput     atomic.Bool
	deliverModelAnswers atomic.Bool

	mu       sync.Mutex
	sessions map[string]*sessionMirrorState
}

type sessionMirrorState struct {
	binding SessionBinding

	turnActive     bool
	userMirrored   bool
	lastUserText   string
	answerMirrored bool
	lastAnswerText string

	lastMirrorMessageID string
}

// NewSessionSync creates a mirror with explicit switches.
func NewSessionSync(service *Service, mirrorUserInput, deliverModelAnswers bool) *SessionSync {
	s := &SessionSync{
		service:  service,
		sessions: make(map[string]*sessionMirrorState),
	}
	s.mirrorUserInput.Store(mirrorUserInput)
	s.deliverModelAnswers.Store(deliverModelAnswers)
	return s
}

// UpdateConfig atomically applies new global switches. Disabling either the
// feature or both mirror switches clears existing bindings so no further
// mirroring occurs after the setting is turned off.
func (s *SessionSync) UpdateConfig(cfg config.ProactiveDeliveryConfig) {
	if s == nil {
		return
	}
	mirror := cfg.Enabled && cfg.MirrorUserInput
	answers := cfg.Enabled && cfg.DeliverModelAnswers
	s.mirrorUserInput.Store(mirror)
	s.deliverModelAnswers.Store(answers)
	if !mirror && !answers {
		s.mu.Lock()
		s.sessions = make(map[string]*sessionMirrorState)
		s.mu.Unlock()
	}
}

// NewSessionSyncFromConfig derives the switches from configuration. The
// top-level Enabled flag gates both mirror switches.
func NewSessionSyncFromConfig(service *Service, cfg config.ProactiveDeliveryConfig) *SessionSync {
	return NewSessionSync(service, cfg.Enabled && cfg.MirrorUserInput, cfg.Enabled && cfg.DeliverModelAnswers)
}

// BindSession associates sessionKey with an existing target. Rebinding resets
// the per-session dedup state.
func (s *SessionSync) BindSession(botID, targetID, sessionKey string) error {
	sessionKey = strings.TrimSpace(sessionKey)
	botID = strings.TrimSpace(botID)
	targetID = strings.TrimSpace(targetID)
	if sessionKey == "" {
		return errors.New("proactive: session_key is required")
	}
	if botID == "" || targetID == "" {
		return errors.New("proactive: bot_id and target_id are required")
	}
	if s.service == nil || s.service.Registry() == nil {
		return errors.New("proactive: service unavailable")
	}
	if _, ok := s.service.Registry().Get(botID, targetID); !ok {
		return ErrTargetNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[sessionKey] = &sessionMirrorState{
		binding: SessionBinding{BotID: botID, TargetID: targetID},
	}
	return nil
}

// UnbindSession removes a binding and its dedup state.
func (s *SessionSync) UnbindSession(sessionKey string) {
	sessionKey = strings.TrimSpace(sessionKey)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sessionKey)
}

// LastMirroredMessageID returns the platform message ID of the most recent
// successful mirror for sessionKey, if the send adapter reported one.
func (s *SessionSync) LastMirroredMessageID(sessionKey string) string {
	sessionKey = strings.TrimSpace(sessionKey)
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.sessions[sessionKey]; ok {
		return st.lastMirrorMessageID
	}
	return ""
}

// OnUserMessage mirrors one user input. channel and chatID identify the source
// session and are currently informational; delivery always uses the bound
// target. Duplicate calls with the same text inside one turn are ignored.
func (s *SessionSync) OnUserMessage(sessionKey, channel, chatID, text string) error {
	return s.OnUserMessageContext(context.Background(), sessionKey, channel, chatID, text)
}

// OnUserMessageContext is OnUserMessage with an explicit context.
func (s *SessionSync) OnUserMessageContext(ctx context.Context, sessionKey, channel, chatID, text string) error {
	sessionKey = strings.TrimSpace(sessionKey)
	text = strings.TrimSpace(text)
	if sessionKey == "" || text == "" || !s.mirrorUserInput.Load() {
		return nil
	}

	s.mu.Lock()
	st, binding, ok := s.readyStateLocked(sessionKey)
	if !ok {
		s.mu.Unlock()
		return nil
	}
	state := st
	if !st.turnActive {
		st.turnActive = true
		st.userMirrored = false
		st.answerMirrored = false
		st.lastAnswerText = ""
	}
	if st.userMirrored && st.lastUserText == text {
		s.mu.Unlock()
		return nil
	}
	// Mark before sending so concurrent duplicate calls collapse. Roll back on
	// failure to allow a retry.
	st.userMirrored = true
	st.lastUserText = text
	s.mu.Unlock()

	receipt, err := s.service.Send(ctx, binding.BotID, binding.TargetID, text, FormatPlain)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[sessionKey] != state {
		return err
	}
	if err != nil {
		state.userMirrored = false
		if state.lastUserText == text {
			state.lastUserText = ""
		}
		return err
	}
	s.recordReceiptLocked(state, receipt)
	return nil
}

// OnTurnEnd mirrors the final model answer when completed is true. Repeated
// calls for the same turn and answers equal to the already-mirrored user input
// are suppressed.
func (s *SessionSync) OnTurnEnd(sessionKey, finalText string, completed bool) error {
	return s.OnTurnEndContext(context.Background(), sessionKey, finalText, completed)
}

// OnTurnEndContext is OnTurnEnd with an explicit context.
func (s *SessionSync) OnTurnEndContext(ctx context.Context, sessionKey, finalText string, completed bool) error {
	sessionKey = strings.TrimSpace(sessionKey)
	finalText = strings.TrimSpace(finalText)
	if sessionKey == "" || !s.deliverModelAnswers.Load() {
		return nil
	}

	s.mu.Lock()
	st, binding, ok := s.readyStateLocked(sessionKey)
	if !ok {
		s.mu.Unlock()
		return nil
	}
	state := st
	if !completed {
		st.turnActive = false
		st.userMirrored = false
		st.lastUserText = ""
		s.mu.Unlock()
		return nil
	}
	if finalText == "" {
		st.turnActive = false
		st.userMirrored = false
		st.lastUserText = ""
		s.mu.Unlock()
		return nil
	}
	if st.answerMirrored {
		s.mu.Unlock()
		return nil
	}
	if st.userMirrored && st.lastUserText == finalText {
		st.answerMirrored = true
		st.lastAnswerText = finalText
		st.turnActive = false
		s.mu.Unlock()
		return nil
	}
	st.answerMirrored = true
	st.lastAnswerText = finalText
	st.turnActive = false
	s.mu.Unlock()

	receipt, err := s.service.Send(ctx, binding.BotID, binding.TargetID, finalText, FormatPlain)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[sessionKey] != state {
		return err
	}
	if err != nil {
		state.answerMirrored = false
		if state.lastAnswerText == finalText {
			state.lastAnswerText = ""
		}
		return err
	}
	s.recordReceiptLocked(state, receipt)
	return nil
}

// readyStateLocked returns the session state when there is a binding, the
// service is available, and the target is still eligible for mirroring.
func (s *SessionSync) readyStateLocked(sessionKey string) (*sessionMirrorState, SessionBinding, bool) {
	st, ok := s.sessions[sessionKey]
	if !ok || s.service == nil || s.service.Registry() == nil {
		return nil, SessionBinding{}, false
	}
	target, ok := s.service.Registry().Get(st.binding.BotID, st.binding.TargetID)
	if !ok || !target.SyncSession {
		return nil, SessionBinding{}, false
	}
	return st, st.binding, true
}

func (s *SessionSync) recordReceiptLocked(st *sessionMirrorState, receipt DeliveryReceipt) {
	if receipt.MessageID != "" {
		st.lastMirrorMessageID = receipt.MessageID
	}
}
