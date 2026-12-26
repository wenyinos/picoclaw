package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sipeed/picoclaw/pkg/memory"
	ppid "github.com/sipeed/picoclaw/pkg/pid"
	"github.com/sipeed/picoclaw/pkg/providers"
)

func sessionMatchesQuery(item sessionListItem, sess sessionFile, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(item.ID), query) ||
		strings.Contains(strings.ToLower(item.Title), query) ||
		strings.Contains(strings.ToLower(item.Preview), query) ||
		strings.Contains(strings.ToLower(sess.Key), query) ||
		strings.Contains(strings.ToLower(sess.Summary), query) {
		return true
	}
	for _, msg := range sess.Messages {
		if strings.Contains(strings.ToLower(msg.Content), query) {
			return true
		}
	}
	return false
}

func (h *Handler) handleRenameSession(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.PathValue("id"))
	if sessionID == "" {
		http.Error(w, "missing session id", http.StatusBadRequest)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	defer func() { _ = r.Body.Close() }()

	var req struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	title := strings.TrimSpace(req.Title)
	if len([]rune(title)) > maxSessionTitleRunes*2 {
		title = truncateRunes(title, maxSessionTitleRunes*2)
	}

	dir, err := h.sessionsDir()
	if err != nil {
		http.Error(w, "failed to resolve sessions directory", http.StatusInternalServerError)
		return
	}
	memory.FlushDirectory(dir)

	ref, err := h.findPicoJSONLSession(dir, sessionID)
	if err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	base := filepath.Join(dir, sanitizeSessionKey(ref.Key))
	metaPath := base + ".meta.json"
	meta, err := h.readSessionMeta(metaPath, ref.Key)
	if err != nil {
		http.Error(w, "failed to read session metadata", http.StatusInternalServerError)
		return
	}
	meta.Title = title
	meta.UpdatedAt = time.Now().UTC()

	if err := writeSessionMetaAtomic(metaPath, meta); err != nil {
		http.Error(w, "failed to update session title", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    true,
		"id":    sessionID,
		"title": title,
	})
}

func (h *Handler) handleExportSession(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.PathValue("id"))
	if sessionID == "" {
		http.Error(w, "missing session id", http.StatusBadRequest)
		return
	}

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "md"
	}
	if format != "md" && format != "markdown" && format != "json" {
		http.Error(w, "unsupported export format", http.StatusBadRequest)
		return
	}

	dir, toolFeedbackMaxArgsLength, err := h.sessionRuntimeSettings()
	if err != nil {
		http.Error(w, "failed to resolve sessions directory", http.StatusInternalServerError)
		return
	}
	memory.FlushDirectory(dir)

	var sess sessionFile
	if ref, refErr := h.findPicoJSONLSession(dir, sessionID); refErr == nil {
		sess, err = h.readJSONLSession(dir, ref.Key)
	} else if legacyRef, legErr := h.findLegacyPicoSession(dir, sessionID); legErr == nil {
		sess, err = h.readLegacySession(legacyRef.Path)
	} else {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "failed to read session", http.StatusInternalServerError)
		return
	}

	safeName := sanitizeSessionKey(sessionID)
	if format == "json" {
		if cd := mime.FormatMediaType("attachment", map[string]string{"filename": safeName + ".json"}); cd != "" {
			w.Header().Set("Content-Disposition", cd)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":       sessionID,
			"title":    sess.Title,
			"summary":  sess.Summary,
			"created":  sess.Created.Format(time.RFC3339),
			"updated":  sess.Updated.Format(time.RFC3339),
			"messages": visibleSessionMessages(sess.Messages, toolFeedbackMaxArgsLength),
		})
		return
	}

	var b strings.Builder
	heading := strings.TrimSpace(sess.Title)
	if heading == "" {
		heading = "Session " + sessionID
	}
	b.WriteString("# ")
	b.WriteString(heading)
	b.WriteString("\n\n")
	if strings.TrimSpace(sess.Summary) != "" {
		b.WriteString("> ")
		b.WriteString(strings.ReplaceAll(strings.TrimSpace(sess.Summary), "\n", "\n> "))
		b.WriteString("\n\n")
	}
	for _, msg := range visibleSessionMessages(sess.Messages, toolFeedbackMaxArgsLength) {
		b.WriteString("## ")
		b.WriteString(msg.Role)
		if msg.ModelName != "" {
			b.WriteString(" (")
			b.WriteString(msg.ModelName)
			b.WriteString(")")
		}
		b.WriteString("\n\n")
		b.WriteString(msg.Content)
		b.WriteString("\n\n")
	}

	if cd := mime.FormatMediaType("attachment", map[string]string{"filename": safeName + ".md"}); cd != "" {
		w.Header().Set("Content-Disposition", cd)
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func (h *Handler) handleForkSession(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.PathValue("id"))
	if sessionID == "" {
		http.Error(w, "missing session id", http.StatusBadRequest)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	defer func() { _ = r.Body.Close() }()

	var req struct {
		MessageIndex *int   `json:"message_index"`
		Title        string `json:"title,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	dir, err := h.sessionsDir()
	if err != nil {
		http.Error(w, "failed to resolve sessions directory", http.StatusInternalServerError)
		return
	}
	memory.FlushDirectory(dir)

	ref, err := h.findPicoJSONLSession(dir, sessionID)
	if err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	sess, err := h.readJSONLSession(dir, ref.Key)
	if err != nil {
		http.Error(w, "failed to read session", http.StatusInternalServerError)
		return
	}

	end := len(sess.Messages)
	if req.MessageIndex != nil {
		idx := *req.MessageIndex
		if idx < 0 || idx >= len(sess.Messages) {
			http.Error(w, "message_index out of range", http.StatusBadRequest)
			return
		}
		end = idx + 1
	}
	forkedMsgs := append([]providers.Message(nil), sess.Messages[:end]...)

	newSessionID := uuid.New().String()
	newKey := picoSessionPrefix + newSessionID
	newBase := filepath.Join(dir, sanitizeSessionKey(newKey))
	now := time.Now().UTC()

	title := strings.TrimSpace(req.Title)
	if title == "" {
		baseTitle := strings.TrimSpace(sess.Title)
		if baseTitle == "" {
			baseTitle = sessionID
		}
		title = baseTitle + " (fork)"
	}

	if err := writeSessionJSONLAtomic(newBase+".jsonl", forkedMsgs); err != nil {
		http.Error(w, "failed to write forked session", http.StatusInternalServerError)
		return
	}
	newMeta := memory.SessionMeta{
		Key:       newKey,
		Title:     title,
		Count:     len(forkedMsgs),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := writeSessionMetaAtomic(newBase+".meta.json", newMeta); err != nil {
		_ = os.Remove(newBase + ".jsonl")
		http.Error(w, "failed to write forked metadata", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"id":            newSessionID,
		"key":           newKey,
		"title":         title,
		"message_count": len(forkedMsgs),
	})
}

func (h *Handler) handleTruncateSession(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.PathValue("id"))
	if sessionID == "" {
		http.Error(w, "missing session id", http.StatusBadRequest)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	defer func() { _ = r.Body.Close() }()

	var req struct {
		MessageIndex int `json:"message_index"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.MessageIndex < 0 {
		http.Error(w, "message_index must be >= 0", http.StatusBadRequest)
		return
	}

	dir, err := h.sessionsDir()
	if err != nil {
		http.Error(w, "failed to resolve sessions directory", http.StatusInternalServerError)
		return
	}
	memory.FlushDirectory(dir)

	ref, err := h.findPicoJSONLSession(dir, sessionID)
	if err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	base := filepath.Join(dir, sanitizeSessionKey(ref.Key))
	metaPath := base + ".meta.json"
	jsonlPath := base + ".jsonl"

	meta, err := h.readSessionMeta(metaPath, ref.Key)
	if err != nil {
		http.Error(w, "failed to read session metadata", http.StatusInternalServerError)
		return
	}
	messages, err := h.readSessionMessages(jsonlPath, meta.Skip)
	if err != nil {
		http.Error(w, "failed to read session messages", http.StatusInternalServerError)
		return
	}
	if req.MessageIndex > len(messages) {
		http.Error(w, "message_index out of range", http.StatusBadRequest)
		return
	}
	kept := append([]providers.Message(nil), messages[:req.MessageIndex]...)

	if err := writeSessionJSONLAtomic(jsonlPath, kept); err != nil {
		http.Error(w, "failed to truncate session", http.StatusInternalServerError)
		return
	}
	meta.Skip = 0
	meta.Count = len(kept)
	meta.UpdatedAt = time.Now().UTC()
	if err := writeSessionMetaAtomic(metaPath, meta); err != nil {
		http.Error(w, "failed to update session metadata", http.StatusInternalServerError)
		return
	}

	gatewaySynced := h.notifyGatewaySessionReset(r.Context(), ref.Key, kept)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"id":             sessionID,
		"kept_messages":  len(kept),
		"gateway_synced": gatewaySynced,
	})
}

func (h *Handler) notifyGatewaySessionReset(
	ctx context.Context,
	sessionKey string,
	messages []providers.Message,
) bool {
	pidData := ppid.ReadPidFileWithCheck(globalConfigDir())
	if pidData == nil || pidData.Token == "" || pidData.Port <= 0 {
		return false
	}
	host := pidData.Host
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	targetURL := "http://" + net.JoinHostPort(host, strconv.Itoa(pidData.Port)) + "/api/internal/session/reset"
	payload, err := json.Marshal(map[string]any{
		"session_key":  sessionKey,
		"messages":     messages,
		"has_messages": true,
	})
	if err != nil {
		return false
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, bytes.NewReader(payload))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+pidData.Token)

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

func writeSessionMetaAtomic(path string, meta memory.SessionMeta) error {
	encoded, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("encode session meta: %w", err)
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, encoded, 0o600); err != nil {
		return fmt.Errorf("write temp session meta: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace session meta: %w", err)
	}
	return nil
}

func writeSessionJSONLAtomic(path string, messages []providers.Message) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, msg := range messages {
		if err := enc.Encode(msg); err != nil {
			return fmt.Errorf("encode session message: %w", err)
		}
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("write temp session jsonl: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace session jsonl: %w", err)
	}
	return nil
}
