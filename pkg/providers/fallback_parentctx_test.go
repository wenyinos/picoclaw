package providers

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFallback_ParentDeadlineDoesNotPoisonCooldownOrFallback(t *testing.T) {
	ct := NewCooldownTracker()
	fc := NewFallbackChain(ct, nil)
	candidates := []FallbackCandidate{
		makeCandidate("openai", "gpt-4"),
		makeCandidate("anthropic", "claude"),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	attempts := 0
	run := func(ctx context.Context, provider, model string) (*LLMResponse, error) {
		attempts++
		if provider != "openai" {
			t.Errorf("fallback candidate %s called after parent deadline", provider)
			return nil, errors.New("unexpected")
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}

	_, err := fc.Execute(ctx, candidates, run)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
	primaryKey := ModelKey("openai", "gpt-4")
	if !ct.IsAvailable(primaryKey) {
		t.Fatal("primary provider was placed in cooldown by parent deadline")
	}
	if got := ct.ErrorCount(primaryKey); got != 0 {
		t.Fatalf("primary ErrorCount = %d, want 0", got)
	}

	// A healthy provider must not be skipped on a subsequent request.
	ran := false
	result, err := fc.Execute(context.Background(), candidates[:1],
		func(ctx context.Context, provider, model string) (*LLMResponse, error) {
			ran = true
			return &LLMResponse{Content: "ok", FinishReason: "stop"}, nil
		})
	if err != nil || result == nil || !ran {
		t.Fatalf("healthy provider was skipped: ran=%v err=%v", ran, err)
	}
}

func TestFallback_ParentCanceledDoesNotPoisonCooldown(t *testing.T) {
	ct := NewCooldownTracker()
	fc := NewFallbackChain(ct, nil)
	candidates := []FallbackCandidate{
		makeCandidate("openai", "gpt-4"),
		makeCandidate("anthropic", "claude"),
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := func(ctx context.Context, provider, model string) (*LLMResponse, error) {
		if provider != "openai" {
			t.Errorf("fallback candidate %s called after parent cancel", provider)
		}
		cancel()
		return nil, context.Canceled
	}
	_, err := fc.Execute(ctx, candidates, run)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if !ct.IsAvailable(ModelKey("openai", "gpt-4")) {
		t.Fatal("primary provider was placed in cooldown by parent cancellation")
	}
}

func TestFallback_UpstreamTimeoutWithHealthyParentMarksCooldown(t *testing.T) {
	ct := NewCooldownTracker()
	fc := NewFallbackChain(ct, nil)
	candidates := []FallbackCandidate{
		makeCandidate("openai", "gpt-4"),
		makeCandidate("anthropic", "claude"),
	}
	attempts := 0
	run := func(ctx context.Context, provider, model string) (*LLMResponse, error) {
		attempts++
		if provider == "openai" {
			return nil, errors.New("Post \"https://example.com\": i/o timeout")
		}
		return &LLMResponse{Content: "from fallback", FinishReason: "stop"}, nil
	}
	result, err := fc.Execute(context.Background(), candidates, run)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
	if result.Provider != "anthropic" {
		t.Fatalf("provider = %q, want anthropic", result.Provider)
	}
	primaryKey := ModelKey("openai", "gpt-4")
	if ct.IsAvailable(primaryKey) {
		t.Fatal("upstream timeout with active parent should cool down the provider")
	}
	if got := ct.ErrorCount(primaryKey); got != 1 {
		t.Fatalf("primary ErrorCount = %d, want 1", got)
	}
	if result.Attempts[0].Reason != FailoverTimeout {
		t.Fatalf("attempt reason = %q, want timeout", result.Attempts[0].Reason)
	}
}

func TestFallback_SuccessClearsCooldownAfterUpstreamTimeout(t *testing.T) {
	ct := NewCooldownTracker()
	fc := NewFallbackChain(ct, nil)
	candidates := []FallbackCandidate{makeCandidate("openai", "gpt-4")}
	key := ModelKey("openai", "gpt-4")
	attempt := 0
	run := func(ctx context.Context, provider, model string) (*LLMResponse, error) {
		attempt++
		if attempt == 1 {
			ct.MarkFailure(key, FailoverTimeout)
		}
		return &LLMResponse{Content: "ok", FinishReason: "stop"}, nil
	}
	if _, err := fc.Execute(context.Background(), candidates, run); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ct.IsAvailable(key) || ct.ErrorCount(key) != 0 {
		t.Fatalf("success did not clear cooldown: available=%v count=%d", ct.IsAvailable(key), ct.ErrorCount(key))
	}
}
