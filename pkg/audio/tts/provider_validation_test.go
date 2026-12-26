package tts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

func assertNoMediaFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("media store cache dir has leftover files after rejected audio: %v", names)
	}
}

func TestProvidersRejectBadMP3BeforeMediaStore(t *testing.T) {
	badPayload := []byte("ID3bad-audio")

	t.Run("mimo", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"message": map[string]any{
						"audio": map[string]any{
							"data": base64.StdEncoding.EncodeToString(badPayload),
						},
					},
				}},
			})
		}))
		defer server.Close()
		provider, err := NewMimoTTSProviderFromConfig(
			newVoiceProfile(server.URL+"/v1", "mimo-v2.5-tts", "mimo_default", "key"),
		)
		if err != nil {
			t.Fatalf("provider: %v", err)
		}
		dir := t.TempDir()
		store := media.NewFileMediaStoreWithCleanup(media.MediaCleanerConfig{Dir: dir})
		if _, err := SynthesizeAndStore(
			context.Background(),
			provider,
			store,
			"hello",
			"",
			"discord",
			"chat",
		); err == nil {
			t.Fatal("expected bad MP3 rejection")
		}
		assertNoMediaFiles(t, dir)
	})

	for _, tc := range []struct {
		name         string
		providerName string
		baseSuffix   string
		model        string
		voice        string
		endpoint     string
	}{
		{
			name:         "qwen",
			providerName: ProviderQwenAudio,
			baseSuffix:   "/compatible-mode/v1",
			model:        "qwen-audio-3.1-tts-flash",
			voice:        "longanhuan_v3.1",
			endpoint:     "/api/v1/services/audio/tts/SpeechSynthesizer",
		},
		{
			name:         "voice-studio",
			providerName: ProviderVoiceStudio,
			baseSuffix:   "",
			model:        "cosyvoice-v3-flash",
			voice:        "55150124-5f83-4587-8090-ee33e0f0545d",
			endpoint:     "/v1/tts/synthesize",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case tc.endpoint:
					_ = json.NewEncoder(w).Encode(map[string]any{
						"output": map[string]any{
							"audio": map[string]any{"url": server.URL + "/bad.mp3"},
						},
					})
				case "/bad.mp3":
					_, _ = w.Write(badPayload)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			profile := newVoiceProfile(
				server.URL+tc.baseSuffix,
				tc.model,
				tc.voice,
				"key",
			)
			profile.PrivateHostWhitelist = config.FlexibleStringSlice{"127.0.0.1"}
			profile.SampleRate = 24000
			provider, err := NewProviderFromProfile(tc.providerName, profile)
			if err != nil {
				t.Fatalf("provider: %v", err)
			}
			dir := t.TempDir()
			store := media.NewFileMediaStoreWithCleanup(media.MediaCleanerConfig{Dir: dir})
			if _, err := SynthesizeAndStore(
				context.Background(),
				provider,
				store,
				"hello",
				"",
				"discord",
				"chat",
			); err == nil {
				t.Fatal("expected bad MP3 rejection")
			}
			assertNoMediaFiles(t, dir)
		})
	}
}

func TestOpenAITTSProviderFromConfig_DefaultsToMP3AndSupportsRequest(t *testing.T) {
	var gotBody map[string]any
	var gotPath string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if got := r.Header.Get("Authorization"); got != "Bearer sk-tts-test" {
			t.Errorf("Authorization = %q, want Bearer sk-tts-test", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("fake-mp3"))
	}))
	defer server.Close()

	profile := newVoiceProfile(server.URL+"/v1", "gpt-4o-mini-tts", "alloy", "sk-tts-test")
	provider, err := NewProviderFromProfile(ProviderOpenAI, profile)
	if err != nil {
		t.Fatalf("NewProviderFromProfile(openai) error: %v", err)
	}
	reqProvider, ok := provider.(RequestTTSProvider)
	if !ok {
		t.Fatalf("expected OpenAITTSProvider to implement RequestTTSProvider")
	}

	res, err := reqProvider.SynthesizeWithRequest(context.Background(), SynthesisRequest{
		Text:  "hello",
		Voice: "nova",
	})
	if err != nil {
		t.Fatalf("SynthesizeWithRequest() error: %v", err)
	}
	_ = res.Stream.Close()

	if gotPath != "/v1/audio/speech" {
		t.Errorf("path = %q, want /v1/audio/speech", gotPath)
	}
	if gotBody["response_format"] != "mp3" {
		t.Errorf("response_format = %v, want mp3", gotBody["response_format"])
	}
	if gotBody["voice"] != "nova" {
		t.Errorf("voice = %v, want nova", gotBody["voice"])
	}
	if res.FileExt != ".mp3" || res.ContentType != "audio/mpeg" {
		t.Errorf("audio meta = (%q, %q), want (.mp3, audio/mpeg)", res.FileExt, res.ContentType)
	}
}

func TestOpenAITTSProviderValidation(t *testing.T) {
	if err := ValidateProviderBaseURL(ProviderOpenAI, "https://api.openai.com/v1"); err != nil {
		t.Fatalf("expected valid OpenAI base URL, got: %v", err)
	}
	if err := ValidateProviderBaseURL(ProviderOpenAI, "ftp://invalid"); err == nil {
		t.Fatal("expected error for non-http(s) base URL")
	}
	if _, ok := ProviderPresetByID(ProviderOpenAI); !ok {
		t.Fatal("expected OpenAI preset to be registered")
	}
	if _, err := NewOpenAITTSProviderFromConfig(
		newVoiceProfile("https://api.openai.com/v1", "gpt-4o-mini-tts", "alloy", ""),
	); err == nil {
		t.Fatal("expected error for missing api key")
	}
}
