package weixin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newWeixinTestChannel(t *testing.T, serverURL string) *WeixinChannel {
	t.Helper()
	cfg := &config.WeixinSettings{BaseURL: serverURL + "/"}
	cfg.SetToken("token-1")
	bc := &config.Channel{Type: config.ChannelWeixin, Enabled: true}
	ch, err := NewWeixinChannel(bc, cfg, bus.NewMessageBus())
	if err != nil {
		t.Fatalf("NewWeixinChannel() error = %v", err)
	}
	ch.SetRunning(true)
	ch.contextTokens.Store("user-1", "ctx-1")
	return ch
}

func TestWeixinQuotaQueuesAndFlushesOnNextInbound(t *testing.T) {
	var calls atomic.Int32
	var accepting atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ilink/bot/sendmessage" {
			t.Errorf("unexpected path %q", r.URL.Path)
			return
		}
		var req SendMessageReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		calls.Add(1)
		if !accepting.Load() {
			_, _ = io.WriteString(w, `{"ret":45009,"errcode":0,"errmsg":"api daily quota limit"}`)
			return
		}
		_, _ = io.WriteString(w, `{"ret":0,"errcode":0}`)
	}))
	defer server.Close()

	ch := newWeixinTestChannel(t, server.URL)

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "user-1",
		Content: "queued reply",
	}); !errors.Is(err, channels.ErrRateLimit) {
		t.Fatalf("Send() error = %v, want channels.ErrRateLimit", err)
	}
	if got := ch.outboundQueue.length("user-1"); got != 1 {
		t.Fatalf("queue length = %d, want 1", got)
	}

	accepting.Store(true)
	ch.flushOutboundQueue(context.Background(), "user-1")
	if got := ch.outboundQueue.length("user-1"); got != 0 {
		t.Fatalf("queue length after flush = %d, want 0", got)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("sendmessage calls = %d, want 2", got)
	}
}

func TestWeixinSendSplitsLongText(t *testing.T) {
	var calls atomic.Int32
	var sizes []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SendMessageReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		calls.Add(1)
		for _, item := range req.Msg.ItemList {
			if item.TextItem != nil {
				sizes = append(sizes, len([]rune(item.TextItem.Text)))
			}
		}
		_, _ = io.WriteString(w, `{"ret":0,"errcode":0}`)
	}))
	defer server.Close()

	ch := newWeixinTestChannel(t, server.URL)
	content := strings.Repeat("a", 4000)
	if _, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "user-1", Content: content}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("sendmessage calls = %d, want 3", got)
	}
	for i, size := range sizes {
		if size > weixinTextChunkMax {
			t.Fatalf("chunk[%d] size = %d, want <= %d", i, size, weixinTextChunkMax)
		}
	}
}

func TestWeixinSendDropsPlaceholderContextOnAmbiguousError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream exploded", http.StatusInternalServerError)
	}))
	defer server.Close()

	ch := newWeixinTestChannel(t, server.URL)
	if _, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "user-1", Content: "hi"}); err == nil {
		t.Fatal("Send() error = nil, want failure")
	}
	if got := ch.outboundQueue.length("user-1"); got != 0 {
		t.Fatalf("queue length = %d, want 0 for ambiguous failure", got)
	}
}

func TestSplitWeixinTextBalancesCodeFences(t *testing.T) {
	content := "intro\n```go\n" + strings.Repeat("fmt.Println(\"hello world\")\n", 200) + "```\noutro"
	chunks := splitWeixinText(content, weixinTextChunkMax)
	if len(chunks) < 2 {
		t.Fatalf("chunks = %d, want multiple", len(chunks))
	}
	for i, chunk := range chunks {
		if got := len([]rune(chunk)); got > weixinTextChunkMax {
			t.Fatalf("chunk[%d] size = %d, want <= %d", i, got, weixinTextChunkMax)
		}
		if insideCodeFence(chunk) {
			t.Fatalf("chunk[%d] left an unbalanced code fence:\n%s", i, chunk)
		}
	}
}

func TestWeixinQuotaErrorClassification(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"daily quota", &weixinAPIError{Operation: "sendmessage", Errcode: 45009}, true},
		{"minute quota", &weixinAPIError{Operation: "sendmessage", Errcode: 45011}, true},
		{"http 429", fmtError("http 429 Too Many Requests"), true},
		{"wrapped sentinel", errors.Join(ErrQuotaExhausted, errors.New("x")), true},
		{"session expired", &weixinAPIError{Operation: "sendmessage", Errcode: -14}, false},
		{"network", errors.New("connection reset by peer"), false},
	}
	for _, tc := range cases {
		if got := isWeixinQuotaError(tc.err); got != tc.want {
			t.Fatalf("%s: isWeixinQuotaError() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestWeixinOutboundQueueCap(t *testing.T) {
	q := newWeixinOutboundQueue()
	for i := 0; i < weixinOutboundQueueMax+5; i++ {
		q.enqueue("chat", queuedWeixinOutbound{Text: "item"})
	}
	if got := q.length("chat"); got != weixinOutboundQueueMax {
		t.Fatalf("queue length = %d, want %d", got, weixinOutboundQueueMax)
	}
}

func TestWeixinOutboundQueueLRUEviction(t *testing.T) {
	q := newWeixinOutboundQueue()
	for i := 0; i < weixinOutboundChatsMax; i++ {
		chatID := fmt.Sprintf("chat-%d", i)
		q.enqueue(chatID, queuedWeixinOutbound{Text: "init"})
		if i == 2 {
			q.enqueue(chatID, queuedWeixinOutbound{Text: "init-2"})
		}
	}
	// Refresh chat-0 as MRU so chat-1 becomes LRU.
	q.enqueue("chat-0", queuedWeixinOutbound{Text: "refresh"})
	// Read operations must not refresh LRU order.
	if _, ok := q.front("chat-1"); !ok {
		t.Fatal("chat-1 front missing before eviction")
	}
	if got := q.length("chat-1"); got != 1 {
		t.Fatalf("chat-1 length = %d, want 1", got)
	}

	q.enqueue("chat-new", queuedWeixinOutbound{Text: "overflow"})
	if got := q.length("chat-1"); got != 0 {
		t.Fatalf("chat-1 length after overflow = %d, want 0 (evicted)", got)
	}
	if got := q.length("chat-0"); got != 2 {
		t.Fatalf("chat-0 length after overflow = %d, want 2 (kept as MRU)", got)
	}
	if got := q.length("chat-new"); got != 1 {
		t.Fatalf("chat-new length after overflow = %d, want 1", got)
	}

	// popFront must not refresh LRU order when items remain.
	q.popFront("chat-2")
	if got := q.length("chat-2"); got != 1 {
		t.Fatalf("chat-2 length after popFront = %d, want 1", got)
	}
	q.enqueue("chat-new-2", queuedWeixinOutbound{Text: "overflow-2"})
	if got := q.length("chat-2"); got != 0 {
		t.Fatalf("chat-2 length after overflow-2 = %d, want 0 (evicted without refresh)", got)
	}
}

func TestWeixinCapabilities(t *testing.T) {
	ch := &WeixinChannel{}
	got := channels.DetectCapabilities(ch)
	for _, want := range []channels.Capability{
		channels.CapabilityMedia,
		channels.CapabilityFile,
		channels.CapabilityImage,
		channels.CapabilityVoice,
		channels.CapabilityTyping,
	} {
		if !got[want] {
			t.Fatalf("capability %q missing from %v", want, got)
		}
	}
	if got[channels.CapabilityGroupHistory] {
		t.Fatalf("capability %q should be false for 1v1 weixin", channels.CapabilityGroupHistory)
	}
}

type stringError string

func (e stringError) Error() string { return string(e) }

func fmtError(s string) error { return stringError(s) }
