package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/audio/asr"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	asrMediaTokenBytes  = 32
	asrMediaTTL         = 30 * time.Minute
	asrMediaMaxEntries  = 256
	asrMediaCleanupEach = 8
)

type asrMediaEntry struct {
	path      string
	expiresAt time.Time
}

// asrMediaBridge exposes short-lived signed URLs for local audio files so the
// remote speech provider can fetch them. Entries are in-memory only and expire
// after 30 minutes; tokens are never logged.
type asrMediaBridge struct {
	mu        sync.Mutex
	publicURL string
	entries   map[string]asrMediaEntry
	now       func() time.Time
}

func newASRMediaBridge(publicBaseURL string) *asrMediaBridge {
	base := strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")
	if base == "" {
		return nil
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return nil
	}
	return &asrMediaBridge{
		publicURL: base,
		entries:   make(map[string]asrMediaEntry),
		now:       time.Now,
	}
}

func (b *asrMediaBridge) Register(localPath string) (string, error) {
	if b == nil {
		return "", fmt.Errorf("speech public_base_url is not configured")
	}
	info, err := os.Lstat(localPath)
	if err != nil {
		return "", fmt.Errorf("audio file is not accessible: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("audio path must be a regular file")
	}
	var tokenBytes [asrMediaTokenBytes]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return "", fmt.Errorf("create media token: %w", err)
	}
	token := hex.EncodeToString(tokenBytes[:])
	b.mu.Lock()
	b.gcLocked()
	b.entries[token] = asrMediaEntry{
		path:      localPath,
		expiresAt: b.nowLocked().Add(asrMediaTTL),
	}
	if len(b.entries) > asrMediaMaxEntries {
		b.pruneOldestLocked()
	}
	b.mu.Unlock()
	return b.publicURL + "/api/asr-media/" + token, nil
}

func (b *asrMediaBridge) resolve(token string) (string, bool) {
	if b == nil {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	entry, ok := b.entries[token]
	if !ok {
		return "", false
	}
	if b.nowLocked().After(entry.expiresAt) {
		delete(b.entries, token)
		return "", false
	}
	return entry.path, true
}

func (b *asrMediaBridge) serveHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/asr-media/"))
	if token == "" {
		http.NotFound(w, r)
		return
	}
	localPath, ok := b.resolve(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(localPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	contentType := mime.TypeByExtension(strings.ToLower(filepath.Ext(localPath)))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	filename := filepath.Base(localPath)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filename, info.ModTime(), file)
}

// FileLinkResolver adapts the bridge to the ASR FileLinkResolver signature.
func (b *asrMediaBridge) FileLinkResolver() func(ctx context.Context, localPath string) (string, error) {
	if b == nil {
		return nil
	}
	return func(_ context.Context, localPath string) (string, error) {
		return b.Register(localPath)
	}
}

func (b *asrMediaBridge) nowLocked() time.Time {
	if b.now != nil {
		return b.now()
	}
	return time.Now()
}

func (b *asrMediaBridge) gcLocked() {
	now := b.nowLocked()
	for token, entry := range b.entries {
		if now.After(entry.expiresAt) {
			delete(b.entries, token)
		}
	}
}

func (b *asrMediaBridge) pruneOldestLocked() {
	for len(b.entries) > asrMediaMaxEntries {
		var oldestToken string
		var oldest time.Time
		for token, entry := range b.entries {
			if oldestToken == "" || entry.expiresAt.Before(oldest) {
				oldestToken = token
				oldest = entry.expiresAt
			}
		}
		if oldestToken == "" {
			return
		}
		delete(b.entries, oldestToken)
	}
}

// registerASRMediaBridge mounts the signed media route on the gateway mux and
// returns the bridge for resolver injection.
func registerASRMediaBridge(cfg *config.Config, register func(pattern string, handler http.Handler)) *asrMediaBridge {
	if cfg == nil || !cfg.Tools.TranscribeAudio.Enabled {
		return nil
	}
	active := strings.TrimSpace(cfg.Tools.TranscribeAudio.ActiveProvider)
	if active == "" {
		return nil
	}
	profile, ok := cfg.Tools.TranscribeAudio.Providers[active]
	if !ok {
		return nil
	}
	bridge := newASRMediaBridge(profile.PublicBaseURL)
	if bridge == nil {
		return nil
	}
	if register != nil {
		handler := http.HandlerFunc(bridge.serveHTTP)
		register("/api/asr-media/", handler)
		logger.InfoCF("voice", "Speech media bridge enabled", map[string]any{
			"provider": active,
		})
	}
	return bridge
}

// buildGatewayTranscriber constructs the configured transcriber, injecting the
// signed media bridge when the TeleAI ASR provider is active.
func buildGatewayTranscriber(cfg *config.Config, bridge *asrMediaBridge) asr.Transcriber {
	if bridge != nil {
		if tr := asr.NewTeleAITranscriberFromConfig(cfg, bridge.FileLinkResolver()); tr != nil {
			return tr
		}
	}
	return asr.DetectTranscriber(cfg)
}
