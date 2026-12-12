package dingtalk

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

type fakeUpload struct {
	MediaType string
	Filename  string
	Size      int
	Token     string
}

type fakeCardUpdate struct {
	CardID  string
	Title   string
	Content string
}

type fakeRobotCall struct {
	Path      string
	RobotCode string
	ChatID    string
	MsgKey    string
	MsgParam  string
}

// fakeDingTalkServer emulates the DingTalk oapi/api endpoints used by the
// channel. No test ever talks to the real platform.
type fakeDingTalkServer struct {
	mu sync.Mutex

	tokenCalls   int
	uploads      []fakeUpload
	cardCreates  []map[string]any
	cardUpdates  []fakeCardUpdate
	robotCalls   []fakeRobotCall
	webhookCalls []map[string]any

	cardID    string
	mediaID   string
	token     string
	tokenFail bool

	createFail bool
	updateFail bool
	robotFail  bool
	uploadFail bool
	// uploadFailType fails only that media type when set (e.g. "image").
	uploadFailType string

	webhookMarkdownFail    bool
	webhookMarkdownErrcode bool
	webhookTextFail        bool
}

func (f *fakeDingTalkServer) newChannel(
	t *testing.T,
	cfg config.DingTalkSettings,
) (*DingTalkChannel, *httptest.Server) {
	t.Helper()

	if f.cardID == "" {
		f.cardID = "card-123"
	}
	if f.mediaID == "" {
		f.mediaID = "media-123"
	}
	if f.token == "" {
		f.token = "token-abc"
	}

	srv := httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(srv.Close)

	if cfg.ClientID == "" {
		cfg.ClientID = "test-client-id"
	}
	if cfg.ClientSecret.String() == "" {
		cfg.ClientSecret.Set("test-client-secret")
	}

	ch, err := NewDingTalkChannel(
		&config.Channel{Type: config.ChannelDingTalk, Enabled: true},
		&cfg,
		bus.NewMessageBus(),
	)
	if err != nil {
		t.Fatalf("new channel: %v", err)
	}
	ch.api.baseURL = srv.URL
	ch.api.oapiBaseURL = srv.URL
	ch.api.httpClient = srv.Client()
	ch.SetRunning(true)
	return ch, srv
}

func (f *fakeDingTalkServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/gettoken":
		f.mu.Lock()
		f.tokenCalls++
		fail := f.tokenFail
		token := f.token
		f.mu.Unlock()
		if fail {
			http.Error(w, "token failure", http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{
			"errcode":      0,
			"errmsg":       "ok",
			"access_token": token,
			"expires_in":   7200,
		})

	case r.URL.Path == "/media/upload":
		upload, err := f.readUpload(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.uploads = append(f.uploads, upload)
		fail := f.uploadFail || (f.uploadFailType != "" && f.uploadFailType == upload.MediaType)
		mediaID := f.mediaID
		f.mu.Unlock()
		if fail {
			writeJSON(w, map[string]any{"errcode": 400, "errmsg": "upload rejected"})
			return
		}
		writeJSON(w, map[string]any{"errcode": 0, "errmsg": "ok", "media_id": mediaID})

	case r.URL.Path == dingTalkCardBasePath && r.Method == http.MethodPost:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.cardCreates = append(f.cardCreates, body)
		fail := f.createFail
		cardID := f.cardID
		f.mu.Unlock()
		if fail {
			http.Error(w, "card create failure", http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"cardId": cardID})

	case strings.HasPrefix(r.URL.Path, dingTalkCardBasePath+"/") && r.Method == http.MethodPut:
		var body struct {
			CardData struct {
				CardParamMap map[string]string `json:"cardParamMap"`
			} `json:"cardData"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.cardUpdates = append(f.cardUpdates, fakeCardUpdate{
			CardID:  strings.TrimPrefix(r.URL.Path, dingTalkCardBasePath+"/"),
			Title:   body.CardData.CardParamMap["title"],
			Content: body.CardData.CardParamMap["content"],
		})
		fail := f.updateFail
		f.mu.Unlock()
		if fail {
			http.Error(w, "card update failure", http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"success": true})

	case r.URL.Path == "/v1.0/robot/groupMessages/send",
		r.URL.Path == "/v1.0/robot/oToMessages/batchSend":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		call := fakeRobotCall{
			Path:      r.URL.Path,
			RobotCode: stringValue(body["robotCode"]),
			MsgKey:    stringValue(body["msgKey"]),
			MsgParam:  stringValue(body["msgParam"]),
			ChatID:    stringValue(body["openConversationId"]),
		}
		if ids, ok := body["userIds"].([]any); ok && len(ids) > 0 {
			call.ChatID = stringValue(ids[0])
		}
		f.mu.Lock()
		f.robotCalls = append(f.robotCalls, call)
		fail := f.robotFail
		f.mu.Unlock()
		if fail {
			http.Error(w, "robot failure", http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"processQueryKey": "ok"})

	case r.URL.Path == "/assets/pic.png":
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("fake-png-bytes"))

	case r.URL.Path == "/webhook":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.webhookCalls = append(f.webhookCalls, body)
		msgType := stringValue(body["msgtype"])
		failMarkdown := f.webhookMarkdownFail && msgType == "markdown"
		failText := f.webhookTextFail && msgType == "text"
		errcodeMarkdown := f.webhookMarkdownErrcode && msgType == "markdown"
		f.mu.Unlock()
		if failMarkdown || failText {
			http.Error(w, "webhook rejected", http.StatusInternalServerError)
			return
		}
		if errcodeMarkdown {
			writeJSON(w, map[string]any{"errcode": 93000, "errmsg": "unsupported content"})
			return
		}
		writeJSON(w, map[string]any{"errcode": 0, "errmsg": "ok"})

	default:
		http.NotFound(w, r)
	}
}

func (f *fakeDingTalkServer) readUpload(r *http.Request) (fakeUpload, error) {
	if err := r.ParseMultipartForm(dingTalkMediaMaxBytes + 1024); err != nil {
		return fakeUpload{}, fmt.Errorf("parse multipart: %w", err)
	}
	file, header, err := r.FormFile("media")
	if err != nil {
		return fakeUpload{}, fmt.Errorf("form file: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return fakeUpload{}, err
	}
	filename := ""
	if header != nil {
		filename = header.Filename
	}
	return fakeUpload{
		MediaType: r.URL.Query().Get("type"),
		Filename:  filename,
		Size:      len(data),
		Token:     r.URL.Query().Get("access_token"),
	}, nil
}

func (f *fakeDingTalkServer) snapshot() (
	uploads []fakeUpload,
	cardCreates []map[string]any,
	cardUpdates []fakeCardUpdate,
	robotCalls []fakeRobotCall,
	webhookCalls []map[string]any,
	tokenCalls int,
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeUpload(nil), f.uploads...),
		append([]map[string]any(nil), f.cardCreates...),
		append([]fakeCardUpdate(nil), f.cardUpdates...),
		append([]fakeRobotCall(nil), f.robotCalls...),
		append([]map[string]any(nil), f.webhookCalls...),
		f.tokenCalls
}

func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func writeTempFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := t.TempDir() + "/" + name
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	return path
}
