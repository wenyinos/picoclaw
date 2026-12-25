package telegram

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"time"

	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"

	"github.com/sipeed/picoclaw/pkg/commands"
	"github.com/sipeed/picoclaw/pkg/logger"
)

var commandRegistrationBackoff = []time.Duration{
	5 * time.Second,
	15 * time.Second,
	60 * time.Second,
	5 * time.Minute,
	10 * time.Minute,
}

func commandRegistrationDelay(attempt int) time.Duration {
	if len(commandRegistrationBackoff) == 0 {
		return 0
	}
	base := commandRegistrationBackoff[min(attempt, len(commandRegistrationBackoff)-1)]
	// Full jitter in [0.5, 1.0) to avoid synchronized retries across instances.
	return time.Duration(float64(base) * (0.5 + rand.Float64()*0.5))
}

// RegisterCommands registers bot commands on Telegram platform with chat-type scopes.
func (c *TelegramChannel) RegisterCommands(ctx context.Context, defs []commands.Definition) error {
	language := c.BotLanguage()
	allCommands := buildTelegramBotCommands(defs, language)
	groupCommands := buildTelegramBotCommands(commands.FilterDefinitionsForChatType(defs, "group"), language)

	targets := []struct {
		scope telego.BotCommandScope
		cmds  []telego.BotCommand
	}{
		{scope: tu.ScopeAllPrivateChats(), cmds: allCommands},
		{scope: tu.ScopeAllGroupChats(), cmds: groupCommands},
		{scope: tu.ScopeDefault(), cmds: groupCommands},
	}

	for _, target := range targets {
		if err := c.syncScopedCommands(ctx, target.scope, target.cmds); err != nil {
			return fmt.Errorf("register telegram commands (%s): %w", target.scope.ScopeType(), err)
		}
	}
	return nil
}

func buildTelegramBotCommands(defs []commands.Definition, language string) []telego.BotCommand {
	botCommands := make([]telego.BotCommand, 0, len(defs))
	for _, def := range defs {
		description := def.DescriptionFor(language)
		if def.Name == "" || description == "" {
			continue
		}
		botCommands = append(botCommands, telego.BotCommand{
			Command:     def.Name,
			Description: description,
		})
	}
	return botCommands
}

func (c *TelegramChannel) syncScopedCommands(
	ctx context.Context,
	scope telego.BotCommandScope,
	botCommands []telego.BotCommand,
) error {
	current, err := c.bot.GetMyCommands(ctx, &telego.GetMyCommandsParams{Scope: scope})
	if err != nil {
		// If we can't read current commands, fall through to set them.
		logger.WarnCF("telegram", "Failed to get current commands, will set unconditionally",
			map[string]any{"scope": scope.ScopeType(), "error": err.Error()})
	} else if slices.Equal(current, botCommands) {
		logger.DebugCF("telegram", "Bot commands are up to date", map[string]any{
			"scope": scope.ScopeType(),
		})
		return nil
	}

	return c.bot.SetMyCommands(ctx, &telego.SetMyCommandsParams{
		Scope:    scope,
		Commands: botCommands,
	})
}

func (c *TelegramChannel) startCommandRegistration(ctx context.Context, defs []commands.Definition) {
	if len(defs) == 0 {
		return
	}

	register := c.registerFunc
	if register == nil {
		register = c.RegisterCommands
	}
	delayFn := c.commandRegDelayFn
	if delayFn == nil {
		delayFn = commandRegistrationDelay
	}

	regCtx, cancel := context.WithCancel(ctx)
	c.commandRegCancel = cancel

	// Registration runs asynchronously so Telegram message intake is never blocked
	// by temporary upstream API failures. Retry stops on success or channel shutdown.
	go func() {
		attempt := 0
		timer := time.NewTimer(0)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		defer timer.Stop()
		for {
			err := register(regCtx, defs)
			if err == nil {
				logger.InfoCF("telegram", "Telegram commands registered", map[string]any{
					"count": len(defs),
				})
				return
			}

			delay := delayFn(attempt)
			logger.WarnCF("telegram", "Telegram command registration failed; will retry", map[string]any{
				"error":       err.Error(),
				"retry_after": delay.String(),
			})
			attempt++

			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(delay)

			select {
			case <-regCtx.Done():
				return
			case <-timer.C:
			}
		}
	}()
}
