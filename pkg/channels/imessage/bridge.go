package imessage

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const bridgeScannerBuffer = 1 << 20 // 1 MiB per JSON line

type bridgeSendRequest struct {
	Action  string `json:"action"`
	To      string `json:"to"`
	Text    string `json:"text,omitempty"`
	File    string `json:"file,omitempty"`
	Service string `json:"service"`
}

type bridgeLine struct {
	Event   string `json:"event,omitempty"`
	OK      *bool  `json:"ok,omitempty"`
	Error   string `json:"error,omitempty"`
	ID      string `json:"id,omitempty"`
	From    string `json:"from,omitempty"`
	Text    string `json:"text,omitempty"`
	Date    string `json:"date,omitempty"`
	Service string `json:"service,omitempty"`
}

type bridgeResponse struct {
	OK    bool
	Error string
}

func execCmdDefault(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}

// startBridgeLocked launches the configured bridge. The caller holds c.mu.
func (c *IMessageChannel) startBridgeLocked() error {
	parts, err := splitCommandLine(c.settings.BridgeCommand)
	if err != nil {
		return err
	}
	if len(parts) == 0 {
		return fmt.Errorf("bridge_command is empty")
	}

	execCmd := c.execCmd
	if execCmd == nil {
		execCmd = execCmdDefault
	}
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := execCmd(ctx, parts[0], parts[1:]...)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("stdout pipe: %w", err)
	}
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return fmt.Errorf("start %q: %w", parts[0], err)
	}

	c.bridgeCmd = cmd
	c.bridgeInMu.Lock()
	c.bridgeIn = stdin
	c.bridgeInMu.Unlock()
	c.bridgeResponses = make(chan bridgeResponse, 1)
	c.bridgeExit = make(chan struct{})
	c.wg.Add(1)
	go c.runBridge(cmd, stdout)
	return nil
}

func (c *IMessageChannel) runBridge(cmd *exec.Cmd, stdout io.ReadCloser) {
	defer c.wg.Done()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64<<10), bridgeScannerBuffer)
	for scanner.Scan() {
		c.handleBridgeLine(scanner.Text())
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		logger.WarnCF("imessage", "Bridge stdout scan ended with error", map[string]any{
			"error": err.Error(),
		})
	}
	if err := cmd.Wait(); err != nil {
		logger.InfoCF("imessage", "Bridge process exited", map[string]any{"error": err.Error()})
	} else {
		logger.InfoC("imessage", "Bridge process exited")
	}
	c.SetRunning(false)
	if c.bridgeExit != nil {
		close(c.bridgeExit)
	}
}

// handleBridgeLine parses one JSON Lines message. Only the bridge reader
// goroutine calls this.
func (c *IMessageChannel) handleBridgeLine(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}

	var parsed bridgeLine
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		logger.WarnCF("imessage", "Ignoring malformed bridge line", map[string]any{
			"error": err.Error(),
		})
		return
	}

	if parsed.Event == "message" {
		c.handleBridgeMessage(parsed)
		return
	}
	if parsed.OK != nil {
		response := bridgeResponse{OK: *parsed.OK, Error: parsed.Error}
		responses := c.bridgeResponses
		if responses == nil {
			return
		}
		select {
		case responses <- response:
		default:
			// A timed-out sender left a stale slot; drop the newest response
			// rather than blocking the reader.
		}
		return
	}

	logger.WarnC("imessage", "Ignoring bridge line with no event/ok field")
}

func (c *IMessageChannel) handleBridgeMessage(parsed bridgeLine) {
	if !c.matchesService(parsed.Service) {
		return
	}
	from := strings.TrimSpace(parsed.From)
	if from == "" || parsed.Text == "" {
		return
	}

	c.bridgeSeq++
	messageID := strings.TrimSpace(parsed.ID)
	if messageID == "" {
		messageID = fmt.Sprintf("imsg-bridge-%d", c.bridgeSeq)
	}

	var date time.Time
	if strings.TrimSpace(parsed.Date) != "" {
		parsedDate, err := time.Parse(time.RFC3339, parsed.Date)
		if err != nil {
			logger.WarnCF("imessage", "Ignoring invalid bridge message date", map[string]any{
				"error": err.Error(),
			})
		} else {
			date = parsedDate
		}
	}

	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	sender := bus.SenderInfo{
		Platform:    config.ChannelIMessage,
		PlatformID:  from,
		CanonicalID: identity.BuildCanonicalID(config.ChannelIMessage, from),
	}
	if !c.AuthorizeDM(ctx, sender, func(replyCtx context.Context, text string) error {
		return c.sendBridge(replyCtx, from, text)
	}) {
		return
	}
	if err := c.publishInbound(ctx, from, messageID, parsed.Text, date, parsed.Service); err != nil {
		logger.WarnCF("imessage", "Failed to publish bridge inbound message", map[string]any{
			"message_id": messageID,
			"error":      err.Error(),
		})
	}
}

func (c *IMessageChannel) sendBridge(ctx context.Context, to, text string) error {
	return c.sendBridgePayload(ctx, bridgeSendRequest{
		Action:  "send",
		To:      to,
		Text:    text,
		Service: c.service(),
	})
}

func (c *IMessageChannel) sendBridgeFile(ctx context.Context, to, file string) error {
	return c.sendBridgePayload(ctx, bridgeSendRequest{
		Action:  "send_file",
		To:      to,
		File:    file,
		Service: c.service(),
	})
}

func (c *IMessageChannel) sendBridgePayload(ctx context.Context, request bridgeSendRequest) error {
	if ctx == nil {
		ctx = context.Background()
	}

	// One request/response at a time keeps the line protocol unambiguous.
	c.bridgeSendMu.Lock()
	defer c.bridgeSendMu.Unlock()

	c.bridgeInMu.Lock()
	stdin := c.bridgeIn
	c.bridgeInMu.Unlock()

	c.mu.Lock()
	responses := c.bridgeResponses
	exit := c.bridgeExit
	c.mu.Unlock()

	if stdin == nil || responses == nil || exit == nil {
		return channels.ErrNotRunning
	}

	// Drop a response that arrived after a previous timeout.
	select {
	case <-responses:
	default:
	}

	payload, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("imessage: marshal bridge request: %w", err)
	}
	payload = append(payload, '\n')

	c.bridgeInMu.Lock()
	_, writeErr := stdin.Write(payload)
	c.bridgeInMu.Unlock()
	if writeErr != nil {
		return fmt.Errorf("%w: bridge write: %v", channels.ErrTemporary, writeErr)
	}

	timer := time.NewTimer(bridgeSendTimeout)
	defer timer.Stop()

	select {
	case response := <-responses:
		if response.OK {
			return nil
		}
		if response.Error != "" {
			return fmt.Errorf("%w: bridge: %s", channels.ErrSendFailed, response.Error)
		}
		return channels.ErrSendFailed
	case <-ctx.Done():
		return ctx.Err()
	case <-exit:
		return channels.ErrNotRunning
	case <-timer.C:
		return fmt.Errorf("%w: bridge send timed out", channels.ErrTemporary)
	}
}

func (c *IMessageChannel) closeBridgeInput() {
	c.bridgeInMu.Lock()
	if c.bridgeIn != nil {
		_ = c.bridgeIn.Close()
		c.bridgeIn = nil
	}
	c.bridgeInMu.Unlock()
}

// splitCommandLine splits a command string with single/double quotes and
// backslash escapes. It is intentionally small; the bridge command is a local
// trusted operator setting.
func splitCommandLine(input string) ([]string, error) {
	var (
		args    []string
		current strings.Builder
		quote   rune
		escaped bool
	)
	flush := func() {
		if current.Len() == 0 {
			return
		}
		args = append(args, current.String())
		current.Reset()
	}

	for _, r := range input {
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '\'' || r == '"'):
			quote = r
		case quote == 0 && (r == ' ' || r == '\t' || r == '\n' || r == '\r'):
			flush()
		default:
			current.WriteRune(r)
		}
	}
	if escaped {
		current.WriteRune('\\')
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in bridge_command")
	}
	flush()
	return args, nil
}
