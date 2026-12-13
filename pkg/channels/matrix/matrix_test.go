package matrix

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"maunium.net/go/mautrix/crypto/attachment"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

func newTestChannel(t *testing.T, homeserver string, mutate func(*config.MatrixSettings)) (*MatrixChannel, *bus.MessageBus) {
	t.Helper()
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)

	ts := &config.MatrixSettings{
		Homeserver:     homeserver,
		UserID:         "@bot:test",
		AccessToken:    *config.NewSecureString("test-token"),
		E2EEMode:       "off",
		ThreadsMode:    "inherit",
		TriggerOnReply: "never",
		SyncStorePath:  filepath.Join(t.TempDir(), "matrix-sync.json"),
	}
	if mutate != nil {
		mutate(ts)
	}
	bc := &config.Channel{
		Type:    config.ChannelMatrix,
		Enabled: true,
	}
	ch, err := NewMatrixChannel(bc, ts, messageBus)
	if err != nil {
		t.Fatalf("NewMatrixChannel: %v", err)
	}
	ch.SetRunning(true)
	return ch, messageBus
}

func msgEvent(id, sender, msgType, body string, extras map[string]any) matrixEvent {
	content := map[string]any{"msgtype": msgType, "body": body}
	for key, value := range extras {
		content[key] = value
	}
	raw, _ := json.Marshal(content)
	return matrixEvent{Type: "m.room.message", EventID: id, Sender: sender, Content: raw}
}

func directAccountData(rooms ...string) matrixEvent {
	raw, _ := json.Marshal(map[string][]string{"@bot:test": rooms})
	return matrixEvent{Type: "m.direct", Content: raw}
}

func recvInbound(t *testing.T, b *bus.MessageBus, want int) []bus.InboundMessage {
	t.Helper()
	var out []bus.InboundMessage
	for len(out) < want {
		select {
		case msg := <-b.InboundChan():
			out = append(out, msg)
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for %d inbound messages, got %d", want, len(out))
		}
	}
	select {
	case msg := <-b.InboundChan():
		t.Fatalf("unexpected extra inbound message: %+v", msg)
	case <-time.After(100 * time.Millisecond):
	}
	return out
}

func TestEnsureLoggedInWithPassword(t *testing.T) {
	var loginBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != loginPath {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		_ = json.NewDecoder(r.Body).Decode(&loginBody)
		_ = json.NewEncoder(w).Encode(loginResponse{
			UserID:      "@bot:test",
			AccessToken: "issued-token",
			DeviceID:    "DEVICE",
		})
	}))
	defer server.Close()

	ch, _ := newTestChannel(t, server.URL, func(s *config.MatrixSettings) {
		s.AccessToken = config.SecureString{}
		s.Password = *config.NewSecureString("secret")
	})
	if err := ch.ensureLoggedIn(context.Background()); err != nil {
		t.Fatalf("ensureLoggedIn: %v", err)
	}
	if ch.accessToken != "issued-token" {
		t.Fatalf("accessToken = %q", ch.accessToken)
	}
	if ch.userID != "@bot:test" {
		t.Fatalf("userID = %q", ch.userID)
	}
	if loginBody["type"] != "m.login.password" {
		t.Fatalf("login type = %v", loginBody["type"])
	}
	identifier, _ := loginBody["identifier"].(map[string]any)
	if identifier["user"] != "@bot:test" {
		t.Fatalf("identifier.user = %v", identifier["user"])
	}
	if loginBody["password"] != "secret" {
		t.Fatalf("password not forwarded")
	}
}

func TestHandleSyncFiltersMessages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/joined_members") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"joined": map[string]any{
					"@bot:test":   map[string]any{},
					"@alice:test": map[string]any{},
					"@carol:test": map[string]any{},
				},
			})
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	ch, b := newTestChannel(t, server.URL, func(s *config.MatrixSettings) {
		s.TriggerOnReply = "never"
	})

	resp := &syncResponse{NextBatch: "s1"}
	resp.AccountData.Events = []matrixEvent{directAccountData("!dm:test")}
	resp.Rooms.Join = map[string]syncJoinedRoom{
		"!dm:test": {
			Timeline: struct {
				Events []matrixEvent `json:"events"`
			}{Events: []matrixEvent{
				msgEvent("$dm1", "@alice:test", "m.text", "hello", nil),
				msgEvent("$dm2", "@bot:test", "m.text", "self message", nil),
			}},
		},
		"!group:test": {
			Timeline: struct {
				Events []matrixEvent `json:"events"`
			}{Events: []matrixEvent{
				msgEvent("$g1", "@alice:test", "m.text", "just chatter", nil),
				msgEvent("$g2", "@alice:test", "m.text", "hey @bot:test ping", nil),
				msgEvent("$g3", "@carol:test", "m.text", "/status", nil),
			}},
		},
	}
	resp.Rooms.Invite = map[string]syncInvitedRoom{}

	if err := ch.handleSyncResponse(context.Background(), resp); err != nil {
		t.Fatalf("handleSyncResponse: %v", err)
	}

	got := recvInbound(t, b, 3)
	byID := map[string]bus.InboundMessage{}
	for _, msg := range got {
		byID[msg.MessageID] = msg
	}
	if _, ok := byID["$dm1"]; !ok {
		t.Fatalf("direct message was not published: %+v", got)
	}
	if byID["$dm1"].Context.ChatType != "direct" {
		t.Fatalf("dm chat type = %q", byID["$dm1"].Context.ChatType)
	}
	if _, ok := byID["$g2"]; !ok {
		t.Fatalf("mentioned group message was not published: %+v", got)
	}
	if _, ok := byID["$g3"]; !ok {
		t.Fatalf("command group message was not published: %+v", got)
	}
	if _, ok := byID["$g1"]; ok {
		t.Fatalf("unmentioned group message should be filtered: %+v", byID["$g1"])
	}
	if _, ok := byID["$dm2"]; ok {
		t.Fatalf("self message should be filtered")
	}

	if ch.getSince() != "s1" {
		t.Fatalf("since = %q", ch.getSince())
	}
	info, err := os.Stat(ch.syncStorePath)
	if err != nil {
		t.Fatalf("stat sync store: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("sync store perm = %o, want 600", perm)
	}
}

func TestSendTextThreadAndHTML(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		bodies = append(bodies, body)
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"event_id": "$sent"})
	}))
	defer server.Close()

	ch, _ := newTestChannel(t, server.URL, nil)
	ids, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "!room:test" + threadSuffix + "$root:test",
		Content: "hi <b>\nline",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(ids) != 1 || ids[0] != "$sent" {
		t.Fatalf("ids = %v", ids)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 {
		t.Fatalf("send count = %d", len(bodies))
	}
	if !strings.Contains(paths[0], "/rooms/!room:test/send/m.room.message/") {
		t.Fatalf("path = %q", paths[0])
	}
	body := bodies[0]
	if body["msgtype"] != "m.text" || body["body"] != "hi <b>\nline" {
		t.Fatalf("body = %+v", body)
	}
	if body["format"] != "org.matrix.custom.html" {
		t.Fatalf("format = %v", body["format"])
	}
	formatted, _ := body["formatted_body"].(string)
	if !strings.Contains(formatted, "hi &lt;b&gt;<br>line") {
		t.Fatalf("formatted_body = %q", formatted)
	}
	relates, _ := body["m.relates_to"].(map[string]any)
	if relates["rel_type"] != "m.thread" || relates["event_id"] != "$root:test" {
		t.Fatalf("m.relates_to = %+v", relates)
	}
}

func TestEditMessageUsesReplacement(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]string{"event_id": "$edit"})
	}))
	defer server.Close()

	ch, _ := newTestChannel(t, server.URL, nil)
	if err := ch.EditMessage(context.Background(), "!room:test", "$orig", "new text"); err != nil {
		t.Fatalf("EditMessage: %v", err)
	}
	relates, _ := body["m.relates_to"].(map[string]any)
	if relates["rel_type"] != "m.replace" || relates["event_id"] != "$orig" {
		t.Fatalf("m.relates_to = %+v", relates)
	}
	newContent, _ := body["m.new_content"].(map[string]any)
	if newContent["body"] != "new text" {
		t.Fatalf("m.new_content = %+v", newContent)
	}
}

func TestThreadSuffix(t *testing.T) {
	room, root := splitChatID("!room:test" + threadSuffix + "$root:test")
	if room != "!room:test" || root != "$root:test" {
		t.Fatalf("split = %q, %q", room, root)
	}
	room, root = splitChatID("!room:test")
	if room != "!room:test" || root != "" {
		t.Fatalf("split plain = %q, %q", room, root)
	}
}

func TestInboundMediaDownloadStored(t *testing.T) {
	payload := []byte("fake-png-data")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/media/download/") {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(payload)
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	ch, b := newTestChannel(t, server.URL, nil)
	ch.SetMediaStore(media.NewFileMediaStore())

	resp := &syncResponse{NextBatch: "s2"}
	resp.AccountData.Events = []matrixEvent{directAccountData("!dm:test")}
	resp.Rooms.Join = map[string]syncJoinedRoom{
		"!dm:test": {
			Timeline: struct {
				Events []matrixEvent `json:"events"`
			}{Events: []matrixEvent{
				msgEvent("$img1", "@alice:test", "m.image", "pic.png", map[string]any{
					"url":  "mxc://media.test/abc",
					"info": map[string]any{"mimetype": "image/png", "size": len(payload)},
				}),
			}},
		},
	}
	resp.Rooms.Invite = map[string]syncInvitedRoom{}

	if err := ch.handleSyncResponse(context.Background(), resp); err != nil {
		t.Fatalf("handleSyncResponse: %v", err)
	}
	got := recvInbound(t, b, 1)
	if len(got[0].Media) != 1 || !strings.HasPrefix(got[0].Media[0], "media://") {
		t.Fatalf("media = %+v", got[0].Media)
	}
	localPath, err := ch.GetMediaStore().Resolve(got[0].Media[0])
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != string(payload) {
		t.Fatalf("downloaded data = %q", data)
	}
	if !strings.Contains(got[0].Content, "[image]") {
		t.Fatalf("content = %q", got[0].Content)
	}
}

func TestSendMediaUploadsAndFallsBackToFile(t *testing.T) {
	var mu sync.Mutex
	var sentBodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == uploadPath:
			_ = json.NewEncoder(w).Encode(map[string]string{"content_uri": "mxc://media.test/uploaded"})
		case strings.Contains(r.URL.Path, "/send/m.room.message/"):
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			if body["msgtype"] == "m.image" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"errcode": "M_UNKNOWN",
					"error":   "image rejected",
				})
				return
			}
			mu.Lock()
			sentBodies = append(sentBodies, body)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"event_id": "$file"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	ch, _ := newTestChannel(t, server.URL, nil)
	store := media.NewFileMediaStore()
	ch.SetMediaStore(store)

	localPath := filepath.Join(t.TempDir(), "photo.png")
	if err := os.WriteFile(localPath, []byte("png-bytes"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	ref, err := store.Store(localPath, media.MediaMeta{Filename: "photo.png", ContentType: "image/png"}, "scope")
	if err != nil {
		t.Fatalf("Store: %v", err)
	}

	ids, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "!room:test",
		Parts: []bus.MediaPart{{
			Type:        "image",
			Ref:         ref,
			Filename:    "photo.png",
			ContentType: "image/png",
		}},
	})
	if err != nil {
		t.Fatalf("SendMedia: %v", err)
	}
	if len(ids) != 1 || ids[0] != "$file" {
		t.Fatalf("ids = %v", ids)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sentBodies) != 1 {
		t.Fatalf("sent bodies = %d", len(sentBodies))
	}
	if sentBodies[0]["msgtype"] != "m.file" {
		t.Fatalf("fallback msgtype = %v", sentBodies[0]["msgtype"])
	}
	if sentBodies[0]["url"] != "mxc://media.test/uploaded" {
		t.Fatalf("url = %v", sentBodies[0]["url"])
	}
}

func TestE2EERequiredRefusesStart(t *testing.T) {
	ch, _ := newTestChannel(t, "http://127.0.0.1:1", func(s *config.MatrixSettings) {
		s.E2EEMode = "required"
	})
	err := ch.Start(context.Background())
	if err == nil {
		t.Fatal("Start should fail when e2ee_mode=required")
	}
	if !strings.Contains(err.Error(), "e2ee_mode=required") {
		t.Fatalf("error = %v", err)
	}
}

func TestStreamingEditsSingleMessage(t *testing.T) {
	var mu sync.Mutex
	var methods []string
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		methods = append(methods, r.Method)
		bodies = append(bodies, body)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"event_id": "$stream"})
	}))
	defer server.Close()

	ch, _ := newTestChannel(t, server.URL, nil)
	streamer, err := ch.BeginStream(context.Background(), "!room:test")
	if err != nil {
		t.Fatalf("BeginStream: %v", err)
	}
	if err := streamer.Update(context.Background(), "partial output"); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := streamer.Finalize(context.Background(), "final output"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("requests = %d", len(bodies))
	}
	if methods[0] != http.MethodPut {
		t.Fatalf("first method = %s", methods[0])
	}
	relates, _ := bodies[1]["m.relates_to"].(map[string]any)
	if relates["rel_type"] != "m.replace" || relates["event_id"] != "$stream" {
		t.Fatalf("edit relates_to = %+v", relates)
	}
	newContent, _ := bodies[1]["m.new_content"].(map[string]any)
	if newContent["body"] != "final output" {
		t.Fatalf("final body = %+v", newContent)
	}
}

func TestGroupTriggerOnReplyAny(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/joined_members") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"joined": map[string]any{"@bot:test": map[string]any{}, "@alice:test": map[string]any{}, "@carol:test": map[string]any{}},
			})
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	ch, b := newTestChannel(t, server.URL, func(s *config.MatrixSettings) {
		s.TriggerOnReply = "any"
	})
	resp := &syncResponse{NextBatch: "s3"}
	resp.Rooms.Join = map[string]syncJoinedRoom{
		"!group:test": {
			Timeline: struct {
				Events []matrixEvent `json:"events"`
			}{Events: []matrixEvent{
				msgEvent("$r1", "@alice:test", "m.text", "replying without a mention", map[string]any{
					"m.relates_to": map[string]any{
						"m.in_reply_to": map[string]any{"event_id": "$orig"},
					},
				}),
			}},
		},
	}
	resp.Rooms.Invite = map[string]syncInvitedRoom{}

	if err := ch.handleSyncResponse(context.Background(), resp); err != nil {
		t.Fatalf("handleSyncResponse: %v", err)
	}
	got := recvInbound(t, b, 1)
	if got[0].MessageID != "$r1" {
		t.Fatalf("message = %+v", got[0])
	}
	if got[0].Context.ReplyToMessageID != "$orig" {
		t.Fatalf("reply_to = %q", got[0].Context.ReplyToMessageID)
	}
}

func TestGroupTriggerOnReplyBotOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/joined_members"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"joined": map[string]any{"@bot:test": map[string]any{}, "@alice:test": map[string]any{}, "@carol:test": map[string]any{}},
			})
		case strings.HasSuffix(r.URL.Path, "/event/$botmsg"):
			_ = json.NewEncoder(w).Encode(map[string]string{"sender": "@bot:test"})
		case strings.HasSuffix(r.URL.Path, "/event/$humanmsg"):
			_ = json.NewEncoder(w).Encode(map[string]string{"sender": "@alice:test"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	ch, b := newTestChannel(t, server.URL, func(s *config.MatrixSettings) {
		s.TriggerOnReply = "bot-only"
	})
	resp := &syncResponse{NextBatch: "s4"}
	replyTo := func(eventID string) map[string]any {
		return map[string]any{
			"m.relates_to": map[string]any{
				"m.in_reply_to": map[string]any{"event_id": eventID},
			},
		}
	}
	resp.Rooms.Join = map[string]syncJoinedRoom{
		"!group:test": {
			Timeline: struct {
				Events []matrixEvent `json:"events"`
			}{Events: []matrixEvent{
				msgEvent("$r-bot", "@alice:test", "m.text", "reply to bot", replyTo("$botmsg")),
				msgEvent("$r-human", "@alice:test", "m.text", "reply to human", replyTo("$humanmsg")),
			}},
		},
	}
	resp.Rooms.Invite = map[string]syncInvitedRoom{}

	if err := ch.handleSyncResponse(context.Background(), resp); err != nil {
		t.Fatalf("handleSyncResponse: %v", err)
	}
	got := recvInbound(t, b, 1)
	if got[0].MessageID != "$r-bot" {
		t.Fatalf("published %+v", got[0])
	}
}

func TestJoinOnInvite(t *testing.T) {
	var joined []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/_matrix/client/v3/join/") {
			joined = append(joined, strings.TrimPrefix(r.URL.Path, "/_matrix/client/v3/join/"))
			_ = json.NewEncoder(w).Encode(map[string]string{"room_id": "!new:test"})
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	ch, _ := newTestChannel(t, server.URL, func(s *config.MatrixSettings) {
		s.JoinOnInvite = true
	})
	resp := &syncResponse{NextBatch: "s5"}
	resp.Rooms.Invite = map[string]syncInvitedRoom{"!new:test": {}}
	if err := ch.handleSyncResponse(context.Background(), resp); err != nil {
		t.Fatalf("handleSyncResponse: %v", err)
	}
	if len(joined) != 1 || joined[0] != "!new:test" {
		t.Fatalf("joined = %v", joined)
	}
}

type fakeMatrixE2EE struct {
	encrypted bool
}

func (f fakeMatrixE2EE) Decrypt(context.Context, string, matrixEvent) (matrixEvent, bool) {
	return matrixEvent{}, false
}

func (f fakeMatrixE2EE) IsEncrypted(context.Context, string) (bool, error) {
	return f.encrypted, nil
}

func (f fakeMatrixE2EE) Encrypt(_ context.Context, _ string, content any) (any, bool, error) {
	return content, f.encrypted, nil
}

func (f fakeMatrixE2EE) Close() error {
	return nil
}

func TestSendMediaEncryptsInEncryptedRoom(t *testing.T) {
	var (
		mu       sync.Mutex
		uploaded []byte
		sentBody map[string]any
		sentPath string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == uploadPath:
			reader, err := r.MultipartReader()
			if err != nil {
				t.Errorf("MultipartReader: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			part, err := reader.NextPart()
			if err != nil {
				t.Errorf("NextPart: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			data, _ := io.ReadAll(part)
			mu.Lock()
			uploaded = data
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"content_uri": "mxc://media.test/encrypted"})
		case strings.Contains(r.URL.Path, "/send/"):
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			sentBody = body
			sentPath = r.URL.Path
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"event_id": "$encrypted"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	ch, _ := newTestChannel(t, server.URL, nil)
	ch.e2ee = fakeMatrixE2EE{encrypted: true}
	store := media.NewFileMediaStore()
	ch.SetMediaStore(store)

	plaintext := []byte("png-bytes")
	localPath := filepath.Join(t.TempDir(), "photo.png")
	if err := os.WriteFile(localPath, plaintext, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	ref, err := store.Store(localPath, media.MediaMeta{Filename: "photo.png", ContentType: "image/png"}, "scope")
	if err != nil {
		t.Fatalf("Store: %v", err)
	}

	ids, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "!room:test",
		Parts: []bus.MediaPart{{
			Type:        "image",
			Ref:         ref,
			Filename:    "photo.png",
			ContentType: "image/png",
		}},
	})
	if err != nil {
		t.Fatalf("SendMedia: %v", err)
	}
	if len(ids) != 1 || ids[0] != "$encrypted" {
		t.Fatalf("ids = %v", ids)
	}

	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(sentPath, "/send/m.room.encrypted/") {
		t.Fatalf("send path = %q", sentPath)
	}
	if _, ok := sentBody["url"]; ok {
		t.Fatalf("encrypted media must not expose a plaintext url: %+v", sentBody)
	}
	fileValue, ok := sentBody["file"].(map[string]any)
	if !ok {
		t.Fatalf("file = %+v", sentBody["file"])
	}
	if fileValue["url"] != "mxc://media.test/encrypted" {
		t.Fatalf("file.url = %v", fileValue["url"])
	}
	info, _ := sentBody["info"].(map[string]any)
	if info["mimetype"] != "image/png" || info["size"] != float64(len(plaintext)) {
		t.Fatalf("info = %+v", info)
	}

	rawFile, err := json.Marshal(fileValue)
	if err != nil {
		t.Fatalf("marshal file: %v", err)
	}
	var encInfo event.EncryptedFileInfo
	if err := json.Unmarshal(rawFile, &encInfo); err != nil {
		t.Fatalf("unmarshal file: %v", err)
	}
	decrypted, err := encInfo.DecryptInPlaceReturn(uploaded)
	if err != nil {
		t.Fatalf("decrypt uploaded media: %v", err)
	}
	if string(decrypted) != string(plaintext) {
		t.Fatalf("decrypted = %q, want %q", decrypted, plaintext)
	}
}

func TestDownloadEncryptedMediaDecrypts(t *testing.T) {
	plaintext := []byte("encrypted-image-bytes")
	encFile := attachment.NewEncryptedFile()
	ciphertext := encFile.Encrypt(plaintext)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/media/download/media.test/enc") {
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(ciphertext)
	}))
	defer server.Close()

	ch, _ := newTestChannel(t, server.URL, nil)
	store := media.NewFileMediaStore()
	ch.SetMediaStore(store)

	rawContent, err := json.Marshal(map[string]any{
		"msgtype": "m.image",
		"body":    "pic.png",
		"file": &event.EncryptedFileInfo{
			EncryptedFile: *encFile,
			URL:           id.ContentURIString("mxc://media.test/enc"),
		},
		"info": map[string]any{"mimetype": "image/png", "size": len(plaintext)},
	})
	if err != nil {
		t.Fatalf("marshal content: %v", err)
	}
	var content messageContent
	if err := json.Unmarshal(rawContent, &content); err != nil {
		t.Fatalf("unmarshal content: %v", err)
	}

	ref, err := ch.downloadMediaToStore(context.Background(), content, "!room:test", "$media")
	if err != nil {
		t.Fatalf("downloadMediaToStore: %v", err)
	}
	path, err := store.Resolve(ref)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != string(plaintext) {
		t.Fatalf("downloaded = %q, want %q", data, plaintext)
	}
}

func TestEncryptedRoomRejectsPlaintextMedia(t *testing.T) {
	ch, _ := newTestChannel(t, "http://127.0.0.1:1", nil)
	ch.e2ee = fakeMatrixE2EE{encrypted: true}
	_, err := ch.sendRoomEvent(context.Background(), "!room:test", "m.room.message", map[string]any{
		"msgtype": "m.image",
		"body":    "photo.png",
		"url":     "mxc://media.test/plaintext",
	})
	if err == nil || !strings.Contains(err.Error(), "encrypted file payload") {
		t.Fatalf("error = %v", err)
	}
}
