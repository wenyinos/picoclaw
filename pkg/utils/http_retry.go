package utils

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

const maxRetries = 3

var (
	retryDelayUnit        = time.Second
	maxRetrySleepDuration = 1 * time.Minute
)

func shouldRetry(statusCode int) bool {
	return statusCode == http.StatusTooManyRequests ||
		statusCode >= 500
}

// DoRequestWithRetry retries idempotent requests on retryable status codes.
// Non-GET/HEAD requests with a body are only retried when the request can be
// replayed via GetBody; otherwise a single attempt is made. The returned
// response body is owned by the caller, including after retries are exhausted.
func DoRequestWithRetry(client *http.Client, req *http.Request) (*http.Response, error) {
	if client == nil || req == nil {
		return nil, fmt.Errorf("utils: nil client or request")
	}

	attempts := maxRetries
	hasBody := req.Body != nil && req.Body != http.NoBody
	if req.Method != http.MethodGet && req.Method != http.MethodHead && hasBody && req.GetBody == nil {
		attempts = 1
	}

	var resp *http.Response
	var err error

	for i := range attempts {
		attemptReq := req
		if i > 0 && hasBody && req.GetBody != nil {
			body, bodyErr := req.GetBody()
			if bodyErr != nil {
				return nil, fmt.Errorf("utils: rebuild request body: %w", bodyErr)
			}
			attemptReq = req.Clone(req.Context())
			attemptReq.Body = body
		}

		resp, err = client.Do(attemptReq)
		if err != nil {
			if resp != nil {
				_ = resp.Body.Close()
				resp = nil
			}
			if i == attempts-1 {
				return nil, err
			}
		} else if resp == nil {
			return nil, fmt.Errorf("utils: nil response without error")
		} else if resp.StatusCode == http.StatusOK || !shouldRetry(resp.StatusCode) {
			return resp, nil
		} else if i == attempts-1 {
			return resp, nil
		} else {
			delay := retryDelayForAttempt(resp, i)
			_ = resp.Body.Close()
			resp = nil
			if err = sleepWithCtx(req.Context(), delay); err != nil {
				return nil, fmt.Errorf("failed to sleep: %w", err)
			}
			continue
		}

		if i < attempts-1 {
			if err = sleepWithCtx(req.Context(), retryDelayForAttempt(resp, i)); err != nil {
				return nil, fmt.Errorf("failed to sleep: %w", err)
			}
		}
	}
	return resp, err
}

func retryDelayForAttempt(resp *http.Response, attempt int) time.Duration {
	fallback := retryDelayUnit * time.Duration(attempt+1)
	if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		return clampRetryDelay(fallback)
	}

	retryAfter := resp.Header.Get("Retry-After")
	if retryAfter == "" {
		return clampRetryDelay(fallback)
	}

	if delay, ok := numericRetryAfterDelay(retryAfter); ok {
		return delay
	}

	if when, err := http.ParseTime(retryAfter); err == nil {
		delay := time.Until(when)
		if serverDate, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
			delay = when.Sub(serverDate)
		}
		if delay < 0 {
			return 0
		}
		return clampRetryDelay(delay)
	}

	return clampRetryDelay(fallback)
}

func numericRetryAfterDelay(retryAfter string) (time.Duration, bool) {
	seconds, err := strconv.ParseInt(retryAfter, 10, 64)
	if err != nil || seconds < 0 {
		return 0, false
	}
	maxSeconds := int64(maxRetrySleepDuration / time.Second)
	if seconds > maxSeconds {
		return maxRetrySleepDuration, true
	}
	return clampRetryDelay(time.Duration(seconds) * time.Second), true
}

func clampRetryDelay(delay time.Duration) time.Duration {
	if delay <= 0 {
		return 0
	}
	if delay > maxRetrySleepDuration {
		return maxRetrySleepDuration
	}
	return delay
}

func sleepWithCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
