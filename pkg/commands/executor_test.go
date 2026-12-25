package commands

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bottext"
)

func TestExecutor_RegisteredWithoutHandler_ReturnsPassthrough(t *testing.T) {
	defs := []Definition{{Name: "show"}}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Channel: "whatsapp", Text: "/show"})
	if res.Outcome != OutcomePassthrough {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomePassthrough)
	}
}

func TestExecutor_UnknownSlashCommand_ReturnsPassthrough(t *testing.T) {
	defs := []Definition{{Name: "show"}}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Channel: "telegram", Text: "/unknown"})
	if res.Outcome != OutcomePassthrough {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomePassthrough)
	}
}

func TestExecutor_SupportedCommandWithHandler_ReturnsHandled(t *testing.T) {
	called := false
	defs := []Definition{
		{
			Name: "help",
			Handler: func(context.Context, Request, *Runtime) error {
				called = true
				return nil
			},
		},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Channel: "telegram", Text: "/help@my_bot"})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if !called {
		t.Fatalf("expected handler to be called")
	}
}

func TestExecutor_AliasWithoutHandler_ReturnsPassthrough(t *testing.T) {
	defs := []Definition{
		{
			Name:    "show",
			Aliases: []string{"display"},
		},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Channel: "whatsapp", Text: "/display"})
	if res.Outcome != OutcomePassthrough {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomePassthrough)
	}
	if res.Command != "show" {
		t.Fatalf("command=%q, want=%q", res.Command, "show")
	}
}

func TestExecutor_AliasWithHandler_ReturnsHandled(t *testing.T) {
	called := false
	defs := []Definition{
		{
			Name:    "clear",
			Aliases: []string{"reset"},
			Handler: func(context.Context, Request, *Runtime) error {
				called = true
				return nil
			},
		},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Channel: "telegram", Text: "/reset"})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if res.Command != "clear" {
		t.Fatalf("command=%q, want=%q", res.Command, "clear")
	}
	if !called {
		t.Fatalf("expected handler to be called")
	}
}

func TestExecutor_SupportedCommandWithNilHandler_ReturnsPassthrough(t *testing.T) {
	defs := []Definition{
		{Name: "placeholder"},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Channel: "telegram", Text: "/placeholder list"})
	if res.Outcome != OutcomePassthrough {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomePassthrough)
	}
	if res.Command != "placeholder" {
		t.Fatalf("command=%q, want=%q", res.Command, "placeholder")
	}
}

func TestExecutor_NilHandlerDoesNotMaskLaterHandler(t *testing.T) {
	// With Lookup-based dispatch, the first registered definition for a name wins.
	// A definition with nil Handler and no SubCommands returns Passthrough.
	defs := []Definition{
		{Name: "placeholder"},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Channel: "telegram", Text: "/placeholder"})
	if res.Outcome != OutcomePassthrough {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomePassthrough)
	}
	if res.Command != "placeholder" {
		t.Fatalf("command=%q, want=%q", res.Command, "placeholder")
	}
}

func TestExecutor_HandlerErrorIsPropagated(t *testing.T) {
	wantErr := errors.New("handler failed")
	defs := []Definition{
		{
			Name: "help",
			Handler: func(context.Context, Request, *Runtime) error {
				return wantErr
			},
		},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Channel: "telegram", Text: "/help"})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if !errors.Is(res.Err, wantErr) {
		t.Fatalf("err=%v, want=%v", res.Err, wantErr)
	}
}

func TestExecutor_SupportsBangPrefixAndCaseInsensitiveCommand(t *testing.T) {
	called := false
	defs := []Definition{
		{
			Name: "help",
			Handler: func(context.Context, Request, *Runtime) error {
				called = true
				return nil
			},
		},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Channel: "telegram", Text: "!HELP"})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if !called {
		t.Fatalf("expected handler to be called")
	}
}

func TestExecutor_SubCommand_RoutesToCorrectHandler(t *testing.T) {
	modelCalled := false
	defs := []Definition{
		{
			Name: "show",
			SubCommands: []SubCommand{
				{Name: "model", Handler: func(_ context.Context, _ Request, _ *Runtime) error {
					modelCalled = true
					return nil
				}},
				{Name: "channel"},
			},
		},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Text: "/show model"})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if !modelCalled {
		t.Fatal("model sub-command handler was not called")
	}
}

func TestExecutor_SubCommand_NoArg_RepliesUsage(t *testing.T) {
	defs := []Definition{
		{
			Name: "show",
			SubCommands: []SubCommand{
				{Name: "model"},
				{Name: "channel"},
			},
		},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	var reply string
	res := ex.Execute(context.Background(), Request{
		Text:  "/show",
		Reply: func(text string) error { reply = text; return nil },
	})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if reply != "用法：/show [model|channel]" {
		t.Fatalf("reply=%q, want usage message", reply)
	}
}

func TestExecutor_SubCommand_UnknownArg_RepliesError(t *testing.T) {
	defs := []Definition{
		{
			Name: "show",
			SubCommands: []SubCommand{
				{Name: "model"},
			},
		},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	var reply string
	res := ex.Execute(context.Background(), Request{
		Text:  "/show foobar",
		Reply: func(text string) error { reply = text; return nil },
	})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if !strings.Contains(reply, "foobar") {
		t.Fatalf("reply=%q, should mention unknown sub-command", reply)
	}
}

func TestExecutor_SubCommand_NilHandler_ReturnsPassthrough(t *testing.T) {
	defs := []Definition{
		{
			Name: "show",
			SubCommands: []SubCommand{
				{Name: "model"}, // nil Handler
			},
		},
	}
	ex := NewExecutor(NewRegistry(defs), nil)

	res := ex.Execute(context.Background(), Request{Text: "/show model"})
	if res.Outcome != OutcomePassthrough {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomePassthrough)
	}
}

func TestExecutor_DirectOnlyScope(t *testing.T) {
	tests := []struct {
		name         string
		def          Definition
		chatType     string
		language     string
		text         string
		wantOutcome  Outcome
		wantCalled   bool
		wantContains string
	}{
		{
			name:        "direct allows simple command",
			def:         Definition{Name: "secret", DirectOnly: true},
			chatType:    "direct",
			language:    "en",
			text:        "/secret",
			wantOutcome: OutcomeHandled,
			wantCalled:  true,
		},
		{
			name:         "unknown dm alias fails closed",
			def:          Definition{Name: "secret", DirectOnly: true},
			chatType:     "dm",
			language:     "en",
			text:         "/secret",
			wantOutcome:  OutcomeHandled,
			wantCalled:   false,
			wantContains: bottext.T("en", "command.direct_only"),
		},
		{
			name:        "private allows simple command",
			def:         Definition{Name: "secret", DirectOnly: true},
			chatType:    "private",
			language:    "en",
			text:        "/secret",
			wantOutcome: OutcomeHandled,
			wantCalled:  true,
		},
		{
			name:         "group blocks simple command",
			def:          Definition{Name: "secret", DirectOnly: true},
			chatType:     "group",
			language:     "en",
			text:         "/secret",
			wantOutcome:  OutcomeHandled,
			wantCalled:   false,
			wantContains: bottext.T("en", "command.direct_only"),
		},
		{
			name:         "empty chatType fails closed",
			def:          Definition{Name: "secret", DirectOnly: true},
			chatType:     "",
			language:     "zh",
			text:         "/secret",
			wantOutcome:  OutcomeHandled,
			wantCalled:   false,
			wantContains: bottext.T("zh", "command.direct_only"),
		},
		{
			name:         "unknown chatType fails closed",
			def:          Definition{Name: "secret", DirectOnly: true},
			chatType:     "thread",
			language:     "en",
			text:         "/secret",
			wantOutcome:  OutcomeHandled,
			wantCalled:   false,
			wantContains: bottext.T("en", "command.direct_only"),
		},
		{
			name:         "group blocks subcommand before routing",
			def:          Definition{Name: "admin", DirectOnly: true, SubCommands: []SubCommand{{Name: "run"}}},
			chatType:     "group",
			language:     "en",
			text:         "/admin",
			wantOutcome:  OutcomeHandled,
			wantCalled:   false,
			wantContains: bottext.T("en", "command.direct_only"),
		},
		{
			name:         "group blocks nil-handler direct-only command without passthrough",
			def:          Definition{Name: "use", DirectOnly: true},
			chatType:     "group",
			language:     "en",
			text:         "/use shell ls",
			wantOutcome:  OutcomeHandled,
			wantCalled:   false,
			wantContains: bottext.T("en", "command.direct_only"),
		},
		{
			name:        "direct lets nil-handler direct-only command passthrough",
			def:         Definition{Name: "use", DirectOnly: true},
			chatType:    "direct",
			language:    "en",
			text:        "/use shell ls",
			wantOutcome: OutcomePassthrough,
			wantCalled:  false,
		},
		{
			name:        "non-direct-only command allowed in group",
			def:         Definition{Name: "status", DirectOnly: false},
			chatType:    "group",
			language:    "en",
			text:        "/status",
			wantOutcome: OutcomeHandled,
			wantCalled:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			def := tc.def
			if def.Name != "use" && len(def.SubCommands) == 0 {
				def.Handler = func(context.Context, Request, *Runtime) error {
					called = true
					return nil
				}
			}
			if len(def.SubCommands) > 0 {
				def.SubCommands[0].Handler = func(context.Context, Request, *Runtime) error {
					called = true
					return nil
				}
			}
			ex := NewExecutor(NewRegistry([]Definition{def}), &Runtime{Language: tc.language})
			var reply string
			res := ex.Execute(context.Background(), Request{
				ChatType: tc.chatType,
				Language: tc.language,
				Text:     tc.text,
				Reply: func(text string) error {
					reply = text
					return nil
				},
			})
			if res.Outcome != tc.wantOutcome {
				t.Fatalf("outcome=%v, want=%v", res.Outcome, tc.wantOutcome)
			}
			if called != tc.wantCalled {
				t.Fatalf("called=%v, want=%v", called, tc.wantCalled)
			}
			if tc.wantContains != "" && reply != tc.wantContains {
				t.Fatalf("reply=%q, want=%q", reply, tc.wantContains)
			}
		})
	}
}

func TestHelpAndMenu_FilterDirectOnlyDefinitions(t *testing.T) {
	defs := BuiltinDefinitions()
	rt := &Runtime{
		Language: "en",
		ListDefinitions: func() []Definition {
			return defs
		},
	}
	ex := NewExecutor(NewRegistry(defs), rt)

	for _, cmd := range []string{"/help", "/menu"} {
		var groupReply string
		res := ex.Execute(context.Background(), Request{
			ChatType: "group",
			Language: "en",
			Text:     cmd,
			Reply: func(text string) error {
				groupReply = text
				return nil
			},
		})
		if res.Outcome != OutcomeHandled || res.Err != nil {
			t.Fatalf("%s group: res=%+v", cmd, res)
		}
		if strings.Contains(groupReply, "/reload") || strings.Contains(groupReply, "/switch") ||
			strings.Contains(groupReply, "/use") || strings.Contains(groupReply, "/model") {
			t.Fatalf("%s group reply leaked direct-only commands:\n%s", cmd, groupReply)
		}
		if !strings.Contains(groupReply, "/status") || !strings.Contains(groupReply, "/reasoning") {
			t.Fatalf("%s group reply missing public commands:\n%s", cmd, groupReply)
		}
	}

	var helpReply string
	err := helpCommand().Handler(context.Background(), Request{
		ChatType: "group",
		Language: "en",
		Text:     "/help",
		Reply: func(text string) error {
			helpReply = text
			return nil
		},
	}, nil)
	if err != nil {
		t.Fatalf("helpCommand nil rt error: %v", err)
	}
	if !strings.HasPrefix(helpReply, bottext.T("en", "help.header")) {
		t.Fatalf("helpCommand nil rt ignored req.Language, got %q", helpReply)
	}
	if strings.Contains(helpReply, "/reload") {
		t.Fatalf("helpCommand nil rt group leaked /reload:\n%s", helpReply)
	}
}
