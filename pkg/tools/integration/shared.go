package integrationtools

import (
	"context"
	"errors"
	"strings"

	"github.com/sipeed/picoclaw/pkg/constants"
	"github.com/sipeed/picoclaw/pkg/session"
	toolshared "github.com/sipeed/picoclaw/pkg/tools/shared"
)

type (
	Tool          = toolshared.Tool
	ToolResult    = toolshared.ToolResult
	AsyncCallback = toolshared.AsyncCallback
)

func WithToolContext(ctx context.Context, channel, chatID string) context.Context {
	return toolshared.WithToolContext(ctx, channel, chatID)
}

func WithToolInboundContext(
	ctx context.Context,
	channel, chatID, messageID, replyToMessageID string,
) context.Context {
	return toolshared.WithToolInboundContext(ctx, channel, chatID, messageID, replyToMessageID)
}

func WithToolChatKind(ctx context.Context, chatKind string) context.Context {
	return toolshared.WithToolChatKind(ctx, chatKind)
}

func ToolChatKind(ctx context.Context) string {
	return toolshared.ToolChatKind(ctx)
}

func WithToolSessionContext(
	ctx context.Context,
	agentID, sessionKey string,
	scope *session.SessionScope,
) context.Context {
	return toolshared.WithToolSessionContext(ctx, agentID, sessionKey, scope)
}

func ToolChannel(ctx context.Context) string {
	return toolshared.ToolChannel(ctx)
}

func ToolChatID(ctx context.Context) string {
	return toolshared.ToolChatID(ctx)
}

func ToolMessageID(ctx context.Context) string {
	return toolshared.ToolMessageID(ctx)
}

func ToolAgentID(ctx context.Context) string {
	return toolshared.ToolAgentID(ctx)
}

func ToolSessionKey(ctx context.Context) string {
	return toolshared.ToolSessionKey(ctx)
}

func ToolSessionScope(ctx context.Context) *session.SessionScope {
	return toolshared.ToolSessionScope(ctx)
}

func ErrorResult(message string) *ToolResult {
	return toolshared.ErrorResult(message)
}

func SilentResult(forLLM string) *ToolResult {
	return toolshared.SilentResult(forLLM)
}

func NewToolResult(forLLM string) *ToolResult {
	return toolshared.NewToolResult(forLLM)
}

func UserResult(content string) *ToolResult {
	return toolshared.UserResult(content)
}

func MediaResult(forLLM string, mediaRefs []string) *ToolResult {
	return toolshared.MediaResult(forLLM, mediaRefs)
}

// requirePrivateChat is the hard gate for tools that may never run in group or
// public conversations. Missing chat kind is allowed only for local/internal
// calls; a remote channel without a chat kind fails closed.
func requirePrivateChat(ctx context.Context) error {
	kind := strings.ToLower(strings.TrimSpace(ToolChatKind(ctx)))
	if kind == "" {
		channel := strings.TrimSpace(ToolChannel(ctx))
		if channel == "" || constants.IsInternalChannel(channel) {
			return nil
		}
		return errors.New("this tool is private-chat only")
	}
	if kind != "private" {
		return errors.New("this tool is private-chat only")
	}
	return nil
}
