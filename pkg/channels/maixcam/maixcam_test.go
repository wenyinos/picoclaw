package maixcam

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newTestMaixCamChannel(t *testing.T, allowFrom []string, devices ...config.MaixCamDeviceSettings) (*MaixCamChannel, *bus.MessageBus) {
	t.Helper()
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)
	cfg := &config.MaixCamSettings{
		Host:    "127.0.0.1",
		Port:    0,
		Devices: devices,
	}
	ch, err := NewMaixCamChannel(&config.Channel{AllowFrom: allowFrom}, cfg, messageBus)
	if err != nil {
		t.Fatalf("NewMaixCamChannel: %v", err)
	}
	if err := ch.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = ch.Stop(context.Background()) })
	return ch, messageBus
}

func maixCamDevice(id, secret string) config.MaixCamDeviceSettings {
	return config.MaixCamDeviceSettings{DeviceID: id, Secret: *config.NewSecureString(secret)}
}

func authProof(secret, challenge string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(challenge))
	return hex.EncodeToString(mac.Sum(nil))
}

func connectMaixCam(t *testing.T, addr, deviceID, secret string) (net.Conn, *json.Decoder, error) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return nil, nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	decoder := json.NewDecoder(conn)
	var challenge maixCamAuthChallengeMessage
	if err := decoder.Decode(&challenge); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	if challenge.Type != maixCamAuthChallenge || challenge.Challenge == "" {
		_ = conn.Close()
		return nil, nil, errors.New("unexpected auth challenge")
	}
	if err := json.NewEncoder(conn).Encode(MaixCamMessage{
		Type:     maixCamAuthType,
		DeviceID: deviceID,
		MAC:      authProof(secret, challenge.Challenge),
	}); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	var ack maixCamAuthOKMessage
	if err := decoder.Decode(&ack); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	if ack.Type != maixCamAuthOK || ack.DeviceID != deviceID {
		_ = conn.Close()
		return nil, nil, errors.New("authentication rejected")
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, decoder, nil
}

func sendPersonDetected(t *testing.T, conn net.Conn, timestamp float64) {
	t.Helper()
	err := json.NewEncoder(conn).Encode(MaixCamMessage{
		Type:      "person_detected",
		Timestamp: timestamp,
		Data: map[string]any{
			"class_name": "person",
			"score":      0.9,
			"x":          1.0,
			"y":          2.0,
			"w":          3.0,
			"h":          4.0,
		},
	})
	if err != nil {
		t.Fatalf("send person_detected: %v", err)
	}
}

func readInbound(t *testing.T, messageBus *bus.MessageBus) bus.InboundMessage {
	t.Helper()
	select {
	case msg := <-messageBus.InboundChan():
		return msg
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for inbound message")
		return bus.InboundMessage{}
	}
}

func assertNoInbound(t *testing.T, messageBus *bus.MessageBus) {
	t.Helper()
	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("unexpected inbound message: %+v", msg)
	case <-time.After(100 * time.Millisecond):
	}
}

func readCommand(t *testing.T, decoder *json.Decoder) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := decoder.Decode(&payload); err != nil {
		t.Fatalf("decode command: %v", err)
	}
	return payload
}

func TestMaixCamDualDeviceIsolationAndDirectedSend(t *testing.T) {
	ch, messageBus := newTestMaixCamChannel(t, nil,
		maixCamDevice("cam-a", "secret-a"),
		maixCamDevice("cam-b", "secret-b"),
	)
	addr := ch.listener.Addr().String()

	connA, decA, err := connectMaixCam(t, addr, "cam-a", "secret-a")
	if err != nil {
		t.Fatalf("connect cam-a: %v", err)
	}
	defer connA.Close()
	connB, decB, err := connectMaixCam(t, addr, "cam-b", "secret-b")
	if err != nil {
		t.Fatalf("connect cam-b: %v", err)
	}
	defer connB.Close()

	sendPersonDetected(t, connA, 100)
	inbound := readInbound(t, messageBus)
	if inbound.Context.SenderID != "cam-a" || inbound.Context.ChatID != "cam-a" {
		t.Fatalf("inbound identity = sender %q chat %q, want cam-a", inbound.Context.SenderID, inbound.Context.ChatID)
	}
	if inbound.Sender.CanonicalID != "maixcam:cam-a" {
		t.Fatalf("canonical id = %q", inbound.Sender.CanonicalID)
	}
	if inbound.Context.Raw["device_id"] != "cam-a" {
		t.Fatalf("raw device_id = %q", inbound.Context.Raw["device_id"])
	}
	assertNoInbound(t, messageBus)

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "cam-a", Content: "reply-a"}); err != nil {
		t.Fatalf("Send cam-a: %v", err)
	}
	replyA := readCommand(t, decA)
	if replyA["message"] != "reply-a" || replyA["device_id"] != "cam-a" || replyA["chat_id"] != "cam-a" {
		t.Fatalf("cam-a reply = %+v", replyA)
	}

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "cam-b", Content: "reply-b"}); err != nil {
		t.Fatalf("Send cam-b: %v", err)
	}
	// If sends were broadcast, cam-b would first receive "reply-a" here.
	replyB := readCommand(t, decB)
	if replyB["message"] != "reply-b" || replyB["device_id"] != "cam-b" {
		t.Fatalf("cam-b reply = %+v", replyB)
	}

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "cam-unknown", Content: "nope"}); err == nil {
		t.Fatal("Send to missing device returned nil error")
	}

	// Duplicate device IDs are rejected; the original connection keeps working.
	dupConn, _, err := connectMaixCam(t, addr, "cam-a", "secret-a")
	if err == nil {
		_ = dupConn.Close()
		t.Fatal("duplicate device connection was accepted")
	}
	// If cam-b's reply had leaked to cam-a, this read would observe it first.
	if _, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "cam-a", Content: "still-a"}); err != nil {
		t.Fatalf("Send after duplicate attempt: %v", err)
	}
	replyA = readCommand(t, decA)
	if replyA["message"] != "still-a" {
		t.Fatalf("reply after duplicate = %+v", replyA)
	}
}

func TestMaixCamRejectsUnauthenticatedAndWrongSecret(t *testing.T) {
	ch, messageBus := newTestMaixCamChannel(t, nil,
		maixCamDevice("cam-a", "secret-a"),
	)
	addr := ch.listener.Addr().String()

	// Wrong secret: the server closes without authenticating.
	conn, _, err := connectMaixCam(t, addr, "cam-a", "wrong-secret")
	if err == nil {
		_ = conn.Close()
		t.Fatal("connection with wrong secret was authenticated")
	}

	// No auth message at all: sending data directly is treated as an auth
	// attempt of the wrong type and closed.
	conn2, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial raw: %v", err)
	}
	_ = conn2.SetDeadline(time.Now().Add(2 * time.Second))
	dec := json.NewDecoder(conn2)
	var challenge maixCamAuthChallengeMessage
	if err := dec.Decode(&challenge); err != nil {
		t.Fatalf("decode challenge: %v", err)
	}
	if err := json.NewEncoder(conn2).Encode(MaixCamMessage{
		Type: "person_detected",
		Data: map[string]any{"score": 1.0},
	}); err != nil {
		t.Fatalf("send raw message: %v", err)
	}
	var ack map[string]any
	if err := dec.Decode(&ack); err == nil {
		t.Fatalf("unauthenticated connection received response: %+v", ack)
	}
	_ = conn2.Close()

	assertNoInbound(t, messageBus)
	ch.clientsMux.RLock()
	clientCount := len(ch.clients)
	ch.clientsMux.RUnlock()
	if clientCount != 0 {
		t.Fatalf("unauthenticated/suspect connections registered = %d, want 0", clientCount)
	}
	if _, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "cam-a", Content: "x"}); err == nil {
		t.Fatal("Send succeeded without authenticated device")
	}
}

func TestMaixCamRejectsNonAllowListedDevice(t *testing.T) {
	ch, messageBus := newTestMaixCamChannel(t, []string{"cam-a"},
		maixCamDevice("cam-a", "secret-a"),
		maixCamDevice("cam-b", "secret-b"),
	)
	addr := ch.listener.Addr().String()

	connB, _, err := connectMaixCam(t, addr, "cam-b", "secret-b")
	if err == nil {
		_ = connB.Close()
		t.Fatal("non-allowlisted device was authenticated")
	}
	ch.clientsMux.RLock()
	clientCount := len(ch.clients)
	ch.clientsMux.RUnlock()
	if clientCount != 0 {
		t.Fatalf("registered clients = %d, want 0", clientCount)
	}
	if _, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "cam-b", Content: "x"}); err == nil {
		t.Fatal("Send to non-allowlisted device succeeded")
	}
	assertNoInbound(t, messageBus)

	connA, decA, err := connectMaixCam(t, addr, "cam-a", "secret-a")
	if err != nil {
		t.Fatalf("connect allowlisted cam-a: %v", err)
	}
	defer connA.Close()
	sendPersonDetected(t, connA, 200)
	inbound := readInbound(t, messageBus)
	if inbound.Sender.PlatformID != "cam-a" {
		t.Fatalf("sender = %q, want cam-a", inbound.Sender.PlatformID)
	}
	if _, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "cam-a", Content: "ok"}); err != nil {
		t.Fatalf("Send to cam-a: %v", err)
	}
	reply := readCommand(t, decA)
	if reply["message"] != "ok" {
		t.Fatalf("reply = %+v", reply)
	}
}

func TestMaixCamOldConfigFailsClosed(t *testing.T) {
	cfg := &config.MaixCamSettings{Host: "127.0.0.1", Port: 0}
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)
	ch, err := NewMaixCamChannel(&config.Channel{}, cfg, messageBus)
	if err != nil {
		t.Fatalf("NewMaixCamChannel: %v", err)
	}
	if err := ch.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = ch.Stop(context.Background()) }()
	if _, _, err := connectMaixCam(t, ch.listener.Addr().String(), "legacy", "legacy"); err == nil {
		t.Fatal("legacy config without device credentials accepted a connection")
	}
}
