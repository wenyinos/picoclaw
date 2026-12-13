//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"

	"github.com/sipeed/picoclaw/pkg/bottext"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

// feishuMenuCommands lists the shortcuts rendered as buttons in the /menu card.
// Callback handling is intentionally not wired here; the buttons are useful as
// a discoverable, display-only command list until a card callback endpoint is
// added.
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

func buildMenuCard(language string) (string, error) {
	elements := []map[string]any{
		{
			"tag":     "markdown",
			"content": bottext.T(language, "feishu.menu.hint"),
		},
	}
	for _, command := range feishuMenuCommands {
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

func menuTextFallback(language string) string {
	var b strings.Builder
	b.WriteString(bottext.T(language, "menu.header"))
	b.WriteString("\n")
	for _, command := range feishuMenuCommands {
		b.WriteString(command)
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// tryHandleMenuCommand sends the interactive menu card when card_menu is
// enabled and the inbound message is /menu or /m. It returns true when the
// command was consumed so the message is not forwarded to the agent.
func (c *FeishuChannel) tryHandleMenuCommand(ctx context.Context, chatID, content string) bool {
	if c == nil || c.config == nil || !c.config.CardMenu {
		return false
	}
	if !isMenuCommand(content) {
		return false
	}

	language := c.BotLanguage()
	cardContent, err := buildMenuCard(language)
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
	if _, textErr := c.sendText(ctx, chatID, menuTextFallback(language)); textErr != nil {
		logger.ErrorCF("feishu", "Menu text fallback failed", map[string]any{
			"chat_id": chatID,
			"error":   textErr.Error(),
		})
	}
	return true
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

// handleCardActionTrigger publishes a menu button click as an inbound command.
// It is only registered when native_command_panel is enabled.
func (c *FeishuChannel) handleCardActionTrigger(
	ctx context.Context,
	event *callback.CardActionTriggerEvent,
) (*callback.CardActionTriggerResponse, error) {
	empty := &callback.CardActionTriggerResponse{}
	if event == nil || event.Event == nil || event.Event.Action == nil {
		return empty, nil
	}
	rawCommand, _ := event.Event.Action.Value["command"].(string)
	if !isFeishuMenuPanelCommand(rawCommand) {
		logger.DebugCF("feishu", "Ignoring card action with unknown command", map[string]any{
			"command": rawCommand,
		})
		return empty, nil
	}
	chatID := ""
	messageID := ""
	if event.Event.Context != nil {
		chatID = strings.TrimSpace(event.Event.Context.OpenChatID)
		messageID = strings.TrimSpace(event.Event.Context.OpenMessageID)
	}
	if chatID == "" {
		return empty, nil
	}
	operatorID := ""
	if event.Event.Operator != nil {
		operatorID = strings.TrimSpace(event.Event.Operator.OpenID)
	}
	sender := bus.SenderInfo{
		Platform:    "feishu",
		PlatformID:  operatorID,
		CanonicalID: identity.BuildCanonicalID("feishu", operatorID),
	}
	if !c.IsAllowedSender(sender) {
		return empty, nil
	}
	inboundCtx := bus.InboundContext{
		Channel:   "feishu",
		ChatID:    chatID,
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
func (c *FeishuChannel) sendAssistantCenterCard(ctx context.Context, chatID string) {
	if c == nil || c.config == nil || !c.config.AssistantCenterCard || chatID == "" {
		return
	}
	cardContent, err := buildMenuCard(c.BotLanguage())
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
