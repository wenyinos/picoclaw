package weixin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	// weixinOutboundQueueMax bounds the in-process outbound backlog per chat.
	weixinOutboundQueueMax = 20
	// weixinOutboundChatsMax caps the number of distinct chats kept in memory.
	weixinOutboundChatsMax = 256
	// weixinTextChunkMax keeps replies under the platform's ~2000 character
	// practical limit with room for markdown fences.
	weixinTextChunkMax      = 1800
	weixinQueueFlushTimeout = 30 * time.Second
)

// ErrQuotaExhausted marks send failures caused by platform quota/rate limits.
// Those failures are safe to queue: the platform rejected the request before
// delivery, so replaying it later cannot duplicate a message.
var ErrQuotaExhausted = errors.New("weixin: outbound quota exhausted")

type weixinAPIError struct {
	Operation string
	Ret       int
	Errcode   int
	Errmsg    string
}

func (e *weixinAPIError) Error() string {
	return fmt.Sprintf(
		"%s failed: ret=%d errcode=%d errmsg=%s",
		e.Operation, e.Ret, e.Errcode, e.Errmsg,
	)
}

func (e *weixinAPIError) Is(target error) bool {
	if target != ErrQuotaExhausted {
		return false
	}
	return isWeixinQuotaCode(e.Ret) ||
		isWeixinQuotaCode(e.Errcode) ||
		isWeixinQuotaText(e.Errmsg)
}

func isWeixinQuotaCode(code int) bool {
	switch code {
	case 429, 45009, 45011, 45047:
		return true
	default:
		return false
	}
}

func isWeixinQuotaText(text string) bool {
	text = strings.ToLower(text)
	for _, keyword := range []string{
		"quota",
		"rate limit",
		"too many requests",
		"frequency",
		"exceed limit",
		"limit reached",
		"限流",
		"频率",
		"额度",
	} {
		if strings.Contains(text, keyword) {
			return true
		}
	}
	return false
}

func isWeixinQuotaError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrQuotaExhausted) {
		return true
	}
	return isWeixinQuotaText(err.Error())
}

type queuedWeixinOutbound struct {
	Text  string
	Parts []bus.MediaPart
}

type weixinOutboundQueue struct {
	once  sync.Once
	chats *channels.BoundedCache[string, []queuedWeixinOutbound]
}

func newWeixinOutboundQueue() *weixinOutboundQueue {
	return &weixinOutboundQueue{
		chats: channels.NewBoundedCache[string, []queuedWeixinOutbound](weixinOutboundChatsMax, 0),
	}
}

func (q *weixinOutboundQueue) ensureChats() *channels.BoundedCache[string, []queuedWeixinOutbound] {
	if q == nil {
		return nil
	}
	q.once.Do(func() {
		if q.chats == nil {
			q.chats = channels.NewBoundedCache[string, []queuedWeixinOutbound](weixinOutboundChatsMax, 0)
		}
	})
	return q.chats
}

func (q *weixinOutboundQueue) enqueue(chatID string, items ...queuedWeixinOutbound) {
	if q == nil || strings.TrimSpace(chatID) == "" || len(items) == 0 {
		return
	}
	chats := q.ensureChats()
	chats.Mutate(chatID, true, func(old []queuedWeixinOutbound, _ bool) ([]queuedWeixinOutbound, bool) {
		queue := make([]queuedWeixinOutbound, 0, len(old)+len(items))
		queue = append(queue, old...)
		queue = append(queue, items...)
		if len(queue) > weixinOutboundQueueMax {
			// Keep the newest backlog; old entries were already superseded by newer
			// agent output and would otherwise permanently block the queue.
			drop := len(queue) - weixinOutboundQueueMax
			queue = append([]queuedWeixinOutbound(nil), queue[drop:]...)
		}
		return queue, true
	})
}

func (q *weixinOutboundQueue) front(chatID string) (queuedWeixinOutbound, bool) {
	chats := q.ensureChats()
	if chats == nil {
		return queuedWeixinOutbound{}, false
	}
	queue, ok := chats.Peek(chatID)
	if !ok || len(queue) == 0 {
		return queuedWeixinOutbound{}, false
	}
	return queue[0], true
}

func (q *weixinOutboundQueue) popFront(chatID string) {
	chats := q.ensureChats()
	if chats == nil {
		return
	}
	chats.Mutate(chatID, false, func(old []queuedWeixinOutbound, exists bool) ([]queuedWeixinOutbound, bool) {
		if !exists || len(old) <= 1 {
			return nil, false
		}
		next := make([]queuedWeixinOutbound, len(old)-1)
		copy(next, old[1:])
		return next, true
	})
}

func (q *weixinOutboundQueue) length(chatID string) int {
	chats := q.ensureChats()
	if chats == nil {
		return 0
	}
	queue, ok := chats.Peek(chatID)
	if !ok {
		return 0
	}
	return len(queue)
}

func (c *WeixinChannel) enqueueOutbound(chatID string, items ...queuedWeixinOutbound) {
	if c.outboundQueue == nil {
		return
	}
	c.outboundQueue.enqueue(chatID, items...)
	logger.WarnCF("weixin", "Queued outbound message after quota rejection", map[string]any{
		"chat_id": chatID,
		"items":   len(items),
		"backlog": c.outboundQueue.length(chatID),
	})
}

// flushOutboundQueue is called on the next inbound message from a user. It
// never retries an ambiguous failure so a message cannot be delivered twice.
func (c *WeixinChannel) flushOutboundQueue(ctx context.Context, chatID string) {
	if c.outboundQueue == nil || c.outboundQueue.length(chatID) == 0 {
		return
	}
	contextToken := ""
	if v, ok := c.contextTokens.Load(chatID); ok {
		contextToken, _ = v.(string)
	}
	if contextToken == "" {
		return
	}

	flushCtx, cancel := context.WithTimeout(ctx, weixinQueueFlushTimeout)
	defer cancel()

	for {
		item, ok := c.outboundQueue.front(chatID)
		if !ok {
			return
		}

		var err error
		switch {
		case item.Text != "":
			err = c.sendTextMessage(flushCtx, chatID, contextToken, item.Text)
		case len(item.Parts) > 0:
			_, err = c.sendMediaParts(flushCtx, chatID, contextToken, item.Parts)
		}

		if err != nil && isWeixinQuotaError(err) {
			logger.WarnCF("weixin", "Quota still exhausted; keeping outbound backlog", map[string]any{
				"chat_id": chatID,
				"error":   err.Error(),
			})
			return
		}
		if err != nil {
			// Outcome is uncertain (or a permanent non-quota error): drop the
			// item rather than risk sending it twice later.
			logger.WarnCF("weixin", "Dropping queued outbound after uncertain failure", map[string]any{
				"chat_id": chatID,
				"error":   err.Error(),
			})
		}
		c.outboundQueue.popFront(chatID)
	}
}

// splitWeixinText splits long replies at newline boundaries and keeps fenced
// code blocks balanced when a split lands inside one.
func splitWeixinText(content string, limit int) []string {
	content = strings.TrimRight(content, "\n")
	if content == "" {
		return nil
	}
	if limit <= 0 {
		return []string{content}
	}
	runes := []rune(content)
	if len(runes) <= limit {
		return []string{content}
	}

	var chunks []string
	for len(runes) > limit {
		cut := limit
		for i := limit - 1; i > limit/2; i-- {
			if runes[i] == '\n' {
				cut = i + 1
				break
			}
		}

		chunk := string(runes[:cut])
		remainder := string(runes[cut:])
		if insideCodeFence(chunk) {
			chunk = strings.TrimRight(chunk, "\n") + "\n```"
			remainder = "```\n" + remainder
		}
		chunk = strings.TrimRight(chunk, "\n")
		if strings.TrimSpace(chunk) != "" {
			chunks = append(chunks, chunk)
		}
		runes = []rune(remainder)
	}
	if rest := strings.TrimSpace(string(runes)); rest != "" {
		chunks = append(chunks, rest)
	}
	return chunks
}

func insideCodeFence(text string) bool {
	fences := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fences++
		}
	}
	return fences%2 == 1
}
