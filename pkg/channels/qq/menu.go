package qq

import (
	"context"
	"strings"

	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/dto/keyboard"

	"github.com/sipeed/picoclaw/pkg/bottext"
	"github.com/sipeed/picoclaw/pkg/logger"
)

// menuButtons lists the commands exposed by the native QQ menu. Button data is
// sent back by QQ as interaction button_data, so it must be the exact command
// text the agent already understands.
var menuButtons = []string{
	"/status",
	"/new",
	"/stop",
	"/model",
	"/session",
	"/help",
}

// tryHandleMenuCommand answers /menu locally with a native keyboard when
// menu_keyboard is enabled. It returns true only after a successful send; any
// failure falls through to the normal text menu.
func (c *QQChannel) tryHandleMenuCommand(ctx context.Context, chatID, content string) bool {
	if c == nil || c.config == nil || !c.config.MenuKeyboard {
		return false
	}
	cmd := strings.ToLower(strings.TrimSpace(content))
	if cmd != "/menu" && cmd != "/m" {
		return false
	}
	if c.getChatKind(chatID) == "" {
		return false
	}

	keyboardPayload := &keyboard.MessageKeyboard{
		Content: &keyboard.CustomKeyboard{
			Rows: []*keyboard.Row{
				{Buttons: menuRow(menuButtons[:3])},
				{Buttons: menuRow(menuButtons[3:])},
			},
		},
	}
	_, err := c.SendStructured(ctx, chatID, QQStructuredMessage{
		Content:  bottext.T(c.BotLanguage(), "menu.title"),
		MsgType:  dto.TextMsg,
		Keyboard: keyboardPayload,
	})
	if err != nil {
		logger.WarnCF("qq", "Native menu send failed; falling back to text menu", map[string]any{
			"chat_id": chatID,
			"error":   err.Error(),
		})
		return false
	}
	return true
}

func menuRow(commands []string) []*keyboard.Button {
	buttons := make([]*keyboard.Button, 0, len(commands))
	for _, command := range commands {
		id := "cmd-" + strings.TrimPrefix(command, "/")
		buttons = append(buttons, &keyboard.Button{
			ID: id,
			RenderData: &keyboard.RenderData{
				Label:        command,
				VisitedLabel: command,
				Style:        1,
			},
			Action: &keyboard.Action{
				Type:  keyboard.ActionTypeCallback,
				Data:  command,
				Enter: true,
			},
		})
	}
	return buttons
}
