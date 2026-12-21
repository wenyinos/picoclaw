package common

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// WithStreamingReadIdleTimeout wraps body so any single Read call that blocks
// longer than timeout closes the underlying body and returns an idle timeout
// error prefixed with errPrefix (defaulting to "stream idle timeout").
func WithStreamingReadIdleTimeout(body io.ReadCloser, timeout time.Duration, errPrefix string) io.ReadCloser {
	if body == nil || timeout <= 0 {
		return body
	}
	errPrefix = strings.TrimSpace(errPrefix)
	if errPrefix == "" {
		errPrefix = "stream idle timeout"
	}
	return &streamingReadIdleTimeoutBody{
		body:      body,
		timeout:   timeout,
		errPrefix: errPrefix,
	}
}

type streamingReadIdleTimeoutBody struct {
	body      io.ReadCloser
	timeout   time.Duration
	errPrefix string
}

func (b *streamingReadIdleTimeoutBody) Read(p []byte) (int, error) {
	timedOut := make(chan struct{})
	timer := time.AfterFunc(b.timeout, func() {
		close(timedOut)
		_ = b.body.Close()
	})
	n, err := b.body.Read(p)
	if !timer.Stop() {
		<-timedOut
		return n, fmt.Errorf("%s after %s", b.errPrefix, b.timeout)
	}
	return n, err
}

func (b *streamingReadIdleTimeoutBody) Close() error {
	return b.body.Close()
}
