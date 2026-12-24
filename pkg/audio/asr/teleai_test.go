package asr

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func testASRProfile(baseURL string) config.TranscribeAudioProviderConfig {
	return config.TranscribeAudioProviderConfig{
		BaseURL:        baseURL,
		ShortPath:      "/short",
		Model:          "短语音识别(2202011)",
		TimeoutSeconds: 60,
		DeviceUUID:     "device-1",
		APIKey:         *config.NewSecureString("asr-key"),
		AppID:          *config.NewSecureString("app-1"),
	}
}

func shortPCM(seconds int) []byte {
	samples := teleaiASRSampleRate * seconds
	buf := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		binary.LittleEndian.PutUint16(buf[i*2:], 100)
	}
	return buf
}

func TestTeleAIProviderTranscribeDataSuccess(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer asr-key" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("X-APP-ID"); got != "app-1" {
			t.Errorf("X-APP-ID = %q", got)
		}
		if got := r.Header.Get("Device-Uuid"); got != "device-1" {
			t.Errorf("Device-Uuid = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		reqID, _ := body["req_id"].(string)
		if reqID == "" {
			t.Error("req_id is empty")
		}
		if int(body["sample_rate"].(float64)) != teleaiASRSampleRate {
			t.Errorf("sample_rate = %v", body["sample_rate"])
		}
		audioData, _ := body["audio_data"].(string)
		decoded, err := base64.StdEncoding.DecodeString(audioData)
		if err != nil {
			t.Errorf("audio_data base64 decode: %v", err)
		}
		if len(decoded) == 0 {
			t.Error("audio_data is empty")
		}
		if hotwords, ok := body["hotwords"].([]any); !ok || len(hotwords) != 1 || hotwords[0] != "中国电信" {
			t.Errorf("hotwords = %v", body["hotwords"])
		}
		if enabled, _ := body["enable_punc"].(bool); !enabled {
			t.Errorf("enable_punc = %v", body["enable_punc"])
		}
		requests.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": map[string]any{
				"sentences": []any{
					map[string]any{"texts": "北京的天气。", "begin_time": 840, "end_time": 3040},
				},
			},
			"code":       10000,
			"status_msg": "Success",
			"message":    "Success",
			"status":     10000,
		})
	}))
	defer server.Close()

	provider, err := NewTeleAIProvider(testASRProfile(server.URL))
	if err != nil {
		t.Fatalf("NewTeleAIProvider: %v", err)
	}
	enablePunc := true
	enableITN := true
	resp, err := provider.TranscribeData(context.Background(), shortPCM(1), TranscribeOptions{
		Hotwords:          []string{"中国电信"},
		EnablePunctuation: &enablePunc,
		EnableITN:         &enableITN,
	})
	if err != nil {
		t.Fatalf("TranscribeData: %v", err)
	}
	if resp.Text != "北京的天气。" {
		t.Fatalf("text = %q", resp.Text)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d, want 1", requests.Load())
	}
}

func TestTeleAIProviderSplitsLongPCM(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": map[string]any{
				"sentences": []any{map[string]any{"texts": "片段"}},
			},
			"code":    10000,
			"message": "Success",
		})
	}))
	defer server.Close()

	provider, _ := NewTeleAIProvider(testASRProfile(server.URL))
	// 61 seconds of PCM: must be split into two requests.
	if _, err := provider.TranscribeData(context.Background(), shortPCM(61), TranscribeOptions{}); err != nil {
		t.Fatalf("TranscribeData: %v", err)
	}
	if requests.Load() != 2 {
		t.Fatalf("requests = %d, want 2", requests.Load())
	}
}

func TestTeleAIProviderAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":       10903,
			"message":    "Recognition failed",
			"status_msg": "Recognition failed",
		})
	}))
	defer server.Close()

	provider, _ := NewTeleAIProvider(testASRProfile(server.URL))
	_, err := provider.TranscribeData(context.Background(), shortPCM(1), TranscribeOptions{})
	if err == nil || !strings.Contains(err.Error(), "10903") {
		t.Fatalf("err = %v, want code 10903", err)
	}
	if strings.Contains(err.Error(), "asr-key") {
		t.Fatal("error must not leak API key")
	}
}

func TestTeleAIProviderValidation(t *testing.T) {
	profile := testASRProfile("https://api.example.test")
	profile.APIKey = config.SecureString{}
	if _, err := NewTeleAIProvider(profile); err == nil {
		t.Fatal("missing api_key must fail")
	}
	profile = testASRProfile("ftp://example.test")
	if _, err := NewTeleAIProvider(profile); err == nil {
		t.Fatal("non-http base_url must fail")
	}
}

func TestDetectTranscriberPrefersTranscribeAudio(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Tools.TranscribeAudio.Enabled = true
	cfg.Tools.TranscribeAudio.Providers[config.ASRProviderTeleAI] = testASRProfile("https://api.example.test")
	tr := DetectTranscriber(cfg)
	if tr == nil || tr.Name() != "teleai-asr" {
		t.Fatalf("DetectTranscriber() = %v, want teleai-asr", tr)
	}
	cfg.Tools.TranscribeAudio.Enabled = false
	if tr := DetectTranscriber(cfg); tr != nil {
		t.Fatalf("disabled transcribe_audio must not select TeleAI: %v", tr)
	}
}
