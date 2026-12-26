package commands

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestOutboxCommandDirectOnlyAndActions(t *testing.T) {
	defs := BuiltinDefinitions()
	reg := NewRegistry(defs)
	def, ok := reg.Lookup("outbox")
	if !ok {
		t.Fatal("outbox command not registered")
	}
	if !def.DirectOnly {
		t.Fatal("outbox command must be DirectOnly")
	}

	var retriedID, droppedID string
	rt := &Runtime{
		Language: "en",
		ListOutbox: func() []OutboxEntry {
			return []OutboxEntry{
				{
					ID:          "ob1",
					Channel:     "telegram",
					ChatID:      "c1",
					Attempts:    1,
					Outcome:     "failed",
					NextRetryAt: 1700000060,
					Preview:     "hello world",
				},
			}
		},
		RetryOutbox: func(_ context.Context, id string) error {
			retriedID = id
			if id == "bad" {
				return errors.New("unknown outcome")
			}
			return nil
		},
		DropOutbox: func(id string) error {
			droppedID = id
			return nil
		},
	}

	ex := NewExecutor(reg, rt)

	var reply string
	res := ex.Execute(context.Background(), Request{
		Channel:  "telegram",
		ChatID:   "g1",
		ChatType: "group",
		Text:     "/outbox list",
		Reply:    func(s string) error { reply = s; return nil },
	})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("group /outbox outcome = %v, want handled", res.Outcome)
	}
	if strings.Contains(reply, "ob1") {
		t.Fatalf("group /outbox must not leak entries, got %q", reply)
	}

	ex.Execute(context.Background(), Request{
		Channel:  "telegram",
		ChatID:   "c1",
		ChatType: "direct",
		Text:     "/outbox list",
		Reply:    func(s string) error { reply = s; return nil },
	})
	if !strings.Contains(reply, "ob1") || !strings.Contains(reply, "hello world") {
		t.Fatalf("list reply = %q", reply)
	}

	ex.Execute(context.Background(), Request{
		Channel:  "telegram",
		ChatID:   "c1",
		ChatType: "direct",
		Text:     "/outbox retry ob1",
		Reply:    func(s string) error { reply = s; return nil },
	})
	if retriedID != "ob1" || !strings.Contains(reply, "delivered") {
		t.Fatalf("retry id=%q reply=%q", retriedID, reply)
	}

	ex.Execute(context.Background(), Request{
		Channel:  "telegram",
		ChatID:   "c1",
		ChatType: "direct",
		Text:     "/outbox retry bad",
		Reply:    func(s string) error { reply = s; return nil },
	})
	if !strings.Contains(reply, "unknown outcome") {
		t.Fatalf("retry failure reply = %q", reply)
	}

	ex.Execute(context.Background(), Request{
		Channel:  "telegram",
		ChatID:   "c1",
		ChatType: "direct",
		Text:     "/outbox drop ob1",
		Reply:    func(s string) error { reply = s; return nil },
	})
	if droppedID != "ob1" || !strings.Contains(reply, "dropped") {
		t.Fatalf("drop id=%q reply=%q", droppedID, reply)
	}
}

func TestWhoamiCommandOutput(t *testing.T) {
	reg := NewRegistry(BuiltinDefinitions())
	def, ok := reg.Lookup("whoami")
	if !ok {
		t.Fatal("whoami command not registered")
	}
	if def.DirectOnly {
		t.Fatal("whoami command should be read-only in groups too")
	}

	rt := &Runtime{
		Language: "en",
		GetWhoami: func(req Request) WhoamiInfo {
			return WhoamiInfo{
				Channel:        req.Channel,
				ChatID:         req.ChatID,
				ChatType:       req.ChatType,
				SenderID:       req.SenderID,
				CanonicalID:    "telegram:123",
				LinkedIdentity: "alice",
				SessionKey:     "sk_v1_abc",
				DomainID:       "personal",
			}
		},
	}

	var reply string
	NewExecutor(reg, rt).Execute(context.Background(), Request{
		Channel:  "telegram",
		ChatID:   "chat-1",
		ChatType: "direct",
		SenderID: "123",
		Text:     "/whoami",
		Reply:    func(s string) error { reply = s; return nil },
	})
	for _, want := range []string{
		"Channel: telegram",
		"ChatID: chat-1",
		"ChatType: direct",
		"SenderID: 123",
		"CanonicalID: telegram:123",
		"LinkedIdentity: alice",
		"SessionKey: sk_v1_abc",
		"DomainID: personal",
	} {
		if !strings.Contains(reply, want) {
			t.Fatalf("whoami reply missing %q: %q", want, reply)
		}
	}
}
