package devices

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/constants"
	"github.com/sipeed/picoclaw/pkg/devices/events"
	"github.com/sipeed/picoclaw/pkg/devices/sources"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/state"
)

type Service struct {
	bus           *bus.MessageBus
	state         *state.Manager
	sources       []events.EventSource
	enabled       bool
	notifyChannel string
	notifyChatID  string
	revealSerial  bool
	ctx           context.Context
	cancel        context.CancelFunc
	mu            sync.RWMutex
}

type Config struct {
	Enabled       bool
	MonitorUSB    bool // When true, monitor USB hotplug (Linux only)
	NotifyChannel string
	NotifyChatID  string
	RevealSerial  bool
	// Future: MonitorBluetooth, MonitorPCI, etc.
}

func NewService(cfg Config, stateMgr *state.Manager) *Service {
	s := &Service{
		state:         stateMgr,
		enabled:       cfg.Enabled,
		notifyChannel: strings.TrimSpace(cfg.NotifyChannel),
		notifyChatID:  strings.TrimSpace(cfg.NotifyChatID),
		revealSerial:  cfg.RevealSerial,
		sources:       make([]EventSource, 0),
	}

	if cfg.Enabled && cfg.MonitorUSB {
		s.sources = append(s.sources, sources.NewUSBMonitor())
	}

	return s
}

func (s *Service) SetBus(msgBus *bus.MessageBus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bus = msgBus
}

func (s *Service) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.enabled || len(s.sources) == 0 {
		logger.InfoC("devices", "Device event service disabled or no sources")
		return nil
	}

	s.ctx, s.cancel = context.WithCancel(ctx)

	for _, src := range s.sources {
		eventCh, err := src.Start(s.ctx)
		if err != nil {
			logger.ErrorCF("devices", "Failed to start source", map[string]any{
				"kind":  src.Kind(),
				"error": err.Error(),
			})
			continue
		}
		go s.handleEvents(src.Kind(), eventCh)
		logger.InfoCF("devices", "Device source started", map[string]any{
			"kind": src.Kind(),
		})
	}

	logger.InfoC("devices", "Device event service started")
	return nil
}

func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}

	for _, src := range s.sources {
		src.Stop()
	}

	logger.InfoC("devices", "Device event service stopped")
}

func (s *Service) handleEvents(kind events.Kind, eventCh <-chan *events.DeviceEvent) {
	for ev := range eventCh {
		if ev == nil {
			continue
		}
		s.sendNotification(ev)
	}
}

func (s *Service) sendNotification(ev *events.DeviceEvent) {
	s.mu.RLock()
	msgBus := s.bus
	platform := s.notifyChannel
	chatID := s.notifyChatID
	revealSerial := s.revealSerial
	s.mu.RUnlock()

	if msgBus == nil {
		return
	}
	if platform == "" || chatID == "" {
		logger.DebugCF("devices", "No approved notification target configured; skipping notification", map[string]any{
			"kind":   ev.Kind,
			"action": ev.Action,
		})
		return
	}
	if constants.IsInternalChannel(platform) {
		return
	}
	targetKey := platform + ":" + chatID
	if s.state != nil {
		if lastChannel := s.state.GetLastChannel(); lastChannel == targetKey {
			lastType := strings.ToLower(strings.TrimSpace(s.state.GetLastChatType()))
			if lastType != "" && lastType != "direct" && lastType != "private" {
				logger.DebugCF("devices", "Configured notification target is not private; skipping", map[string]any{
					"kind":   ev.Kind,
					"action": ev.Action,
					"to":     platform,
				})
				return
			}
		}
	}

	content := ev.FormatMessage()
	if revealSerial {
		content = ev.FormatMessageRaw()
	}
	pubCtx, pubCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer pubCancel()
	if err := msgBus.PublishOutbound(pubCtx, bus.OutboundMessage{
		Context: bus.NewOutboundContext(platform, chatID, ""),
		Content: content,
	}); err != nil {
		logger.WarnCF("devices", "Failed to publish device notification", map[string]any{
			"kind":   ev.Kind,
			"action": ev.Action,
			"to":     platform,
			"error":  err.Error(),
		})
		return
	}

	logger.InfoCF("devices", "Device notification sent", map[string]any{
		"kind":   ev.Kind,
		"action": ev.Action,
		"to":     platform,
	})
}

func parseLastChannel(lastChannel string) (platform, userID string) {
	if lastChannel == "" {
		return "", ""
	}
	parts := strings.SplitN(lastChannel, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", ""
	}
	return parts[0], parts[1]
}
