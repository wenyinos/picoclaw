package imessage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	// appleEpochUnix is 2001-01-01T00:00:00Z, the reference date used by
	// chat.db's message.date column (nanoseconds).
	appleEpochUnix = int64(978307200)
	// pollBatchSize bounds one SQLite query.
	pollBatchSize = 200
)

// sendAppleScript sends one text segment through Messages.app.
func (c *IMessageChannel) sendAppleScript(ctx context.Context, to, text string) error {
	script := buildAppleScript(to, text, c.service())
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
	return nil
}

// escapeAppleScriptString escapes backslashes and double quotes so the value
// can be embedded in an AppleScript string literal.
func escapeAppleScriptString(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return value
}

// buildAppleScript renders the Messages.app send statement.
func buildAppleScript(to, text, service string) string {
	return fmt.Sprintf(
		`tell application "Messages" to send "%s" to buddy "%s" of service "%s"`,
		escapeAppleScriptString(text),
		escapeAppleScriptString(to),
		escapeAppleScriptString(service),
	)
}

func truncateOutput(output string) string {
	output = strings.TrimSpace(output)
	if len(output) > 400 {
		return output[:400]
	}
	return output
}

// chatDBPoller owns the read-only chat.db handle.
type chatDBPoller struct {
	db   *sql.DB
	path string
}

func openChatDB(path string) (*chatDBPoller, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("imessage: chat.db path is empty")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("imessage: %s is a directory", path)
	}

	// mode=ro keeps Messages.app's database authoritative; busy_timeout avoids
	// failing immediately while Messages is writing.
	dsn := (&url.URL{
		Scheme:   "file",
		Path:     path,
		RawQuery: "mode=ro&_pragma=busy_timeout(5000)",
	}).String()

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &chatDBPoller{db: db, path: path}, nil
}

func (p *chatDBPoller) Close() error {
	if p == nil || p.db == nil {
		return nil
	}
	return p.db.Close()
}

func (p *chatDBPoller) maxRowID(ctx context.Context) (int64, error) {
	var maxID sql.NullInt64
	err := p.db.QueryRowContext(ctx, `SELECT MAX(ROWID) FROM message`).Scan(&maxID)
	if err != nil {
		return 0, err
	}
	if !maxID.Valid {
		return 0, nil
	}
	return maxID.Int64, nil
}

// pollOnce reads at most one batch of new messages. Only messages not sent by
// the local account are published.
func (c *IMessageChannel) pollOnce() {
	receiver := c.receiver
	if receiver == nil {
		return
	}
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}

	if !c.stateReady {
		state, found, err := loadState(c.statePath)
		if err != nil {
			logger.WarnCF(
				"imessage",
				"Failed to read state file; starting from current chat.db position",
				map[string]any{
					"error": err.Error(),
				},
			)
		}
		if found && err == nil {
			c.lastRowID = state.LastRowID
			c.stateReady = true
		} else {
			baseline, baseErr := receiver.maxRowID(ctx)
			if baseErr != nil {
				logger.WarnCF("imessage", "Failed to read chat.db baseline", map[string]any{
					"error": baseErr.Error(),
				})
				return
			}
			c.lastRowID = baseline
			if saveErr := saveState(c.statePath, baseline); saveErr != nil {
				logger.WarnCF("imessage", "Failed to write state file", map[string]any{
					"error": saveErr.Error(),
				})
			}
			c.stateReady = true
		}
	}

	queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rows, err := receiver.db.QueryContext(queryCtx, `
		SELECT
			m.ROWID,
			m.text,
			m.attributedBody,
			m.is_from_me,
			m.date,
			m.service,
			h.id
		FROM message AS m
		LEFT JOIN handle AS h ON h.ROWID = m.handle_id
		WHERE m.ROWID > ? AND m.is_from_me = 0
		ORDER BY m.ROWID ASC
		LIMIT ?`, c.lastRowID, pollBatchSize)
	if err != nil {
		logger.WarnCF("imessage", "Failed to query chat.db", map[string]any{"error": err.Error()})
		return
	}
	defer rows.Close()

	newLast := c.lastRowID
	for rows.Next() {
		var (
			rowID          int64
			text           sql.NullString
			attributedBody []byte
			isFromMe       int
			date           sql.NullInt64
			service        sql.NullString
			handle         sql.NullString
		)
		if err := rows.Scan(&rowID, &text, &attributedBody, &isFromMe, &date, &service, &handle); err != nil {
			logger.WarnCF("imessage", "Failed to scan chat.db row", map[string]any{"error": err.Error()})
			break
		}
		if isFromMe != 0 {
			if rowID > newLast {
				newLast = rowID
			}
			continue
		}

		if !handle.Valid || strings.TrimSpace(handle.String) == "" {
			if rowID > newLast {
				newLast = rowID
			}
			continue
		}
		if !c.matchesService(service.String) {
			if rowID > newLast {
				newLast = rowID
			}
			continue
		}
		sender := bus.SenderInfo{
			Platform:    config.ChannelIMessage,
			PlatformID:  strings.TrimSpace(handle.String),
			CanonicalID: identity.BuildCanonicalID(config.ChannelIMessage, strings.TrimSpace(handle.String)),
		}
		if !c.AuthorizeDM(ctx, sender, func(replyCtx context.Context, replyText string) error {
			return c.sendAppleScript(replyCtx, strings.TrimSpace(handle.String), replyText)
		}) {
			if rowID > newLast {
				newLast = rowID
			}
			continue
		}

		content := text.String
		if strings.TrimSpace(content) == "" {
			content = strings.TrimSpace(extractAttributedBodyText(attributedBody))
		}
		mediaRefs := c.attachmentRefs(ctx, rowID)
		if strings.TrimSpace(content) == "" {
			if len(mediaRefs) == 0 {
				if rowID > newLast {
					newLast = rowID
				}
				continue
			}
			content = "[file]"
		}

		inboundDate := time.Time{}
		if date.Valid {
			inboundDate = appleTimestamp(date.Int64)
		}
		if err := c.publishInbound(
			ctx,
			handle.String,
			fmt.Sprintf("imsg-%d", rowID),
			content,
			inboundDate,
			service.String,
			mediaRefs...,
		); err != nil {
			// Keep this row and everything after it for the next poll.
			logger.WarnCF("imessage", "Failed to publish inbound message", map[string]any{
				"message_id": fmt.Sprintf("imsg-%d", rowID),
				"error":      err.Error(),
			})
			break
		}
		if rowID > newLast {
			newLast = rowID
		}
	}
	if err := rows.Err(); err != nil {
		logger.WarnCF("imessage", "Failed while iterating chat.db rows", map[string]any{"error": err.Error()})
	}

	if newLast != c.lastRowID {
		c.lastRowID = newLast
		if err := saveState(c.statePath, newLast); err != nil {
			logger.WarnCF("imessage", "Failed to persist chat.db position", map[string]any{
				"error": err.Error(),
			})
		}
	}
}

// appleTimestamp converts chat.db nanoseconds since 2001-01-01 to time.Time.
func appleTimestamp(nanoseconds int64) time.Time {
	if nanoseconds <= 0 {
		return time.Time{}
	}
	seconds := nanoseconds / int64(time.Second)
	remainder := nanoseconds % int64(time.Second)
	return time.Unix(appleEpochUnix+seconds, remainder)
}

// extractAttributedBodyText is a deliberately rough fallback for rows where
// message.text is NULL. attributedBody is an NSKeyedArchiver blob; instead of
// parsing it, keep the longest printable UTF-8 run that is not archive
// metadata.
func extractAttributedBodyText(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}

	var (
		best    string
		current []byte
	)
	flush := func() {
		if len(current) == 0 {
			return
		}
		candidate := strings.TrimSpace(string(current))
		current = current[:0]
		// NSKeyedArchiver stores a length byte before the string. When that
		// byte is printable it becomes a leading '+' or '|' marker.
		candidate = strings.TrimLeft(candidate, "+|")
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || !utf8.ValidString(candidate) || isArchiveMetadata(candidate) {
			return
		}
		if utf8.RuneCountInString(candidate) > utf8.RuneCountInString(best) {
			best = candidate
		}
	}

	for _, b := range raw {
		if b == '\n' || b == '\r' || b == '\t' || (b >= 0x20 && b != 0x7f) {
			current = append(current, b)
			continue
		}
		flush()
	}
	flush()
	return best
}

func isArchiveMetadata(candidate string) bool {
	metadata := []string{
		"NSMutableAttributedString",
		"NSAttributedString",
		"NSString",
		"NSDictionary",
		"NSMutableDictionary",
		"AttributeName",
		"AttributeValue",
		"streamtyped",
		"bplist",
		"com.apple",
	}
	for _, marker := range metadata {
		if strings.Contains(candidate, marker) {
			return true
		}
	}
	return false
}

type imessageState struct {
	LastRowID int64 `json:"last_rowid"`
}

func loadState(path string) (imessageState, bool, error) {
	if strings.TrimSpace(path) == "" {
		return imessageState{}, false, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return imessageState{}, false, nil
	}
	if err != nil {
		return imessageState{}, false, err
	}
	var state imessageState
	if err := json.Unmarshal(data, &state); err != nil {
		return imessageState{}, false, err
	}
	return state, true, nil
}

// saveState writes the position atomically with 0600 permissions.
func saveState(path string, lastRowID int64) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".imessage-state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	encoder := json.NewEncoder(tmp)
	if err := encoder.Encode(imessageState{LastRowID: lastRowID}); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// publishInbound normalizes and publishes one iMessage message. Both the
// AppleScript/chat.db and bridge backends use this path.
func (c *IMessageChannel) publishInbound(
	ctx context.Context,
	chatID, messageID, text string,
	date time.Time,
	service string,
	mediaRefs ...string,
) error {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var raw map[string]string
	if strings.TrimSpace(service) != "" || !date.IsZero() {
		raw = make(map[string]string, 2)
		if service != "" {
			raw["service"] = service
		}
		if !date.IsZero() {
			raw["date"] = date.UTC().Format(time.RFC3339Nano)
		}
	}

	inbound := bus.InboundContext{
		Channel:   config.ChannelIMessage,
		ChatID:    chatID,
		ChatType:  "direct",
		SenderID:  chatID,
		MessageID: messageID,
		Raw:       raw,
	}
	sender := bus.SenderInfo{
		Platform:    config.ChannelIMessage,
		PlatformID:  chatID,
		CanonicalID: identity.BuildCanonicalID(config.ChannelIMessage, chatID),
	}
	return c.HandleInboundContext(ctx, chatID, text, mediaRefs, inbound, sender)
}
