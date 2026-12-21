package imessage

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

// SendMedia sends image/file parts by resolving each media ref to a local path.
func (c *IMessageChannel) SendMedia(ctx context.Context, msg bus.OutboundMediaMessage) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if c.mediaStore == nil {
		return nil, fmt.Errorf("imessage: media store not configured")
	}

	c.mu.Lock()
	unavailable := c.unavailable
	unavailableErr := c.unavailableErr
	mode := c.mode
	c.mu.Unlock()
	if unavailable {
		if unavailableErr != nil {
			return nil, unavailableErr
		}
		return nil, ErrUnavailable
	}
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	if mode == modeNone {
		return nil, ErrUnavailable
	}

	var sent []string
	for _, part := range msg.Parts {
		localPath, _, err := c.mediaStore.ResolveWithMeta(part.Ref)
		if err != nil {
			return sent, fmt.Errorf("imessage: resolve media ref %s: %w", part.Ref, err)
		}
		info, err := os.Stat(localPath)
		if err != nil || info.IsDir() {
			return sent, fmt.Errorf("imessage: media file is unavailable")
		}
		switch mode {
		case modeAppleScript:
			err = c.sendAppleScriptFile(ctx, msg.ChatID, localPath)
		case modeBridge:
			err = c.sendBridgeFile(ctx, msg.ChatID, localPath)
		default:
			return sent, ErrUnavailable
		}
		if err != nil {
			return sent, err
		}
		sent = append(sent, part.Ref)
	}
	return sent, nil
}

// buildAppleScriptFile renders an attachment send statement.
func buildAppleScriptFile(to, path, service string) string {
	return fmt.Sprintf(
		`tell application "Messages" to send (POSIX file "%s") to buddy "%s" of service "%s"`,
		escapeAppleScriptString(path),
		escapeAppleScriptString(to),
		escapeAppleScriptString(service),
	)
}

func (c *IMessageChannel) sendAppleScriptFile(ctx context.Context, to, path string) error {
	script := buildAppleScriptFile(to, path, c.service())
	execCmd := c.execCmd
	if execCmd == nil {
		execCmd = execCmdDefault
	}
	cmd := execCmd(ctx, "osascript", "-e", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("%w: osascript: %v: %s", channels.ErrSendFailed, err, truncateOutput(string(out)))
	}
	logger.DebugCF("imessage", "iMessage attachment sent", map[string]any{
		"to":   to,
		"path": path,
	})
	return nil
}

// attachmentRefs registers existing chat.db attachments in the media store.
// Messages.app owns the originals, so the store only remembers the path.
func (c *IMessageChannel) attachmentRefs(ctx context.Context, messageRowID int64) []string {
	if c.mediaStore == nil || c.receiver == nil {
		return nil
	}
	queryCtx := ctx
	if queryCtx == nil {
		queryCtx = context.Background()
	}
	rows, err := c.receiver.db.QueryContext(queryCtx, `
		SELECT COALESCE(a.filename,''), COALESCE(a.mime_type,''), COALESCE(a.transfer_name,'')
		FROM message_attachment_join AS j
		JOIN attachment AS a ON a.ROWID = j.attachment_id
		WHERE j.message_id = ?`, messageRowID)
	if err != nil {
		logger.DebugCF("imessage", "Failed to query chat.db attachments", map[string]any{
			"message_row": messageRowID,
			"error":       err.Error(),
		})
		return nil
	}
	defer rows.Close()

	scope := fmt.Sprintf("imessage:imsg-%d", messageRowID)
	var refs []string
	for rows.Next() {
		var filename, mimeType, transferName string
		if err := rows.Scan(&filename, &mimeType, &transferName); err != nil {
			continue
		}
		filename = expandHomePath(strings.TrimSpace(filename))
		if filename == "" {
			continue
		}
		ref, storeErr := c.mediaStore.Store(filename, c.attachmentMeta(transferName, filename, mimeType), scope)
		if storeErr != nil {
			logger.DebugCF("imessage", "Failed to register chat.db attachment", map[string]any{
				"path":  filename,
				"error": storeErr.Error(),
			})
			continue
		}
		refs = append(refs, ref)
	}
	if err := rows.Err(); err != nil {
		logger.DebugCF("imessage", "Failed to iterate chat.db attachments", map[string]any{
			"message_row": messageRowID,
			"error":       err.Error(),
		})
	}
	return refs
}

func (c *IMessageChannel) attachmentMeta(transferName, filename, mimeType string) media.MediaMeta {
	name := strings.TrimSpace(transferName)
	if name == "" {
		parts := strings.Split(strings.ReplaceAll(filename, `\`, "/"), "/")
		if len(parts) > 0 {
			name = parts[len(parts)-1]
		}
	}
	return media.MediaMeta{Filename: name, ContentType: strings.TrimSpace(mimeType)}
}

func expandHomePath(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		return home + path[1:]
	}
	return path
}
