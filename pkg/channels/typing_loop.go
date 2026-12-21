package channels

import (
	"context"
	"time"
)

// RunTypingLoop executes refresh on each interval tick until ctx is cancelled,
// stopCh (if non-nil) is closed, or maxDuration (if positive) elapses.
// Callers perform any initial synchronous typing send before invoking this loop.
func RunTypingLoop(
	ctx context.Context,
	stopCh <-chan struct{},
	interval time.Duration,
	maxDuration time.Duration,
	refresh func(context.Context),
) {
	if ctx == nil || refresh == nil || interval <= 0 {
		return
	}
	var cancel context.CancelFunc
	if maxDuration > 0 {
		ctx, cancel = context.WithTimeout(ctx, maxDuration)
		defer cancel()
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh(ctx)
		}
	}
}
