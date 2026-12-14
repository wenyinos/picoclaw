package asr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/logger"
)

func TestSpeechAccumulatorByteLimitTruncatesAndCloses(t *testing.T) {
	acc := &speechAccumulator{sampleRate: 48000}
	if err := acc.Push(bus.AudioChunk{Sequence: 1, Timestamp: 0, SampleRate: 48000, Data: make([]byte, 1024)}); err != nil {
		t.Fatalf("first Push: %v", err)
	}
	remaining := maxVoiceSegmentBytes - 1024
	if err := acc.Push(bus.AudioChunk{Sequence: 2, Timestamp: 960, SampleRate: 48000, Data: make([]byte, remaining)}); err != nil {
		t.Fatalf("boundary Push: %v", err)
	}
	err := acc.Push(bus.AudioChunk{Sequence: 3, Timestamp: 1920, SampleRate: 48000, Data: []byte{1}})
	if !errors.Is(err, errVoiceSegmentLimit) {
		t.Fatalf("Push err = %v, want errVoiceSegmentLimit", err)
	}
	bytes, _ := acc.stats()
	if bytes != maxVoiceSegmentBytes {
		t.Fatalf("bytes = %d, want %d (chunk over limit not written)", bytes, maxVoiceSegmentBytes)
	}
	if !acc.closed || !strings.Contains(acc.reason(), "byte limit") {
		t.Fatalf("closed=%v reason=%q", acc.closed, acc.reason())
	}
}

func TestSpeechAccumulatorDurationLimitTruncatesAndCloses(t *testing.T) {
	acc := &speechAccumulator{sampleRate: 48000}
	push := func(ts uint32) error {
		return acc.Push(bus.AudioChunk{
			Timestamp:  ts,
			SampleRate: 48000,
			Data:       []byte{0xF8, 0xFF, 0xFE},
		})
	}
	if err := push(0); err != nil {
		t.Fatal(err)
	}
	if err := push(48000 * 30); err != nil {
		t.Fatalf("30s Push: %v", err)
	}
	if err := push(48000 * 60); err != nil {
		t.Fatalf("60s boundary Push: %v", err)
	}
	err := push(48000*60 + 1)
	if !errors.Is(err, errVoiceSegmentLimit) {
		t.Fatalf("Push err = %v, want errVoiceSegmentLimit", err)
	}
	_, duration := acc.stats()
	if duration != maxVoiceSegmentDuration {
		t.Fatalf("duration = %v, want %v", duration, maxVoiceSegmentDuration)
	}
	if !acc.closed || !strings.Contains(acc.reason(), "duration limit") {
		t.Fatalf("closed=%v reason=%q", acc.closed, acc.reason())
	}
}

type blockingTranscriber struct {
	active  atomic.Int32
	maxSeen atomic.Int32
	started chan struct{}
	release chan struct{}
	done    chan struct{}
}

func (b *blockingTranscriber) Name() string { return "blocking" }

func (b *blockingTranscriber) Transcribe(ctx context.Context, _ string) (*TranscriptionResponse, error) {
	cur := b.active.Add(1)
	for {
		prev := b.maxSeen.Load()
		if cur <= prev || b.maxSeen.CompareAndSwap(prev, cur) {
			break
		}
	}
	select {
	case b.started <- struct{}{}:
	default:
	}
	select {
	case <-b.release:
	case <-ctx.Done():
		b.active.Add(-1)
		return nil, ctx.Err()
	}
	b.active.Add(-1)
	select {
	case b.done <- struct{}{}:
	default:
	}
	return &TranscriptionResponse{Text: "ok"}, nil
}

func newTestAgentAccumulator(t *testing.T, agent *Agent, sessionID, speakerID string) *speechAccumulator {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, sessionID+"_"+speakerID+".ogg")
	if err := os.WriteFile(path, []byte("voice-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	acc := &speechAccumulator{
		file:        path,
		lastAudioAt: time.Now().Add(-2 * time.Second),
		chatID:      "chat",
		speakerID:   speakerID,
		sessionID:   sessionID,
		channel:     "discord",
	}
	key := sessionID + "_" + speakerID
	agent.mu.Lock()
	agent.sessions[key] = acc
	agent.mu.Unlock()
	return acc
}

func TestAgentWorkerPoolBoundsConcurrency(t *testing.T) {
	mb := bus.NewMessageBus()
	defer mb.Close()

	bt := &blockingTranscriber{
		started: make(chan struct{}, 8),
		release: make(chan struct{}),
		done:    make(chan struct{}, 8),
	}
	agent := NewAgent(mb, bt)
	defer agent.shutdown()

	const total = 6
	for i := range total {
		newTestAgentAccumulator(t, agent, "sess", string(rune('a'+i)))
	}
	agent.checkSilence(context.Background())

	for range defaultTranscriptionWorkers {
		select {
		case <-bt.started:
		case <-time.After(time.Second):
			t.Fatal("worker did not start transcription")
		}
	}
	time.Sleep(50 * time.Millisecond)
	if got := bt.maxSeen.Load(); got > int32(defaultTranscriptionWorkers) {
		t.Fatalf("max concurrent transcriptions = %d, want <= %d", got, defaultTranscriptionWorkers)
	}
	close(bt.release)
	for range total {
		select {
		case <-bt.done:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for transcriptions to finish")
		}
	}
}

func TestAgentQueueFullDropsWithoutBlockingAndCleansUp(t *testing.T) {
	mb := bus.NewMessageBus()
	defer mb.Close()

	bt := &blockingTranscriber{
		started: make(chan struct{}, 4),
		release: make(chan struct{}),
		done:    make(chan struct{}, 4),
	}
	agent := NewAgent(mb, bt)
	defer func() {
		close(bt.release)
		agent.shutdown()
	}()

	// Keep both workers busy first.
	for i := range defaultTranscriptionWorkers {
		acc := newTestAgentAccumulator(t, agent, "busy", string(rune('a'+i)))
		agent.enqueue(acc, "test")
	}
	for range defaultTranscriptionWorkers {
		select {
		case <-bt.started:
		case <-time.After(time.Second):
			t.Fatal("worker did not block on transcriber")
		}
	}

	// Fill the bounded queue.
	for i := range defaultTranscriptionQueue {
		acc := newTestAgentAccumulator(t, agent, "queued", string(rune('a'+i)))
		agent.enqueue(acc, "test")
	}
	rejected := newTestAgentAccumulator(t, agent, "rejected", "a")
	start := time.Now()
	agent.enqueue(rejected, "test")
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("queue-full enqueue blocked for %v", elapsed)
	}
	if _, err := os.Stat(rejected.file); !os.IsNotExist(err) {
		t.Fatalf("rejected utterance file should be cleaned up, stat err = %v", err)
	}
}

func TestAgentCancellationCleansSessionsAndTempDir(t *testing.T) {
	mb := bus.NewMessageBus()
	defer mb.Close()

	agent := NewAgent(mb, &fakeTranscriber{text: "ok"})
	ctx, cancel := context.WithCancel(context.Background())
	agent.Start(ctx)

	chunk := bus.AudioChunk{
		SessionID:  "sess",
		SpeakerID:  "speaker",
		ChatID:     "chat",
		Channel:    "discord",
		Sequence:   1,
		Timestamp:  1,
		SampleRate: 48000,
		Channels:   2,
		Format:     "opus",
		Data:       []byte{0xF8, 0xFF, 0xFE},
	}
	agent.handleChunk(chunk)

	agent.mu.Lock()
	acc := agent.sessions["sess_speaker"]
	tempDir := agent.tempDir
	agent.mu.Unlock()
	if acc == nil || acc.file == "" {
		t.Fatal("expected active session with temp file")
	}
	if info, err := os.Stat(acc.file); err != nil {
		t.Fatalf("stat temp file: %v", err)
	} else if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("temp file permissions = %o, want private", info.Mode().Perm())
	}
	if info, err := os.Stat(tempDir); err != nil {
		t.Fatalf("stat temp dir: %v", err)
	} else if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("temp dir permissions = %o, want 0700", info.Mode().Perm())
	}

	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, fileErr := os.Stat(acc.file)
		_, dirErr := os.Stat(tempDir)
		agent.mu.Lock()
		active := len(agent.sessions)
		agent.mu.Unlock()
		if os.IsNotExist(fileErr) && os.IsNotExist(dirErr) && active == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("cancellation did not clean up voice session, temp file, or temp directory")
}

func TestAgentTranscriptionDerivesTimeout(t *testing.T) {
	mb := bus.NewMessageBus()
	defer mb.Close()

	var hadDeadline atomic.Bool
	tr := transcriberFunc(func(ctx context.Context, _ string) (*TranscriptionResponse, error) {
		_, ok := ctx.Deadline()
		hadDeadline.Store(ok)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	agent := NewAgent(mb, tr)
	agent.transcriptTimeout = 50 * time.Millisecond
	defer agent.shutdown()

	path := filepath.Join(t.TempDir(), "timeout.ogg")
	if err := os.WriteFile(path, []byte("voice"), 0o600); err != nil {
		t.Fatal(err)
	}
	acc := &speechAccumulator{file: path, chatID: "chat", speakerID: "sp", sessionID: "s"}
	start := time.Now()
	agent.processUtterance(context.Background(), acc)
	if time.Since(start) > time.Second {
		t.Fatalf("transcription did not honor derived timeout: %v", time.Since(start))
	}
	if !hadDeadline.Load() {
		t.Fatal("transcriber did not receive a deadline context")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("temp file not removed after timeout: %v", err)
	}
}

type transcriberFunc func(context.Context, string) (*TranscriptionResponse, error)

func (f transcriberFunc) Name() string { return "func" }

func (f transcriberFunc) Transcribe(ctx context.Context, path string) (*TranscriptionResponse, error) {
	return f(ctx, path)
}

func TestAgentLogsDoNotContainTranscriptText(t *testing.T) {
	mb := bus.NewMessageBus()
	defer mb.Close()

	logPath := filepath.Join(t.TempDir(), "asr.log")
	if err := logger.EnableFileLogging(logPath); err != nil {
		t.Fatalf("EnableFileLogging: %v", err)
	}
	defer logger.DisableFileLogging()

	const secret = "SECRET_TRANSCRIPT_BODY_123"
	agent := NewAgent(mb, &fakeTranscriber{text: secret})
	defer agent.shutdown()

	path := filepath.Join(t.TempDir(), "voice.ogg")
	if err := os.WriteFile(path, []byte("voice-audio-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	acc := &speechAccumulator{file: path, chatID: "chat", speakerID: "sp", sessionID: "s", channel: "discord"}
	agent.processUtterance(context.Background(), acc)

	logged, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("ReadFile(log): %v", err)
	}
	if strings.Contains(string(logged), secret) {
		t.Fatalf("log output leaked transcript text: %s", logged)
	}
	if !strings.Contains(string(logged), "Transcription completed") {
		t.Fatalf("expected transcription log entry, got: %s", logged)
	}
	if !strings.Contains(string(logged), "\"hash\"") || !strings.Contains(string(logged), "\"bytes\"") {
		t.Fatalf("expected file metadata in log, got: %s", logged)
	}
}
