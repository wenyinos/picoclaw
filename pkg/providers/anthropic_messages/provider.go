// PicoClaw - Ultra-lightweight personal AI agent
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

package anthropicmessages

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/providers/common"
	"github.com/sipeed/picoclaw/pkg/providers/protocoltypes"
)

type (
	ToolCall               = protocoltypes.ToolCall
	FunctionCall           = protocoltypes.FunctionCall
	LLMResponse            = protocoltypes.LLMResponse
	UsageInfo              = protocoltypes.UsageInfo
	Message                = protocoltypes.Message
	ToolDefinition         = protocoltypes.ToolDefinition
	ToolFunctionDefinition = protocoltypes.ToolFunctionDefinition
)

const (
	defaultAPIVersion     = "2023-06-01"
	defaultBaseURL        = "https://api.anthropic.com/v1"
	defaultRequestTimeout = 120 * time.Second
	maxResponseBodyBytes  = 32 << 20
)

// ProviderOptions configures an Anthropic Messages API provider.
type ProviderOptions struct {
	APIKey             string
	APIBase            string
	Proxy              string
	UserAgent          string
	TimeoutSeconds     int
	CustomHeaders      map[string]string
	ExtraBody          map[string]any
	DisablePromptCache bool
}

// Provider implements Anthropic Messages API via HTTP (without SDK).
// It supports custom endpoints that use Anthropic's native message format.
type Provider struct {
	apiKey             string
	apiBase            string
	httpClient         *http.Client
	userAgent          string
	customHeaders      map[string]string
	extraBody          map[string]any
	disablePromptCache bool
}

// NewProvider creates a new Anthropic Messages API provider.
func NewProvider(apiKey, apiBase, userAgent string) *Provider {
	return NewProviderWithOptions(apiKey, apiBase, "", userAgent, 0, nil)
}

// NewProviderWithTimeout creates a provider with custom request timeout.
func NewProviderWithTimeout(apiKey, apiBase, userAgent string, timeoutSeconds int) *Provider {
	return NewProviderWithOptions(apiKey, apiBase, "", userAgent, timeoutSeconds, nil)
}

// NewProviderWithOptions creates a provider with optional proxy, request timeout,
// and custom HTTP headers while reusing the shared HTTP transport pool.
func NewProviderWithOptions(
	apiKey, apiBase, proxy, userAgent string,
	timeoutSeconds int,
	customHeaders map[string]string,
) *Provider {
	return NewProviderWithConfig(ProviderOptions{
		APIKey:         apiKey,
		APIBase:        apiBase,
		Proxy:          proxy,
		UserAgent:      userAgent,
		TimeoutSeconds: timeoutSeconds,
		CustomHeaders:  customHeaders,
	})
}

// NewProviderWithConfig creates an Anthropic Messages API provider using the
// provided ProviderOptions while reusing the shared HTTP transport pool.
func NewProviderWithConfig(opts ProviderOptions) *Provider {
	baseURL := common.NormalizeBaseURL(opts.APIBase, defaultBaseURL, true)
	timeout := defaultRequestTimeout
	if opts.TimeoutSeconds > 0 {
		timeout = time.Duration(opts.TimeoutSeconds) * time.Second
	}

	httpClient := &http.Client{
		Timeout:       timeout,
		CheckRedirect: common.NewOriginBoundCheckRedirectForBase(baseURL),
	}
	if _, ok := http.DefaultTransport.(*http.Transport); ok || strings.TrimSpace(opts.Proxy) != "" {
		httpClient.Transport = common.SharedHTTPTransport(opts.Proxy)
	}

	return &Provider{
		apiKey:             opts.APIKey,
		apiBase:            baseURL,
		userAgent:          opts.UserAgent,
		customHeaders:      maps.Clone(opts.CustomHeaders),
		extraBody:          maps.Clone(opts.ExtraBody),
		disablePromptCache: opts.DisablePromptCache,
		httpClient:         httpClient,
	}
}

// Chat sends messages to the Anthropic Messages API and returns the response.
func (p *Provider) Chat(
	ctx context.Context,
	messages []Message,
	tools []ToolDefinition,
	model string,
	options map[string]any,
) (*LLMResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("API key not configured")
	}

	// Build request body
	requestBody, err := buildRequestBodyWithConfig(
		messages, tools, model, options, p.extraBody, p.disablePromptCache,
	)
	if err != nil {
		return nil, fmt.Errorf("building request body: %w", err)
	}

	req, err := p.buildHTTPRequest(ctx, requestBody, options, false)
	if err != nil {
		return nil, err
	}

	// Execute request
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("executing HTTP request: %w", err)
	}
	defer resp.Body.Close()

	// Read response body with bounded limit to prevent unbounded allocations.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading response body: %w", err)
	}
	if len(body) > maxResponseBodyBytes {
		return nil, fmt.Errorf("response body exceeds %d byte limit", maxResponseBodyBytes)
	}

	if err := checkHTTPStatus(resp.StatusCode, body); err != nil {
		return nil, err
	}

	// Parse response
	return parseResponseBody(body)
}

func (p *Provider) buildHTTPRequest(
	ctx context.Context,
	requestBody map[string]any,
	options map[string]any,
	stream bool,
) (*http.Request, error) {
	jsonBody, err := json.Marshal(requestBody)
	if err != nil {
		return nil, fmt.Errorf("serializing request body: %w", err)
	}

	endpointURL, err := url.JoinPath(p.apiBase, "messages")
	if err != nil {
		return nil, fmt.Errorf("building endpoint URL: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("creating HTTP request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", p.apiKey) //nolint:canonicalheader // Anthropic API requires exact header name
	req.Header.Set("Anthropic-Version", defaultAPIVersion)
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	if p.userAgent != "" {
		req.Header.Set("User-Agent", p.userAgent)
	}
	sessionKey := common.ResolveSessionKey(options)
	for k, v := range p.customHeaders {
		if strings.TrimSpace(k) == "" {
			continue
		}
		v = strings.ReplaceAll(v, common.SessionKeyPlaceholder, sessionKey)
		req.Header.Set(k, v)
	}

	return req, nil
}

func checkHTTPStatus(statusCode int, body []byte) error {
	switch statusCode {
	case http.StatusUnauthorized:
		return fmt.Errorf("authentication failed (401): check your API key")
	case http.StatusTooManyRequests:
		return fmt.Errorf("rate limited (429): %s", string(body))
	case http.StatusBadRequest:
		return fmt.Errorf("bad request (400): %s", string(body))
	case http.StatusNotFound:
		return fmt.Errorf("endpoint not found (404): %s", string(body))
	case http.StatusInternalServerError:
		return fmt.Errorf("internal server error (500): %s", string(body))
	case http.StatusServiceUnavailable:
		return fmt.Errorf("service unavailable (503): %s", string(body))
	default:
		if statusCode != http.StatusOK {
			return fmt.Errorf("API request failed with status %d: %s", statusCode, string(body))
		}
		return nil
	}
}

// GetDefaultModel returns the default model for this provider.
func (p *Provider) GetDefaultModel() string {
	return "claude-sonnet-4.6"
}

// buildRequestBody converts internal message format to Anthropic Messages API format.
func buildRequestBody(
	messages []Message,
	tools []ToolDefinition,
	model string,
	options map[string]any,
) (map[string]any, error) {
	return buildRequestBodyWithConfig(messages, tools, model, options, nil, false)
}

func buildRequestBodyWithConfig(
	messages []Message,
	tools []ToolDefinition,
	model string,
	options map[string]any,
	extraBody map[string]any,
	disablePromptCache bool,
) (map[string]any, error) {
	// max_tokens is required and guaranteed by agent loop
	maxTokens, ok := common.AsInt(options["max_tokens"])
	if !ok {
		return nil, fmt.Errorf("max_tokens is required in options")
	}

	result := map[string]any{
		"model":      model,
		"max_tokens": int64(maxTokens),
		"messages":   []any{},
	}

	// Set temperature from options
	if temp, ok := common.AsFloat(options["temperature"]); ok {
		result["temperature"] = temp
	}

	if thinking := buildThinkingConfig(options["thinking_level"], maxTokens); thinking != nil {
		result["thinking"] = thinking
	}

	// Process messages
	var systemPrompt string
	var systemBlocks []map[string]any
	hasSystemParts := false
	var apiMessages []any

	for _, msg := range messages {
		switch msg.Role {
		case "system":
			if len(msg.SystemParts) > 0 && !disablePromptCache {
				hasSystemParts = true
				for _, part := range msg.SystemParts {
					if part.Text == "" {
						continue
					}
					partType := part.Type
					if strings.TrimSpace(partType) == "" {
						partType = "text"
					}
					block := map[string]any{
						"type": partType,
						"text": part.Text,
					}
					if part.CacheControl != nil && strings.TrimSpace(part.CacheControl.Type) != "" {
						block["cache_control"] = map[string]any{
							"type": part.CacheControl.Type,
						}
					}
					systemBlocks = append(systemBlocks, block)
				}
			} else if msg.Content != "" {
				if hasSystemParts {
					systemBlocks = append(systemBlocks, map[string]any{
						"type": "text",
						"text": msg.Content,
					})
				} else if systemPrompt != "" {
					systemPrompt += "\n\n" + msg.Content
				} else {
					systemPrompt = msg.Content
				}
			} else if len(msg.SystemParts) > 0 && disablePromptCache {
				var joined strings.Builder
				for _, part := range msg.SystemParts {
					if part.Text == "" {
						continue
					}
					if joined.Len() > 0 {
						joined.WriteString("\n\n")
					}
					joined.WriteString(part.Text)
				}
				if text := joined.String(); text != "" {
					if systemPrompt != "" {
						systemPrompt += "\n\n" + text
					} else {
						systemPrompt = text
					}
				}
			}

		case "user":
			if msg.ToolCallID != "" {
				// Tool result message — merge into previous user message if it contains tool_results
				toolResultBlock := map[string]any{
					"type":        "tool_result",
					"tool_use_id": msg.ToolCallID,
					"content":     msg.Content,
				}
				if mergeToolResultIntoPrevious(apiMessages, toolResultBlock) {
					continue
				}
				apiMessages = append(apiMessages, map[string]any{
					"role":    "user",
					"content": []map[string]any{toolResultBlock},
				})
			} else if len(msg.Media) > 0 {
				content := buildUserMediaContent(msg.Content, msg.Media)
				apiMessages = append(apiMessages, map[string]any{
					"role":    "user",
					"content": content,
				})
			} else {
				// Regular user message
				apiMessages = append(apiMessages, map[string]any{
					"role":    "user",
					"content": msg.Content,
				})
			}

		case "assistant":
			content := []any{}

			// Add text content if present
			if msg.Content != "" {
				content = append(content, map[string]any{
					"type": "text",
					"text": msg.Content,
				})
			}

			// Add tool_use blocks
			for _, tc := range msg.ToolCalls {
				// Resolve tool name: prefer tc.Name, fallback to tc.Function.Name
				// (tc.Name/tc.Arguments are json:"-" and may be empty when
				// history is reloaded from the session store)
				toolName := tc.Name
				if toolName == "" && tc.Function != nil {
					toolName = tc.Function.Name
				}
				if strings.TrimSpace(toolName) == "" {
					continue
				}

				// Resolve arguments: prefer tc.Arguments, fallback to parsing
				// tc.Function.Arguments
				input := tc.Arguments
				if input == nil && tc.Function != nil && tc.Function.Arguments != "" {
					if err := json.Unmarshal([]byte(tc.Function.Arguments), &input); err != nil {
						input = map[string]any{}
					}
				}
				// Handle nil Arguments (GLM-4 may return null input)
				if input == nil {
					input = map[string]any{}
				}

				toolUse := map[string]any{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  toolName,
					"input": input,
				}
				content = append(content, toolUse)
			}

			apiMessages = append(apiMessages, map[string]any{
				"role":    "assistant",
				"content": content,
			})

		case "tool":
			// Tool result (alternative format) — merge into previous user message if it contains tool_results
			toolResultBlock := map[string]any{
				"type":        "tool_result",
				"tool_use_id": msg.ToolCallID,
				"content":     msg.Content,
			}
			if mergeToolResultIntoPrevious(apiMessages, toolResultBlock) {
				continue
			}
			apiMessages = append(apiMessages, map[string]any{
				"role":    "user",
				"content": []map[string]any{toolResultBlock},
			})
		}
	}

	result["messages"] = apiMessages

	// Set system prompt if present
	if hasSystemParts && len(systemBlocks) > 0 {
		if systemPrompt != "" {
			prefix := map[string]any{"type": "text", "text": systemPrompt}
			systemBlocks = append([]map[string]any{prefix}, systemBlocks...)
		}
		result["system"] = systemBlocks
	} else if systemPrompt != "" {
		result["system"] = systemPrompt
	}

	// Add tools if present
	if len(tools) > 0 {
		result["tools"] = buildTools(tools)
	}

	// Merge extraBody without overriding core request keys.
	for k, v := range extraBody {
		switch k {
		case "model", "messages", "stream":
			continue
		default:
			result[k] = v
		}
	}

	return result, nil
}

func mergeToolResultIntoPrevious(apiMessages []any, toolResultBlock map[string]any) bool {
	if len(apiMessages) == 0 {
		return false
	}
	prev, ok := apiMessages[len(apiMessages)-1].(map[string]any)
	if !ok || prev["role"] != "user" {
		return false
	}
	switch content := prev["content"].(type) {
	case []map[string]any:
		prev["content"] = append(content, toolResultBlock)
		return true
	case []any:
		prev["content"] = append(content, toolResultBlock)
		return true
	default:
		return false
	}
}

func buildUserMediaContent(text string, media []string) any {
	blocks := make([]any, 0, len(media)+1)
	for _, raw := range media {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if mediaType, data, ok := parseBase64ImageDataURL(trimmed); ok {
			blocks = append(blocks, map[string]any{
				"type": "image",
				"source": map[string]any{
					"type":       "base64",
					"media_type": mediaType,
					"data":       data,
				},
			})
			continue
		}
		if strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://") {
			blocks = append(blocks, map[string]any{
				"type": "image",
				"source": map[string]any{
					"type": "url",
					"url":  trimmed,
				},
			})
		}
	}
	if len(blocks) == 0 {
		return text
	}
	if text != "" {
		blocks = append(blocks, map[string]any{
			"type": "text",
			"text": text,
		})
	}
	return blocks
}

func parseBase64ImageDataURL(mediaURL string) (mediaType string, data string, ok bool) {
	if !strings.HasPrefix(mediaURL, "data:") {
		return "", "", false
	}
	payload := strings.TrimPrefix(mediaURL, "data:")
	header, data, found := strings.Cut(payload, ",")
	if !found {
		return "", "", false
	}
	mediaType, params, _ := strings.Cut(header, ";")
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	data = strings.TrimSpace(data)
	if !strings.HasPrefix(mediaType, "image/") || data == "" {
		return "", "", false
	}
	if !strings.Contains(strings.ToLower(params), "base64") {
		return "", "", false
	}
	return mediaType, data, true
}

func buildThinkingConfig(raw any, maxTokens int) map[string]any {
	level, ok := raw.(string)
	if !ok {
		return nil
	}
	level = strings.ToLower(strings.TrimSpace(level))
	if level == "" || level == "off" || level == "minimal" {
		return nil
	}
	if level == "adaptive" {
		return map[string]any{"type": "adaptive"}
	}
	var budget int
	switch level {
	case "low":
		budget = 1024
	case "medium":
		budget = 4096
	case "high":
		budget = 8192
	case "xhigh":
		budget = 16384
	default:
		return nil
	}
	if maxTokens <= 1024 {
		return nil
	}
	if budget >= maxTokens {
		budget = maxTokens - 1
	}
	if budget < 1024 {
		return nil
	}
	return map[string]any{
		"type":          "enabled",
		"budget_tokens": budget,
	}
}

// buildTools converts tool definitions to Anthropic format.
func buildTools(tools []ToolDefinition) []any {
	result := make([]any, len(tools))
	for i, tool := range tools {
		toolDef := map[string]any{
			"name":         tool.Function.Name,
			"description":  tool.Function.Description,
			"input_schema": tool.Function.Parameters,
		}
		result[i] = toolDef
	}
	return result
}

func buildUsageInfo(usage usageInfo) *UsageInfo {
	promptTokens := int(usage.InputTokens + usage.CacheCreationInputTokens + usage.CacheReadInputTokens)
	completionTokens := int(usage.OutputTokens)
	info := &UsageInfo{
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      promptTokens + completionTokens,
	}
	if usage.CacheReadInputTokens > 0 || usage.CacheCreationInputTokens > 0 {
		info.PromptTokensDetails = &protocoltypes.UsageTokensDetails{
			CachedTokens:        int(usage.CacheReadInputTokens),
			CacheCreationTokens: int(usage.CacheCreationInputTokens),
		}
	}
	return info
}

func mapStopReason(stopReason string) string {
	switch stopReason {
	case "tool_use":
		return "tool_calls"
	case "max_tokens":
		return "length"
	case "end_turn", "stop_sequence":
		return "stop"
	default:
		return "stop"
	}
}

// parseResponseBody parses Anthropic Messages API response.
func parseResponseBody(body []byte) (*LLMResponse, error) {
	var resp anthropicMessageResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parsing JSON response: %w", err)
	}

	// Extract content and tool calls
	var content strings.Builder
	var reasoning strings.Builder
	toolCalls := make([]ToolCall, 0) // Initialize as empty slice (not nil) for consistent JSON serialization

	for _, block := range resp.Content {
		switch block.Type {
		case "text":
			content.WriteString(block.Text)
		case "thinking":
			reasoning.WriteString(block.Thinking)
		case "tool_use":
			argsJSON, _ := json.Marshal(block.Input)
			toolCalls = append(toolCalls, ToolCall{
				ID:        block.ID,
				Name:      block.Name,
				Arguments: block.Input,
				Function: &FunctionCall{
					Name:      block.Name,
					Arguments: string(argsJSON),
				},
			})
		}
	}

	return &LLMResponse{
		Content:          content.String(),
		ReasoningContent: reasoning.String(),
		ToolCalls:        toolCalls,
		FinishReason:     mapStopReason(resp.StopReason),
		Usage:            buildUsageInfo(resp.Usage),
	}, nil
}

// Anthropic API response structures

type anthropicMessageResponse struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Role       string         `json:"role"`
	Content    []contentBlock `json:"content"`
	StopReason string         `json:"stop_reason"`
	Model      string         `json:"model"`
	Usage      usageInfo      `json:"usage"`
}

type contentBlock struct {
	Type     string         `json:"type"`
	Text     string         `json:"text,omitempty"`
	Thinking string         `json:"thinking,omitempty"`
	ID       string         `json:"id,omitempty"`
	Name     string         `json:"name,omitempty"`
	Input    map[string]any `json:"input,omitempty"`
}

type usageInfo struct {
	InputTokens              int64 `json:"input_tokens"`
	OutputTokens             int64 `json:"output_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
}
