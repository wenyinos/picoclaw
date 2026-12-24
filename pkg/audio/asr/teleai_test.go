package asr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

func testASRProfile(baseURL string) config.TranscribeAudioProviderConfig {
	return config.TranscribeAudioProviderConfig{
		BaseURL:             baseURL,
		FilePath:            "/asr",
		QueryPath:           "/query",
		Model:               "Xing-Audio4.0-ASR",
		TimeoutSeconds:      60,
		PollIntervalSeconds: 1,
		APIKey:              *config.NewSecureString("asr-key"),
		AppID:               *config.NewSecureString("app-1"),
		DeviceUUID:          "device-1",
	}
}

func TestTeleAIProviderTranscribeURLSuccess(t *testing.T) {
	var polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/asr":
			if r.Method != http.MethodPost {
				t.Errorf("submit method = %s", r.Method)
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
				t.Errorf("decode submit body: %v", err)
			}
			reqID, _ := body["req_id"].(string)
			if reqID == "" || len(reqID) > 32 {
				t.Errorf("req_id = %q, want 1-32 chars", reqID)
			}
			if intValue(body["return_mode"]) != 1 {
				t.Errorf("return_mode = %v", body["return_mode"])
			}
			audio, _ := body["audio"].(map[string]any)
			if audio["file_link"] != "https://example.test/a.wav" {
				t.Errorf("file_link = %v", audio["file_link"])
			}
			// Actual gateway shape: no top-level code, output.task_id.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output": map[string]any{
					"task_status": "PENDING",
					"task_id":     "task-123",
				},
				"request_id": "req-abc",
			})
		case "/query":
			if got := r.URL.Query().Get("requestId"); got != "task-123" {
				t.Errorf("requestId = %q, want output.task_id task-123", got)
			}
			if polls.Add(1) < 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 990003, "msg": "任务处理中"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output": map[string]any{
					"task_status": "SUCCEEDED",
					"code":        10000,
					"task_id":     "task-123",
					"message":     "Success",
					"meta_data":   map[string]any{"business_duration": 3101},
					"result": map[string]any{
						"sentences": []any{
							map[string]any{
								"speaker_id": -1,
								"begin_time": 0,
								"end_time":   3101,
								"text":       "北京的天气。",
								"channel_id": 0,
							},
						},
					},
				},
				"request_id": "req-abc",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := NewTeleAIProvider(testASRProfile(server.URL))
	if err != nil {
		t.Fatalf("NewTeleAIProvider: %v", err)
	}
	smart := 1
	diarize := false
	resp, err := provider.TranscribeURL(context.Background(), "https://example.test/a.wav", TranscribeOptions{
		Prompt:             "客服通话录音",
		Hotwords:           []string{"中国电信"},
		SmartLevel:         &smart,
		SpeakerDiarization: &diarize,
	})
	if err != nil {
		t.Fatalf("TranscribeURL: %v", err)
	}
	if resp.Text != "北京的天气。" {
		t.Fatalf("text = %q", resp.Text)
	}
}

func TestTeleAIProviderSpeakerPrefix(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asr" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output": map[string]any{"task_status": "PENDING", "task_id": "task-1"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output": map[string]any{
				"task_status": "SUCCEEDED",
				"code":        10000,
				"result": map[string]any{
					"sentences": []any{
						map[string]any{"speaker_id": 0, "text": "你好"},
						map[string]any{"speaker_id": 1, "text": "你好呀"},
					},
				},
			},
		})
	}))
	defer server.Close()

	provider, _ := NewTeleAIProvider(testASRProfile(server.URL))
	diarize := true
	resp, err := provider.TranscribeURL(context.Background(), "https://example.test/a.wav", TranscribeOptions{
		SpeakerDiarization: &diarize,
	})
	if err != nil {
		t.Fatalf("TranscribeURL: %v", err)
	}
	if resp.Text != "[说话人 0] 你好\n[说话人 1] 你好呀" {
		t.Fatalf("text = %q", resp.Text)
	}
}

func TestTeleAIProviderDocumentedShapeCompatible(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asr" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output": map[string]any{"task_status": "PENDING", "task_id": "task-1"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 10000,
			"data": map[string]any{"status": 2},
			"result": map[string]any{
				"sentences": []any{
					map[string]any{"speaker_id": -1, "text": "文档版结果"},
				},
			},
		})
	}))
	defer server.Close()

	provider, _ := NewTeleAIProvider(testASRProfile(server.URL))
	resp, err := provider.TranscribeURL(context.Background(), "https://example.test/a.wav", TranscribeOptions{})
	if err != nil {
		t.Fatalf("TranscribeURL: %v", err)
	}
	if resp.Text != "文档版结果" {
		t.Fatalf("text = %q", resp.Text)
	}
}

func TestTeleAIProviderSubmitFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 10903, "msg": "非法数据查询请求"})
	}))
	defer server.Close()

	provider, _ := NewTeleAIProvider(testASRProfile(server.URL))
	_, err := provider.TranscribeURL(context.Background(), "https://example.test/a.wav", TranscribeOptions{})
	if err == nil || !strings.Contains(err.Error(), "10903") {
		t.Fatalf("err = %v, want code 10903", err)
	}
	if strings.Contains(err.Error(), "asr-key") {
		t.Fatal("error must not leak API key")
	}
}

func TestTeleAIProviderQueryFailedStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asr" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output": map[string]any{"task_status": "PENDING", "task_id": "task-1"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output": map[string]any{
				"task_status": "FAILED",
				"code":        10201,
				"message":     "Fetch audio failed",
			},
		})
	}))
	defer server.Close()

	provider, _ := NewTeleAIProvider(testASRProfile(server.URL))
	_, err := provider.TranscribeURL(context.Background(), "https://example.test/a.wav", TranscribeOptions{})
	if err == nil || !strings.Contains(err.Error(), "10201") {
		t.Fatalf("err = %v, want code 10201", err)
	}
}

func TestTeleAIProviderCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asr" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output": map[string]any{"task_status": "PENDING", "task_id": "task-1"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 990003, "msg": "任务处理中"})
	}))
	defer server.Close()

	provider, _ := NewTeleAIProvider(testASRProfile(server.URL))
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	_, err := provider.TranscribeURL(ctx, "https://example.test/a.wav", TranscribeOptions{})
	if err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("err = %v, want cancellation", err)
	}
}

func TestTeleAITranscriberRequiresResolver(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()

	provider, _ := NewTeleAIProvider(testASRProfile(server.URL))
	tr := NewTeleAITranscriber(provider, nil)
	if _, err := tr.Transcribe(context.Background(), "/tmp/a.wav"); err == nil {
		t.Fatal("missing resolver must fail")
	}
	tr = NewTeleAITranscriber(provider, func(context.Context, string) (string, error) {
		return "https://bridge.example.test/a.wav", nil
	})
	if tr.Name() != "teleai-asr" {
		t.Fatalf("Name() = %q", tr.Name())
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
