//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/sipeed/picoclaw/pkg/logger"
)

// feishuMenuCommands lists the shortcuts rendered as buttons in the /menu card.
// Callback handling is intentionally not wired here; the buttons are useful as
// a discoverable, display-only command list until a card callback endpoint is
// added.
var feishuMenuCommands = []string{
	"/status",
	"/help",
	"/new",
	"/model",
	"/history",
	"/context",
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

func buildMenuCard() (string, error) {
	elements := []map[string]any{
		{
			"tag":     "markdown",
			"content": "Choose a command below, or type it directly in the chat.",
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
			"title": map[string]any{"tag": "plain_text", "content": "Quick Menu"},
		},
		"body": map[string]any{"elements": elements},
	}
	data, err := json.Marshal(card)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func menuTextFallback() string {
	var b strings.Builder
	b.WriteString("Commands:\n")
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

	cardContent, err := buildMenuCard()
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
	if _, textErr := c.sendText(ctx, chatID, menuTextFallback()); textErr != nil {
		logger.ErrorCF("feishu", "Menu text fallback failed", map[string]any{
			"chat_id": chatID,
			"error":   textErr.Error(),
		})
	}
	return true
}
