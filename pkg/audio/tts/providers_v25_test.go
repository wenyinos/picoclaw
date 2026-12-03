package tts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func newVoiceProfile(baseURL, model, voice string, key string) config.VoiceTTSProviderConfig {
	return config.VoiceTTSProviderConfig{
		BaseURL:      baseURL,
		Model:        model,
		DefaultMode:  ModePreset,
		DefaultVoice: voice,
		APIKey:       *config.NewSecureString(key),
	}
}

func TestResolveMimoEndpointStrict(t *testing.T) {
	t.Parallel()
	endpoint, err := resolveMimoEndpoint("https://example.com/v1/")
	if err != nil {
		t.Fatalf("resolveMimoEndpoint failed: %v", err)
	}
	if endpoint != "https://example.com/v1/chat/completions" {
		t.Fatalf("endpoint = %q", endpoint)
	}
	for _, invalid := range []string{
		"https://example.com",
		"https://example.com/",
		"https://example.com/v1/chat/completions",
		"ftp://example.com/v1",
	} {
		if _, err := resolveMimoEndpoint(invalid); err == nil {
			t.Fatalf("expected invalid MiMo base URL %q", invalid)
		}
	}
}

func TestResolveQwenEndpointUsesPublicCompatibleBase(t *testing.T) {
	t.Parallel()
	endpoint, err := resolveQwenEndpoint("https://dashscope.aliyuncs.com/compatible-mode/v1")
	if err != nil {
		t.Fatalf("resolveQwenEndpoint failed: %v", err)
	}
	const want = "https://dashscope.aliyuncs.com/api/v1/services/audio/tts/SpeechSynthesizer"
	if endpoint != want {
		t.Fatalf("endpoint = %q, want %q", endpoint, want)
	}
	for _, invalid := range []string{
		"https://dashscope.aliyuncs.com/api/v1",
		"https://dashscope.aliyuncs.com/compatible-mode/v1/services/audio/tts/SpeechSynthesizer",
		"https://dashscope.aliyuncs.com/",
	} {
		if _, err := resolveQwenEndpoint(invalid); err == nil {
			t.Fatalf("expected invalid Qwen base URL %q", invalid)
		}
	}
}

func TestMimoProviderModesRequestContracts(t *testing.T) {
	t.Parallel()

	var (
		mu       sync.Mutex
		requests []map[string]any
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if got := r.Header.Get("api-key"); got != "mimo-key" {
			t.Errorf("api-key = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		mu.Lock()
		requests = append(requests, body)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{
					"audio":              map[string]any{"data": base64.StdEncoding.EncodeToString([]byte("ID3mimo"))},
					"final_text_preview": "generated preview",
				},
			}},
		})
	}))
	defer server.Close()

	profile := newVoiceProfile(server.URL+"/v1", "mimo-v2.5-tts", "mimo_default", "mimo-key")
	profile.DesignModel = "mimo-v2.5-tts-voicedesign"
	profile.DefaultStyle = "warm default style"
	profile.VoiceDesign = "warm default voice design"
	profile.DefaultMode = ModePreset
	profile.OptimizeTextPreview = true
	provider, err := NewMimoTTSProviderFromConfig(profile)
	if err != nil {
		t.Fatalf("NewMimoTTSProviderFromConfig: %v", err)
	}

	cases := []struct {
		name       string
		request    SynthesisRequest
		wantModel  string
		wantRoles  []string
		wantVoice  string
		wantOptimz bool
	}{
		{
			name:      "preset",
			request:   SynthesisRequest{Mode: ModePreset, Text: "hello"},
			wantModel: "mimo-v2.5-tts",
			wantRoles: []string{"assistant"},
			wantVoice: "mimo_default",
		},
		{
			name:      "style",
			request:   SynthesisRequest{Mode: ModeStyle, Text: "hello", Style: "happy"},
			wantModel: "mimo-v2.5-tts",
			wantRoles: []string{"user", "assistant"},
			wantVoice: "mimo_default",
		},
		{
			name:       "design optimize uses preview",
			request:    SynthesisRequest{Mode: ModeDesign, VoiceDescription: "soft voice"},
			wantModel:  "mimo-v2.5-tts-voicedesign",
			wantRoles:  []string{"user"},
			wantVoice:  "",
			wantOptimz: true,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			result, err := provider.SynthesizeWithRequest(context.Background(), tc.request)
			if err != nil {
				t.Fatalf("SynthesizeWithRequest: %v", err)
			}
			if _, err := io.ReadAll(result.Stream); err != nil {
				t.Fatalf("read stream: %v", err)
			}
			_ = result.Stream.Close()
			if result.FileExt != ".mp3" || result.ContentType != "audio/mpeg" {
				t.Fatalf("metadata = %q/%q", result.FileExt, result.ContentType)
			}
			if result.FinalTextPreview != "generated preview" {
				t.Fatalf("preview = %q", result.FinalTextPreview)
			}
		})
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(requests))
	}
	for idx, want := range cases {
		body := requests[idx]
		if body["model"] != want.wantModel {
			t.Fatalf("%s model = %#v", want.name, body["model"])
		}
		messages, ok := body["messages"].([]any)
		if !ok || len(messages) != len(want.wantRoles) {
			t.Fatalf("%s messages = %#v", want.name, body["messages"])
		}
		for i, role := range want.wantRoles {
			message := messages[i].(map[string]any)
			if message["role"] != role {
				t.Fatalf("%s message[%d] role = %#v", want.name, i, message["role"])
			}
		}
		audio := body["audio"].(map[string]any)
		if audio["format"] != "mp3" {
			t.Fatalf("%s format = %#v", want.name, audio["format"])
		}
		if want.wantVoice == "" {
			if _, exists := audio["voice"]; exists {
				t.Fatalf("%s design request must not include voice", want.name)
			}
		} else if audio["voice"] != want.wantVoice {
			t.Fatalf("%s voice = %#v", want.name, audio["voice"])
		}
		if want.wantOptimz && audio["optimize_text_preview"] != true {
			t.Fatalf("%s optimize = %#v", want.name, audio["optimize_text_preview"])
		}
	}
}

func TestMimoProviderDoesNotTryFallbackPath(t *testing.T) {
	t.Parallel()
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		http.Error(w, "rejected", http.StatusBadRequest)
	}))
	defer server.Close()

	provider, err := NewMimoTTSProviderFromConfig(
		newVoiceProfile(server.URL+"/v1", "mimo-v2.5-tts", "mimo_default", "key"),
	)
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	_, err = provider.SynthesizeWithRequest(context.Background(), SynthesisRequest{Text: "hello"})
	if err == nil {
		t.Fatal("expected error")
	}
	if len(paths) != 1 || paths[0] != "/v1/chat/completions" {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestQwenProviderNativeProtocolAndDownload(t *testing.T) {
	t.Parallel()

	const audioPayload = "ID3qwen-audio"
	var (
		paths      []string
		authHeader string
		request    map[string]any
	)
	var testServer *httptest.Server
	testServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/v1/services/audio/tts/SpeechSynthesizer":
			authHeader = r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&request)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output": map[string]any{
					"audio": map[string]any{"url": testServer.URL + "/audio.mp3"},
				},
			})
		case "/audio.mp3":
			if r.Header.Get("Authorization") != "" {
				t.Error("audio download must not carry Authorization")
			}
			_, _ = w.Write([]byte(audioPayload))
		default:
			http.NotFound(w, r)
		}
	}))
	defer testServer.Close()

	profile := newVoiceProfile(
		testServer.URL+"/compatible-mode/v1",
		"qwen-audio-3.1-tts-flash",
		"longanhuan_v3.1",
		"qwen-key",
	)
	profile.SampleRate = 24000
	provider, err := NewQwenTTSProviderFromConfig(profile)
	if err != nil {
		t.Fatalf("NewQwenTTSProviderFromConfig: %v", err)
	}
	result, err := provider.SynthesizeWithRequest(context.Background(), SynthesisRequest{
		Mode:  ModeStyle,
		Text:  "hello",
		Style: "slow and warm",
	})
	if err != nil {
		t.Fatalf("SynthesizeWithRequest: %v", err)
	}
	data, _ := io.ReadAll(result.Stream)
	_ = result.Stream.Close()
	if string(data) != audioPayload {
		t.Fatalf("audio = %q", data)
	}
	if authHeader != "Bearer qwen-key" {
		t.Fatalf("authorization = %q", authHeader)
	}
	if len(paths) != 2 || paths[0] != "/api/v1/services/audio/tts/SpeechSynthesizer" || paths[1] != "/audio.mp3" {
		t.Fatalf("paths = %#v", paths)
	}
	if request["model"] != "qwen-audio-3.1-tts-flash" {
		t.Fatalf("model = %#v", request["model"])
	}
	input, ok := request["input"].(map[string]any)
	if !ok {
		t.Fatalf("input = %#v", request["input"])
	}
	if input["format"] != "mp3" || input["sample_rate"] != float64(24000) ||
		input["instruction"] != "slow and warm" || input["text"] != "hello" ||
		input["voice"] != "longanhuan_v3.1" {
		t.Fatalf("input = %#v", input)
	}
	if _, exists := request["messages"]; exists {
		t.Fatal("Qwen request must not include chat messages")
	}
}

func TestQwenProviderMissingAudioURL(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"output": map[string]any{}})
	}))
	defer server.Close()

	profile := newVoiceProfile(
		server.URL+"/compatible-mode/v1",
		"qwen-audio-3.1-tts-flash",
		"Cherry",
		"key",
	)
	profile.SampleRate = 24000
	provider, err := NewQwenTTSProviderFromConfig(profile)
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	_, err = provider.SynthesizeWithRequest(context.Background(), SynthesisRequest{Text: "hello"})
	if err == nil || !strings.Contains(err.Error(), "missing output.audio.url") {
		t.Fatalf("error = %v", err)
	}
}

func TestQwenProviderDoesNotTryFallbackProtocol(t *testing.T) {
	t.Parallel()
	var (
		mu    sync.Mutex
		paths []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		http.NotFound(w, r)
	}))
	defer server.Close()

	profile := newVoiceProfile(
		server.URL+"/compatible-mode/v1",
		"qwen-audio-3.1-tts-flash",
		"Cherry",
		"key",
	)
	profile.SampleRate = 24000
	provider, err := NewQwenTTSProviderFromConfig(profile)
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	_, err = provider.SynthesizeWithRequest(context.Background(), SynthesisRequest{Text: "hello"})
	if err == nil {
		t.Fatal("expected error")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 1 || paths[0] != "/api/v1/services/audio/tts/SpeechSynthesizer" {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestQwenProviderRejectsNonMP3Download(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/services/audio/tts/SpeechSynthesizer":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output": map[string]any{
					"audio": map[string]any{"url": "http://" + r.Host + "/not-audio"},
				},
			})
		case "/not-audio":
			_, _ = w.Write([]byte("plain text"))
		}
	}))
	defer server.Close()

	profile := newVoiceProfile(
		server.URL+"/compatible-mode/v1",
		"qwen-audio-3.1-tts-flash",
		"Cherry",
		"key",
	)
	profile.SampleRate = 24000
	provider, err := NewQwenTTSProviderFromConfig(profile)
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	_, err = provider.SynthesizeWithRequest(context.Background(), SynthesisRequest{Text: "hello"})
	if err == nil || !strings.Contains(err.Error(), "not a valid MP3") {
		t.Fatalf("error = %v", err)
	}
}

func TestResolveTTSDirectProviderTakesPrecedence(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{
		Voice: config.VoiceConfig{
			TTSModelName: "legacy",
			TTS: config.VoiceTTSConfig{
				ActiveProvider: ProviderQwenAudio,
				Providers: map[string]config.VoiceTTSProviderConfig{
					ProviderQwenAudio: func() config.VoiceTTSProviderConfig {
						p := newVoiceProfile(
							"https://dashscope.aliyuncs.com/compatible-mode/v1",
							"qwen-audio-3.1-tts-flash",
							"longanhuan_v3.1",
							"qwen-key",
						)
						p.SampleRate = 24000
						return p
					}(),
				},
			},
		},
	}
	provider, err := ResolveTTS(cfg)
	if err != nil {
		t.Fatalf("ResolveTTS: %v", err)
	}
	if _, ok := provider.(*QwenTTSProvider); !ok {
		t.Fatalf("provider type = %T", provider)
	}
}
