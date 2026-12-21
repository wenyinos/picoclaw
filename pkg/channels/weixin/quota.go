package weixin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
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
	mu    sync.Mutex
	items map[string][]queuedWeixinOutbound
}

func newWeixinOutboundQueue() *weixinOutboundQueue {
	return &weixinOutboundQueue{items: make(map[string][]queuedWeixinOutbound)}
}

func (q *weixinOutboundQueue) enqueue(chatID string, items ...queuedWeixinOutbound) {
	if q == nil || strings.TrimSpace(chatID) == "" || len(items) == 0 {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()

	if _, exists := q.items[chatID]; !exists && len(q.items) >= weixinOutboundChatsMax {
		for k := range q.items {
			delete(q.items, k)
			break
		}
	}
	queue := append(q.items[chatID], items...)
	if len(queue) > weixinOutboundQueueMax {
		// Keep the newest backlog; old entries were already superseded by newer
		// agent output and would otherwise permanently block the queue.
		drop := len(queue) - weixinOutboundQueueMax
		queue = queue[drop:]
	}
	q.items[chatID] = queue
}

func (q *weixinOutboundQueue) front(chatID string) (queuedWeixinOutbound, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	queue := q.items[chatID]
	if len(queue) == 0 {
		return queuedWeixinOutbound{}, false
	}
	return queue[0], true
}

func (q *weixinOutboundQueue) popFront(chatID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	queue := q.items[chatID]
	if len(queue) <= 1 {
		delete(q.items, chatID)
		return
	}
	q.items[chatID] = queue[1:]
}

func (q *weixinOutboundQueue) length(chatID string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items[chatID])
}

func (q *weixinOutboundQueue) requeueFront(chatID string, item queuedWeixinOutbound) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items[chatID] = append([]queuedWeixinOutbound{item}, q.items[chatID]...)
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
