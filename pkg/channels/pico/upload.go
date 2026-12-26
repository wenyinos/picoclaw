package pico

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

const picoMaxUploadBytes = config.DefaultMaxMediaSize

var allowedInboundFileMIMETypes = map[string]struct{}{
	"text/plain":                    {},
	"text/markdown":                 {},
	"text/csv":                      {},
	"text/tsv":                      {},
	"text/html":                     {},
	"text/xml":                      {},
	"text/css":                      {},
	"text/javascript":               {},
	"text/x-python":                 {},
	"text/x-go":                     {},
	"text/x-c":                      {},
	"text/x-csrc":                   {},
	"text/x-chdr":                   {},
	"text/x-c++src":                 {},
	"text/x-java-source":            {},
	"text/x-rust":                   {},
	"text/x-shellscript":            {},
	"text/yaml":                     {},
	"application/json":              {},
	"application/pdf":               {},
	"application/xml":               {},
	"application/yaml":              {},
	"application/x-yaml":            {},
	"application/javascript":        {},
	"application/typescript":        {},
	"application/sql":               {},
	"application/rtf":               {},
	"application/toml":              {},
	"application/zip":               {},
	"application/gzip":              {},
	"application/x-gzip":            {},
	"application/msword":            {},
	"application/vnd.ms-excel":      {},
	"application/vnd.ms-powerpoint": {},
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   {},
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         {},
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": {},
}

var allowedInboundFileExtensions = map[string]string{
	".txt":  "text/plain",
	".md":   "text/markdown",
	".csv":  "text/csv",
	".tsv":  "text/tsv",
	".log":  "text/plain",
	".json": "application/json",
	".yaml": "application/yaml",
	".yml":  "application/yaml",
	".toml": "application/toml",
	".xml":  "application/xml",
	".html": "text/html",
	".css":  "text/css",
	".js":   "text/javascript",
	".mjs":  "text/javascript",
	".ts":   "application/typescript",
	".tsx":  "application/typescript",
	".jsx":  "text/javascript",
	".go":   "text/x-go",
	".py":   "text/x-python",
	".rs":   "text/x-rust",
	".java": "text/x-java-source",
	".c":    "text/x-c",
	".h":    "text/x-chdr",
	".cpp":  "text/x-c++src",
	".sql":  "application/sql",
	".pdf":  "application/pdf",
	".rtf":  "application/rtf",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".zip":  "application/zip",
	".gz":   "application/gzip",
}

func normalizeUploadMIME(filename, rawMIME string) (string, bool) {
	parsed := strings.ToLower(strings.TrimSpace(rawMIME))
	if mediaType, _, err := mime.ParseMediaType(parsed); err == nil && mediaType != "" {
		parsed = strings.ToLower(strings.TrimSpace(mediaType))
	}
	if _, ok := allowedInlineImageMIMETypes[parsed]; ok {
		return parsed, true
	}
	if _, ok := allowedInboundFileMIMETypes[parsed]; ok {
		return parsed, true
	}
	ext := strings.ToLower(filepath.Ext(filename))
	if fallback, ok := allowedInboundFileExtensions[ext]; ok && (parsed == "" || parsed == "application/octet-stream") {
		return fallback, true
	}
	return "", false
}

func sanitizeUploadFilename(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "attachment"
	}
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f || r == '/' || r == '\\' || r == ':' || r == '\x00':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.TrimSpace(b.String())
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "attachment"
	}
	return cleaned
}

func picoUploadDir() (string, error) {
	dir := filepath.Join(os.TempDir(), "picoclaw-pico-uploads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create upload directory: %w", err)
	}
	return dir, nil
}

func (c *PicoChannel) persistInboundFile(
	sessionID string,
	filename string,
	contentType string,
	data []byte,
) (string, string, error) {
	if len(data) == 0 {
		return "", "", fmt.Errorf("attachment is empty")
	}
	if len(data) > picoMaxUploadBytes {
		return "", "", fmt.Errorf("attachment exceeds %d byte limit", picoMaxUploadBytes)
	}

	safeName := sanitizeUploadFilename(filename)
	mimeType, ok := normalizeUploadMIME(safeName, contentType)
	if !ok {
		return "", "", fmt.Errorf("unsupported attachment type: %s", contentType)
	}

	uploadDir, err := picoUploadDir()
	if err != nil {
		return "", "", err
	}

	storedName := fmt.Sprintf("pico-%s-%s", uuid.New().String(), safeName)
	localPath := filepath.Join(uploadDir, storedName)
	f, err := os.OpenFile(localPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", "", fmt.Errorf("create uploaded file: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(localPath)
		return "", "", fmt.Errorf("write uploaded file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(localPath)
		return "", "", fmt.Errorf("close uploaded file: %w", err)
	}

	store := c.GetMediaStore()
	if store == nil {
		return localPath, "", nil
	}
	scope := "pico:" + strings.TrimSpace(sessionID)
	ref, err := store.Store(localPath, media.MediaMeta{
		Filename:      safeName,
		ContentType:   mimeType,
		Source:        "pico:upload",
		CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
	}, scope)
	if err != nil {
		_ = os.Remove(localPath)
		return "", "", fmt.Errorf("register uploaded file: %w", err)
	}
	downloadURL, err := picoDownloadURLForRef(ref)
	if err != nil {
		return "", "", fmt.Errorf("build download URL: %w", err)
	}
	return ref, downloadURL, nil
}

func (c *PicoChannel) handleMediaUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !c.IsRunning() {
		http.Error(w, "channel not running", http.StatusServiceUnavailable)
		return
	}
	if !c.authenticate(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, picoMaxUploadBytes+1024*1024)
	defer func() { _ = r.Body.Close() }()

	if err := r.ParseMultipartForm(picoMaxUploadBytes); err != nil {
		writePicoJSONError(w, http.StatusBadRequest, "invalid multipart upload: "+err.Error())
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writePicoJSONError(w, http.StatusBadRequest, "missing file field")
		return
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, picoMaxUploadBytes+1))
	if err != nil {
		writePicoJSONError(w, http.StatusInternalServerError, "failed to read uploaded file")
		return
	}
	if len(data) > picoMaxUploadBytes {
		writePicoJSONError(
			w,
			http.StatusRequestEntityTooLarge,
			fmt.Sprintf("file exceeds %d byte limit", picoMaxUploadBytes),
		)
		return
	}

	safeName := sanitizeUploadFilename(header.Filename)
	rawMIME := header.Header.Get("Content-Type")
	mimeType, ok := normalizeUploadMIME(safeName, rawMIME)
	if !ok {
		writePicoJSONError(w, http.StatusUnsupportedMediaType, "unsupported file type: "+rawMIME)
		return
	}

	sessionID := strings.TrimSpace(r.FormValue("session_id"))
	if sessionID == "" {
		sessionID = "default"
	}

	ref, downloadURL, err := c.persistInboundFile(sessionID, safeName, mimeType, data)
	if err != nil {
		writePicoJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"ref":          ref,
		"url":          downloadURL,
		"filename":     safeName,
		"content_type": mimeType,
		"type":         picoInferAttachmentType(safeName, mimeType),
		"size":         len(data),
	})
}

func (c *PicoChannel) parseInboundFileAttachments(
	payload map[string]any,
	sessionID string,
) ([]string, []string, error) {
	raw, ok := payload["attachments"]
	if !ok || raw == nil {
		return nil, nil, nil
	}
	values, ok := raw.([]any)
	if !ok {
		return nil, nil, fmt.Errorf("attachments must be an array")
	}

	var refs []string
	var notes []string
	for i, item := range values {
		att, ok := item.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("attachments[%d]: attachment must be an object", i)
		}
		attType, _ := att["type"].(string)
		attType = strings.ToLower(strings.TrimSpace(attType))
		if attType == "image" {
			continue
		}

		filename, _ := att["filename"].(string)
		safeName := sanitizeUploadFilename(filename)
		contentType, _ := att["content_type"].(string)

		if refStr, _ := att["ref"].(string); strings.HasPrefix(strings.TrimSpace(refStr), "media://") {
			refStr = strings.TrimSpace(refStr)
			refs = append(refs, refStr)
			notes = append(notes, fmt.Sprintf("[Attached file: %s]", safeName))
			continue
		}

		dataURL, _ := att["data_url"].(string)
		if dataURL == "" {
			if u, ok := att["url"].(string); ok {
				if strings.HasPrefix(strings.TrimSpace(u), "data:") {
					dataURL = strings.TrimSpace(u)
				} else if strings.HasPrefix(strings.TrimSpace(u), "/pico/media/") {
					refID := strings.TrimPrefix(strings.TrimSpace(u), "/pico/media/")
					refs = append(refs, "media://"+refID)
					notes = append(notes, fmt.Sprintf("[Attached file: %s]", safeName))
					continue
				}
			}
		}
		if dataURL == "" {
			continue
		}

		header, encoded, found := strings.Cut(dataURL, ",")
		if !found || !strings.Contains(header, ";base64") {
			return nil, nil, fmt.Errorf("attachments[%d]: file data URL must be base64 encoded", i)
		}
		headerMIME, _, _ := strings.Cut(strings.TrimPrefix(header, "data:"), ";")
		if contentType == "" {
			contentType = headerMIME
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
		if err != nil {
			return nil, nil, fmt.Errorf("attachments[%d]: invalid base64 file data", i)
		}
		ref, _, err := c.persistInboundFile(sessionID, safeName, contentType, decoded)
		if err != nil {
			return nil, nil, fmt.Errorf("attachments[%d]: %w", i, err)
		}
		refs = append(refs, ref)
		notes = append(notes, fmt.Sprintf("[Attached file: %s]", safeName))
	}
	return refs, notes, nil
}
