package channels

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
)

type resumableMediaTestChannel struct {
	BaseChannel
	mu       sync.Mutex
	requests [][]string
	failed   bool
}

func (c *resumableMediaTestChannel) Start(context.Context) error {
	c.SetRunning(true)
	return nil
}

func (c *resumableMediaTestChannel) Stop(context.Context) error {
	c.SetRunning(false)
	return nil
}

func (c *resumableMediaTestChannel) Send(context.Context, bus.OutboundMessage) ([]string, error) {
	return nil, nil
}

func (c *resumableMediaTestChannel) SendMedia(ctx context.Context, msg bus.OutboundMediaMessage) ([]string, error) {
	res := c.SendMediaResult(ctx, msg)
	if res.State != DeliveryConfirmed {
		return res.MessageIDs, res.Err
	}
	return res.MessageIDs, nil
}

func (c *resumableMediaTestChannel) SendMediaResult(_ context.Context, msg bus.OutboundMediaMessage) MediaSendResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make([]string, 0, len(msg.Parts))
	for _, part := range msg.Parts {
		ids = append(ids, part.PartID)
	}
	c.requests = append(c.requests, ids)
	res := MediaSendResult{State: DeliveryConfirmed}
	var confirmed []string
	for i, part := range msg.Parts {
		if !c.failed && i == 1 {
			c.failed = true
			res.Parts = append(res.Parts, MediaPartResult{
				PartID: part.PartID, Index: i, State: DeliveryFailed, Err: fmt.Errorf("part %d: %w", i, ErrTemporary),
			})
			res.State = DeliveryPartial
			res.FailedPart = i
			res.Err = fmt.Errorf("part %d: %w", i, ErrTemporary)
			continue
		}
		id := "id-" + part.PartID
		confirmed = append(confirmed, id)
		res.Parts = append(res.Parts, MediaPartResult{
			PartID: part.PartID, Index: i, State: DeliveryConfirmed, MessageIDs: []string{id},
		})
	}
	res.MessageIDs = confirmed
	if res.State == DeliveryPartial && len(confirmed) == 0 {
		res.State = DeliveryFailed
	}
	return res
}

func TestManagerSendMediaRetriesOnlyUnconfirmedParts(t *testing.T) {
	ch := &resumableMediaTestChannel{}
	m := newTestManager()
	m.channels["media"] = ch
	w := newChannelWorker("media", ch, "media")
	m.workers["media"] = w
	msg := testOutboundMediaMessage(bus.OutboundMediaMessage{
		Context: bus.NewOutboundContext("media", "chat-1", ""),
		Parts: []bus.MediaPart{
			{Type: "image", Ref: "media://1"},
			{Type: "image", Ref: "media://2"},
			{Type: "image", Ref: "media://3"},
		},
	})
	res := m.SendMediaResult(context.Background(), msg)
	if res.State != DeliveryConfirmed || len(res.MessageIDs) != 3 {
		t.Fatalf("result = %+v", res)
	}
	if len(ch.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(ch.requests))
	}
	if len(ch.requests[0]) != 3 || len(ch.requests[1]) != 1 {
		t.Fatalf("request sizes = %v, want first=3 retry=1", ch.requests)
	}
	if ch.requests[0][1] != ch.requests[1][0] {
		t.Fatalf("retried part %q, want %q", ch.requests[1][0], ch.requests[0][1])
	}
	seen := map[string]bool{}
	for _, id := range res.MessageIDs {
		if seen[id] {
			t.Fatalf("duplicate confirmed ID %q in %v", id, res.MessageIDs)
		}
		seen[id] = true
	}
}
