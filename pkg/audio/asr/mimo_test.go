package asr

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func testMimoProfile(baseURL string) config.TranscribeAudioProviderConfig {
	return config.TranscribeAudioProviderConfig{
		BaseURL:        baseURL,
		Model:          "mimo-v2.5-asr",
		Language:       "zh",
		TimeoutSeconds: 600,
		APIKey:         *config.NewSecureString("mimo-key"),
	}
}

func TestMimoProviderTranscribeWAV(t *testing.T) {
	var gotModel, gotData, gotLanguage, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		gotModel, _ = body["model"].(string)
		if options, ok := body["asr_options"].(map[string]any); ok {
			gotLanguage, _ = options["language"].(string)
		}
		messages, _ := body["messages"].([]any)
		if len(messages) == 1 {
			content, _ := messages[0].(map[string]any)["content"].([]any)
			if len(content) == 1 {
				part, _ := content[0].(map[string]any)
				if audio, ok := part["input_audio"].(map[string]any); ok {
					gotData, _ = audio["data"].(string)
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{
					"message": map[string]any{"content": "北京的天气。", "role": "assistant"},
				},
			},
		})
	}))
	defer server.Close()

	audioPath := filepath.Join(t.TempDir(), "sample.wav")
	raw := []byte("RIFFsample-audio")
	if err := os.WriteFile(audioPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	provider, err := NewMimoProvider(testMimoProfile(server.URL))
	if err != nil {
		t.Fatalf("NewMimoProvider: %v", err)
	}
	resp, err := provider.TranscribeFile(context.Background(), audioPath, TranscribeOptions{})
	if err != nil {
		t.Fatalf("TranscribeFile: %v", err)
	}
	if resp.Text != "北京的天气。" {
		t.Fatalf("text = %q", resp.Text)
	}
	if gotModel != "mimo-v2.5-asr" {
		t.Fatalf("model = %q", gotModel)
	}
	if gotAuth != "Bearer mimo-key" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotLanguage != "zh" {
		t.Fatalf("language = %q", gotLanguage)
	}
	wantData := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(raw)
	if gotData != wantData {
		t.Fatalf("audio data = %q, want %q", gotData, wantData)
	}
}

func TestMimoProviderMP3DataURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		messages, _ := body["messages"].([]any)
		content, _ := messages[0].(map[string]any)["content"].([]any)
		audio, _ := content[0].(map[string]any)["input_audio"].(map[string]any)
		if data, _ := audio["data"].(string); !strings.HasPrefix(data, "data:audio/mpeg;base64,") {
			t.Errorf("mp3 data URL = %q", data)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": "hello"}}},
		})
	}))
	defer server.Close()

	audioPath := filepath.Join(t.TempDir(), "sample.mp3")
	if err := os.WriteFile(audioPath, []byte("ID3mp3"), 0o600); err != nil {
		t.Fatal(err)
	}
	provider, _ := NewMimoProvider(testMimoProfile(server.URL))
	resp, err := provider.TranscribeFile(context.Background(), audioPath, TranscribeOptions{})
	if err != nil {
		t.Fatalf("TranscribeFile: %v", err)
	}
	if resp.Text != "hello" {
		t.Fatalf("text = %q", resp.Text)
	}
}

func TestMimoProviderAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer server.Close()

	audioPath := filepath.Join(t.TempDir(), "sample.wav")
	if err := os.WriteFile(audioPath, []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	provider, _ := NewMimoProvider(testMimoProfile(server.URL))
	_, err := provider.TranscribeFile(context.Background(), audioPath, TranscribeOptions{})
	if err == nil || !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("err = %v, want invalid api key", err)
	}
	if strings.Contains(err.Error(), "mimo-key") {
		t.Fatal("error must not leak API key")
	}
}

func TestMimoProviderValidation(t *testing.T) {
	profile := testMimoProfile("https://api.example.test")
	profile.APIKey = config.SecureString{}
	if _, err := NewMimoProvider(profile); err == nil {
		t.Fatal("missing api_key must fail")
	}
	profile = testMimoProfile("https://api.example.test")
	profile.Language = "fr"
	if _, err := NewMimoProvider(profile); err == nil {
		t.Fatal("unsupported language must fail")
	}
}

func TestProviderTranscriberFromConfigSelectsMimo(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Tools.TranscribeAudio.Enabled = true
	cfg.Tools.TranscribeAudio.ActiveProvider = config.ASRProviderMimo
	cfg.Tools.TranscribeAudio.Providers[config.ASRProviderMimo] = testMimoProfile("https://api.example.test")
	tr := DetectTranscriber(cfg)
	if tr == nil || tr.Name() != "mimo-asr" {
		t.Fatalf("DetectTranscriber() = %v, want mimo-asr", tr)
	}
}
