//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"

	"github.com/sipeed/picoclaw/pkg/bottext"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/commands"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

// feishuMenuCommands lists the shortcuts rendered as buttons in the /menu card.
// Group and unknown chat types filter DirectOnly entries using
// commands.BuiltinDefinitions so the UI matches runtime enforcement.
var feishuMenuCommands = []string{
	"/status",
	"/new",
	"/session",
	"/workspace",
	"/model",
	"/history",
	"/context",
	"/stop",
	"/compact",
	"/help",
	"/menu",
}

func allowedFeishuMenuCommandSet(chatType string) map[string]bool {
	allowed := make(map[string]bool)
	for _, def := range commands.FilterDefinitionsForChatType(commands.BuiltinDefinitions(), chatType) {
		name := strings.ToLower(strings.TrimSpace(def.Name))
		if name != "" {
			allowed["/"+name] = true
		}
		for _, alias := range def.Aliases {
			a := strings.ToLower(strings.TrimSpace(alias))
			if a != "" {
				allowed["/"+a] = true
			}
		}
	}
	return allowed
}

func allowedFeishuMenuCommands(chatType string) []string {
	allowed := allowedFeishuMenuCommandSet(chatType)
	out := make([]string, 0, len(feishuMenuCommands))
	for _, command := range feishuMenuCommands {
		if allowed[strings.ToLower(command)] {
			out = append(out, command)
		}
	}
	return out
}

func isMenuCommand(content string) bool {
	tokens := strings.Fields(strings.TrimSpace(content))
	if len(tokens) == 0 {
		return false
	}
	switch strings.ToLower(tokens[0]) {
	case "/menu", "/m":
		return true
	default:
		return false
	}
}

func buildMenuCard(language, chatType string) (string, error) {
	elements := []map[string]any{
		{
			"tag":     "markdown",
			"content": bottext.T(language, "feishu.menu.hint"),
		},
	}
	for _, command := range allowedFeishuMenuCommands(chatType) {
		elements = append(elements, map[string]any{
			"tag":  "button",
			"text": map[string]any{"tag": "plain_text", "content": command},
			"type": "default",
			"behaviors": []map[string]any{
				{
					"type":  "callback",
					"value": map[string]any{"command": command},
				},
			},
		})
	}

	card := map[string]any{
		"schema": "2.0",
		"header": map[string]any{
			"title": map[string]any{"tag": "plain_text", "content": bottext.T(language, "feishu.menu.title")},
		},
		"body": map[string]any{"elements": elements},
	}
	data, err := json.Marshal(card)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func menuTextFallback(language, chatType string) string {
	var b strings.Builder
	b.WriteString(bottext.T(language, "menu.header"))
	b.WriteString("\n")
	for _, command := range allowedFeishuMenuCommands(chatType) {
		b.WriteString(command)
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// tryHandleMenuCommand sends the interactive menu card when card_menu is
// enabled and the inbound message is /menu or /m. It returns true when the
// command was consumed so the message is not forwarded to the agent.
func (c *FeishuChannel) tryHandleMenuCommand(ctx context.Context, chatID, chatType, content string) bool {
	if c == nil || c.config == nil || !c.config.CardMenu {
		return false
	}
	if !isMenuCommand(content) {
		return false
	}

	language := c.BotLanguage()
	cardContent, err := buildMenuCard(language, chatType)
	if err == nil {
		if _, sendErr := c.sendCard(ctx, chatID, cardContent); sendErr == nil {
			return true
		} else {
			err = sendErr
		}
	}

	logger.WarnCF("feishu", "Menu card send failed, falling back to text", map[string]any{
		"chat_id": chatID,
		"error":   err.Error(),
	})
	if _, textErr := c.sendText(ctx, chatID, menuTextFallback(language, chatType)); textErr != nil {
		logger.ErrorCF("feishu", "Menu text fallback failed", map[string]any{
			"chat_id": chatID,
			"error":   textErr.Error(),
		})
	}
	return true
}

func (c *FeishuChannel) lastInboundChatType(chatID string) string {
	if c == nil || chatID == "" {
		return ""
	}
	if stored, ok := c.lastInbound.Load(chatID); ok {
		if inbound, ok := stored.(bus.InboundContext); ok {
			return strings.TrimSpace(inbound.ChatType)
		}
	}
	return ""
}

// isFeishuMenuPanelCommand restricts card callbacks to the commands rendered by
// this menu. A callback value must never be treated as free-form input.
func isFeishuMenuPanelCommand(command string) bool {
	command = strings.TrimSpace(strings.ToLower(command))
	for _, allowed := range feishuMenuCommands {
		if strings.EqualFold(command, allowed) {
			return true
		}
	}
	return command == "/m"
}

func isFeishuMenuPanelCommandForChatType(command, chatType string) bool {
	if !isFeishuMenuPanelCommand(command) {
		return false
	}
	normalized := strings.TrimSpace(strings.ToLower(command))
	return allowedFeishuMenuCommandSet(chatType)[normalized]
}

// handleCardActionTrigger routes approval card actions unconditionally and
// dispatches menu button clicks when native_command_panel is enabled.
func (c *FeishuChannel) handleCardActionTrigger(
	ctx context.Context,
	event *callback.CardActionTriggerEvent,
) (*callback.CardActionTriggerResponse, error) {
	empty := &callback.CardActionTriggerResponse{}
	if event == nil || event.Event == nil || event.Event.Action == nil {
		return empty, nil
	}
	if rawApprovalID, _ := event.Event.Action.Value["approval_id"].(string); strings.TrimSpace(rawApprovalID) != "" {
		return c.handleApprovalCardAction(ctx, event)
	}
	if c.config == nil || !c.config.NativeCommandPanel {
		return empty, nil
	}
	rawCommand, _ := event.Event.Action.Value["command"].(string)
	chatID := ""
	messageID := ""
	if event.Event.Context != nil {
		chatID = strings.TrimSpace(event.Event.Context.OpenChatID)
		messageID = strings.TrimSpace(event.Event.Context.OpenMessageID)
	}
	if chatID == "" {
		return empty, nil
	}
	chatType := c.lastInboundChatType(chatID)
	if !isFeishuMenuPanelCommandForChatType(rawCommand, chatType) {
		logger.DebugCF("feishu", "Ignoring card action with disallowed command", map[string]any{
			"command":   rawCommand,
			"chat_type": chatType,
		})
		return empty, nil
	}
	operatorID := extractFeishuOperatorID(event.Event.Operator)
	channelName := c.Name()
	sender := bus.SenderInfo{
		Platform:    channelName,
		PlatformID:  operatorID,
		CanonicalID: identity.BuildCanonicalID(channelName, operatorID),
	}
	if !c.IsAllowedSender(sender) {
		return empty, nil
	}
	inboundCtx := bus.InboundContext{
		Channel:   channelName,
		ChatID:    chatID,
		ChatType:  chatType,
		SenderID:  operatorID,
		MessageID: messageID,
		Raw:       map[string]string{"card_action": "true"},
	}
	if err := c.HandleInboundContext(
		ctx,
		chatID,
		strings.TrimSpace(rawCommand),
		nil,
		inboundCtx,
		sender,
	); err != nil {
		logger.WarnCF("feishu", "Failed to dispatch card action command", map[string]any{
			"chat_id": chatID,
			"error":   err.Error(),
		})
	}
	return empty, nil
}

// isNewSessionCommand matches /new and /reset with an optional title.
func isNewSessionCommand(content string) bool {
	tokens := strings.Fields(strings.TrimSpace(content))
	if len(tokens) == 0 {
		return false
	}
	switch strings.ToLower(tokens[0]) {
	case "/new", "/reset":
		return true
	default:
		return false
	}
}

// sendAssistantCenterCard sends the command menu as the post-/new assistant
// center card. Failures are best effort and never interrupt the command.
func (c *FeishuChannel) sendAssistantCenterCard(ctx context.Context, chatID, chatType string) {
	if c == nil || c.config == nil || !c.config.AssistantCenterCard || chatID == "" {
		return
	}
	cardContent, err := buildMenuCard(c.BotLanguage(), chatType)
	if err != nil {
		return
	}
	if _, err := c.sendCard(ctx, chatID, cardContent); err != nil {
		logger.WarnCF("feishu", "Assistant center card failed", map[string]any{
			"chat_id": chatID,
			"error":   err.Error(),
		})
	}
}
