package asr

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

const (
	teleaiASRDefaultBaseURL = "https://api-maas.teleai.com.cn"
	teleaiASRDefaultFile    = "/aipaas/voice/v1/xingAsrNostreaming/llm-filetrans"
	teleaiASRDefaultQuery   = "/aipaas/lm/v1/asyncResult/query"
	teleaiASRDefaultTimeout = 600
	teleaiASRDefaultPoll    = 2
	teleaiASRMaxResponse    = 4 << 20
)

// TranscribeOptions controls optional ASR request features mapped onto the
// TeleAI option/context fields.
type TranscribeOptions struct {
	Prompt             string
	Hotwords           []string
	SmartLevel         *int
	SpeakerDiarization *bool
	DialectTranslation *bool
}

// FileLinkResolver maps a local audio path to an HTTP(S) URL the provider can
// fetch. It returns an error when no public bridge is configured.
type FileLinkResolver func(ctx context.Context, localPath string) (string, error)

// TeleAIProvider calls the TeleAI Xing-Audio4.0 non-streaming file
// transcription API.
type TeleAIProvider struct {
	baseURL      string
	filePath     string
	queryPath    string
	model        string
	timeout      time.Duration
	pollInterval time.Duration
	appID        string
	deviceUUID   string
	apiKey       string
	client       *http.Client
}

// NewTeleAIProvider builds a provider from the dashboard profile.
func NewTeleAIProvider(profile config.TranscribeAudioProviderConfig) (*TeleAIProvider, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	if baseURL == "" {
		baseURL = teleaiASRDefaultBaseURL
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		return nil, fmt.Errorf("speech provider base_url must be http(s)")
	}
	apiKey := strings.TrimSpace(profile.APIKey.String())
	if apiKey == "" {
		return nil, fmt.Errorf("speech provider api_key is not configured")
	}
	filePath := strings.TrimSpace(profile.FilePath)
	if filePath == "" {
		filePath = teleaiASRDefaultFile
	}
	if !strings.HasPrefix(filePath, "/") {
		filePath = "/" + filePath
	}
	queryPath := strings.TrimSpace(profile.QueryPath)
	if queryPath == "" {
		queryPath = teleaiASRDefaultQuery
	}
	if !strings.HasPrefix(queryPath, "/") {
		queryPath = "/" + queryPath
	}
	timeout := profile.TimeoutSeconds
	if timeout <= 0 {
		timeout = teleaiASRDefaultTimeout
	}
	if timeout < 60 {
		timeout = 60
	}
	if timeout > 1800 {
		timeout = 1800
	}
	poll := profile.PollIntervalSeconds
	if poll <= 0 {
		poll = teleaiASRDefaultPoll
	}
	if poll < 1 {
		poll = 1
	}
	if poll > 10 {
		poll = 10
	}
	return &TeleAIProvider{
		baseURL:      baseURL,
		filePath:     filePath,
		queryPath:    queryPath,
		model:        strings.TrimSpace(profile.Model),
		timeout:      time.Duration(timeout) * time.Second,
		pollInterval: time.Duration(poll) * time.Second,
		appID:        strings.TrimSpace(profile.AppID.String()),
		deviceUUID:   strings.TrimSpace(profile.DeviceUUID),
		apiKey:       apiKey,
		client:       &http.Client{Timeout: 120 * time.Second},
	}, nil
}

func (p *TeleAIProvider) Name() string { return "teleai-asr" }

// TranscribeURL submits a public audio URL and waits for the transcription.
func (p *TeleAIProvider) TranscribeURL(
	ctx context.Context,
	fileURL string,
	opts TranscribeOptions,
) (*TranscriptionResponse, error) {
	fileURL = strings.TrimSpace(fileURL)
	if fileURL == "" {
		return nil, fmt.Errorf("audio url is required")
	}
	if !strings.HasPrefix(strings.ToLower(fileURL), "http://") &&
		!strings.HasPrefix(strings.ToLower(fileURL), "https://") {
		return nil, fmt.Errorf("audio url must be http(s)")
	}
	reqID, err := newASRReqID()
	if err != nil {
		return nil, fmt.Errorf("create speech request id: %w", err)
	}
	body := map[string]any{
		"req_id":      reqID,
		"return_mode": 1,
		"audio":       map[string]any{"file_link": fileURL},
	}
	if option := buildOption(opts); len(option) > 0 {
		body["option"] = option
	}
	if contextBody := buildContext(opts); len(contextBody) > 0 {
		body["context"] = contextBody
	}
	submitResp, err := p.postJSON(ctx, p.baseURL+p.filePath, body)
	if err != nil {
		return nil, err
	}
	taskID := extractASRTaskID(submitResp)
	if taskID == "" {
		if msg := codeText(submitResp); msg != "" && msg != "10000" {
			return nil, fmt.Errorf("speech submit failed: code=%s msg=%s", msg, providerMessage(submitResp))
		}
		return nil, fmt.Errorf("speech submit response missing output.task_id")
	}
	return p.pollResult(ctx, taskID, opts)
}

func (p *TeleAIProvider) pollResult(
	ctx context.Context,
	taskID string,
	opts TranscribeOptions,
) (*TranscriptionResponse, error) {
	deadline := time.Now().Add(p.timeout)
	queryURL := p.baseURL + p.queryPath + "?requestId=" + url.QueryEscape(taskID)
	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("speech transcription canceled: %w", err)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("speech transcription timed out after %s (task_id=%s)", p.timeout, taskID)
		}
		if err := sleepASRContext(ctx, p.pollInterval); err != nil {
			return nil, fmt.Errorf("speech transcription canceled: %w", err)
		}
		resp, err := p.getJSON(ctx, queryURL)
		if err != nil {
			return nil, err
		}
		state, result, err := parseASRQuery(resp, taskID)
		if err != nil {
			return nil, err
		}
		if state == asrStatePending {
			continue
		}
		return buildTranscriptionResult(result, opts), nil
	}
}

type asrQueryState int

const (
	asrStatePending asrQueryState = iota
	asrStateDone
)

func parseASRQuery(resp map[string]any, taskID string) (asrQueryState, map[string]any, error) {
	// Actual gateway shape: {"output":{task_status, code, result, message}}
	if output, ok := resp["output"].(map[string]any); ok {
		code := codeText(output)
		status := strings.ToUpper(strings.TrimSpace(stringValue(output["task_status"])))
		switch status {
		case "SUCCEEDED", "SUCCESS":
			if code != "" && code != "10000" {
				return asrStatePending, nil, fmt.Errorf("speech transcription failed: code=%s msg=%s task_id=%s",
					code, providerMessage(output), taskID)
			}
			result, _ := output["result"].(map[string]any)
			return asrStateDone, result, nil
		case "FAILED", "CANCELED", "ERROR":
			return asrStatePending, nil, fmt.Errorf("speech transcription failed: code=%s msg=%s task_id=%s",
				code, providerMessage(output), taskID)
		default:
			if code == "990003" || code == "992008" || code == "" ||
				status == "PENDING" || status == "RUNNING" || status == "PROCESSING" {
				return asrStatePending, nil, nil
			}
			return asrStatePending, nil, fmt.Errorf("speech transcription failed: code=%s msg=%s task_id=%s",
				code, providerMessage(output), taskID)
		}
	}
	// Documented shape: {"code":10000,"data":{"status":2,...}} or
	// {"code":10000,"result":{"sentences":[...]}}.
	code := codeText(resp)
	if code == "990003" || code == "992008" {
		return asrStatePending, nil, nil
	}
	if code != "" && code != "10000" {
		return asrStatePending, nil, fmt.Errorf("speech transcription failed: code=%s msg=%s task_id=%s",
			code, providerMessage(resp), taskID)
	}
	data, _ := resp["data"].(map[string]any)
	if data != nil {
		if status, ok := data["status"]; ok {
			switch intValue(status) {
			case 2:
			case 3:
				return asrStatePending, nil, fmt.Errorf("speech transcription failed: status=3 task_id=%s", taskID)
			default:
				return asrStatePending, nil, nil
			}
		}
	}
	if result, ok := resp["result"].(map[string]any); ok {
		return asrStateDone, result, nil
	}
	if data != nil {
		if result, ok := data["result"].(map[string]any); ok {
			return asrStateDone, result, nil
		}
	}
	return asrStatePending, nil, nil
}

func buildTranscriptionResult(result map[string]any, opts TranscribeOptions) *TranscriptionResponse {
	text := joinSentenceText(result, opts)
	return &TranscriptionResponse{Text: text}
}

func joinSentenceText(result map[string]any, opts TranscribeOptions) string {
	if result == nil {
		return ""
	}
	sentences, ok := result["sentences"].([]any)
	if !ok {
		return ""
	}
	includeSpeaker := opts.SpeakerDiarization != nil && *opts.SpeakerDiarization
	parts := make([]string, 0, len(sentences))
	for _, item := range sentences {
		sentence, ok := item.(map[string]any)
		if !ok {
			continue
		}
		text := strings.TrimSpace(stringValue(sentence["text"]))
		if text == "" {
			continue
		}
		if includeSpeaker {
			if speaker := intValue(sentence["speaker_id"]); speaker >= 0 {
				parts = append(parts, fmt.Sprintf("[说话人 %d] %s", speaker, text))
				continue
			}
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n")
}

func buildOption(opts TranscribeOptions) map[string]any {
	option := map[string]any{}
	if opts.SmartLevel != nil {
		option["smart_level"] = *opts.SmartLevel
	}
	if opts.SpeakerDiarization != nil {
		option["enable_sd"] = *opts.SpeakerDiarization
	}
	if opts.DialectTranslation != nil {
		option["enable_dialect_trans"] = *opts.DialectTranslation
	}
	return option
}

func buildContext(opts TranscribeOptions) map[string]any {
	contextBody := map[string]any{}
	if prompt := strings.TrimSpace(opts.Prompt); prompt != "" {
		contextBody["prompt"] = prompt
	}
	if len(opts.Hotwords) > 0 {
		contextBody["hotwords"] = opts.Hotwords
	}
	return contextBody
}

func (p *TeleAIProvider) postJSON(ctx context.Context, endpoint string, body map[string]any) (map[string]any, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode speech request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create speech request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	if p.appID != "" {
		req.Header.Set("X-APP-ID", p.appID)
	}
	if p.deviceUUID != "" {
		req.Header.Set("Device-Uuid", p.deviceUUID)
	}
	return p.doJSON(req)
}

func (p *TeleAIProvider) getJSON(ctx context.Context, endpoint string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create speech query request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	if p.appID != "" {
		req.Header.Set("X-APP-ID", p.appID)
	}
	if p.deviceUUID != "" {
		req.Header.Set("Device-Uuid", p.deviceUUID)
	}
	return p.doJSON(req)
}

func (p *TeleAIProvider) doJSON(req *http.Request) (map[string]any, error) {
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("speech provider request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, teleaiASRMaxResponse))
	if err != nil {
		return nil, fmt.Errorf("read speech provider response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("speech provider returned HTTP %d", resp.StatusCode)
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode speech provider response: %w", err)
	}
	return parsed, nil
}

func extractASRTaskID(resp map[string]any) string {
	if output, ok := resp["output"].(map[string]any); ok {
		if taskID := strings.TrimSpace(stringValue(output["task_id"])); taskID != "" {
			return taskID
		}
	}
	return strings.TrimSpace(stringValue(resp["task_id"]))
}

func codeText(resp map[string]any) string {
	value, ok := resp["code"]
	if !ok {
		return ""
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return fmt.Sprintf("%.0f", v)
	default:
		return ""
	}
}

func providerMessage(resp map[string]any) string {
	for _, key := range []string{"msg", "message", "status_msg"} {
		if value, ok := resp[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func stringValue(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func intValue(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case int:
		return v
	default:
		return 0
	}
}

func newASRReqID() (string, error) {
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	// TeleAI req_id is limited to 32 characters.
	return "pa_" + hex.EncodeToString(suffix[:]), nil
}

func sleepASRContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// TeleAITranscriber adapts TeleAIProvider to the Transcriber interface used by
// the inbound auto-transcription path.
type TeleAITranscriber struct {
	provider *TeleAIProvider
	resolver FileLinkResolver
}

// NewTeleAITranscriber builds a transcriber that resolves local audio paths to
// public URLs through resolver.
func NewTeleAITranscriber(provider *TeleAIProvider, resolver FileLinkResolver) *TeleAITranscriber {
	return &TeleAITranscriber{provider: provider, resolver: resolver}
}

// NewTeleAITranscriberFromConfig builds a transcriber from the active
// transcribe_audio provider config.
func NewTeleAITranscriberFromConfig(cfg *config.Config, resolver FileLinkResolver) *TeleAITranscriber {
	if cfg == nil {
		return nil
	}
	active := strings.TrimSpace(cfg.Tools.TranscribeAudio.ActiveProvider)
	if active == "" {
		return nil
	}
	profile, ok := cfg.Tools.TranscribeAudio.Providers[active]
	if !ok {
		return nil
	}
	provider, err := NewTeleAIProvider(profile)
	if err != nil {
		return nil
	}
	return NewTeleAITranscriber(provider, resolver)
}

func (t *TeleAITranscriber) Name() string {
	if t == nil || t.provider == nil {
		return "teleai-asr"
	}
	return t.provider.Name()
}

func (t *TeleAITranscriber) Transcribe(ctx context.Context, audioFilePath string) (*TranscriptionResponse, error) {
	if t == nil || t.provider == nil {
		return nil, fmt.Errorf("speech provider is not configured")
	}
	if t.resolver == nil {
		return nil, fmt.Errorf("audio file link resolver is not configured")
	}
	fileURL, err := t.resolver(ctx, audioFilePath)
	if err != nil {
		return nil, err
	}
	return t.provider.TranscribeURL(ctx, fileURL, TranscribeOptions{})
}
