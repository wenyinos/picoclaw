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
		if _, err := SynthesizeAndStore(context.Background(), provider, store, "hello", "", "discord", "chat"); err == nil {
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
			if _, err := SynthesizeAndStore(context.Background(), provider, store, "hello", "", "discord", "chat"); err == nil {
				t.Fatal("expected bad MP3 rejection")
			}
			assertNoMediaFiles(t, dir)
		})
	}
}
