package commands

import (
	"context"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bottext"
)

func stopCommand() Definition {
	return Definition{
		Name:        "stop",
		Description: "Stop the current task",
		Usage:       "/stop",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.StopActiveTurn == nil {
				return req.Reply(tr(req, "unavailable"))
			}

			result, err := rt.StopActiveTurn()
			if err != nil {
				return req.Reply(tr(req, "stop.failed", err.Error()))
			}

			return req.Reply(FormatStopReplyForLanguage(result, req.Language))
		},
	}
}

// FormatStopReply renders a user-facing reply for a stop request.
func FormatStopReply(result StopResult) string {
	return FormatStopReplyForLanguage(result, "en")
}

// FormatStopReplyForLanguage renders the stop reply in the bot locale.
func FormatStopReplyForLanguage(result StopResult, language string) string {
	if !result.Stopped {
		return bottext.T(language, "stop.none")
	}

	taskName := compactStopTaskName(result.TaskName)
	if taskName == "" {
		return bottext.T(language, "stop.stopped")
	}

	return bottext.T(language, "stop.stopped_name", taskName)
}

func compactStopTaskName(taskName string) string {
	taskName = strings.Join(strings.Fields(strings.TrimSpace(taskName)), " ")
	if taskName == "" {
		return ""
	}
	if len(taskName) > 80 {
		return taskName[:77] + "..."
	}
	return taskName
}
