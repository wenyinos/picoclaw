package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestDecodeJSONBodyRejectsOversizedWith413(t *testing.T) {
	body := `{"name":"` + strings.Repeat("a", 64) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	rec := httptest.NewRecorder()

	_, err := decodeJSONBody[map[string]string](rec, req, 16)
	if err == nil {
		t.Fatal("expected error for oversized body")
	}
	if !isBodyTooLarge(err) {
		t.Fatalf("expected MaxBytesError, got %T: %v", err, err)
	}
	writeBodyDecodeError(rec, err)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestMemoryForgetAndReplayAcceptChunkedBody(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("PICOCLAW_HOME", tmpHome)
	cfgPath := filepath.Join(tmpHome, "config.json")
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = filepath.Join(tmpHome, "workspace")
	cfg.Memory.DBPath = "memory/memory.db"
	if err := config.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	h := NewHandler(cfgPath)

	// ContentLength == -1 simulates chunked transfer encoding.
	forgetReq := httptest.NewRequest(
		http.MethodPost,
		"/api/memory/entries/nonexistent/forget",
		io.NopCloser(strings.NewReader(`{"confirm":true}`)),
	)
	forgetReq.ContentLength = -1
	forgetReq.SetPathValue("id", "nonexistent")
	forgetRec := httptest.NewRecorder()
	h.handleMemoryForgetEntry(forgetRec, forgetReq)
	if forgetRec.Code != http.StatusBadRequest {
		t.Fatalf(
			"forget chunked status = %d, want %d (body=%s)",
			forgetRec.Code,
			http.StatusBadRequest,
			forgetRec.Body.String(),
		)
	}
	if !strings.Contains(forgetRec.Body.String(), "expected_revision") {
		t.Fatalf("expected chunked body to be parsed and require expected_revision, got %s", forgetRec.Body.String())
	}

	replayReq := httptest.NewRequest(
		http.MethodPost,
		"/api/memory/ledger/replay",
		io.NopCloser(strings.NewReader(`{"dry_run":true}`)),
	)
	replayReq.ContentLength = -1
	replayRec := httptest.NewRecorder()
	h.handleMemoryLedgerReplay(replayRec, replayReq)
	if replayRec.Code != http.StatusOK {
		t.Fatalf(
			"replay chunked status = %d, want %d (body=%s)",
			replayRec.Code,
			http.StatusOK,
			replayRec.Body.String(),
		)
	}
}

func TestVersionResolveLeaderPanicAndCancelDoNotDeadlock(t *testing.T) {
	origFind := findPicoclawBinaryForInfo
	origRun := runPicoclawVersionOutput
	origState := currentGatewayVersionState
	t.Cleanup(func() {
		findPicoclawBinaryForInfo = origFind
		runPicoclawVersionOutput = origRun
		currentGatewayVersionState = origState
		versionInfoCache.resetForTest()
	})
	versionInfoCache.resetForTest()

	findPicoclawBinaryForInfo = func() string { return "/bin/picoclaw" }
	currentGatewayVersionState = func() (int, bool) { return 4242, true }

	started := make(chan struct{})
	release := make(chan struct{})
	runPicoclawVersionOutput = func(ctx context.Context, _ string) (string, error) {
		close(started)
		<-release
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "picoclaw 1.2.3 (git: abcdef0)", nil
	}

	h := NewHandler(filepath.Join(t.TempDir(), "config.json"))
	reqCtx, cancel := context.WithCancel(context.Background())
	done := make(chan systemVersionResponse, 1)
	go func() {
		done <- h.resolveSystemVersionInfo(reqCtx)
	}()

	<-started
	cancel()
	// Release after the caller's request context is already canceled; the probe
	// must still finish cleanly with the independent context and not deadlock.
	close(release)

	select {
	case got := <-done:
		if got.Version != "1.2.3" {
			t.Fatalf("version = %q, want %q", got.Version, "1.2.3")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("resolveSystemVersionInfo timed out")
	}

	// Simulate leader panic and confirm inflightCh is closed.
	versionInfoCache.resetForTest()
	runPicoclawVersionOutput = func(context.Context, string) (string, error) {
		panic("probe panic")
	}
	didPanic := false
	func() {
		defer func() {
			if recover() != nil {
				didPanic = true
			}
		}()
		_ = h.resolveSystemVersionInfo(context.Background())
	}()
	if !didPanic {
		t.Fatal("expected panic from probe")
	}
	// Subsequent call must acquire leader without blocking.
	runPicoclawVersionOutput = func(context.Context, string) (string, error) {
		return "picoclaw 1.2.4 (git: 1234567)", nil
	}
	got := h.resolveSystemVersionInfo(context.Background())
	if got.Version != "1.2.4" {
		t.Fatalf("post-panic version = %q, want %q", got.Version, "1.2.4")
	}
}

func TestHandleUpdateRejectsConcurrentRequestsWith409(t *testing.T) {
	origUpdate := applyOfficialUpdate
	t.Cleanup(func() { applyOfficialUpdate = origUpdate })

	started := make(chan struct{})
	release := make(chan struct{})
	applyOfficialUpdate = func(_, _ string) error {
		close(started)
		<-release
		return nil
	}

	h := NewHandler(filepath.Join(t.TempDir(), "config.json"))
	firstDone := make(chan int, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/update", bytes.NewReader([]byte(`{"channel":"stable"}`)))
		rec := httptest.NewRecorder()
		h.handleUpdate(rec, req)
		firstDone <- rec.Code
	}()

	<-started
	secondReq := httptest.NewRequest(http.MethodPost, "/api/update", bytes.NewReader([]byte(`{"channel":"stable"}`)))
	secondRec := httptest.NewRecorder()
	h.handleUpdate(secondRec, secondReq)
	if secondRec.Code != http.StatusConflict {
		t.Fatalf("concurrent status = %d, want %d", secondRec.Code, http.StatusConflict)
	}
	close(release)

	if code := <-firstDone; code != http.StatusOK {
		t.Fatalf("first status = %d, want %d", code, http.StatusOK)
	}
}

func TestNormalizeImportedSkillContentTruncatesDescriptionByRune(t *testing.T) {
	longDesc := strings.Repeat("你", 1200)
	input := []byte("---\nname: test-skill\ndescription: " + longDesc + "\n---\n\nbody\n")
	out := normalizeImportedSkillContent(input, "test-skill")
	if !utf8.Valid(out) {
		t.Fatal("normalized skill content contains invalid UTF-8")
	}
}
