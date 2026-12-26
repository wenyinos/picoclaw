package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

const (
	modelProbeTimeout = 5 * time.Second

	ProbeStatusAvailable    = "available"
	ProbeStatusUnreachable  = "unreachable"
	ProbeStatusUnconfigured = "unconfigured"
	ProbeStatusNotFound     = "not_found"
)

// ProbeResult is the outcome of a model endpoint connectivity probe.
type ProbeResult struct {
	Success   bool   `json:"success"`
	Status    string `json:"status"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// ProbeModel looks up modelName in cfg.ModelList and performs a connectivity probe.
func ProbeModel(ctx context.Context, cfg *config.Config, modelName string) ProbeResult {
	if cfg == nil {
		return ProbeResult{
			Success: false,
			Status:  ProbeStatusNotFound,
			Error:   "config is nil",
		}
	}
	name := strings.TrimSpace(modelName)
	var target *config.ModelConfig
	for _, m := range cfg.ModelList {
		if m != nil && m.ModelName == name {
			target = m
			break
		}
	}
	if target == nil {
		return ProbeResult{
			Success: false,
			Status:  ProbeStatusNotFound,
			Error:   fmt.Sprintf("model %q not found in model_list", name),
		}
	}

	if !hasModelProbeConfiguration(target) {
		return ProbeResult{
			Success: false,
			Status:  ProbeStatusUnconfigured,
			Error:   "API key not configured",
		}
	}

	start := time.Now()
	available := ProbeModelConfig(ctx, target)
	latency := time.Since(start).Milliseconds()

	if available {
		return ProbeResult{
			Success:   true,
			Status:    ProbeStatusAvailable,
			LatencyMS: latency,
		}
	}
	return ProbeResult{
		Success:   false,
		Status:    ProbeStatusUnreachable,
		LatencyMS: latency,
		Error:     "Endpoint unreachable",
	}
}

// ProbeModelConfig performs a real network probe to verify model endpoint reachability.
func ProbeModelConfig(ctx context.Context, m *config.ModelConfig) bool {
	if m == nil {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	apiBase := probeModelAPIBase(m)
	protocol, modelID := splitProbeModel(m)

	switch protocol {
	case "ollama":
		return probeOllamaModel(ctx, apiBase, modelID)
	case "vllm", "lmstudio", "gpt4free":
		return probeOpenAICompatibleModel(ctx, apiBase, modelID, m.APIKey())
	case "claude-cli":
		return probeCommandAvailable("claude")
	case "codex-cli":
		return probeCommandAvailable("codex")
	default:
		// For remote providers (OpenAI, Anthropic, Gemini, DeepSeek, etc.),
		// make a real GET /models request to verify connectivity and credentials.
		if apiBase != "" {
			return probeOpenAICompatibleModel(ctx, apiBase, modelID, m.APIKey())
		}
		return false
	}
}

func hasModelProbeConfiguration(m *config.ModelConfig) bool {
	if m == nil {
		return false
	}
	if strings.TrimSpace(m.APIKey()) != "" {
		return true
	}
	protocol, _ := splitProbeModel(m)
	switch protocol {
	case "ollama", "vllm", "lmstudio", "gpt4free", "claude-cli", "codex-cli":
		return true
	default:
		return strings.TrimSpace(m.APIBase) != "" && isLocalProbeAPIBase(m.APIBase)
	}
}

func isLocalProbeAPIBase(raw string) bool {
	u, err := parseProbeAPIBase(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1", "0.0.0.0":
		return true
	default:
		return false
	}
}

func probeCommandAvailable(command string) bool {
	_, err := exec.LookPath(command)
	return err == nil
}

func probeModelAPIBase(m *config.ModelConfig) string {
	if apiBase := strings.TrimSpace(m.APIBase); apiBase != "" {
		return normalizeProbeAPIBase(apiBase)
	}

	protocol, _ := splitProbeModel(m)
	if defaultBase := DefaultAPIBaseForProtocol(protocol); defaultBase != "" {
		return normalizeProbeAPIBase(defaultBase)
	}
	return ""
}

func normalizeProbeAPIBase(raw string) string {
	u, err := parseProbeAPIBase(raw)
	if err != nil {
		return strings.TrimSpace(raw)
	}

	switch strings.ToLower(u.Hostname()) {
	case "0.0.0.0":
		u.Host = net.JoinHostPort("127.0.0.1", u.Port())
	case "::":
		u.Host = net.JoinHostPort("::1", u.Port())
	default:
		return strings.TrimSpace(raw)
	}

	if u.Port() == "" {
		u.Host = u.Hostname()
	}

	return u.String()
}

func splitProbeModel(m *config.ModelConfig) (protocol, modelID string) {
	protocol, modelID = ExtractProtocol(m)
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	modelID = strings.TrimSpace(modelID)
	if p, rest, ok := strings.Cut(modelID, "/"); ok &&
		strings.EqualFold(NormalizeProvider(p), protocol) &&
		strings.TrimSpace(rest) != "" {
		modelID = strings.TrimSpace(rest)
	}
	return protocol, strings.ToLower(modelID)
}

func probeOllamaModel(ctx context.Context, apiBase, modelID string) bool {
	root, err := probeAPIRootFromAPIBase(apiBase)
	if err != nil {
		return false
	}

	var resp struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := probeGetJSON(ctx, root+"/api/tags", &resp, ""); err != nil {
		return false
	}

	for _, model := range resp.Models {
		if ollamaProbeModelMatches(model.Name, modelID) || ollamaProbeModelMatches(model.Model, modelID) {
			return true
		}
	}
	return false
}

func probeOpenAICompatibleModel(ctx context.Context, apiBase, modelID, apiKey string) bool {
	if strings.TrimSpace(apiBase) == "" {
		return false
	}

	var respEnvelope struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	fetchURL := strings.TrimRight(strings.TrimSpace(apiBase), "/") + "/models"
	if err := probeGetJSON(ctx, fetchURL, &respEnvelope, apiKey); err == nil {
		for _, model := range respEnvelope.Data {
			if strings.EqualFold(strings.TrimSpace(model.ID), modelID) {
				return true
			}
		}
		return false
	}

	var respArray []struct {
		ID string `json:"id"`
	}
	if err := probeGetJSON(ctx, fetchURL, &respArray, apiKey); err != nil {
		return false
	}

	for _, model := range respArray {
		if strings.EqualFold(strings.TrimSpace(model.ID), modelID) {
			return true
		}
	}
	return false
}

func probeGetJSON(ctx context.Context, rawURL string, out any, apiKey string) error {
	ctx, cancel := context.WithTimeout(ctx, modelProbeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	if apiKey = strings.TrimSpace(apiKey); apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

func probeAPIRootFromAPIBase(raw string) (string, error) {
	u, err := parseProbeAPIBase(raw)
	if err != nil {
		return "", err
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String(), nil
}

func parseProbeAPIBase(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty api base")
	}

	u, err := url.Parse(raw)
	if err == nil && u.Hostname() != "" {
		return u, nil
	}

	u, err = url.Parse("//" + raw)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("invalid api base %q", raw)
	}
	if u.Scheme == "" {
		u.Scheme = "http"
	}
	return u, nil
}

func ollamaProbeModelMatches(candidate, want string) bool {
	candidate = strings.TrimSpace(candidate)
	want = strings.TrimSpace(want)
	if candidate == "" || want == "" {
		return false
	}

	candidateBase, candidateTag := splitOllamaProbeModel(candidate)
	wantBase, wantTag := splitOllamaProbeModel(want)
	if candidateBase == "" || wantBase == "" {
		return false
	}

	if candidateTag == "" {
		candidateTag = "latest"
	}
	if wantTag == "" {
		wantTag = "latest"
	}

	return strings.EqualFold(candidateBase, wantBase) && strings.EqualFold(candidateTag, wantTag)
}

func splitOllamaProbeModel(raw string) (base, tag string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}

	base, tag, _ = strings.Cut(raw, ":")
	return strings.TrimSpace(base), strings.TrimSpace(tag)
}
