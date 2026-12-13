package weixin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/audio/silk"
	"github.com/sipeed/picoclaw/pkg/bus"
	basechannels "github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestParseWeixinMediaAESKey(t *testing.T) {
	raw := []byte("1234567890abcdef")

	got, err := parseWeixinMediaAESKey(base64.StdEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatalf("parseWeixinMediaAESKey(raw) error = %v", err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("parseWeixinMediaAESKey(raw) = %x, want %x", got, raw)
	}

	hexEncoded := base64.StdEncoding.EncodeToString([]byte("31323334353637383930616263646566"))
	got, err = parseWeixinMediaAESKey(hexEncoded)
	if err != nil {
		t.Fatalf("parseWeixinMediaAESKey(hex-string) error = %v", err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("parseWeixinMediaAESKey(hex-string) = %x, want %x", got, raw)
	}
}

func TestDownloadAndDecryptCDNBuffer(t *testing.T) {
	key := []byte("1234567890abcdef")
	plaintext := []byte("hello weixin")
	ciphertext, err := encryptAESECB(plaintext, key)
	if err != nil {
		t.Fatalf("encryptAESECB() error = %v", err)
	}

	ch := &WeixinChannel{
		api: &ApiClient{
			HttpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/download" {
					t.Fatalf("download path = %q, want /download", r.URL.Path)
				}
				if r.URL.Query().Get("encrypted_query_param") != "token" {
					t.Fatalf("encrypted_query_param = %q, want token", r.URL.Query().Get("encrypted_query_param"))
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(ciphertext)),
					Header:     make(http.Header),
				}, nil
			})},
		},
		config: &config.WeixinSettings{
			CDNBaseURL: "https://cdn.example.com",
		},
		typingCache: make(map[string]typingTicketCacheEntry),
	}

	got, err := ch.downloadAndDecryptCDNBuffer(context.Background(), "token", "", key)
	if err != nil {
		t.Fatalf("downloadAndDecryptCDNBuffer() error = %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("downloadAndDecryptCDNBuffer() = %q, want %q", got, plaintext)
	}
}

func TestDownloadAndDecryptCDNBufferUsesFullURLWhenProvided(t *testing.T) {
	key := []byte("1234567890abcdef")
	plaintext := []byte("hello weixin")
	ciphertext, err := encryptAESECB(plaintext, key)
	if err != nil {
		t.Fatalf("encryptAESECB() error = %v", err)
	}

	fullURLAttempts := 0
	ch := &WeixinChannel{
		api: &ApiClient{
			HttpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() == "https://full.example.com/download" {
					fullURLAttempts++
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(bytes.NewReader(ciphertext)),
						Header:     make(http.Header),
					}, nil
				}
				t.Fatalf("unexpected fallback request: %s", r.URL.String())
				return nil, nil
			})},
		},
		config: &config.WeixinSettings{
			CDNBaseURL: "https://cdn.example.com",
		},
		typingCache: make(map[string]typingTicketCacheEntry),
	}

	got, err := ch.downloadAndDecryptCDNBuffer(context.Background(), "token", "https://full.example.com/download", key)
	if err != nil {
		t.Fatalf("downloadAndDecryptCDNBuffer() error = %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("downloadAndDecryptCDNBuffer() = %q, want %q", got, plaintext)
	}
	if fullURLAttempts == 0 {
		t.Fatalf("fullURLAttempts = %d, want > 0", fullURLAttempts)
	}
}

func TestDownloadAndDecryptCDNBufferFallsBackToConstructedURLWhenFullURLFails(t *testing.T) {
	key := []byte("1234567890abcdef")
	plaintext := []byte("hello weixin")
	ciphertext, err := encryptAESECB(plaintext, key)
	if err != nil {
		t.Fatalf("encryptAESECB() error = %v", err)
	}

	fullURLAttempts := 0
	constructedAttempts := 0
	ch := &WeixinChannel{
		api: &ApiClient{
			HttpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() == "https://full.example.com/download?encrypted_query_param=token&taskid=123" {
					fullURLAttempts++
					return &http.Response{
						StatusCode: http.StatusInternalServerError,
						Body:       io.NopCloser(bytes.NewReader(nil)),
						Header:     make(http.Header),
					}, nil
				}
				if r.URL.String() != "https://cdn.example.com/download?encrypted_query_param=token" {
					t.Fatalf("unexpected fallback request: %s", r.URL.String())
				}
				constructedAttempts++
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(ciphertext)),
					Header:     make(http.Header),
				}, nil
			})},
		},
		config: &config.WeixinSettings{
			CDNBaseURL: "https://cdn.example.com",
		},
		typingCache: make(map[string]typingTicketCacheEntry),
	}

	got, err := ch.downloadAndDecryptCDNBuffer(
		context.Background(),
		"token",
		"https://full.example.com/download?encrypted_query_param=token&taskid=123",
		key,
	)
	if err != nil {
		t.Fatalf("downloadAndDecryptCDNBuffer() error = %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("downloadAndDecryptCDNBuffer() = %q, want %q", got, plaintext)
	}
	if fullURLAttempts == 0 {
		t.Fatalf("fullURLAttempts = %d, want > 0", fullURLAttempts)
	}
	if constructedAttempts == 0 {
		t.Fatalf("constructedAttempts = %d, want > 0", constructedAttempts)
	}
}

func TestBuildCDNDownloadURLEscapesOpaqueToken(t *testing.T) {
	token := "MFcCAQAESzBJAgEAAgSieMV9AgM9CcwCBEoKPqICBGnHZB0EJDk4OWY5YWU0LTc4OGItNGQ5Ni1iMjZhLWU4YjhlMmEwOWVkZgIEIR0IAgIBAAQFAExUPQA%3D"

	got := buildCDNDownloadURL("https://cdn.example.com", token)

	if got != "https://cdn.example.com/download?encrypted_query_param=MFcCAQAESzBJAgEAAgSieMV9AgM9CcwCBEoKPqICBGnHZB0EJDk4OWY5YWU0LTc4OGItNGQ5Ni1iMjZhLWU4YjhlMmEwOWVkZgIEIR0IAgIBAAQFAExUPQA%253D" {
		t.Fatalf("buildCDNDownloadURL() = %q", got)
	}
}

func TestUploadBufferToCDN(t *testing.T) {
	key := []byte("1234567890abcdef")
	plaintext := []byte("upload me")
	wantCipher, err := encryptAESECB(plaintext, key)
	if err != nil {
		t.Fatalf("encryptAESECB() error = %v", err)
	}

	ch := &WeixinChannel{
		api: &ApiClient{
			HttpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/upload" {
					t.Fatalf("upload path = %q, want /upload", r.URL.Path)
				}
				if got := r.URL.Query().Get("encrypted_query_param"); got != "upload-param" {
					t.Fatalf("encrypted_query_param = %q, want upload-param", got)
				}
				if got := r.URL.Query().Get("filekey"); got != "file-key" {
					t.Fatalf("filekey = %q, want file-key", got)
				}
				body, _ := io.ReadAll(r.Body)
				if !bytes.Equal(body, wantCipher) {
					t.Fatalf("upload body = %x, want %x", body, wantCipher)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Header: http.Header{
						"X-Encrypted-Param": []string{"download-param"},
					},
				}, nil
			})},
		},
		config: &config.WeixinSettings{
			CDNBaseURL: "https://cdn.example.com",
		},
		typingCache: make(map[string]typingTicketCacheEntry),
	}

	got, err := ch.uploadBufferToCDN(context.Background(), plaintext, "upload-param", "", "file-key", key)
	if err != nil {
		t.Fatalf("uploadBufferToCDN() error = %v", err)
	}
	if got != "download-param" {
		t.Fatalf("uploadBufferToCDN() = %q, want download-param", got)
	}
}

func TestLoadSaveGetUpdatesBuf(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sync.json")

	if err := saveGetUpdatesBuf(path, "cursor-123"); err != nil {
		t.Fatalf("saveGetUpdatesBuf() error = %v", err)
	}

	got, err := loadGetUpdatesBuf(path)
	if err != nil {
		t.Fatalf("loadGetUpdatesBuf() error = %v", err)
	}
	if got != "cursor-123" {
		t.Fatalf("loadGetUpdatesBuf() = %q, want cursor-123", got)
	}
}

func TestBuildWeixinSyncBufPathUsesPicoclawHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)

	wxCfg := &config.WeixinSettings{
		BaseURL: "https://ilinkai.weixin.qq.com/",
	}
	wxCfg.SetToken("token-123")
	got := buildWeixinSyncBufPath(wxCfg)
	if filepath.Dir(got) != filepath.Join(home, "channels", "weixin", "sync") {
		t.Fatalf("sync path dir = %q", filepath.Dir(got))
	}
}

func TestSessionPauseGuard(t *testing.T) {
	ch := &WeixinChannel{
		typingCache: make(map[string]typingTicketCacheEntry),
	}

	ch.pauseSession("getupdates", 0, weixinSessionExpiredCode, "expired")

	if err := ch.ensureSessionActive(); !errors.Is(err, basechannels.ErrSendFailed) {
		t.Fatalf("ensureSessionActive() error = %v, want ErrSendFailed", err)
	}

	ch.pauseMu.Lock()
	ch.pauseUntil = time.Now().Add(-time.Second)
	ch.pauseMu.Unlock()

	if err := ch.ensureSessionActive(); err != nil {
		t.Fatalf("ensureSessionActive() after expiry error = %v, want nil", err)
	}
}

func TestSelectInboundMediaItemFallsBackToRefMessage(t *testing.T) {
	msg := WeixinMessage{
		ItemList: []MessageItem{
			{
				Type: MessageItemTypeText,
				TextItem: &TextItem{
					Text: "look",
				},
				RefMsg: &RefMessage{
					MessageItem: &MessageItem{
						Type: MessageItemTypeImage,
						ImageItem: &ImageItem{
							Media: &CDNMedia{
								EncryptQueryParam: "abc",
							},
						},
					},
				},
			},
		},
	}

	item := selectInboundMediaItem(msg)
	if item == nil {
		t.Fatal("selectInboundMediaItem() = nil, want ref media item")
	}
	if item.Type != MessageItemTypeImage {
		t.Fatalf("selectInboundMediaItem().Type = %d, want %d", item.Type, MessageItemTypeImage)
	}
}

func TestOutboundMediaKindMapsAudioToSupportedTypes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		partType    string
		filename    string
		contentType string
		want        int
	}{
		{"audio", "tts-1.mp3", "audio/mpeg", UploadMediaTypeFile},
		{"audio", "", "audio/mpeg", UploadMediaTypeFile},
		{"audio", "voice.silk", "", UploadMediaTypeVoice},
		{"audio", "voice.amr", "", UploadMediaTypeFile},
		{"audio", "voice.wav", "audio/wav", UploadMediaTypeFile},
		{"audio", "", "application/octet-stream", UploadMediaTypeFile},
		{"", "tts-1.mp3", "audio/mpeg", UploadMediaTypeFile},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.filename+"_"+tc.contentType, func(t *testing.T) {
			t.Parallel()
			if got := outboundMediaKind(tc.partType, tc.filename, tc.contentType); got != tc.want {
				t.Fatalf("outboundMediaKind() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestSendUploadedMedia_SendsSilkVoiceItem(t *testing.T) {
	var requests []SendMessageReq
	ch := &WeixinChannel{
		api: &ApiClient{
			BaseURL: "https://ilinkai.weixin.qq.com/",
			HttpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/ilink/bot/sendmessage" {
					t.Fatalf("sendmessage path = %q, want /ilink/bot/sendmessage", r.URL.Path)
				}
				var req SendMessageReq
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Fatalf("decode sendmessage req: %v", err)
				}
				requests = append(requests, req)
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"ret":0,"errcode":0}`))),
					Header:     make(http.Header),
				}, nil
			})},
		},
		typingCache: make(map[string]typingTicketCacheEntry),
	}

	err := ch.sendUploadedMedia(
		context.Background(),
		"user-1",
		"ctx-1",
		"",
		UploadMediaTypeVoice,
		&uploadedFileInfo{
			downloadParam:   "download-token",
			aesKeyHex:       "31323334353637383930616263646566",
			fileSize:        1024,
			cipherSize:      1040,
			filename:        "voice.silk",
			voiceEncodeType: weixinVoiceEncodeSILK,
		},
	)
	if err != nil {
		t.Fatalf("sendUploadedMedia() error = %v", err)
	}
	if len(requests) != 1 {
		t.Fatalf("sendUploadedMedia() sent %d requests, want 1", len(requests))
	}
	items := requests[0].Msg.ItemList
	if len(items) != 1 || items[0].Type != MessageItemTypeVoice {
		t.Fatalf("item = %+v, want voice item", items)
	}
	voice := items[0].VoiceItem
	if voice == nil || voice.Media == nil {
		t.Fatalf("voice item = %+v, want media", voice)
	}
	if voice.EncodeType != weixinVoiceEncodeSILK {
		t.Fatalf("voice encode_type = %d, want %d (silk)", voice.EncodeType, weixinVoiceEncodeSILK)
	}
	if voice.Text != "" {
		t.Fatalf("voice text = %q, want empty", voice.Text)
	}
	if items[0].FileItem != nil {
		t.Fatal("voice item must not be serialized as a file")
	}
}

func TestSendUploadedMedia_SendsCaptionAsSeparateTextBeforeMedia(t *testing.T) {
	var requests []SendMessageReq
	ch := &WeixinChannel{
		api: &ApiClient{
			BaseURL: "https://ilinkai.weixin.qq.com/",
			HttpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/ilink/bot/sendmessage" {
					t.Fatalf("sendmessage path = %q, want /ilink/bot/sendmessage", r.URL.Path)
				}
				var req SendMessageReq
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Fatalf("decode sendmessage req: %v", err)
				}
				requests = append(requests, req)
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"ret":0,"errcode":0}`))),
					Header:     make(http.Header),
				}, nil
			})},
		},
		typingCache: make(map[string]typingTicketCacheEntry),
	}

	err := ch.sendUploadedMedia(
		context.Background(),
		"user-1",
		"ctx-1",
		"recipe translation",
		UploadMediaTypeImage,
		&uploadedFileInfo{
			downloadParam: "download-token",
			aesKeyHex:     "31323334353637383930616263646566",
			fileSize:      11,
			cipherSize:    16,
			filename:      "photo.png",
		},
	)
	if err != nil {
		t.Fatalf("sendUploadedMedia() error = %v", err)
	}
	if len(requests) != 2 {
		t.Fatalf("sendUploadedMedia() sent %d requests, want 2", len(requests))
	}
	if len(requests[0].Msg.ItemList) != 1 || requests[0].Msg.ItemList[0].Type != MessageItemTypeText {
		t.Fatalf("first request item = %+v, want text item", requests[0].Msg.ItemList)
	}
	if got := requests[0].Msg.ItemList[0].TextItem.Text; got != "recipe translation" {
		t.Fatalf("first request text = %q, want recipe translation", got)
	}
	if len(requests[1].Msg.ItemList) != 1 || requests[1].Msg.ItemList[0].Type != MessageItemTypeImage {
		t.Fatalf("second request item = %+v, want image item", requests[1].Msg.ItemList)
	}
	if requests[1].Msg.ItemList[0].ImageItem == nil || requests[1].Msg.ItemList[0].ImageItem.Media == nil {
		t.Fatalf("second request image media = %+v, want media ref", requests[1].Msg.ItemList[0].ImageItem)
	}
}

func TestOutboundMediaKindVoiceType(t *testing.T) {
	if got := outboundMediaKind("voice", "tts-1.silk", "audio/silk"); got != UploadMediaTypeVoice {
		t.Fatalf("voice+silk kind = %d, want %d", got, UploadMediaTypeVoice)
	}
	if got := outboundMediaKind("voice", "tts-1.mp3", "audio/mpeg"); got != UploadMediaTypeFile {
		t.Fatalf("voice+mp3 kind = %d, want %d", got, UploadMediaTypeFile)
	}
	if got := outboundMediaKind("audio", "tts-1.silk", "audio/silk"); got != UploadMediaTypeVoice {
		t.Fatalf("audio+silk kind = %d, want %d", got, UploadMediaTypeVoice)
	}
}

func TestSendMediaPartVoiceMP3ConvertsToSilk(t *testing.T) {
	if !silk.Available() {
		t.Skip("SILK unavailable on this build")
	}
	source, err := filepath.Abs("../../audio/silk/testdata/voice.mp3")
	if err != nil {
		t.Fatalf("Abs: %v", err)
	}
	info, err := os.Stat(source)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}

	var uploadReq GetUploadUrlReq
	var sent SendMessageReq
	var uploadedSize int64
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ilink/bot/getuploadurl":
			if err := json.NewDecoder(r.Body).Decode(&uploadReq); err != nil {
				t.Errorf("decode getuploadurl: %v", err)
			}
			_ = json.NewEncoder(w).Encode(GetUploadUrlResp{
				APIStatus:     APIStatus{Ret: 0, Errcode: 0},
				UploadFullURL: srv.URL + "/upload",
			})
		case "/upload":
			n, _ := io.Copy(io.Discard, r.Body)
			uploadedSize = n
			w.Header().Set("X-Encrypted-Param", "token-1")
			w.WriteHeader(http.StatusOK)
		case "/ilink/bot/sendmessage":
			if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
				t.Errorf("decode sendmessage: %v", err)
			}
			_ = json.NewEncoder(w).Encode(SendMessageResp{APIStatus: APIStatus{Ret: 0, Errcode: 0}})
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store := media.NewFileMediaStoreWithCleanup(media.MediaCleanerConfig{Dir: t.TempDir()})
	ref, err := store.Store(source, media.MediaMeta{Filename: "voice.mp3", ContentType: "audio/mpeg"}, "test")
	if err != nil {
		t.Fatalf("Store: %v", err)
	}
	base := basechannels.NewBaseChannel("weixin", nil, nil, nil)
	base.SetMediaStore(store)
	ch := &WeixinChannel{
		BaseChannel: base,
		config:      &config.WeixinSettings{VoiceSilkEnabled: true, VoiceMaxSeconds: 60},
		api:         &ApiClient{BaseURL: srv.URL + "/", HttpClient: srv.Client()},
	}

	if err := ch.sendMediaPart(context.Background(), "user-1", "ctx-1", bus.MediaPart{
		Type:        "voice",
		Ref:         ref,
		Filename:    "voice.mp3",
		ContentType: "audio/mpeg",
	}); err != nil {
		t.Fatalf("sendMediaPart: %v", err)
	}

	if uploadReq.MediaType != UploadMediaTypeVoice {
		t.Fatalf("media_type = %d, want %d (voice)", uploadReq.MediaType, UploadMediaTypeVoice)
	}
	if uploadReq.Rawsize <= 0 || uploadReq.Rawsize >= info.Size() {
		t.Fatalf("rawsize = %d, want SILK smaller than source %d", uploadReq.Rawsize, info.Size())
	}
	if uploadedSize == 0 {
		t.Fatal("CDN upload body is empty")
	}
	items := sent.Msg.ItemList
	if len(items) != 1 || items[0].Type != MessageItemTypeVoice || items[0].VoiceItem == nil {
		t.Fatalf("item = %+v, want voice item", items)
	}
	if got := items[0].VoiceItem.EncodeType; got != weixinVoiceEncodeSILK {
		t.Fatalf("encode_type = %d, want %d", got, weixinVoiceEncodeSILK)
	}
}
