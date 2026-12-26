// PicoClaw - Ultra-lightweight personal AI agent
// Inspired by and based on nanobot: https://github.com/HKUDS/nanobot
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

package heartbeat

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/constants"
	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/state"
	"github.com/sipeed/picoclaw/pkg/tools"
)

const (
	minIntervalMinutes     = 5
	defaultIntervalMinutes = 30
	userTasksMarker        = "Add your heartbeat tasks below this line:"
)

// HeartbeatHandler is the function type for handling heartbeat.
// It returns a ToolResult that can indicate async operations.
// channel and chatID are derived from the last active user channel.
type HeartbeatHandler func(prompt, channel, chatID string) *tools.ToolResult

// Destination is the atomic private-chat snapshot a heartbeat may target.
type Destination struct {
	Channel  string
	ChatID   string
	ChatType string
}

// HeartbeatMetaHandler receives the explicit destination snapshot and chat
// type instead of a synthetic "direct" chat identity.
type HeartbeatMetaHandler func(prompt string, dest Destination) *tools.ToolResult

// ResponseSender delivers a heartbeat response synchronously and reports the
// confirmed delivery outcome.
type ResponseSender func(ctx context.Context, dest Destination, content string) ProactiveOutcome

// ProactiveOutcome describes how a proactive prompt section was resolved.
type ProactiveOutcome int

const (
	// ProactiveSilent means the model decided nothing needed to be said.
	ProactiveSilent ProactiveOutcome = iota
	// ProactiveSent means the response was handed to the message bus.
	ProactiveSent
	// ProactiveUnknown means an async task was started; delivery is not proven.
	ProactiveUnknown
	// ProactiveFailed means the handler failed or delivery was impossible.
	ProactiveFailed
)

// ProactiveProvider builds the proactive prompt section for one heartbeat and
// returns a settle callback that records the delivery outcome. An empty section
// means no candidate is due. Providers must not block longer than the supplied
// context allows.
type ProactiveProvider func(ctx context.Context) (section string, settle func(ProactiveOutcome))

// ProactiveDestProvider builds the proactive prompt section for a specific
// validated private destination.
type ProactiveDestProvider func(ctx context.Context, dest Destination) (section string, settle func(ProactiveOutcome))

// ProactiveTargetProvider returns candidate destinations for multi-target
// proactive outreach. Non-private entries are ignored by HeartbeatService.
type ProactiveTargetProvider func(ctx context.Context) []Destination

// HeartbeatService manages periodic heartbeat checks
type HeartbeatService struct {
	workspace        string
	bus              *bus.MessageBus
	state            *state.Manager
	handler          HeartbeatHandler
	metaHandler      HeartbeatMetaHandler
	responseSender   ResponseSender
	proactive        ProactiveProvider
	proactiveDest    ProactiveDestProvider
	proactiveTargets ProactiveTargetProvider
	quietHours       *config.QuietHoursConfig
	nowFunc          func() time.Time
	interval         time.Duration
	enabled          bool
	mu               sync.RWMutex
	stopChan         chan struct{}
	wg               sync.WaitGroup
	executing        atomic.Bool
}

// NewHeartbeatService creates a new heartbeat service
func NewHeartbeatService(workspace string, intervalMinutes int, enabled bool) *HeartbeatService {
	// Apply minimum interval
	if intervalMinutes < minIntervalMinutes && intervalMinutes != 0 {
		intervalMinutes = minIntervalMinutes
	}

	if intervalMinutes == 0 {
		intervalMinutes = defaultIntervalMinutes
	}

	return &HeartbeatService{
		workspace: workspace,
		interval:  time.Duration(intervalMinutes) * time.Minute,
		enabled:   enabled,
		state:     state.NewManager(workspace),
		nowFunc:   time.Now,
	}
}

// SetBus sets the message bus for delivering heartbeat results.
func (hs *HeartbeatService) SetBus(msgBus *bus.MessageBus) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.bus = msgBus
}

// SetHandler sets the heartbeat handler.
func (hs *HeartbeatService) SetHandler(handler HeartbeatHandler) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.handler = handler
}

// SetMetaHandler installs a handler that receives the destination's real chat
// type and snapshot.
func (hs *HeartbeatService) SetMetaHandler(handler HeartbeatMetaHandler) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.metaHandler = handler
}

// SetResponseSender installs a synchronous delivery adapter that reports the
// confirmed delivery outcome instead of only a bus handoff.
func (hs *HeartbeatService) SetResponseSender(sender ResponseSender) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.responseSender = sender
}

// SetProactiveProvider sets the optional proactive candidate provider.
func (hs *HeartbeatService) SetProactiveProvider(provider ProactiveProvider) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.proactive = provider
}

// SetProactiveDestProvider sets the destination-aware proactive provider for
// multi-target private outreach.
func (hs *HeartbeatService) SetProactiveDestProvider(provider ProactiveDestProvider) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.proactiveDest = provider
}

// SetProactiveTargetProvider sets the optional registry of candidate private
// destinations evaluated when the last active destination has no due proactive
// prompt.
func (hs *HeartbeatService) SetProactiveTargetProvider(provider ProactiveTargetProvider) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.proactiveTargets = provider
}

// SetQuietHours installs the quiet-hours window checked before every heartbeat.
func (hs *HeartbeatService) SetQuietHours(qh *config.QuietHoursConfig) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.quietHours = qh
}

func (hs *HeartbeatService) inQuietHours() bool {
	hs.mu.RLock()
	qh := hs.quietHours
	nowFn := hs.nowFunc
	hs.mu.RUnlock()
	if qh == nil {
		return false
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return qh.InQuietHours(nowFn())
}

// Start begins the heartbeat service
func (hs *HeartbeatService) Start() error {
	hs.mu.Lock()
	defer hs.mu.Unlock()

	if hs.stopChan != nil {
		logger.InfoC("heartbeat", "Heartbeat service already running")
		return nil
	}

	if !hs.enabled {
		logger.InfoC("heartbeat", "Heartbeat service disabled")
		return nil
	}

	hs.stopChan = make(chan struct{})
	hs.wg.Add(1)
	go hs.runLoop(hs.stopChan)

	logger.InfoCF("heartbeat", "Heartbeat service started", map[string]any{
		"interval_minutes": hs.interval.Minutes(),
	})

	return nil
}

// Stop gracefully stops the heartbeat service
func (hs *HeartbeatService) Stop() {
	hs.mu.Lock()
	if hs.stopChan == nil {
		hs.mu.Unlock()
		return
	}

	logger.InfoC("heartbeat", "Stopping heartbeat service")
	close(hs.stopChan)
	hs.stopChan = nil
	hs.mu.Unlock()

	hs.wg.Wait()
}

// IsRunning returns whether the service is running
func (hs *HeartbeatService) IsRunning() bool {
	hs.mu.RLock()
	defer hs.mu.RUnlock()
	return hs.stopChan != nil
}

// runLoop runs the heartbeat ticker
func (hs *HeartbeatService) runLoop(stopChan chan struct{}) {
	defer hs.wg.Done()

	ticker := time.NewTicker(hs.interval)
	defer ticker.Stop()

	// Run first heartbeat after initial delay inside runLoop so all executions
	// are serialized and Stop waits for clean exit.
	firstTimer := time.NewTimer(time.Second)
	defer firstTimer.Stop()

	for {
		select {
		case <-stopChan:
			return
		case <-firstTimer.C:
			hs.executeHeartbeat()
		case <-ticker.C:
			hs.executeHeartbeat()
		}
	}
}

// executeHeartbeat performs a single heartbeat check
func (hs *HeartbeatService) executeHeartbeat() {
	if !hs.executing.CompareAndSwap(false, true) {
		return
	}
	defer hs.executing.Store(false)
	hs.mu.RLock()
	enabled := hs.enabled
	handler := hs.handler
	metaHandler := hs.metaHandler
	responseSender := hs.responseSender
	proactive := hs.proactive
	proactiveDest := hs.proactiveDest
	proactiveTargets := hs.proactiveTargets
	if !hs.enabled || hs.stopChan == nil {
		hs.mu.RUnlock()
		return
	}
	hs.mu.RUnlock()

	if !enabled {
		return
	}

	if hs.inQuietHours() {
		hs.logInfof("Skipping heartbeat during quiet hours")
		return
	}

	logger.DebugC("heartbeat", "Executing heartbeat")

	// Resolve the destination and chat type from one state snapshot. A real
	// destination that is not explicitly private fails closed before any model
	// turn or proactive candidate can be created.
	lastChannel, _, chatType := hs.state.LastSnapshot()
	var dest Destination
	hasLastPrivate := false
	if lastChannel != "" {
		platform, userID := hs.parseLastChannel(lastChannel)
		if platform == "" || userID == "" || !bus.IsPrivateChatType(chatType) {
			if proactiveDest == nil || proactiveTargets == nil {
				hs.logInfof("Skipping heartbeat for non-private or unknown destination (chat_type=%q)", chatType)
				return
			}
			hs.logInfof("Skipping non-private last destination (chat_type=%q); checking registered private targets",
				chatType)
		} else {
			dest = Destination{
				Channel: platform, ChatID: userID,
				ChatType: strings.ToLower(strings.TrimSpace(chatType)),
			}
			hasLastPrivate = true
		}
	}

	// Proactive candidates are evaluated before the HEARTBEAT.md check: a
	// proactive greeting must work even when the user has no heartbeat tasks.
	var section string
	var settle func(ProactiveOutcome)
	var prompt string

	if proactiveDest != nil {
		evalCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		candidates := hs.collectPrivateDestinations(evalCtx, dest, hasLastPrivate, proactiveTargets)
		cancel()

		if len(candidates) == 0 {
			if !hasLastPrivate && lastChannel != "" {
				hs.logInfof("No private proactive targets available")
				return
			}
			prompt = hs.buildPrompt()
		} else {
			first := candidates[0]
			if hasLastPrivate && first.Channel == dest.Channel && first.ChatID == dest.ChatID {
				ctx, cCancel := context.WithTimeout(context.Background(), 5*time.Second)
				section, settle = proactiveDest(ctx, first)
				cCancel()
				prompt = hs.buildPrompt()
				if prompt != "" || section != "" {
					dest = first
				} else {
					for _, cand := range candidates[1:] {
						rCtx, rCancel := context.WithTimeout(context.Background(), 5*time.Second)
						s, st := proactiveDest(rCtx, cand)
						rCancel()
						if s != "" {
							dest = cand
							section = s
							settle = st
							prompt = ""
							break
						}
					}
				}
			} else {
				for _, cand := range candidates {
					rCtx, rCancel := context.WithTimeout(context.Background(), 5*time.Second)
					s, st := proactiveDest(rCtx, cand)
					rCancel()
					if s != "" {
						dest = cand
						section = s
						settle = st
						prompt = ""
						break
					}
				}
			}
		}
	} else {
		if proactive != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			section, settle = proactive(ctx)
			cancel()
		}
		prompt = hs.buildPrompt()
	}

	if prompt == "" && section == "" {
		logger.InfoC("heartbeat", "No heartbeat prompt (HEARTBEAT.md empty or missing)")
		return
	}
	if section != "" {
		prompt = combineHeartbeatPrompt(prompt, section)
	}

	if handler == nil && metaHandler == nil {
		hs.logErrorf("Heartbeat handler not configured")
		if settle != nil {
			settle(ProactiveFailed)
		}
		return
	}

	hs.logInfof("Resolved channel: %s, chatID: %s, chatType: %s", dest.Channel, dest.ChatID, dest.ChatType)
	var result *tools.ToolResult
	if metaHandler != nil {
		result = metaHandler(prompt, dest)
	} else {
		result = handler(prompt, dest.Channel, dest.ChatID)
	}

	if result == nil {
		hs.logInfof("Heartbeat handler returned nil result")
		if settle != nil {
			settle(ProactiveFailed)
		}
		return
	}

	// Handle different result types
	if result.IsError {
		hs.logErrorf("Heartbeat error: %s", result.ForLLM)
		if settle != nil {
			settle(ProactiveFailed)
		}
		return
	}

	if result.Async {
		hs.logInfof("Async task started: %s", result.ForLLM)
		logger.InfoCF("heartbeat", "Async heartbeat task started",
			map[string]any{
				"message": result.ForLLM,
			})
		if settle != nil {
			settle(ProactiveUnknown)
		}
		return
	}

	// Check if silent
	if result.Silent {
		hs.logInfof("Heartbeat OK - silent")
		if settle != nil {
			settle(ProactiveSilent)
		}
		return
	}

	// Send result to user through the same private destination snapshot.
	response := result.ForUser
	if response == "" {
		response = result.ForLLM
	}
	outcome := ProactiveFailed
	if response != "" {
		outcome = hs.sendResponse(dest, response, responseSender)
	}
	if settle != nil {
		settle(outcome)
	}

	hs.logInfof("Heartbeat completed: %s", result.ForLLM)
}

// collectPrivateDestinations merges the last private destination (first) with
// any registered targets, filtering strictly to private, non-internal chats and
// deduplicating by channel|chatID.
func (hs *HeartbeatService) collectPrivateDestinations(
	ctx context.Context,
	lastDest Destination,
	hasLastPrivate bool,
	provider ProactiveTargetProvider,
) []Destination {
	seen := make(map[string]struct{})
	var out []Destination
	add := func(d Destination) {
		ch := strings.TrimSpace(d.Channel)
		id := strings.TrimSpace(d.ChatID)
		ct := strings.ToLower(strings.TrimSpace(d.ChatType))
		if ch == "" || id == "" || constants.IsInternalChannel(ch) || !bus.IsPrivateChatType(ct) {
			return
		}
		key := ch + "|" + id
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, Destination{Channel: ch, ChatID: id, ChatType: ct})
	}
	if hasLastPrivate {
		add(lastDest)
	}
	if provider != nil {
		for _, d := range provider(ctx) {
			add(d)
		}
	}
	return out
}

// combineHeartbeatPrompt merges the regular heartbeat prompt with a proactive
// section. Empty parts are omitted.
func combineHeartbeatPrompt(regular, proactive string) string {
	switch {
	case regular == "":
		return proactive
	case proactive == "":
		return regular
	default:
		return regular + "\n\n" + proactive
	}
}

// buildPrompt builds the heartbeat prompt from HEARTBEAT.md
func (hs *HeartbeatService) buildPrompt() string {
	heartbeatPath := filepath.Join(hs.workspace, "HEARTBEAT.md")

	data, err := os.ReadFile(heartbeatPath)
	if err != nil {
		if os.IsNotExist(err) {
			hs.createDefaultHeartbeatTemplate()
			return ""
		}
		hs.logErrorf("Error reading HEARTBEAT.md: %v", err)
		return ""
	}

	content := string(data)
	if !heartbeatHasUserTasks(content) {
		return ""
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	return fmt.Sprintf(`# Heartbeat Check

Current time: %s

You are a proactive AI assistant. This is a scheduled heartbeat check.
Review the following tasks and execute any necessary actions using available skills.
If there is nothing that requires attention, respond ONLY with: HEARTBEAT_OK

%s
`, now, content)
}

// createDefaultHeartbeatTemplate creates the default HEARTBEAT.md file
func (hs *HeartbeatService) createDefaultHeartbeatTemplate() {
	heartbeatPath := filepath.Join(hs.workspace, "HEARTBEAT.md")

	defaultContent := `# Heartbeat Check List

This file contains tasks for the heartbeat service to check periodically.

## Examples

- Check for unread messages
- Review upcoming calendar events
- Check device status (e.g., MaixCam)

## Instructions

- Execute ALL tasks listed below. Do NOT skip any task.
- For simple tasks (e.g., report current time), respond directly.
- For complex tasks that may take time, use the spawn tool to create a subagent.
- The spawn tool is async - subagent results will be sent to the user automatically.
- After spawning a subagent, CONTINUE to process remaining tasks.
- Only respond with HEARTBEAT_OK when ALL tasks are done AND nothing needs attention.

---

Add your heartbeat tasks below this line:
`

	if err := fileutil.WriteFileAtomic(heartbeatPath, []byte(defaultContent), 0o644); err != nil {
		hs.logErrorf("Failed to create default HEARTBEAT.md: %v", err)
	} else {
		hs.logInfof("Created default HEARTBEAT.md template")
	}
}

func heartbeatHasUserTasks(content string) bool {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return false
	}

	markerIdx := strings.Index(content, userTasksMarker)
	if markerIdx < 0 {
		return true
	}

	tasksSection := content[markerIdx+len(userTasksMarker):]
	for _, line := range strings.Split(tasksSection, "\n") {
		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "" {
			continue
		}
		if strings.HasPrefix(trimmedLine, "#") {
			continue
		}
		return true
	}

	return false
}

// sendResponse delivers the heartbeat response to the validated private
// destination snapshot and reports only a confirmed delivery as sent.
func (hs *HeartbeatService) sendResponse(dest Destination, response string, sender ResponseSender) ProactiveOutcome {
	if dest.Channel == "" || dest.ChatID == "" || !bus.IsPrivateChatType(dest.ChatType) {
		hs.logInfof("No private destination validated, heartbeat result not sent")
		return ProactiveFailed
	}
	if constants.IsInternalChannel(dest.Channel) {
		return ProactiveFailed
	}
	if sender != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		outcome := sender(ctx, dest, response)
		cancel()
		switch outcome {
		case ProactiveSent, ProactiveUnknown, ProactiveFailed:
			return outcome
		default:
			return ProactiveFailed
		}
	}

	hs.mu.RLock()
	msgBus := hs.bus
	hs.mu.RUnlock()
	if msgBus == nil {
		hs.logInfof("No message bus configured, heartbeat result not sent")
		return ProactiveFailed
	}

	pubCtx, pubCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer pubCancel()
	outCtx := bus.NewOutboundContext(dest.Channel, dest.ChatID, "")
	outCtx.ChatType = dest.ChatType
	if err := msgBus.PublishOutbound(pubCtx, bus.OutboundMessage{
		Context: outCtx,
		Content: response,
	}); err != nil {
		hs.logErrorf("Heartbeat publish failed: %v", err)
		return ProactiveFailed
	}

	hs.logInfof("Heartbeat result queued via bus to %s (delivery outcome unknown)", dest.Channel)
	return ProactiveUnknown
}

// parseLastChannel parses the last channel string into platform and userID.
// Returns empty strings for invalid or internal channels.
func (hs *HeartbeatService) parseLastChannel(lastChannel string) (platform, userID string) {
	if lastChannel == "" {
		return "", ""
	}

	// Parse channel format: "platform:user_id" (e.g., "telegram:123456")
	parts := strings.SplitN(lastChannel, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		hs.logErrorf("Invalid last channel format: %s", lastChannel)
		return "", ""
	}

	platform, userID = parts[0], parts[1]

	// Skip internal channels
	if constants.IsInternalChannel(platform) {
		hs.logInfof("Skipping internal channel: %s", platform)
		return "", ""
	}

	return platform, userID
}

// logInfof logs an informational message to the heartbeat log
func (hs *HeartbeatService) logInfof(format string, args ...any) {
	hs.logf("INFO", format, args...)
}

// logErrorf logs an error message to the heartbeat log
func (hs *HeartbeatService) logErrorf(format string, args ...any) {
	hs.logf("ERROR", format, args...)
}

// logf writes a message to the heartbeat log file
func (hs *HeartbeatService) logf(level, format string, args ...any) {
	logFile := filepath.Join(hs.workspace, "heartbeat.log")
	f, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()

	timestamp := time.Now().Format("2006-01-02 15:04:05")
	fmt.Fprintf(f, "[%s] [%s] %s\n", timestamp, level, fmt.Sprintf(format, args...))
}
