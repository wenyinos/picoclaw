package imagegen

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
	teleaiDefaultBaseURL     = "https://api-maas.teleai.com.cn"
	teleaiDefaultSubmitPath  = "/aipaas/mllm/v1/aiGeneratedImage/multimodal"
	teleaiDefaultQueryPath   = "/aipaas/lm/v1/asyncResult/query"
	teleaiDefaultFileBaseURL = "https://api-maas.teleai.com.cn/aipaas-file/lm"
	teleaiDefaultTaskID      = 10001
	teleaiDefaultTimeout     = 600
	teleaiDefaultPoll        = 3
	teleaiMaxResponseBytes   = 4 << 20
)

var teleaiRatioToArray = map[string][2]int{
	"1:1":  {1, 1},
	"9:16": {9, 16},
	"16:9": {16, 9},
	"4:3":  {4, 3},
	"3:4":  {3, 4},
	"2:3":  {2, 3},
	"3:2":  {3, 2},
}

// TeleAIProvider calls the TeleAI Xing-Image2.0 asynchronous image API.
type TeleAIProvider struct {
	baseURL      string
	submitPath   string
	queryPath    string
	fileBaseURL  string
	model        string
	taskID       int
	timeout      time.Duration
	pollInterval time.Duration
	appID        string
	apiKey       string
	client       *http.Client
}

// NewTeleAIProvider builds a provider from the dashboard profile.
func NewTeleAIProvider(profile config.GenerateImageProviderConfig) (*TeleAIProvider, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	if baseURL == "" {
		baseURL = teleaiDefaultBaseURL
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		return nil, fmt.Errorf("image generation base_url must be http(s)")
	}
	apiKey := strings.TrimSpace(profile.APIKey.String())
	if apiKey == "" {
		return nil, fmt.Errorf("image generation api_key is not configured")
	}
	submitPath := normalizePath(profile.SubmitPath, teleaiDefaultSubmitPath)
	queryPath := normalizePath(profile.QueryPath, teleaiDefaultQueryPath)
	fileBase := strings.TrimRight(strings.TrimSpace(profile.FileBaseURL), "/")
	if fileBase == "" {
		fileBase = baseURL + "/aipaas-file/lm"
	}
	taskID := profile.TaskID
	if taskID <= 0 {
		taskID = teleaiDefaultTaskID
	}
	timeout := profile.TimeoutSeconds
	if timeout <= 0 {
		timeout = teleaiDefaultTimeout
	}
	if timeout < 60 {
		timeout = 60
	}
	if timeout > 1800 {
		timeout = 1800
	}
	poll := profile.PollIntervalSeconds
	if poll <= 0 {
		poll = teleaiDefaultPoll
	}
	if poll < 1 {
		poll = 1
	}
	if poll > 10 {
		poll = 10
	}
	return &TeleAIProvider{
		baseURL:      baseURL,
		submitPath:   submitPath,
		queryPath:    queryPath,
		fileBaseURL:  fileBase,
		model:        strings.TrimSpace(profile.Model),
		taskID:       taskID,
		timeout:      time.Duration(timeout) * time.Second,
		pollInterval: time.Duration(poll) * time.Second,
		appID:        strings.TrimSpace(profile.AppID.String()),
		apiKey:       apiKey,
		client:       &http.Client{Timeout: 120 * time.Second},
	}, nil
}

func normalizePath(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	if !strings.HasPrefix(value, "/") {
		return "/" + value
	}
	return value
}

func (p *TeleAIProvider) Name() string { return "teleai-image" }

func (p *TeleAIProvider) Generate(ctx context.Context, req Request) ([]string, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("image prompt is required")
	}
	count := req.Count
	if count <= 0 {
		count = 1
	}
	if count > 4 {
		count = 4
	}
	ratio, ok := teleaiRatioToArray[strings.TrimSpace(req.AspectRatio)]
	if !ok {
		ratio = teleaiRatioToArray["1:1"]
	}
	quality := normalizeQuality(req.Quality)
	seqID, err := newSeqID()
	if err != nil {
		return nil, fmt.Errorf("create image request id: %w", err)
	}
	submitBody := map[string]any{
		"seq_id":           seqID,
		"task_id":          p.taskID,
		"prompt":           prompt,
		"batch_size":       count,
		"resolution_ratio": []int{ratio[0], ratio[1]},
		"return_mode":      1,
		"extra_message": []map[string]string{
			{"key": "quality", "value": quality},
			{"key": "task", "value": "t2i"},
		},
	}
	submitResp, err := p.postJSON(ctx, p.baseURL+p.submitPath, submitBody)
	if err != nil {
		return nil, err
	}
	submitCode := codeString(submitResp["code"])
	if submitCode != "10000" {
		return nil, fmt.Errorf("image submit failed: code=%s msg=%s seq_id=%s",
			submitCode, messageString(submitResp), seqID)
	}
	requestID := strings.TrimSpace(firstString(submitResp, "requestId", "request_id"))
	if requestID == "" {
		requestID = seqID
	}
	return p.pollResult(ctx, requestID)
}

func (p *TeleAIProvider) pollResult(ctx context.Context, requestID string) ([]string, error) {
	deadline := time.Now().Add(p.timeout)
	queryURL := p.baseURL + p.queryPath + "?requestId=" + url.QueryEscape(requestID)
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("image generation canceled: %w", ctxErr)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("image generation timed out after %s (requestId=%s)", p.timeout, requestID)
		}
		if err := sleepContext(ctx, p.pollInterval); err != nil {
			return nil, fmt.Errorf("image generation canceled: %w", err)
		}
		resp, err := p.getJSON(ctx, queryURL)
		if err != nil {
			return nil, err
		}
		code := codeString(resp["code"])
		if code == "990003" || code == "992008" {
			continue
		}
		if code != "10000" {
			return nil, fmt.Errorf("image generation failed: code=%s msg=%s requestId=%s",
				code, messageString(resp), requestID)
		}
		data, _ := resp["data"].(map[string]any)
		status := intValue(data["status"])
		switch status {
		case 2:
			result, _ := data["task_result"].(map[string]any)
			images := extractImageRefs(result["out_image"])
			if len(images) == 0 {
				return nil, fmt.Errorf("image generation succeeded but returned no images (requestId=%s)", requestID)
			}
			return p.resolveImageURLs(images), nil
		case 3:
			return nil, fmt.Errorf("image generation failed: code=%s msg=%s requestId=%s",
				code, messageString(resp), requestID)
		default:
			continue
		}
	}
}

func (p *TeleAIProvider) resolveImageURLs(refs []string) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		out = append(out, p.resolveImageURL(ref))
	}
	return out
}

func (p *TeleAIProvider) resolveImageURL(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "data:") {
		return ref
	}
	// Relative signed paths keep their query string byte-for-byte.
	if strings.HasPrefix(ref, "/") {
		return p.fileBaseURL + ref
	}
	return p.fileBaseURL + "/" + ref
}

func (p *TeleAIProvider) postJSON(ctx context.Context, endpoint string, body map[string]any) (map[string]any, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode image request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create image request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	if p.appID != "" {
		req.Header.Set("X-APP-ID", p.appID)
	}
	return p.doJSON(req)
}

func (p *TeleAIProvider) getJSON(ctx context.Context, endpoint string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create image query request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	if p.appID != "" {
		req.Header.Set("X-APP-ID", p.appID)
	}
	return p.doJSON(req)
}

func (p *TeleAIProvider) doJSON(req *http.Request) (map[string]any, error) {
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("image provider request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, teleaiMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read image provider response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image provider returned HTTP %d", resp.StatusCode)
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode image provider response: %w", err)
	}
	return parsed, nil
}

func normalizeQuality(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "highres", "midres", "lowres", "normal":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "normal"
	}
}

func extractImageRefs(raw any) []string {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		switch value := item.(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				out = append(out, value)
			}
		case map[string]any:
			if urlValue, ok := value["url"].(string); ok && strings.TrimSpace(urlValue) != "" {
				out = append(out, urlValue)
			}
		}
	}
	return out
}

func codeString(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return fmt.Sprintf("%.0f", v)
	case json.Number:
		return v.String()
	default:
		return ""
	}
}

func intValue(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case json.Number:
		i, _ := v.Int64()
		return int(i)
	case int:
		return v
	default:
		return 0
	}
}

func messageString(resp map[string]any) string {
	for _, key := range []string{"msg", "message"} {
		if value, ok := resp[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func firstString(resp map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := resp[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func newSeqID() (string, error) {
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("pico_%d_%s", time.Now().Unix(), hex.EncodeToString(suffix[:])), nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
