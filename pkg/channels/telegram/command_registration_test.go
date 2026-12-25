package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sipeed/picoclaw/pkg/commands"
)

func TestStartCommandRegistration_DoesNotBlock(t *testing.T) {
	ch := &TelegramChannel{}
	started := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch.registerFunc = func(context.Context, []commands.Definition) error {
		started <- struct{}{}
		return errors.New("temporary failure")
	}

	ch.startCommandRegistration(ctx, []commands.Definition{{Name: "help"}})

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("registration did not start asynchronously")
	}
}

func TestStartCommandRegistration_RetriesUntilSuccessThenStops(t *testing.T) {
	ch := &TelegramChannel{
		commandRegDelayFn: func(int) time.Duration { return 5 * time.Millisecond },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts atomic.Int32
	ch.registerFunc = func(context.Context, []commands.Definition) error {
		n := attempts.Add(1)
		if n < 3 {
			return errors.New("temporary failure")
		}
		return nil
	}

	ch.startCommandRegistration(ctx, []commands.Definition{{Name: "help", Description: "Help"}})

	deadline := time.Now().Add(250 * time.Millisecond)
	for time.Now().Before(deadline) {
		if attempts.Load() >= 3 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if attempts.Load() < 3 {
		t.Fatalf("expected at least 3 attempts, got %d", attempts.Load())
	}

	stable := attempts.Load()
	time.Sleep(30 * time.Millisecond)
	if attempts.Load() != stable {
		t.Fatalf("expected retries to stop after success, got %d -> %d", stable, attempts.Load())
	}
}

func TestStartCommandRegistration_StopsAfterCancel(t *testing.T) {
	ch := &TelegramChannel{
		commandRegDelayFn: func(int) time.Duration { return 5 * time.Millisecond },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts atomic.Int32
	ch.registerFunc = func(context.Context, []commands.Definition) error {
		attempts.Add(1)
		return errors.New("always fail")
	}

	ch.startCommandRegistration(ctx, []commands.Definition{{Name: "help", Description: "Help"}})

	time.Sleep(20 * time.Millisecond)
	cancel()
	time.Sleep(20 * time.Millisecond) // allow in-flight attempt to settle
	stable := attempts.Load()
	time.Sleep(30 * time.Millisecond)
	if attempts.Load() != stable {
		t.Fatalf("expected retries to quiesce after cancel, got %d -> %d", stable, attempts.Load())
	}
}

func TestRegisterCommands_RegistersByScope(t *testing.T) {
	type capturedSet struct {
		Scope struct {
			Type string `json:"type"`
		} `json:"scope"`
		Commands []telego.BotCommand `json:"commands"`
	}

	var gotGetScopes []string
	var gotSets []capturedSet

	caller := &stubCaller{
		callFn: func(_ context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			switch {
			case strings.Contains(url, "getMyCommands"):
				var req struct {
					Scope struct {
						Type string `json:"type"`
					} `json:"scope"`
				}
				require.NoError(t, json.Unmarshal(data.BodyRaw, &req))
				gotGetScopes = append(gotGetScopes, req.Scope.Type)
				return &ta.Response{Ok: true, Result: []byte(`[]`)}, nil
			case strings.Contains(url, "setMyCommands"):
				var req capturedSet
				require.NoError(t, json.Unmarshal(data.BodyRaw, &req))
				gotSets = append(gotSets, req)
				return &ta.Response{Ok: true, Result: []byte(`true`)}, nil
			default:
				t.Fatalf("unexpected API call: %s", url)
				return nil, nil
			}
		},
	}

	ch := newTestChannel(t, caller)
	defs := []commands.Definition{
		{Name: "help", Description: "Show help"},
		{Name: "secret", Description: "Direct only command", DirectOnly: true},
	}

	require.NoError(t, ch.RegisterCommands(context.Background(), defs))
	assert.Equal(t, []string{
		telego.ScopeTypeAllPrivateChats,
		telego.ScopeTypeAllGroupChats,
		telego.ScopeTypeDefault,
	}, gotGetScopes)

	require.Len(t, gotSets, 3)
	assert.Equal(t, telego.ScopeTypeAllPrivateChats, gotSets[0].Scope.Type)
	assert.Equal(t, []telego.BotCommand{
		{Command: "help", Description: "Show help"},
		{Command: "secret", Description: "Direct only command"},
	}, gotSets[0].Commands)

	assert.Equal(t, telego.ScopeTypeAllGroupChats, gotSets[1].Scope.Type)
	assert.Equal(t, []telego.BotCommand{
		{Command: "help", Description: "Show help"},
	}, gotSets[1].Commands)

	assert.Equal(t, telego.ScopeTypeDefault, gotSets[2].Scope.Type)
	assert.Equal(t, []telego.BotCommand{
		{Command: "help", Description: "Show help"},
	}, gotSets[2].Commands)
}

func TestRegisterCommands_SkipsUnchangedScope(t *testing.T) {
	var setScopes []string

	caller := &stubCaller{
		callFn: func(_ context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			switch {
			case strings.Contains(url, "getMyCommands"):
				var req struct {
					Scope struct {
						Type string `json:"type"`
					} `json:"scope"`
				}
				require.NoError(t, json.Unmarshal(data.BodyRaw, &req))
				if req.Scope.Type == telego.ScopeTypeAllPrivateChats {
					existing, err := json.Marshal([]telego.BotCommand{
						{Command: "help", Description: "Show help"},
						{Command: "secret", Description: "Direct only command"},
					})
					require.NoError(t, err)
					return &ta.Response{Ok: true, Result: existing}, nil
				}
				return &ta.Response{Ok: true, Result: []byte(`[]`)}, nil
			case strings.Contains(url, "setMyCommands"):
				var req struct {
					Scope struct {
						Type string `json:"type"`
					} `json:"scope"`
				}
				require.NoError(t, json.Unmarshal(data.BodyRaw, &req))
				setScopes = append(setScopes, req.Scope.Type)
				return &ta.Response{Ok: true, Result: []byte(`true`)}, nil
			default:
				t.Fatalf("unexpected API call: %s", url)
				return nil, nil
			}
		},
	}

	ch := newTestChannel(t, caller)
	defs := []commands.Definition{
		{Name: "help", Description: "Show help"},
		{Name: "secret", Description: "Direct only command", DirectOnly: true},
	}

	require.NoError(t, ch.RegisterCommands(context.Background(), defs))
	assert.Equal(t, []string{
		telego.ScopeTypeAllGroupChats,
		telego.ScopeTypeDefault,
	}, setScopes)
}
