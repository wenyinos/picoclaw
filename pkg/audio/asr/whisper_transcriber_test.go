package asr

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestWhisperTranscriberTranscribeDataUsesConfiguredModel(t *testing.T) {
	var gotModel string
	var gotPath string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if got := r.Header.Get("Authorization"); got != "Bearer sk-openai-test" {
			t.Errorf("Authorization = %q, want %q", got, "Bearer sk-openai-test")
		}

		reader, err := r.MultipartReader()
		if err != nil {
			t.Fatalf("MultipartReader() error: %v", err)
		}

		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("NextPart() error: %v", err)
			}

			data, err := io.ReadAll(part)
			if err != nil {
				t.Fatalf("ReadAll() error: %v", err)
			}

			if part.FormName() == "model" {
				gotModel = string(data)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(TranscriptionResponse{Text: "hello from whisper"}); err != nil {
			t.Fatalf("Encode() error: %v", err)
		}
	}))
	defer server.Close()

	tr := NewWhisperTranscriber(&config.ModelConfig{
		Model:   "openai/whisper-1",
		APIBase: server.URL,
		APIKeys: config.SimpleSecureStrings("sk-openai-test"),
	})
	tr.httpClient = server.Client()

	resp, err := tr.TranscribeData(context.Background(), []byte("audio"), "clip.ogg")
	if err != nil {
		t.Fatalf("TranscribeData() error: %v", err)
	}
	if resp.Text != "hello from whisper" {
		t.Errorf("Text = %q, want %q", resp.Text, "hello from whisper")
	}
	if gotModel != "whisper-1" {
		t.Errorf("model field = %q, want %q", gotModel, "whisper-1")
	}
	if gotPath != "/audio/transcriptions" {
		t.Errorf("path = %q, want %q", gotPath, "/audio/transcriptions")
	}
}

func TestWhisperTranscriberUsesEndpointAPIBaseWithoutDoubleAppend(t *testing.T) {
	var gotPath string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(TranscriptionResponse{Text: "ok"}); err != nil {
			t.Fatalf("Encode() error: %v", err)
		}
	}))
	defer server.Close()

	tr := NewWhisperTranscriber(&config.ModelConfig{
		Model:   "groq/whisper-large-v3",
		APIBase: server.URL + "/audio/transcriptions",
		APIKeys: config.SimpleSecureStrings("sk-groq-test"),
	})
	tr.httpClient = server.Client()

	if _, err := tr.TranscribeData(context.Background(), []byte("audio"), "clip.ogg"); err != nil {
		t.Fatalf("TranscribeData() error: %v", err)
	}
	if gotPath != "/audio/transcriptions" {
		t.Errorf("path = %q, want %q", gotPath, "/audio/transcriptions")
	}
}

func TestWhisperProviderFromConfigAndTranscribeFile(t *testing.T) {
	var gotModel, gotLang string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer sk-whisper-test" {
			t.Errorf("Authorization = %q, want Bearer sk-whisper-test", got)
		}
		reader, err := r.MultipartReader()
		if err != nil {
			t.Fatalf("MultipartReader() error: %v", err)
		}
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("NextPart() error: %v", err)
			}
			data, err := io.ReadAll(part)
			if err != nil {
				t.Fatalf("ReadAll() error: %v", err)
			}
			switch part.FormName() {
			case "model":
				gotModel = string(data)
			case "language":
				gotLang = string(data)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(TranscriptionResponse{Text: "transcribed text"})
	}))
	defer server.Close()

	profile := config.TranscribeAudioProviderConfig{
		BaseURL:        server.URL + "/v1",
		Model:          "whisper-1",
		Language:       "zh",
		TimeoutSeconds: 180,
		APIKey:         *config.NewSecureString("sk-whisper-test"),
	}
	provider, err := NewProviderFromConfig(config.ASRProviderWhisper, profile)
	if err != nil {
		t.Fatalf("NewProviderFromConfig(whisper) error: %v", err)
	}
	wt, ok := provider.(*WhisperTranscriber)
	if !ok {
		t.Fatalf("expected *WhisperTranscriber, got %T", provider)
	}
	if wt.httpClient.Timeout != 180*time.Second {
		t.Errorf("timeout = %v, want 180s", wt.httpClient.Timeout)
	}
	wt.httpClient = server.Client()

	audioPath := filepath.Join(t.TempDir(), "sample.mp3")
	if err := os.WriteFile(audioPath, []byte("fake-mp3-data"), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}

	resp, err := provider.TranscribeFile(context.Background(), audioPath, TranscribeOptions{})
	if err != nil {
		t.Fatalf("TranscribeFile() error: %v", err)
	}
	if resp.Text != "transcribed text" {
		t.Errorf("Text = %q, want transcribed text", resp.Text)
	}
	if gotModel != "whisper-1" {
		t.Errorf("model = %q, want whisper-1", gotModel)
	}
	if gotLang != "zh" {
		t.Errorf("language = %q, want zh", gotLang)
	}
}

func TestNewWhisperProviderFromConfig_Validation(t *testing.T) {
	if _, err := NewWhisperProviderFromConfig(config.TranscribeAudioProviderConfig{
		BaseURL: "ftp://invalid",
		APIKey:  *config.NewSecureString("sk-test"),
	}); err == nil {
		t.Fatal("expected error for non-http(s) base_url")
	}
	if _, err := NewWhisperProviderFromConfig(config.TranscribeAudioProviderConfig{
		BaseURL: "https://api.openai.com/v1",
	}); err == nil {
		t.Fatal("expected error for missing api_key")
	}
}
