//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const feishuCotAPIPath = "/open-apis/im/v1/message_cot"

// feishuCotHandle identifies one native Feishu thinking-process message.
type feishuCotHandle struct {
	CotID     string
	MessageID string
}

func isLivePushMode(mode string) bool {
	return strings.EqualFold(strings.TrimSpace(mode), "live")
}

// createCot opens a native Feishu thinking-process (COT) message.
func (c *FeishuChannel) createCot(ctx context.Context, chatID string) (*feishuCotHandle, error) {
	body := map[string]any{
		"receive_id":       chatID,
		"cot_hidden":       false,
		"enable_badge":     false,
		"update_feed_rank": false,
	}
	resp, err := c.client.Do(ctx, &larkcore.ApiReq{
		HttpMethod:                http.MethodPost,
		ApiPath:                   feishuCotAPIPath + "?receive_id_type=chat_id",
		Body:                      body,
		SupportedAccessTokenTypes: []larkcore.AccessTokenType{larkcore.AccessTokenTypeTenant},
	})
	if err != nil {
		return nil, fmt.Errorf("feishu cot create: %w", err)
	}
	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			CotID     string `json:"cot_id"`
			MessageID string `json:"message_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(resp.RawBody, &result); err != nil {
		return nil, fmt.Errorf("feishu cot create parse: %w", err)
	}
	if result.Code != 0 {
		c.invalidateTokenOnAuthError(result.Code)
		return nil, fmt.Errorf("feishu cot create api error (code=%d msg=%s)", result.Code, result.Msg)
	}
	if result.Data.CotID == "" || result.Data.MessageID == "" {
		return nil, fmt.Errorf("feishu cot create returned no cot_id/message_id")
	}
	return &feishuCotHandle{CotID: result.Data.CotID, MessageID: result.Data.MessageID}, nil
}

// writeCotEvents appends ordered AG-UI events to one thinking process.
func (c *FeishuChannel) writeCotEvents(ctx context.Context, handle *feishuCotHandle, events []map[string]any) error {
	if handle == nil || len(events) == 0 {
		return nil
	}
	body := map[string]any{
		"events":     events,
		"message_id": handle.MessageID,
		"cot_id":     handle.CotID,
	}
	resp, err := c.client.Do(ctx, &larkcore.ApiReq{
		HttpMethod:                http.MethodPut,
		ApiPath:                   feishuCotAPIPath,
		Body:                      body,
		SupportedAccessTokenTypes: []larkcore.AccessTokenType{larkcore.AccessTokenTypeTenant},
	})
	if err != nil {
		return fmt.Errorf("feishu cot write: %w", err)
	}
	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(resp.RawBody, &result); err != nil {
		return fmt.Errorf("feishu cot write parse: %w", err)
	}
	if result.Code != 0 {
		c.invalidateTokenOnAuthError(result.Code)
		return fmt.Errorf("feishu cot write api error (code=%d msg=%s)", result.Code, result.Msg)
	}
	return nil
}

// liveCotStreamer implements channels.Streamer on top of Feishu's native
// thinking-process events. Failures never suppress the final answer: Finalize
// falls back to a normal text message.
type liveCotStreamer struct {
	channel *FeishuChannel
	chatID  string
	handle  *feishuCotHandle

	throttle  time.Duration
	minGrowth int
	now       func() time.Time

	mu            sync.Mutex
	lastSent      string
	lastSentAt    time.Time
	reasoningSent string
	lastTimestamp int64
	started       bool
	textOpen      bool
	reasoningOpen bool
	finished      bool
	broken        bool
}

func newLiveCotStreamer(
	channel *FeishuChannel,
	chatID string,
	handle *feishuCotHandle,
	cfg streamingSettings,
) *liveCotStreamer {
	throttleSeconds := cfg.ThrottleSeconds
	if throttleSeconds <= 0 {
		throttleSeconds = defaultStreamThrottleSeconds
	}
	minGrowth := cfg.MinGrowthChars
	if minGrowth <= 0 {
		minGrowth = defaultStreamMinGrowthChars
	}
	return &liveCotStreamer{
		channel:   channel,
		chatID:    chatID,
		handle:    handle,
		throttle:  time.Duration(throttleSeconds) * time.Second,
		minGrowth: minGrowth,
		now:       time.Now,
	}
}

// streamingSettings is the subset of config.StreamingConfig used here.
type streamingSettings struct {
	ThrottleSeconds int
	MinGrowthChars  int
}

func (s *liveCotStreamer) nextTimestamp() int64 {
	ts := s.now().UnixMilli()
	if ts <= s.lastTimestamp {
		ts = s.lastTimestamp + 1
	}
	s.lastTimestamp = ts
	return ts
}

func (s *liveCotStreamer) event(eventType string, content map[string]any) map[string]any {
	encoded, _ := json.Marshal(content)
	return map[string]any{
		"event_type": eventType,
		"content":    string(encoded),
		"timestamp":  strconv.FormatInt(s.nextTimestamp(), 10),
	}
}

func (s *liveCotStreamer) send(ctx context.Context, events ...map[string]any) bool {
	if s.broken || len(events) == 0 {
		return !s.broken
	}
	if err := s.channel.writeCotEvents(ctx, s.handle, events); err != nil {
		logger.WarnCF("feishu", "Live COT write failed; falling back to text", map[string]any{
			"chat_id": s.chatID,
			"error":   err.Error(),
		})
		s.broken = true
		return false
	}
	return true
}

func (s *liveCotStreamer) ensureStarted(ctx context.Context) bool {
	if s.started || s.broken {
		return !s.broken
	}
	ok := s.send(ctx, s.event("RUN_STARTED", map[string]any{
		"threadId": s.chatID,
		"runId":    "turn-1",
	}))
	if ok {
		s.started = true
	}
	return ok
}

func (s *liveCotStreamer) ensureTextOpen(ctx context.Context) bool {
	if s.textOpen || s.broken {
		return !s.broken
	}
	ok := s.send(ctx, s.event("TEXT_MESSAGE_START", map[string]any{
		"messageId": "text-1",
		"role":      "assistant",
	}))
	if ok {
		s.textOpen = true
	}
	return ok
}

func (s *liveCotStreamer) closeReasoning(ctx context.Context) {
	if !s.reasoningOpen || s.broken {
		return
	}
	if s.send(ctx, s.event("REASONING_MESSAGE_END", map[string]any{
		"messageId": "reasoning-1",
	})) {
		s.reasoningOpen = false
	}
}

func (s *liveCotStreamer) Update(ctx context.Context, content string) error {
	if s == nil || s.channel == nil || strings.TrimSpace(content) == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished || s.broken {
		return nil
	}
	if content == s.lastSent {
		return nil
	}
	now := s.now()
	if s.lastSent != "" {
		growth := utf8.RuneCountInString(content) - utf8.RuneCountInString(s.lastSent)
		if growth < s.minGrowth && now.Sub(s.lastSentAt) < s.throttle {
			return nil
		}
	}
	if !s.ensureStarted(ctx) || !s.ensureTextOpen(ctx) {
		return nil
	}
	s.closeReasoning(ctx)
	delta := content
	if strings.HasPrefix(content, s.lastSent) {
		delta = content[len(s.lastSent):]
	}
	if delta == "" {
		return nil
	}
	if s.send(ctx, s.event("TEXT_MESSAGE_CONTENT", map[string]any{
		"messageId": "text-1",
		"delta":     delta,
	})) {
		s.lastSent = content
		s.lastSentAt = now
	}
	return nil
}

func (s *liveCotStreamer) Finalize(ctx context.Context, content string) error {
	if s == nil || s.channel == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return nil
	}
	s.finished = true

	if s.broken {
		_, err := s.channel.sendText(ctx, s.chatID, content)
		return err
	}
	if !s.ensureStarted(ctx) || !s.ensureTextOpen(ctx) {
		_, err := s.channel.sendText(ctx, s.chatID, content)
		return err
	}
	s.closeReasoning(ctx)
	delta := content
	if strings.HasPrefix(content, s.lastSent) {
		delta = content[len(s.lastSent):]
	}
	var events []map[string]any
	if delta != "" {
		events = append(events, s.event("TEXT_MESSAGE_CONTENT", map[string]any{
			"messageId": "text-1",
			"delta":     delta,
		}))
	}
	events = append(events,
		s.event("TEXT_MESSAGE_END", map[string]any{"messageId": "text-1"}),
		s.event("RUN_FINISHED", map[string]any{
			"threadId": s.chatID,
			"runId":    "turn-1",
			"status":   "done",
		}),
	)
	if !s.send(ctx, events...) {
		_, err := s.channel.sendText(ctx, s.chatID, content)
		return err
	}
	s.lastSent = content
	return nil
}

func (s *liveCotStreamer) Cancel(ctx context.Context) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return
	}
	s.finished = true
	if s.started && !s.broken {
		s.send(ctx, s.event("RUN_ERROR", map[string]any{
			"message": "cancelled",
			"code":    "TURN_CANCELLED",
		}))
	}
}

// UpdateReasoning streams model reasoning into the COT reasoning message.
func (s *liveCotStreamer) UpdateReasoning(ctx context.Context, content string) error {
	if s == nil || s.channel == nil || strings.TrimSpace(content) == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished || s.broken {
		return nil
	}
	if content == s.reasoningSent {
		return nil
	}
	if !s.ensureStarted(ctx) {
		return nil
	}
	if !s.reasoningOpen {
		if !s.send(ctx, s.event("REASONING_MESSAGE_START", map[string]any{
			"messageId": "reasoning-1",
			"role":      "reasoning",
		})) {
			return nil
		}
		s.reasoningOpen = true
	}
	delta := content
	if strings.HasPrefix(content, s.reasoningSent) {
		delta = content[len(s.reasoningSent):]
	}
	if delta == "" {
		return nil
	}
	if s.send(ctx, s.event("REASONING_MESSAGE_CONTENT", map[string]any{
		"messageId": "reasoning-1",
		"delta":     delta,
	})) {
		s.reasoningSent = content
	}
	return nil
}

// FinalizeReasoning closes the reasoning segment.
func (s *liveCotStreamer) FinalizeReasoning(ctx context.Context, content string) error {
	if s == nil || s.channel == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return nil
	}
	if content != "" {
		if content != s.reasoningSent {
			_ = s.UpdateReasoningLocked(ctx, content)
		}
	}
	s.closeReasoning(ctx)
	return nil
}

// UpdateReasoningLocked is the mutex-held reasoning update used by
// FinalizeReasoning.
func (s *liveCotStreamer) UpdateReasoningLocked(ctx context.Context, content string) error {
	if strings.TrimSpace(content) == "" || s.broken {
		return nil
	}
	if !s.ensureStarted(ctx) {
		return nil
	}
	if !s.reasoningOpen {
		if !s.send(ctx, s.event("REASONING_MESSAGE_START", map[string]any{
			"messageId": "reasoning-1",
			"role":      "reasoning",
		})) {
			return nil
		}
		s.reasoningOpen = true
	}
	delta := content
	if strings.HasPrefix(content, s.reasoningSent) {
		delta = content[len(s.reasoningSent):]
	}
	if delta == "" {
		return nil
	}
	if s.send(ctx, s.event("REASONING_MESSAGE_CONTENT", map[string]any{
		"messageId": "reasoning-1",
		"delta":     delta,
	})) {
		s.reasoningSent = content
	}
	return nil
}

var _ channels.Streamer = (*liveCotStreamer)(nil)
var _ bus.ReasoningStreamer = (*liveCotStreamer)(nil)
