package toolshared

import (
	"context"
	"strings"

	"github.com/sipeed/picoclaw/pkg/session"
)

// Tool is the interface that all tools must implement.
type Tool interface {
	Name() string
	Description() string
	Parameters() map[string]any
	Execute(ctx context.Context, args map[string]any) *ToolResult
}

const (
	ToolPromptLayerCapability = "capability"
	ToolPromptSlotTooling     = "tooling"
	ToolPromptSlotMCP         = "mcp"
	ToolPromptSourceRegistry  = "tool_registry:native"
	ToolPromptSourceDiscovery = "tool_registry:discovery"
)

type PromptMetadata struct {
	Layer  string
	Slot   string
	Source string
}

type PromptMetadataProvider interface {
	PromptMetadata() PromptMetadata
}

// --- Request-scoped tool context (channel / chatID) ---
//
// Carried via context.Value so that concurrent tool calls each receive
// their own immutable copy — no mutable state on singleton tool instances.
//
// Keys are unexported pointer-typed vars — guaranteed collision-free,
// and only accessible through the helper functions below.

type toolCtxKey struct{ name string }

var (
	ctxKeyChannel          = &toolCtxKey{"channel"}
	ctxKeyChannelType      = &toolCtxKey{"channelType"}
	ctxKeyChatID           = &toolCtxKey{"chatID"}
	ctxKeyChatKind         = &toolCtxKey{"chatKind"}
	ctxKeyDomainID         = &toolCtxKey{"domainID"}
	ctxKeyMessageID        = &toolCtxKey{"messageID"}
	ctxKeyReplyToMessageID = &toolCtxKey{"replyToMessageID"}
	ctxKeyAgentID          = &toolCtxKey{"agentID"}
	ctxKeySessionKey       = &toolCtxKey{"sessionKey"}
	ctxKeySessionScope     = &toolCtxKey{"sessionScope"}
	ctxKeyApprovedCWD      = &toolCtxKey{"approvedCWD"}
	ctxKeyIncognito        = &toolCtxKey{"incognito"}
)

// WithToolContext returns a child context carrying channel and chatID.
func WithToolContext(ctx context.Context, channel, chatID string) context.Context {
	ctx = context.WithValue(ctx, ctxKeyChannel, channel)
	ctx = context.WithValue(ctx, ctxKeyChatID, chatID)
	return ctx
}

// WithToolChatKind returns a child context carrying the trusted chat kind
// (private/group/public). It is separate from WithToolContext so existing
// callers keep their defaults.
func WithToolChatKind(ctx context.Context, chatKind string) context.Context {
	return context.WithValue(ctx, ctxKeyChatKind, chatKind)
}

// WithToolChannelType returns a child context carrying the trusted adapter
// type (for example "pico"). The model cannot supply or override it.
func WithToolChannelType(ctx context.Context, channelType string) context.Context {
	return context.WithValue(ctx, ctxKeyChannelType, channelType)
}

// ToolChannelType extracts the trusted adapter type from ctx, or "" if unset.
func ToolChannelType(ctx context.Context) string {
	v, ok := ctx.Value(ctxKeyChannelType).(string)
	if !ok {
		return ""
	}
	return v
}

// WithToolDomainContext returns a child context carrying the host-routed
// memory domain for this turn. The model cannot set or override it.
func WithToolDomainContext(ctx context.Context, domainID string) context.Context {
	return context.WithValue(ctx, ctxKeyDomainID, domainID)
}

// ToolDomainID extracts the host-routed memory domain from ctx, or "" if unset.
func ToolDomainID(ctx context.Context) string {
	v, ok := ctx.Value(ctxKeyDomainID).(string)
	if !ok {
		return ""
	}
	return v
}

// ToolChatKind extracts the trusted chat kind from ctx, or "" if unset.
func ToolChatKind(ctx context.Context) string {
	v, ok := ctx.Value(ctxKeyChatKind).(string)
	if !ok {
		return ""
	}
	return v
}

// WithToolMessageContext returns a child context carrying inbound message IDs.
func WithToolMessageContext(ctx context.Context, messageID, replyToMessageID string) context.Context {
	ctx = context.WithValue(ctx, ctxKeyMessageID, messageID)
	ctx = context.WithValue(ctx, ctxKeyReplyToMessageID, replyToMessageID)
	return ctx
}

// WithToolInboundContext returns a child context carrying channel/chat and inbound IDs.
func WithToolInboundContext(
	ctx context.Context,
	channel, chatID, messageID, replyToMessageID string,
) context.Context {
	ctx = WithToolContext(ctx, channel, chatID)
	ctx = WithToolMessageContext(ctx, messageID, replyToMessageID)
	return ctx
}

// WithToolSessionContext returns a child context carrying turn-scoped session metadata.
func WithToolSessionContext(
	ctx context.Context,
	agentID, sessionKey string,
	scope *session.SessionScope,
) context.Context {
	ctx = context.WithValue(ctx, ctxKeyAgentID, agentID)
	ctx = context.WithValue(ctx, ctxKeySessionKey, sessionKey)
	ctx = context.WithValue(ctx, ctxKeySessionScope, session.CloneScope(scope))
	return ctx
}

// ToolChannel extracts the channel from ctx, or "" if unset.
func ToolChannel(ctx context.Context) string {
	v, ok := ctx.Value(ctxKeyChannel).(string)
	if !ok {
		return ""
	}
	return v
}

// ToolChatID extracts the chatID from ctx, or "" if unset.
func ToolChatID(ctx context.Context) string {
	v, ok := ctx.Value(ctxKeyChatID).(string)
	if !ok {
		return ""
	}
	return v
}

// ToolMessageID extracts the current inbound message ID from ctx, or "" if unset.
func ToolMessageID(ctx context.Context) string {
	v, ok := ctx.Value(ctxKeyMessageID).(string)
	if !ok {
		return ""
	}
	return v
}

// ToolReplyToMessageID extracts the current inbound reply target from ctx, or "" if unset.
func ToolReplyToMessageID(ctx context.Context) string {
	v, ok := ctx.Value(ctxKeyReplyToMessageID).(string)
	if !ok {
		return ""
	}
	return v
}

// ToolAgentID extracts the active turn's agent ID from ctx, or "" if unset.
func ToolAgentID(ctx context.Context) string {
	v, ok := ctx.Value(ctxKeyAgentID).(string)
	if !ok {
		return ""
	}
	return v
}

// ToolSessionKey extracts the active turn's session key from ctx, or "" if unset.
func ToolSessionKey(ctx context.Context) string {
	v, ok := ctx.Value(ctxKeySessionKey).(string)
	if !ok {
		return ""
	}
	return v
}

// ToolSessionScope extracts the active turn's structured session scope from ctx.
// WithApprovedCWD carries the resolved working directory that was shown to
// the approval hook. Exec uses it to reject a cwd changed after approval.
func WithApprovedCWD(ctx context.Context, cwd string) context.Context {
	return context.WithValue(ctx, ctxKeyApprovedCWD, strings.TrimSpace(cwd))
}

// ToolApprovedCWD returns the approved resolved working directory, or "".
func ToolApprovedCWD(ctx context.Context) string {
	v, _ := ctx.Value(ctxKeyApprovedCWD).(string)
	return v
}

// WithToolIncognito returns a child context marking whether the current turn
// runs in an incognito session where persistent writes are forbidden.
func WithToolIncognito(ctx context.Context, incognito bool) context.Context {
	return context.WithValue(ctx, ctxKeyIncognito, incognito)
}

// ToolIncognito reports whether the current turn is running in incognito mode.
func ToolIncognito(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, ok := ctx.Value(ctxKeyIncognito).(bool)
	return ok && v
}

func ToolSessionScope(ctx context.Context) *session.SessionScope {
	scope, ok := ctx.Value(ctxKeySessionScope).(*session.SessionScope)
	if !ok {
		return nil
	}
	return session.CloneScope(scope)
}

// AsyncCallback is a function type that async tools use to notify completion.
// When an async tool finishes its work, it calls this callback with the result.
//
// The ctx parameter allows the callback to be canceled if the agent is shutting down.
// The result parameter contains the tool's execution result.
type AsyncCallback func(ctx context.Context, result *ToolResult)

// AsyncExecutor is an optional interface that tools can implement to support
// asynchronous execution with completion callbacks.
//
// Unlike the old AsyncTool pattern (SetCallback + Execute), AsyncExecutor
// receives the callback as a parameter of ExecuteAsync. This eliminates the
// data race where concurrent calls could overwrite each other's callbacks
// on a shared tool instance.
//
// This is useful for:
//   - Long-running operations that shouldn't block the agent loop
//   - Subagent spawns that complete independently
//   - Background tasks that need to report results later
//
// Example:
//
//	func (t *SpawnTool) ExecuteAsync(ctx context.Context, args map[string]any, cb AsyncCallback) *ToolResult {
//	    go func() {
//	        result := t.runSubagent(ctx, args)
//	        if cb != nil { cb(ctx, result) }
//	    }()
//	    return AsyncResult("Subagent spawned, will report back")
//	}
type AsyncExecutor interface {
	Tool
	// ExecuteAsync runs the tool asynchronously. The callback cb will be
	// invoked (possibly from another goroutine) when the async operation
	// completes. cb is guaranteed to be non-nil by the caller (registry).
	ExecuteAsync(ctx context.Context, args map[string]any, cb AsyncCallback) *ToolResult
}

func ToolToSchema(tool Tool) map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        tool.Name(),
			"description": tool.Description(),
			"parameters":  tool.Parameters(),
		},
	}
}
