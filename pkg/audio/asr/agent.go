package asr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v3/pkg/media/oggwriter"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	maxVoiceSegmentBytes        int64 = 2 << 20
	maxVoiceSegmentDuration           = 60 * time.Second
	maxActiveVoiceSessions            = 32
	defaultTranscriptionWorkers       = 2
	defaultTranscriptionQueue         = 16
	defaultTranscriptionTimeout       = 60 * time.Second
	defaultSilenceTimeout             = 1500 * time.Millisecond
)

var errVoiceSegmentLimit = errors.New("voice segment limit reached")

type speechAccumulator struct {
	writer      *oggwriter.OggWriter
	file        string
	lastAudioAt time.Time
	mu          sync.Mutex
	closed      bool
	closeReason string
	chatID      string
	speakerID   string
	sessionID   string
	channel     string

	bytes         int64
	duration      time.Duration
	hasTimestamp  bool
	lastTimestamp uint32
	sampleRate    uint32
}

func (a *speechAccumulator) Push(chunk bus.AudioChunk) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.closed {
		return nil
	}

	sampleRate := a.sampleRate
	if sampleRate == 0 {
		if chunk.SampleRate > 0 {
			sampleRate = uint32(chunk.SampleRate)
		} else {
			sampleRate = 48000
		}
		a.sampleRate = sampleRate
	}

	var chunkDuration time.Duration
	if a.hasTimestamp {
		delta := chunk.Timestamp - a.lastTimestamp
		if delta > 0 {
			chunkDuration = time.Duration(delta) * time.Second / time.Duration(sampleRate)
			if chunkDuration > maxVoiceSegmentDuration*2 {
				chunkDuration = maxVoiceSegmentDuration * 2
			}
		}
	}
	chunkBytes := int64(len(chunk.Data))
	if a.bytes+chunkBytes > maxVoiceSegmentBytes ||
		a.duration+chunkDuration > maxVoiceSegmentDuration {
		a.closed = true
		if a.duration+chunkDuration > maxVoiceSegmentDuration {
			a.closeReason = "duration limit reached"
		} else {
			a.closeReason = "byte limit reached"
		}
		if a.writer != nil {
			_ = a.writer.Close()
		}
		return fmt.Errorf("%w: %s", errVoiceSegmentLimit, a.closeReason)
	}

	a.lastAudioAt = time.Now()

	pkt := &rtp.Packet{
		Header: rtp.Header{
			SequenceNumber: uint16(chunk.Sequence),
			Timestamp:      chunk.Timestamp,
			SSRC:           1, // Stable arbitrary dummy
		},
		Payload: chunk.Data,
	}

	if a.writer != nil {
		if err := a.writer.WriteRTP(pkt); err != nil {
			logger.ErrorCF("voice-agent", "Failed to write RTP", map[string]any{"error": err})
			a.closed = true
			a.closeReason = "write failed"
			return err
		}
	}
	a.hasTimestamp = true
	a.lastTimestamp = chunk.Timestamp
	a.bytes += chunkBytes
	a.duration += chunkDuration
	return nil
}

func (a *speechAccumulator) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.closed {
		if a.writer != nil {
			_ = a.writer.Close()
		}
		a.closed = true
	}
}

func (a *speechAccumulator) stats() (int64, time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.bytes, a.duration
}

func (a *speechAccumulator) reason() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closeReason
}

type utteranceJob struct {
	acc    *speechAccumulator
	reason string
}

type Agent struct {
	bus         *bus.MessageBus
	transcriber Transcriber

	mu       sync.Mutex
	sessions map[string]*speechAccumulator // keyed by sessionID_speakerID
	tempDir  string
	closed   bool

	jobs              chan utteranceJob
	workerCtx         context.Context
	workerCancel      context.CancelFunc
	workersOnce       sync.Once
	wg                sync.WaitGroup
	shutdownOnce      sync.Once
	transcriptTimeout time.Duration
}

func NewAgent(mb *bus.MessageBus, t Transcriber) *Agent {
	workerCtx, cancel := context.WithCancel(context.Background())
	a := &Agent{
		bus:               mb,
		transcriber:       t,
		sessions:          make(map[string]*speechAccumulator),
		jobs:              make(chan utteranceJob, defaultTranscriptionQueue),
		workerCtx:         workerCtx,
		workerCancel:      cancel,
		transcriptTimeout: defaultTranscriptionTimeout,
	}
	a.startWorkers()
	return a
}

func (a *Agent) startWorkers() {
	a.workersOnce.Do(func() {
		for range defaultTranscriptionWorkers {
			a.wg.Add(1)
			go a.worker()
		}
	})
}

func (a *Agent) worker() {
	defer a.wg.Done()
	for {
		select {
		case <-a.workerCtx.Done():
			return
		case job := <-a.jobs:
			a.processUtteranceWithReason(a.workerCtx, job.acc, job.reason)
		}
	}
}

func (a *Agent) Start(ctx context.Context) {
	logger.InfoCF("voice-agent", "Started Voice Agent orchestrator", nil)
	go a.listenChunks(ctx)
	go a.vadTick(ctx)

	go func() {
		<-ctx.Done()
		a.shutdown()
	}()
}

func (a *Agent) shutdown() {
	a.shutdownOnce.Do(func() {
		a.workerCancel()

		a.mu.Lock()
		a.closed = true
		sessions := make([]*speechAccumulator, 0, len(a.sessions))
		for key, acc := range a.sessions {
			sessions = append(sessions, acc)
			delete(a.sessions, key)
		}
		tempDir := a.tempDir
		a.tempDir = ""
		a.mu.Unlock()

		for _, acc := range sessions {
			a.cleanupAccumulator(acc)
		}
		for {
			select {
			case job := <-a.jobs:
				if job.acc != nil {
					a.cleanupAccumulator(job.acc)
				}
			default:
				goto drained
			}
		}
	drained:
		// Remove the private temp directory even if a running transcription
		// ignores context cancellation, so shutdown never leaves audio behind.
		if tempDir != "" {
			if err := os.RemoveAll(tempDir); err != nil && !os.IsNotExist(err) {
				logger.WarnCF("voice-agent", "Failed to remove temporary voice directory", map[string]any{
					"error": err.Error(),
				})
			}
		}
		a.wg.Wait()
		logger.InfoCF("voice-agent", "Cleaned up voice sessions on shutdown", nil)
	})
}

func (a *Agent) listenChunks(ctx context.Context) {
	chunks := a.bus.AudioChunksChan()
	for {
		select {
		case <-ctx.Done():
			return
		case chunk, ok := <-chunks:
			if !ok {
				return
			}
			a.handleChunk(chunk)
		}
	}
}

func (a *Agent) handleChunk(chunk bus.AudioChunk) {
	// Only accept Opus-encoded audio
	if chunk.Format != "opus" {
		logger.DebugCF("voice-agent", "Ignoring unsupported audio format", map[string]any{"format": chunk.Format})
		return
	}

	key := fmt.Sprintf("%s_%s", chunk.SessionID, chunk.SpeakerID)

	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	acc, exists := a.sessions[key]
	if !exists {
		if len(a.sessions) >= maxActiveVoiceSessions {
			active := len(a.sessions)
			a.mu.Unlock()
			logger.WarnCF("voice-agent", "Active voice session limit reached", map[string]any{
				"active": active,
				"max":    maxActiveVoiceSessions,
			})
			return
		}
		var err error
		acc, err = a.newAccumulatorLocked(key, chunk)
		if err != nil {
			a.mu.Unlock()
			logger.ErrorCF("voice-agent", "Failed to create OggWriter", map[string]any{"error": err})
			return
		}
		a.sessions[key] = acc
		logger.DebugCF("voice-agent", "Started accumulating voice", map[string]any{
			"key":  key,
			"file": filepath.Base(acc.file),
		})
	}
	a.mu.Unlock()

	if err := acc.Push(chunk); err != nil {
		bytes, duration := acc.stats()
		if errors.Is(err, errVoiceSegmentLimit) {
			logger.WarnCF("voice-agent", "Voice segment limit reached", map[string]any{
				"key":      key,
				"file":     filepath.Base(acc.file),
				"bytes":    bytes,
				"duration": duration.String(),
				"reason":   err.Error(),
			})
			a.finishAccumulator(key, acc, "limit")
			return
		}
		logger.ErrorCF("voice-agent", "Failed to write voice segment", map[string]any{
			"file":   filepath.Base(acc.file),
			"bytes":  bytes,
			"reason": err.Error(),
		})
		a.discardAccumulator(key, acc)
	}
}

func (a *Agent) newAccumulatorLocked(
	key string,
	chunk bus.AudioChunk,
) (*speechAccumulator, error) {
	if a.tempDir == "" {
		dir, err := os.MkdirTemp("", "picoclaw-voice-*")
		if err != nil {
			return nil, err
		}
		_ = os.Chmod(dir, 0o700)
		a.tempDir = dir
	}

	sum := sha256.Sum256([]byte(key))
	filename := filepath.Join(
		a.tempDir,
		fmt.Sprintf("voice_%s_%d.ogg", hex.EncodeToString(sum[:8]), time.Now().UnixNano()),
	)
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	if closeErr := file.Close(); closeErr != nil {
		_ = os.Remove(filename)
		return nil, closeErr
	}

	sampleRate := chunk.SampleRate
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	channels := chunk.Channels
	if channels <= 0 {
		channels = 2
	}
	writer, err := oggwriter.New(filename, uint32(sampleRate), uint16(channels))
	if err != nil {
		_ = os.Remove(filename)
		return nil, err
	}

	return &speechAccumulator{
		writer:      writer,
		file:        filename,
		lastAudioAt: time.Now(),
		chatID:      chunk.ChatID,
		speakerID:   chunk.SpeakerID,
		sessionID:   chunk.SessionID,
		channel:     chunk.Channel,
		sampleRate:  uint32(sampleRate),
	}, nil
}

func (a *Agent) vadTick(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.checkSilence(ctx)
		}
	}
}

func (a *Agent) checkSilence(_ context.Context) {
	a.mu.Lock()
	now := time.Now()
	var finished []*speechAccumulator

	for key, acc := range a.sessions {
		acc.mu.Lock()
		last := acc.lastAudioAt
		closed := acc.closed
		acc.mu.Unlock()

		if closed || now.Sub(last) > defaultSilenceTimeout {
			delete(a.sessions, key)
			finished = append(finished, acc)
		}
	}
	a.mu.Unlock()

	for _, acc := range finished {
		acc.Close()
		reason := acc.reason()
		if reason == "" {
			reason = "silence"
		}
		a.enqueue(acc, reason)
	}
}

func (a *Agent) finishAccumulator(key string, acc *speechAccumulator, reason string) {
	a.mu.Lock()
	current, ok := a.sessions[key]
	if ok && current == acc {
		delete(a.sessions, key)
	} else {
		ok = false
	}
	a.mu.Unlock()
	if !ok {
		return
	}
	acc.Close()
	a.enqueue(acc, reason)
}

func (a *Agent) discardAccumulator(key string, acc *speechAccumulator) {
	a.mu.Lock()
	if current, ok := a.sessions[key]; ok && current == acc {
		delete(a.sessions, key)
	}
	a.mu.Unlock()
	a.cleanupAccumulator(acc)
}

func (a *Agent) cleanupAccumulator(acc *speechAccumulator) {
	if acc == nil {
		return
	}
	acc.Close()
	if acc.file != "" {
		if err := os.Remove(acc.file); err != nil && !os.IsNotExist(err) {
			logger.WarnCF("voice-agent", "Failed to remove voice temporary file", map[string]any{
				"file":  filepath.Base(acc.file),
				"error": err.Error(),
			})
		}
	}
}

func (a *Agent) enqueue(acc *speechAccumulator, reason string) {
	if acc == nil {
		return
	}
	select {
	case <-a.workerCtx.Done():
		a.cleanupAccumulator(acc)
		logger.WarnCF("voice-agent", "Voice agent shutting down; dropping utterance", map[string]any{
			"file":   filepath.Base(acc.file),
			"reason": reason,
		})
		return
	default:
	}

	job := utteranceJob{acc: acc, reason: reason}
	select {
	case a.jobs <- job:
		logger.DebugCF("voice-agent", "Queued voice utterance for transcription", map[string]any{
			"file":   filepath.Base(acc.file),
			"reason": reason,
		})
	default:
		bytes, duration := acc.stats()
		logger.WarnCF("voice-agent", "Transcription queue full; dropping utterance", map[string]any{
			"file":     filepath.Base(acc.file),
			"bytes":    bytes,
			"duration": duration.String(),
			"reason":   reason,
		})
		a.cleanupAccumulator(acc)
	}
}

func (a *Agent) processUtterance(ctx context.Context, acc *speechAccumulator) {
	a.processUtteranceWithReason(ctx, acc, acc.reason())
}

func (a *Agent) processUtteranceWithReason(
	ctx context.Context,
	acc *speechAccumulator,
	reason string,
) {
	if acc == nil {
		return
	}
	acc.Close()
	defer func() {
		if acc.file != "" {
			if err := os.Remove(acc.file); err != nil && !os.IsNotExist(err) {
				logger.WarnCF("voice-agent", "Failed to remove transcribed voice file", map[string]any{
					"file":  filepath.Base(acc.file),
					"error": err.Error(),
				})
			}
		}
	}()

	bytes, duration := acc.stats()
	hash, fileSize := hashVoiceFile(acc.file)
	if bytes == 0 {
		bytes = fileSize
	}
	if reason == "" {
		reason = "silence"
	}

	logger.InfoCF("voice-agent", "User finished speaking, transcribing...", map[string]any{
		"file":     filepath.Base(acc.file),
		"bytes":    bytes,
		"duration": duration.String(),
		"hash":     hash,
		"reason":   reason,
	})

	if a.transcriber == nil {
		logger.ErrorCF("voice-agent", "No STT configured!", nil)
		return
	}

	timeout := a.transcriptTimeout
	if timeout <= 0 {
		timeout = defaultTranscriptionTimeout
	}
	transcribeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	res, err := a.transcriber.Transcribe(transcribeCtx, acc.file)
	if err != nil {
		logger.ErrorCF("voice-agent", "Transcription failed", map[string]any{
			"file":   filepath.Base(acc.file),
			"bytes":  bytes,
			"hash":   hash,
			"reason": reason,
			"error":  err,
		})
		return
	}

	if res.Text == "" {
		logger.DebugCF("voice-agent", "Ignored empty transcription", map[string]any{
			"file": filepath.Base(acc.file),
			"hash": hash,
		})
		return
	}

	logger.InfoCF("voice-agent", "Transcription completed", map[string]any{
		"file":           filepath.Base(acc.file),
		"bytes":          bytes,
		"duration":       duration.String(),
		"hash":           hash,
		"audio_duration": res.Duration,
		"reason":         reason,
	})

	channelType := acc.channel
	if channelType == "" {
		channelType = "discord" // fallback for legacy chunks
	}

	text := strings.ToLower(strings.TrimSpace(res.Text))
	if strings.Contains(text, "leave the voice channel") || strings.Contains(text, "leave voice") ||
		strings.Contains(text, "disconnect voice") || strings.Contains(text, "leave the channel") ||
		strings.Contains(text, "leave channel") {
		logger.InfoCF("voice-agent", "Voice command triggered: leave", nil)
		if err := a.bus.PublishVoiceControl(ctx, bus.VoiceControl{
			SessionID: acc.sessionID,
			Type:      "command",
			Action:    "leave",
		}); err != nil {
			logger.ErrorCF("voice-agent", "Failed to publish leave control", map[string]any{"error": err})
		}
		if err := a.bus.PublishOutbound(ctx, bus.OutboundMessage{
			Context: bus.NewOutboundContext(channelType, acc.chatID, ""),
			Content: "Goodbye! Leaving the voice channel.",
		}); err != nil {
			logger.ErrorCF("voice-agent", "Failed to publish goodbye message", map[string]any{"error": err})
		}
		return
	}

	oralPrompt := "\n\n[SYSTEM]: The user just spoke this to you over voice chat. Please reply in a highly concise, conversational, oral style suitable for text-to-speech. Do not use markdown, emojis, asterisks, or code blocks. Speak naturally."

	if err := a.bus.PublishInbound(ctx, bus.InboundMessage{
		Context: bus.InboundContext{
			Channel:  channelType,
			ChatID:   acc.chatID,
			ChatType: "channel",
			SenderID: acc.speakerID,
			Raw: map[string]string{
				"is_voice": "true",
			},
		},
		Content: res.Text + oralPrompt,
	}); err != nil {
		logger.ErrorCF("voice-agent", "Failed to publish inbound message", map[string]any{"error": err})
	}
}

func hashVoiceFile(path string) (string, int64) {
	if path == "" {
		return "", 0
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", n
	}
	return hex.EncodeToString(h.Sum(nil)), n
}
