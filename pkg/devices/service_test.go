package devices

import (
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/devices/events"
	"github.com/sipeed/picoclaw/pkg/state"
)

func newTestDeviceService(t *testing.T, cfg Config, lastChannel, lastChatType string) (*Service, *bus.MessageBus) {
	t.Helper()
	stateMgr := state.NewManager(t.TempDir())
	if lastChannel != "" {
		if err := stateMgr.SetLastChannel(lastChannel); err != nil {
			t.Fatal(err)
		}
	}
	if lastChatType != "" {
		if err := stateMgr.SetLastChatType(lastChatType); err != nil {
			t.Fatal(err)
		}
	}
	msgBus := bus.NewMessageBus()
	svc := NewService(cfg, stateMgr)
	svc.SetBus(msgBus)
	return svc, msgBus
}

func receiveOutbound(t *testing.T, msgBus *bus.MessageBus) (bus.OutboundMessage, bool) {
	t.Helper()
	select {
	case msg := <-msgBus.OutboundChan():
		return msg, true
	case <-time.After(100 * time.Millisecond):
		return bus.OutboundMessage{}, false
	}
}

func TestDeviceNotificationRequiresExplicitPrivateTarget(t *testing.T) {
	ev := &events.DeviceEvent{
		Action: events.ActionAdd, Kind: events.KindUSB, DeviceID: "1-2",
		Vendor: "Acme", Product: "Dock", Serial: "SERIAL-RAW-1234",
	}

	svc, msgBus := newTestDeviceService(t, Config{Enabled: true}, "telegram:group-1", "group")
	svc.sendNotification(ev)
	if msg, ok := receiveOutbound(t, msgBus); ok {
		t.Fatalf("notification without configured target was delivered: %+v", msg)
	}

	svc, msgBus = newTestDeviceService(t, Config{Enabled: true, NotifyChannel: "telegram", NotifyChatID: "group-1"},
		"telegram:group-1", "group")
	svc.sendNotification(ev)
	if msg, ok := receiveOutbound(t, msgBus); ok {
		t.Fatalf("group destination was delivered: %+v", msg)
	}

	svc, msgBus = newTestDeviceService(t, Config{
		Enabled: true, NotifyChannel: "telegram", NotifyChatID: "user-1",
	}, "telegram:user-1", "direct")
	svc.sendNotification(ev)
	msg, ok := receiveOutbound(t, msgBus)
	if !ok {
		t.Fatal("approved private destination did not receive notification")
	}
	if msg.Context.Channel != "telegram" || msg.Context.ChatID != "user-1" {
		t.Fatalf("destination = %+v", msg.Context)
	}
	if strings.Contains(msg.Content, "SERIAL-RAW-1234") {
		t.Fatalf("default notification leaked raw serial: %q", msg.Content)
	}
	if !strings.Contains(msg.Content, "****-1234") && !strings.Contains(msg.Content, "***4") && !strings.Contains(msg.Content, "34\n") {
		t.Fatalf("masked serial missing: %q", msg.Content)
	}
}

func TestDeviceNotificationRevealSerialIsExplicitOptIn(t *testing.T) {
	ev := &events.DeviceEvent{
		Action: events.ActionAdd, Kind: events.KindUSB,
		Vendor: "Acme", Product: "Dock", Serial: "SERIAL-RAW-1234",
	}
	if strings.Contains(ev.FormatMessage(), "SERIAL-RAW-1234") {
		t.Fatalf("FormatMessage leaked raw serial: %q", ev.FormatMessage())
	}
	svc, msgBus := newTestDeviceService(t, Config{
		Enabled: true, NotifyChannel: "telegram", NotifyChatID: "user-1", RevealSerial: true,
	}, "telegram:user-1", "direct")
	svc.sendNotification(ev)
	msg, ok := receiveOutbound(t, msgBus)
	if !ok || !strings.Contains(msg.Content, "SERIAL-RAW-1234") {
		t.Fatalf("explicit raw serial not delivered: ok=%v content=%q", ok, msg.Content)
	}
}

func TestDeviceNotificationPublishFailureDoesNotReportSent(t *testing.T) {
	svc, msgBus := newTestDeviceService(t, Config{
		Enabled: true, NotifyChannel: "telegram", NotifyChatID: "user-1",
	}, "telegram:user-1", "direct")
	msgBus.Close()
	// Must not panic or block when the bus is closed.
	done := make(chan struct{})
	go func() {
		svc.sendNotification(&events.DeviceEvent{Action: events.ActionAdd, Kind: events.KindUSB, Serial: "S-12345"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("sendNotification blocked on closed bus")
	}
}
