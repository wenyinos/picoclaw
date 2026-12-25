package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"

	ta "github.com/mymmrac/telego/telegoapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sipeed/picoclaw/pkg/channels"
)

func TestTelegramCapabilities(t *testing.T) {
	caller := &stubCaller{
		callFn: func(context.Context, string, *ta.RequestData) (*ta.Response, error) {
			return nil, errors.New("unexpected call")
		},
	}
	ch := newTestChannel(t, caller)
	caps := channels.DetectCapabilities(ch)

	for _, want := range []channels.Capability{
		channels.CapabilityStreaming,
		channels.CapabilityMessageEdit,
		channels.CapabilityTyping,
		channels.CapabilityPlaceholder,
		channels.CapabilityMedia,
		channels.CapabilityFile,
		channels.CapabilityImage,
		channels.CapabilityVoice,
		channels.CapabilityCommands,
		channels.CapabilityGroupHistory,
		channels.CapabilityApprovalButtons,
	} {
		if !caps[want] {
			t.Errorf("capability %q = false, want true", want)
		}
	}
}

func TestDeleteMessage_UsesTelegramDeleteMessage(t *testing.T) {
	caller := &stubCaller{
		callFn: func(_ context.Context, url string, _ *ta.RequestData) (*ta.Response, error) {
			if !strings.Contains(url, "deleteMessage") {
				return nil, errors.New("unexpected API endpoint: " + url)
			}
			return &ta.Response{Ok: true, Result: []byte("true")}, nil
		},
	}
	ch := newTestChannel(t, caller)

	require.NoError(t, ch.DeleteMessage(context.Background(), "12345", "99"))
	require.Len(t, caller.calls, 1)
	assert.Contains(t, caller.calls[0].URL, "deleteMessage")
}
