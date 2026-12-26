// PicoClaw - Ultra-lightweight personal AI agent
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

package anthropicmessages

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/providers/common"
	"github.com/sipeed/picoclaw/pkg/providers/protocoltypes"
)

const (
	defaultStreamingReadIdleLimit = 5 * time.Minute
	maxSSELineBytes               = 10 * 1024 * 1024
)

// ChatStream implements providers.StreamingProvider using Anthropic SSE events.
// onChunk receives the accumulated text so far.
func (p *Provider) ChatStream(
	ctx context.Context,
	messages []Message,
	tools []ToolDefinition,
	model string,
	options map[string]any,
	onChunk func(accumulated string),
) (*LLMResponse, error) {
	return p.ChatStreamEvents(
		ctx,
		messages,
		tools,
		model,
		options,
		func(chunk protocoltypes.StreamChunk) {
			if onChunk != nil && strings.TrimSpace(chunk.Content) != "" {
				onChunk(chunk.Content)
			}
		},
	)
}

// ChatStreamEvents implements providers.StreamingEventProvider using Anthropic SSE events.
// onChunk receives cumulative Content and ReasoningContent snapshots.
func (p *Provider) ChatStreamEvents(
	ctx context.Context,
	messages []Message,
	tools []ToolDefinition,
	model string,
	options map[string]any,
	onChunk func(protocoltypes.StreamChunk),
) (*LLMResponse, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("API key not configured")
	}

	requestBody, err := buildRequestBodyWithConfig(
		messages, tools, model, options, p.extraBody, p.disablePromptCache,
	)
	if err != nil {
		return nil, fmt.Errorf("building request body: %w", err)
	}
	requestBody["stream"] = true

	req, err := p.buildHTTPRequest(ctx, requestBody, options, true)
	if err != nil {
		return nil, err
	}

	// Streaming should not use a whole-request timeout; context cancellation and
	// idle read timeout guard the connection.
	checkRedirect := p.httpClient.CheckRedirect
	if checkRedirect == nil && p.apiBase != "" {
		checkRedirect = common.NewOriginBoundCheckRedirectForBase(p.apiBase)
	}
	streamClient := &http.Client{
		Transport:     p.httpClient.Transport,
		CheckRedirect: checkRedirect,
	}

	resp, err := streamClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("executing HTTP request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes+1))
		if readErr != nil {
			return nil, fmt.Errorf("reading error response body: %w", readErr)
		}
		if len(body) > maxResponseBodyBytes {
			return nil, fmt.Errorf("error response body exceeds %d byte limit", maxResponseBodyBytes)
		}
		return nil, checkHTTPStatus(resp.StatusCode, body)
	}

	return parseStreamResponse(
		ctx,
		common.WithStreamingReadIdleTimeout(
			resp.Body,
			defaultStreamingReadIdleLimit,
			"anthropic stream idle timeout",
		),
		onChunk,
	)
}

type streamToolUseState struct {
	id        string
	name      string
	inputJSON strings.Builder
	initial   map[string]any
}

type sseEnvelope struct {
	Type         string           `json:"type"`
	Index        int              `json:"index"`
	Message      *sseMessageStart `json:"message,omitempty"`
	ContentBlock *contentBlock    `json:"content_block,omitempty"`
	Delta        *sseDelta        `json:"delta,omitempty"`
	Usage        *usageInfo       `json:"usage,omitempty"`
	Error        *sseErrorPayload `json:"error,omitempty"`
}

type sseMessageStart struct {
	Usage usageInfo `json:"usage"`
}

type sseDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text,omitempty"`
	Thinking    string `json:"thinking,omitempty"`
	PartialJSON string `json:"partial_json,omitempty"`
	StopReason  string `json:"stop_reason,omitempty"`
}

type sseErrorPayload struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func parseStreamResponse(
	ctx context.Context,
	reader io.Reader,
	onChunk func(protocoltypes.StreamChunk),
) (*LLMResponse, error) {
	var contentBuilder strings.Builder
	var reasoningBuilder strings.Builder
	var usage usageInfo
	var hasUsage bool
	var stopReason string
	var sawMessageStop bool

	activeBlocks := make(map[int]string)
	toolStates := make(map[int]*streamToolUseState)
	toolOrder := make([]int, 0)

	partialResponse := func() *LLMResponse {
		var u *UsageInfo
		if hasUsage {
			u = buildUsageInfo(usage)
		}
		return &LLMResponse{
			Content:          contentBuilder.String(),
			ReasoningContent: reasoningBuilder.String(),
			ToolCalls:        []ToolCall{},
			FinishReason:     mapStopReason(stopReason),
			Usage:            u,
			Partial:          true,
		}
	}

	handleEvent := func(eventName, data string) (done bool, err error) {
		if strings.TrimSpace(data) == "" {
			return false, nil
		}

		var env sseEnvelope
		if err := json.Unmarshal([]byte(data), &env); err != nil {
			return false, fmt.Errorf("parsing anthropic stream event: %w", err)
		}

		evType := env.Type
		if evType == "" {
			evType = eventName
		}

		switch evType {
		case "message_start":
			if env.Message != nil {
				usage = env.Message.Usage
				hasUsage = true
			}

		case "content_block_start":
			if env.ContentBlock == nil {
				return false, nil
			}
			activeBlocks[env.Index] = env.ContentBlock.Type
			switch env.ContentBlock.Type {
			case "text":
				if env.ContentBlock.Text != "" {
					contentBuilder.WriteString(env.ContentBlock.Text)
					if onChunk != nil {
						onChunk(protocoltypes.StreamChunk{Content: contentBuilder.String()})
					}
				}
			case "thinking":
				if env.ContentBlock.Thinking != "" {
					reasoningBuilder.WriteString(env.ContentBlock.Thinking)
					if onChunk != nil {
						onChunk(protocoltypes.StreamChunk{ReasoningContent: reasoningBuilder.String()})
					}
				}
			case "tool_use":
				state := &streamToolUseState{
					id:      env.ContentBlock.ID,
					name:    env.ContentBlock.Name,
					initial: env.ContentBlock.Input,
				}
				if _, exists := toolStates[env.Index]; !exists {
					toolOrder = append(toolOrder, env.Index)
				}
				toolStates[env.Index] = state
			}

		case "content_block_delta":
			if env.Delta == nil {
				return false, nil
			}
			switch env.Delta.Type {
			case "text_delta":
				if env.Delta.Text != "" {
					contentBuilder.WriteString(env.Delta.Text)
					if onChunk != nil {
						onChunk(protocoltypes.StreamChunk{Content: contentBuilder.String()})
					}
				}
			case "thinking_delta":
				if env.Delta.Thinking != "" {
					reasoningBuilder.WriteString(env.Delta.Thinking)
					if onChunk != nil {
						onChunk(protocoltypes.StreamChunk{ReasoningContent: reasoningBuilder.String()})
					}
				}
			case "input_json_delta":
				if state, ok := toolStates[env.Index]; ok && env.Delta.PartialJSON != "" {
					state.inputJSON.WriteString(env.Delta.PartialJSON)
				}
			}

		case "content_block_stop":
			delete(activeBlocks, env.Index)

		case "message_delta":
			if env.Delta != nil && strings.TrimSpace(env.Delta.StopReason) != "" {
				stopReason = env.Delta.StopReason
			}
			if env.Usage != nil {
				if env.Usage.OutputTokens > 0 || !hasUsage {
					usage.OutputTokens = env.Usage.OutputTokens
				}
				if env.Usage.InputTokens > 0 {
					usage.InputTokens = env.Usage.InputTokens
				}
				if env.Usage.CacheCreationInputTokens > 0 {
					usage.CacheCreationInputTokens = env.Usage.CacheCreationInputTokens
				}
				if env.Usage.CacheReadInputTokens > 0 {
					usage.CacheReadInputTokens = env.Usage.CacheReadInputTokens
				}
				hasUsage = true
			}

		case "message_stop":
			sawMessageStop = true
			return true, nil

		case "error":
			msg := "unknown stream error"
			if env.Error != nil && env.Error.Message != "" {
				msg = env.Error.Message
			}
			return true, fmt.Errorf("anthropic stream error: %s", msg)
		}

		return false, nil
	}

	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64<<10), maxSSELineBytes)

	var currentEvent string
	var dataLines []string

	flushEvent := func() (done bool, err error) {
		if len(dataLines) == 0 && currentEvent == "" {
			return false, nil
		}
		ev := currentEvent
		data := strings.Join(dataLines, "\n")
		currentEvent = ""
		dataLines = nil
		if data == "" {
			return false, nil
		}
		return handleEvent(ev, data)
	}

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return partialResponse(), err
		}

		line := scanner.Text()
		if line == "" {
			done, err := flushEvent()
			if err != nil {
				return partialResponse(), err
			}
			if done {
				break
			}
			continue
		}

		if strings.HasPrefix(line, ":") {
			continue
		}
		if after, ok := strings.CutPrefix(line, "event:"); ok {
			currentEvent = strings.TrimSpace(after)
			continue
		}
		if after, ok := strings.CutPrefix(line, "data:"); ok {
			dataLines = append(dataLines, strings.TrimSpace(after))
		}
	}

	if err := scanner.Err(); err != nil {
		return partialResponse(), fmt.Errorf("streaming read error: %w", err)
	}

	if !sawMessageStop {
		if _, err := flushEvent(); err != nil {
			return partialResponse(), err
		}
	}

	if !sawMessageStop && strings.TrimSpace(stopReason) == "" {
		partialResp := partialResponse()
		return partialResp, &protocoltypes.StreamTruncatedError{
			Provider: "anthropic-messages",
			Reason:   "stream ended without message_stop or stop_reason",
			Partial:  partialResp,
		}
	}

	toolCalls := make([]ToolCall, 0, len(toolOrder))
	for _, idx := range toolOrder {
		state := toolStates[idx]
		if state == nil || strings.TrimSpace(state.name) == "" {
			continue
		}
		rawArgs := strings.TrimSpace(state.inputJSON.String())
		args := map[string]any{}
		if rawArgs != "" {
			if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
				args = map[string]any{}
			}
		} else if len(state.initial) > 0 {
			args = state.initial
		}
		argsJSON, _ := json.Marshal(args)
		toolCalls = append(toolCalls, ToolCall{
			ID:        state.id,
			Name:      state.name,
			Arguments: args,
			Function: &FunctionCall{
				Name:      state.name,
				Arguments: string(argsJSON),
			},
		})
	}

	var u *UsageInfo
	if hasUsage {
		u = buildUsageInfo(usage)
	}

	return &LLMResponse{
		Content:          contentBuilder.String(),
		ReasoningContent: reasoningBuilder.String(),
		ToolCalls:        toolCalls,
		FinishReason:     mapStopReason(stopReason),
		Usage:            u,
	}, nil
}
