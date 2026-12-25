package commands

import (
	"fmt"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bottext"
	"github.com/sipeed/picoclaw/pkg/bus"
)

// SubCommand defines a single sub-command within a parent command.
type SubCommand struct {
	Name        string
	Description string
	ArgsUsage   string // optional, e.g. "<session-id>"
	Handler     Handler
}

// Definition is the single-source metadata and behavior contract for a slash command.
//
// Design notes (phase 1):
//   - Every channel reads command shape from this type instead of keeping local copies.
//   - Availability is scoped per definition: commands with DirectOnly require a private chat.
//   - Platform menu registration (for example Telegram BotCommand) also derives from this
//     same definition so UI labels and runtime behavior stay aligned.
type Definition struct {
	Name        string
	Description string
	Usage       string // for simple commands; ignored when SubCommands is set
	Aliases     []string
	SubCommands []SubCommand // optional; when set, Executor routes to sub-command handlers
	Handler     Handler      // for simple commands without sub-commands
	DirectOnly  bool         // when true, command is restricted to private chats
}

// AllowedInChatType reports whether the command may be executed or shown in chatType.
// Commands marked DirectOnly fail closed when chatType is not a recognized private chat.
func (d Definition) AllowedInChatType(chatType string) bool {
	return !d.DirectOnly || bus.IsPrivateChatType(chatType)
}

// FilterDefinitionsForChatType returns definitions allowed in chatType, preserving order.
func FilterDefinitionsForChatType(defs []Definition, chatType string) []Definition {
	if len(defs) == 0 {
		return nil
	}
	filtered := make([]Definition, 0, len(defs))
	for _, def := range defs {
		if def.AllowedInChatType(chatType) {
			filtered = append(filtered, def)
		}
	}
	return filtered
}

// DescriptionFor returns the command description in the requested bot
// language, falling back to the English Description field.
func (d Definition) DescriptionFor(language string) string {
	return bottext.CommandDescription(language, d.Name, d.Description)
}

// EffectiveUsage returns the usage string. When SubCommands are present,
// it is auto-generated from sub-command names so metadata and behavior
// cannot drift.
func (d Definition) EffectiveUsage() string {
	if len(d.SubCommands) == 0 {
		return d.Usage
	}
	names := make([]string, 0, len(d.SubCommands))
	for _, sc := range d.SubCommands {
		name := sc.Name
		if sc.ArgsUsage != "" {
			name += " " + sc.ArgsUsage
		}
		names = append(names, name)
	}
	return fmt.Sprintf("/%s [%s]", d.Name, strings.Join(names, "|"))
}
