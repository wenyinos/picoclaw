package gateway

import (
	"bufio"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/config"
	runtimeevents "github.com/sipeed/picoclaw/pkg/events"
	"github.com/sipeed/picoclaw/pkg/usage"
)

const (
	sseKeepaliveInterval = 15 * time.Second
	logTailPollInterval  = 500 * time.Millisecond
	defaultLogTailLines  = 200
	maxLogTailLines      = 2000
)

func authorizeInternalBearer(r *http.Request, authToken string) bool {
	if authToken == "" {
		return false
	}
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return false
	}
	supplied := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	if supplied == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(supplied), []byte(authToken)) == 1
}

func prepareSSE(w http.ResponseWriter) (http.Flusher, bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	// Gateway HTTP server configures WriteTimeout: 30s; disable it for long-lived SSE streams.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "retry: 3000\n: connected\n\n")
	flusher.Flush()
	return flusher, true
}

func newInternalEventsStreamHandler(agentLoop *agent.AgentLoop, authToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !authorizeInternalBearer(r, authToken) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		flusher, ok := prepareSSE(w)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		ctx := r.Context()
		var sub runtimeevents.Subscription
		var eventCh <-chan runtimeevents.Event
		if agentLoop != nil {
			if ch := agentLoop.RuntimeEvents(); ch != nil {
				s, ec, err := ch.SubscribeChan(ctx, runtimeevents.SubscribeOptions{
					Name:   "gateway-sse",
					Buffer: 128,
				})
				if err == nil {
					sub = s
					eventCh = ec
					defer func() { _ = sub.Close() }()
				}
			}
		}

		keepalive := time.NewTicker(sseKeepaliveInterval)
		defer keepalive.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-keepalive.C:
				if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
					return
				}
				flusher.Flush()
			case evt, ok := <-eventCh:
				if !ok {
					eventCh = nil
					continue
				}
				data, err := json.Marshal(evt)
				if err != nil {
					continue
				}
				if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evt.Kind, data); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	})
}

func newInternalLogsStreamHandler(logFilePath, authToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !authorizeInternalBearer(r, authToken) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		tailLines := parseTailParam(r.URL.Query().Get("tail"))
		flusher, ok := prepareSSE(w)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		ctx := r.Context()
		var offset int64
		if initial, nextOffset, err := readLastLines(logFilePath, tailLines); err == nil {
			offset = nextOffset
			for _, line := range initial {
				if !writeSSEDataLine(w, flusher, line) {
					return
				}
			}
		}

		poll := time.NewTicker(logTailPollInterval)
		defer poll.Stop()
		keepalive := time.NewTicker(sseKeepaliveInterval)
		defer keepalive.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-keepalive.C:
				if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
					return
				}
				flusher.Flush()
			case <-poll.C:
				lines, nextOffset, err := readAppendedLines(logFilePath, offset)
				if err != nil {
					continue
				}
				offset = nextOffset
				for _, line := range lines {
					if !writeSSEDataLine(w, flusher, line) {
						return
					}
				}
			}
		}
	})
}

func newInternalUsageSummaryHandler(agentLoop *agent.AgentLoop, authToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !authorizeInternalBearer(r, authToken) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		window := strings.TrimSpace(r.URL.Query().Get("window"))
		if window == "" {
			window = "24h"
		}

		var (
			summary *usage.Summary
			err     error
		)
		if agentLoop != nil && agentLoop.UsageLedger() != nil {
			summary, err = agentLoop.UsageLedger().QuerySummary(r.Context(), window)
		} else {
			summary, err = usage.QuerySummaryFromFile(r.Context(), usage.DefaultDBPath(config.GetHome()), window)
		}
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(summary)
	})
}

func parseTailParam(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultLogTailLines
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return defaultLogTailLines
	}
	if n > maxLogTailLines {
		return maxLogTailLines
	}
	return n
}

func writeSSEDataLine(w io.Writer, flusher http.Flusher, line string) bool {
	payload, err := json.Marshal(line)
	if err != nil {
		return true
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
		return false
	}
	flusher.Flush()
	return true
}

func gatewayLogFilePath() string {
	return filepath.Join(config.GetHome(), logPath, logFile)
}

func readLastLines(path string, maxLines int) ([]string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	size := info.Size()
	if maxLines <= 0 {
		return nil, size, nil
	}

	var buf []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		buf = append(buf, line)
		if len(buf) > maxLines {
			buf = buf[1:]
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		return buf, size, err
	}
	return buf, size, nil
}

func readAppendedLines(path string, offset int64) ([]string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, offset, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, offset, err
	}
	if info.Size() < offset {
		// File was truncated or rotated; start from beginning.
		offset = 0
	}
	if info.Size() == offset {
		return nil, offset, nil
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}

	var lines []string
	reader := bufio.NewReader(f)
	consumed := offset
	for {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 {
			if strings.HasSuffix(line, "\n") {
				consumed += int64(len(line))
				lines = append(lines, strings.TrimRight(line, "\r\n"))
			} else if readErr == io.EOF {
				// Partial trailing line not yet terminated by newline; retry on next tick.
				break
			}
		}
		if readErr != nil {
			break
		}
	}
	return lines, consumed, nil
}
