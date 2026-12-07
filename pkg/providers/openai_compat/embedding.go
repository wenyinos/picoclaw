package openai_compat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

// Embed calls the OpenAI-compatible /embeddings endpoint. The response order is
// restored by the index field; a dimension mismatch or an empty data array is
// an error so callers can fall back to lexical retrieval.
func (p *Provider) Embed(ctx context.Context, texts []string, model string) ([][]float32, error) {
	if p.apiBase == "" {
		return nil, fmt.Errorf("API base not configured")
	}
	if len(texts) == 0 {
		return nil, nil
	}
	requestBody := map[string]any{
		"model": model,
		"input": texts,
	}
	jsonData, err := json.Marshal(requestBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal embedding request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", p.apiBase+"/embeddings", bytes.NewReader(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create embedding request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if p.userAgent != "" {
		req.Header.Set("User-Agent", p.userAgent)
	}
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send embedding request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embedding endpoint returned %d: %s", resp.StatusCode, readErrorBody(resp))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("failed to read embedding response: %w", err)
	}
	var envelope struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("failed to parse embedding response: %w", err)
	}
	if len(envelope.Data) != len(texts) {
		return nil, fmt.Errorf("embedding response has %d vectors for %d inputs", len(envelope.Data), len(texts))
	}
	sort.SliceStable(envelope.Data, func(i, j int) bool { return envelope.Data[i].Index < envelope.Data[j].Index })
	out := make([][]float32, 0, len(envelope.Data))
	dim := 0
	for i, item := range envelope.Data {
		if item.Index != i {
			return nil, fmt.Errorf("embedding response index mismatch at %d", i)
		}
		if len(item.Embedding) == 0 {
			return nil, fmt.Errorf("embedding response contains an empty vector")
		}
		if dim == 0 {
			dim = len(item.Embedding)
		} else if len(item.Embedding) != dim {
			return nil, fmt.Errorf("embedding dimension mismatch: %d vs %d", len(item.Embedding), dim)
		}
		out = append(out, item.Embedding)
	}
	return out, nil
}

func readErrorBody(resp *http.Response) string {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(raw))
	if len(text) > 400 {
		text = text[:400]
	}
	return text
}
