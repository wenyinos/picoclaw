package imagegen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

const (
	agnesDefaultBaseURL = "https://apihub.agnes-ai.cn"
	agnesDefaultPath    = "/v1/images/generations"
	agnesDefaultModel   = "agnes-image-2.5-flash"
	agnesDefaultSize    = "2K"
	agnesDefaultTimeout = 360
	agnesMaxResponse    = 16 << 20
)

var agnesRatios = map[string]struct{}{
	"1:1": {}, "3:4": {}, "4:3": {}, "16:9": {}, "9:16": {}, "2:3": {}, "3:2": {}, "21:9": {},
}

// AgnesProvider calls the Agnes Image 2.5 Flash synchronous image generation
// API (POST /v1/images/generations).
type AgnesProvider struct {
	baseURL string
	path    string
	model   string
	size    string
	timeout time.Duration
	apiKey  string
	client  *http.Client
}

// NewAgnesProvider builds an Agnes provider from the dashboard profile.
func NewAgnesProvider(profile config.GenerateImageProviderConfig) (*AgnesProvider, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	if baseURL == "" {
		baseURL = agnesDefaultBaseURL
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		return nil, fmt.Errorf("image generation base_url must be http(s)")
	}
	apiKey := strings.TrimSpace(profile.APIKey.String())
	if apiKey == "" {
		return nil, fmt.Errorf("image generation api_key is not configured")
	}
	model := strings.TrimSpace(profile.Model)
	if model == "" {
		model = agnesDefaultModel
	}
	size := strings.TrimSpace(profile.Size)
	if size == "" {
		size = agnesDefaultSize
	}
	timeout := profile.TimeoutSeconds
	if timeout <= 0 {
		timeout = agnesDefaultTimeout
	}
	if timeout < 60 {
		timeout = 60
	}
	if timeout > 1800 {
		timeout = 1800
	}
	return &AgnesProvider{
		baseURL: baseURL,
		path:    normalizePath(profile.SubmitPath, agnesDefaultPath),
		model:   model,
		size:    size,
		timeout: time.Duration(timeout) * time.Second,
		apiKey:  apiKey,
		client:  &http.Client{Timeout: time.Duration(timeout) * time.Second},
	}, nil
}

func (p *AgnesProvider) Name() string { return "agnes-image" }

func (p *AgnesProvider) Generate(ctx context.Context, req Request) ([]string, error) {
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
	ratio := strings.TrimSpace(req.AspectRatio)
	if _, ok := agnesRatios[ratio]; !ok {
		ratio = "1:1"
	}
	genCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	images := make([]string, 0, count)
	for i := 0; i < count; i++ {
		refs, err := p.generateOne(genCtx, prompt, ratio)
		if err != nil {
			return nil, err
		}
		images = append(images, refs...)
	}
	if len(images) == 0 {
		return nil, fmt.Errorf("image generation returned no images")
	}
	return images, nil
}

func (p *AgnesProvider) generateOne(ctx context.Context, prompt, ratio string) ([]string, error) {
	body := map[string]any{
		"model":  p.model,
		"prompt": prompt,
		"size":   p.size,
		"ratio":  ratio,
		"extra_body": map[string]any{
			"response_format": "url",
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode image request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+p.path, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create image request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("image provider request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, agnesMaxResponse))
	if err != nil {
		return nil, fmt.Errorf("read image provider response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image provider returned HTTP %d: %s", resp.StatusCode, agnesErrorMessage(raw))
	}
	var parsed struct {
		Data []struct {
			URL     string `json:"url"`
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode image provider response: %w", err)
	}
	out := make([]string, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		if u := strings.TrimSpace(item.URL); u != "" {
			out = append(out, u)
			continue
		}
		if b64 := strings.TrimSpace(item.B64JSON); b64 != "" {
			out = append(out, agnesBase64DataURI(b64))
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("image generation returned no images")
	}
	return out, nil
}

func agnesErrorMessage(raw []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil {
		if msg := strings.TrimSpace(parsed.Error.Message); msg != "" {
			return msg
		}
		if msg := strings.TrimSpace(parsed.Message); msg != "" {
			return msg
		}
	}
	if len(raw) > 256 {
		return string(raw[:256])
	}
	return strings.TrimSpace(string(raw))
}

func agnesBase64DataURI(b64 string) string {
	// The API returns raw base64 in b64_json. Detect common image signatures so
	// the downstream media validation sees an accurate MIME type.
	decoded, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "data:image/png;base64," + b64
	}
	mime := http.DetectContentType(decoded)
	if !strings.HasPrefix(mime, "image/") {
		mime = "image/png"
	}
	return "data:" + mime + ";base64," + b64
}
