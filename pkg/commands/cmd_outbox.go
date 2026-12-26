package commands

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func outboxCommand() Definition {
	return Definition{
		Name:        "outbox",
		Description: "Inspect, retry, or drop queued outbound messages",
		Usage:       "/outbox [list | retry <id> | drop <id>]",
		DirectOnly:  true,
		Handler: func(ctx context.Context, req Request, rt *Runtime) error {
			if rt == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			args := strings.Fields(strings.TrimSpace(req.Text))
			sub := "list"
			if len(args) >= 2 {
				sub = strings.ToLower(args[1])
			}

			switch sub {
			case "list":
				if rt.ListOutbox == nil {
					return req.Reply(tr(req, "unavailable"))
				}
				entries := rt.ListOutbox()
				if len(entries) == 0 {
					return req.Reply("Outbox is empty.")
				}
				var b strings.Builder
				fmt.Fprintf(&b, "Outbox entries (%d):", len(entries))
				for _, e := range entries {
					outcome := e.Outcome
					if outcome == "" {
						outcome = "pending"
					}
					retryInfo := "ready"
					if e.NextRetryAt > 0 {
						retryInfo = time.Unix(e.NextRetryAt, 0).UTC().Format(time.RFC3339)
					}
					fmt.Fprintf(
						&b,
						"\n- %s | %s:%s | status=%s | attempts=%d | next_retry=%s | %s",
						e.ID,
						e.Channel,
						e.ChatID,
						outcome,
						e.Attempts,
						retryInfo,
						e.Preview,
					)
				}
				return req.Reply(b.String())

			case "retry":
				if len(args) < 3 {
					return req.Reply("Usage: /outbox retry <id>")
				}
				if rt.RetryOutbox == nil {
					return req.Reply(tr(req, "unavailable"))
				}
				id := strings.TrimSpace(args[2])
				if err := rt.RetryOutbox(ctx, id); err != nil {
					return req.Reply(fmt.Sprintf("Outbox retry failed: %v", err))
				}
				return req.Reply(fmt.Sprintf("Outbox entry %s delivered and removed.", id))

			case "drop":
				if len(args) < 3 {
					return req.Reply("Usage: /outbox drop <id>")
				}
				if rt.DropOutbox == nil {
					return req.Reply(tr(req, "unavailable"))
				}
				id := strings.TrimSpace(args[2])
				if err := rt.DropOutbox(id); err != nil {
					return req.Reply(fmt.Sprintf("Outbox drop failed: %v", err))
				}
				return req.Reply(fmt.Sprintf("Outbox entry %s dropped.", id))

			default:
				return req.Reply("Usage: /outbox [list | retry <id> | drop <id>]")
			}
		},
	}
}
