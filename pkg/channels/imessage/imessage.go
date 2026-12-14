// Package imessage implements the iMessage channel.
//
// The channel is compiled and registered on every platform. On macOS it talks
// to Messages.app through AppleScript and reads incoming messages from
// ~/Library/Messages/chat.db. On platforms without Messages.app it can drive an
// external bridge process; when neither backend is available the channel stays
// constructed but reports unavailable, so a bad iMessage configuration never
// prevents the gateway (or any other channel) from starting.
//
// # External bridge protocol
//
// The bridge is a long-running child process. PicoClaw writes newline-delimited
// JSON to its stdin and reads newline-delimited JSON from its stdout (JSON
// Lines). Diagnostics belong on stderr; they are not interpreted.
//
// Send request, one JSON object per line:
//
//	{"action":"send","to":"+15551234567","text":"hello","service":"iMessage"}
//	{"action":"send_file","to":"+15551234567","file":"/tmp/photo.jpg","service":"iMessage"}
//
// Send response:
//
//	{"ok":true}
//	{"ok":false,"error":"buddy not found"}
//
// Inbound events may be emitted at any time on stdout:
//
//	{"event":"message","id":"42","from":"+15551234567","text":"hi","date":"2024-01-02T03:04:05Z","service":"iMessage"}
//
// The date field is optional RFC3339. The id field is optional; when absent a
// synthetic per-process id is used.
package imessage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

const (
	// maxMessageRunes matches the 4000-character segment limit requested for
	// outbound text. Messages longer than this are split by channels.SplitMessage.
	maxMessageRunes = 4000
	// defaultPollInterval is used when poll_interval_secs is unset or invalid.
	defaultPollInterval = 5 * time.Second
	// defaultService is the Messages.app service name.
	defaultService = "iMessage"
	// stateFileName stores the last processed chat.db ROWID in the workspace.
	stateFileName = "imessage-state.json"
	// bridgeSendTimeout bounds one request/response round trip.
	bridgeSendTimeout = 15 * time.Second
	// bridgeWaitTimeout bounds Stop waiting for a graceful process exit.
	bridgeWaitTimeout = 5 * time.Second
)

// ErrUnavailable is returned by Send when no usable backend exists. The exact
// string is part of the channel contract.
var ErrUnavailable = errors.New(
	"iMessage is unavailable on this platform; configure bridge_command or run on macOS",
)

type channelMode int

const (
	modeNone channelMode = iota
	modeAppleScript
	modeBridge
)

// platformProbe isolates runtime.GOOS and exec.LookPath so tests can simulate
// any platform without build tags.
type platformProbe struct {
	GOOS     string
	LookPath func(file string) (string, error)
}

func defaultPlatformProbe() platformProbe {
	return platformProbe{GOOS: runtime.GOOS, LookPath: exec.LookPath}
}

type execCommandFunc func(ctx context.Context, name string, args ...string) *exec.Cmd

// IMessageChannel implements channels.Channel for iMessage.
type IMessageChannel struct {
	*channels.BaseChannel

	settings   *config.IMessageSettings
	workspace  string
	probe      platformProbe
	execCmd    execCommandFunc
	mediaStore media.MediaStore

	mu             sync.Mutex
	started        bool
	stopping       bool
	mode           channelMode
	unavailable    bool
	unavailableErr error
	ctx            context.Context
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	statePath      string
	receiver       *chatDBPoller
	stateReady     bool
	lastRowID      int64

	// Bridge state. bridgeIn/bridgeResponses/bridgeExit are replaced on every
	// Start and cleared on Stop.
	bridgeCmd       *exec.Cmd
	bridgeIn        io.WriteCloser
	bridgeInMu      sync.Mutex
	bridgeSendMu    sync.Mutex
	bridgeResponses chan bridgeResponse
	bridgeExit      chan struct{}
	bridgeSeq       uint64
}

var (
	_ channels.Channel            = (*IMessageChannel)(nil)
	_ channels.CapabilityProvider = (*IMessageChannel)(nil)
)

func init() {
	// RegisterFactory (rather than RegisterSafeFactory) is used so the factory
	// can pass cfg.WorkspacePath() to the state-file writer. The typed decode is
	// identical to RegisterSafeFactory's contract.
	channels.RegisterFactory(
		config.ChannelIMessage,
		func(channelName, _ string, cfg *config.Config, b *bus.MessageBus) (channels.Channel, error) {
			bc := cfg.Channels[channelName]
			if bc == nil {
				return nil, fmt.Errorf("imessage: channel %q: config not found", channelName)
			}
			decoded, err := bc.GetDecoded()
			if err != nil {
				return nil, fmt.Errorf("imessage: channel %q: failed to decode settings: %w", channelName, err)
			}
			settings, ok := decoded.(*config.IMessageSettings)
			if !ok {
				return nil, fmt.Errorf("imessage: channel %q: expected *config.IMessageSettings, got %T", channelName, decoded)
			}
			return newIMessageChannel(bc, settings, b, cfg.WorkspacePath())
		},
	)
}

// NewIMessageChannel constructs the channel with an empty workspace. It exists
// for callers that do not have the full config; the registered factory uses the
// workspace-aware internal constructor.
func NewIMessageChannel(
	bc *config.Channel,
	settings *config.IMessageSettings,
	messageBus *bus.MessageBus,
) (*IMessageChannel, error) {
	return newIMessageChannel(bc, settings, messageBus, "")
}

func newIMessageChannel(
	bc *config.Channel,
	settings *config.IMessageSettings,
	messageBus *bus.MessageBus,
	workspace string,
) (*IMessageChannel, error) {
	if settings == nil {
		settings = &config.IMessageSettings{}
	}
	if strings.TrimSpace(workspace) == "" {
		workspace = filepath.Join(config.GetHome(), "workspace")
	}

	baseOpts := []channels.BaseChannelOption{
		channels.WithMaxMessageLength(maxMessageRunes),
	}
	if bc != nil {
		baseOpts = append(baseOpts,
			channels.WithGroupTrigger(bc.GroupTrigger),
			channels.WithReasoningChannelID(bc.ReasoningChannelID),
		)
	}

	allowFrom := []string(nil)
	if bc != nil {
		allowFrom = bc.AllowFrom
	}
	base := channels.NewBaseChannel(
		config.ChannelIMessage,
		settings,
		messageBus,
		allowFrom,
		baseOpts...,
	)

	ch := &IMessageChannel{
		BaseChannel: base,
		settings:    settings,
		workspace:   workspace,
		probe:       defaultPlatformProbe(),
		execCmd:     exec.CommandContext,
	}
	base.SetOwner(ch)
	return ch, nil
}

// Start probes the available backend. It never returns a platform-availability
// error: an unavailable channel is simply not running, while the gateway keeps
// starting other channels.
func (c *IMessageChannel) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.started || c.stopping {
		return nil
	}
	c.ctx, c.cancel = context.WithCancel(ctx)
	c.started = true
	c.unavailable = false
	c.unavailableErr = nil
	c.mode = modeNone

	if c.probe.GOOS == "darwin" {
		lookPath := c.probe.LookPath
		if lookPath == nil {
			lookPath = exec.LookPath
		}
		if _, err := lookPath("osascript"); err == nil {
			c.mode = modeAppleScript
			c.SetRunning(true)
			c.startReceiverLocked()
			logger.InfoC("imessage", "iMessage channel started (Messages.app via AppleScript)")
			return nil
		}
		logger.WarnCF("imessage", "osascript not found; falling back to bridge if configured", map[string]any{
			"goos": c.probe.GOOS,
		})
	}

	if strings.TrimSpace(c.settings.BridgeCommand) != "" {
		if err := c.startBridgeLocked(); err != nil {
			c.markUnavailableLocked(fmt.Errorf("%w: bridge start failed: %v", ErrUnavailable, err))
			logger.WarnCF("imessage", "iMessage bridge failed to start; channel unavailable", map[string]any{
				"error": err.Error(),
			})
			return nil
		}
		c.mode = modeBridge
		c.SetRunning(true)
		logger.InfoC("imessage", "iMessage channel started (external bridge)")
		return nil
	}

	c.markUnavailableLocked(ErrUnavailable)
	logger.WarnCF("imessage", "iMessage channel unavailable", map[string]any{
		"goos":   c.probe.GOOS,
		"reason": ErrUnavailable.Error(),
	})
	return nil
}

// Stop shuts down polling and the bridge process. It is safe to call more than
// once.
func (c *IMessageChannel) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	c.mu.Lock()
	if !c.started || c.stopping {
		c.mu.Unlock()
		return nil
	}
	// Keep started=true until cleanup finishes so a concurrent Start cannot
	// replace the bridge fields while the old reader is still exiting.
	c.stopping = true
	cancel := c.cancel
	bridgeCmd := c.bridgeCmd
	receiver := c.receiver
	c.cancel = nil
	c.receiver = nil
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	c.closeBridgeInput()
	if receiver != nil {
		if err := receiver.Close(); err != nil {
			logger.WarnCF("imessage", "Failed to close chat.db", map[string]any{"error": err.Error()})
		}
	}

	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(bridgeWaitTimeout):
		if bridgeCmd != nil && bridgeCmd.Process != nil {
			_ = bridgeCmd.Process.Kill()
		}
		<-done
	}

	c.SetRunning(false)
	c.mu.Lock()
	c.started = false
	c.stopping = false
	c.ctx = nil
	c.mode = modeNone
	c.unavailable = false
	c.unavailableErr = nil
	c.stateReady = false
	c.lastRowID = 0
	c.bridgeCmd = nil
	c.bridgeResponses = nil
	c.bridgeExit = nil
	c.mu.Unlock()

	logger.InfoC("imessage", "iMessage channel stopped")
	return nil
}

// Send delivers plain text. Media and files are not supported yet.
func (c *IMessageChannel) Send(ctx context.Context, msg bus.OutboundMessage) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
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
	if strings.TrimSpace(msg.Content) == "" {
		return nil, nil
	}

	segments := channels.SplitMessage(msg.Content, maxMessageRunes)
	for _, segment := range segments {
		var err error
		switch mode {
		case modeAppleScript:
			err = c.sendAppleScript(ctx, msg.ChatID, segment)
		case modeBridge:
			err = c.sendBridge(ctx, msg.ChatID, segment)
		default:
			return nil, ErrUnavailable
		}
		if err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// SetMediaStore injects the shared media store for attachments.
func (c *IMessageChannel) SetMediaStore(store media.MediaStore) {
	c.mediaStore = store
}

// Capabilities declares the iMessage feature set: direct text, images/files.
func (c *IMessageChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityMedia: true,
		channels.CapabilityFile:  true,
		channels.CapabilityImage: true,
		channels.CapabilityVoice: true,
	}
}

func (c *IMessageChannel) markUnavailableLocked(err error) {
	c.unavailable = true
	c.unavailableErr = err
	c.mode = modeNone
	c.SetRunning(false)
}

func (c *IMessageChannel) service() string {
	if c.settings == nil {
		return defaultService
	}
	if service := strings.TrimSpace(c.settings.Service); service != "" {
		return service
	}
	return defaultService
}

func (c *IMessageChannel) matchesService(service string) bool {
	service = strings.TrimSpace(service)
	if service == "" {
		return true
	}
	return strings.EqualFold(service, c.service())
}

func (c *IMessageChannel) pollInterval() time.Duration {
	if c.settings == nil || c.settings.PollIntervalSecs <= 0 {
		return defaultPollInterval
	}
	return time.Duration(c.settings.PollIntervalSecs) * time.Second
}

func (c *IMessageChannel) startReceiverLocked() {
	c.statePath = filepath.Join(c.workspace, stateFileName)
	receiver, err := openChatDB(c.databasePath())
	if err != nil {
		logger.WarnCF("imessage", "chat.db is not readable; channel continues in send-only mode", map[string]any{
			"error": err.Error(),
		})
		return
	}
	c.receiver = receiver
	c.wg.Add(1)
	go c.pollLoop()
}

func (c *IMessageChannel) databasePath() string {
	path := strings.TrimSpace(c.settings.DatabasePath)
	if path == "" {
		home, err := os.UserHomeDir()
		if err == nil {
			path = filepath.Join(home, "Library", "Messages", "chat.db")
		}
	}
	if path != "" && !filepath.IsAbs(path) {
		path = filepath.Join(c.workspace, path)
	}
	return path
}

func (c *IMessageChannel) pollLoop() {
	defer c.wg.Done()

	interval := c.pollInterval()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	c.pollOnce()

	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			c.pollOnce()
		}
	}
}
