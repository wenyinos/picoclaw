package qq

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/openapi/options"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

type sequenceQQAPI struct {
	*fakeQQAPI
	uploads      int
	sends        int
	failUploadAt int
	failSendAt   int
}

func (f *sequenceQQAPI) Transport(ctx context.Context, method, url string, body any) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.uploads++
	if f.uploads == f.failUploadAt {
		return nil, errors.New("transient upload failure")
	}
	return f.fakeQQAPI.Transport(ctx, method, url, body)
}

func (f *sequenceQQAPI) PostGroupMessage(_ context.Context, groupID string, msg dto.APIMessage, _ ...options.Option) (*dto.Message, error) {
	f.sends++
	if f.sends == f.failSendAt {
		return nil, errors.New("transient send failure")
	}
	return &dto.Message{ID: fmt.Sprintf("msg-%d", f.sends)}, nil
}

func newPartialQQChannel(api *sequenceQQAPI) *QQChannel {
	ch := &QQChannel{
		BaseChannel: channels.NewBaseChannel("qq", nil, bus.NewMessageBus(), nil),
		config:      &config.QQSettings{},
		api:         api,
		dedup:       make(map[string]time.Time),
		done:        make(chan struct{}),
		ctx:         context.Background(),
	}
	ch.SetRunning(true)
	ch.chatType.Store("group-1", "group")
	return ch
}

func TestQQSendMediaResultReportsPartialConfirmedParts(t *testing.T) {
	api := &sequenceQQAPI{fakeQQAPI: &fakeQQAPI{
		transportResp: mustJSON(t, dto.Message{FileInfo: []byte("file-info")}),
	}, failSendAt: 2}
	ch := newPartialQQChannel(api)
	parts := []bus.MediaPart{
		{PartID: "p1", Type: "image", Ref: "https://example.com/1.png"},
		{PartID: "p2", Type: "image", Ref: "https://example.com/2.png"},
		{PartID: "p3", Type: "image", Ref: "https://example.com/3.png"},
	}
	res := ch.SendMediaResult(context.Background(), bus.OutboundMediaMessage{
		ChatID: "group-1", Parts: parts,
	})
	if res.State != channels.DeliveryPartial || res.FailedPart != 1 {
		t.Fatalf("result = %+v", res)
	}
	if len(res.MessageIDs) != 1 || res.MessageIDs[0] != "msg-1" {
		t.Fatalf("confirmed IDs = %+v", res.MessageIDs)
	}
	if len(res.Parts) != 2 || res.Parts[0].PartID != "p1" || res.Parts[0].State != channels.DeliveryConfirmed ||
		res.Parts[1].PartID != "p2" || res.Parts[1].State == channels.DeliveryConfirmed {
		t.Fatalf("parts = %+v", res.Parts)
	}
	// Retrying only the unfinished parts sends only p2 and p3.
	api.failSendAt = 0
	retry := ch.SendMediaResult(context.Background(), bus.OutboundMediaMessage{
		ChatID: "group-1", Parts: parts[1:],
	})
	if retry.State != channels.DeliveryConfirmed || len(retry.MessageIDs) != 2 {
		t.Fatalf("retry result = %+v", retry)
	}
	if api.sends != 4 {
		t.Fatalf("sends = %d, want 4 (2 failed attempt sends + 2 retry sends)", api.sends)
	}
}

func TestQQSendMediaClassifiesUnknownOutcome(t *testing.T) {
	api := &sequenceQQAPI{fakeQQAPI: &fakeQQAPI{
		transportResp: mustJSON(t, dto.Message{FileInfo: []byte("file-info")}),
	}}
	ch := newPartialQQChannel(api)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := ch.SendMediaResult(ctx, bus.OutboundMediaMessage{
		ChatID: "group-1",
		Parts:  []bus.MediaPart{{PartID: "p1", Type: "image", Ref: "https://example.com/1.png"}},
	})
	if res.State != channels.DeliveryUnknown || !errors.Is(res.Err, channels.ErrOutcomeUnknown) {
		t.Fatalf("unknown result = %+v", res)
	}
}
