package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sipeed/picoclaw/pkg/commands"
	"github.com/sipeed/picoclaw/pkg/seahorse"
	toolshared "github.com/sipeed/picoclaw/pkg/tools/shared"
)

func TestAgentLoopIncognitoSessionToggleAndCommand(t *testing.T) {
	al := &AgentLoop{}
	const sessionKey = "agent:main:dm:incognito-test"

	if al.isIncognitoSession(sessionKey) {
		t.Fatalf("expected incognito to default to false")
	}

	al.setIncognitoSession(sessionKey, true)
	if !al.isIncognitoSession(sessionKey) {
		t.Fatalf("expected incognito to be true after enable")
	}

	al.setIncognitoSession(sessionKey, false)
	if al.isIncognitoSession(sessionKey) {
		t.Fatalf("expected incognito to be false after disable")
	}

	// Verify command registration and toggle through commands.Executor.
	reg := commands.NewRegistry(commands.BuiltinDefinitions())
	var replies []string
	rt := &commands.Runtime{
		GetIncognito: func() bool { return al.isIncognitoSession(sessionKey) },
		SetIncognito: func(enabled bool) error {
			al.setIncognitoSession(sessionKey, enabled)
			return nil
		},
	}
	exec := commands.NewExecutor(reg, rt)

	for _, text := range []string{"/incognito on", "/incognito status", "/incognito off"} {
		res := exec.Execute(context.Background(), commands.Request{
			Channel:  "pico",
			ChatID:   "chat-1",
			ChatType: "direct",
			Text:     text,
			Reply: func(reply string) error {
				replies = append(replies, reply)
				return nil
			},
		})
		if res.Outcome != commands.OutcomeHandled || res.Err != nil {
			t.Fatalf("command %q unexpected result: %+v", text, res)
		}
	}
	if al.isIncognitoSession(sessionKey) {
		t.Fatalf("expected incognito to be off after /incognito off")
	}
	if len(replies) != 3 {
		t.Fatalf("expected 3 replies, got %d", len(replies))
	}
}

func TestEvolutionBridgeSkipsIncognitoTurn(t *testing.T) {
	bridge := &evolutionBridge{
		isIncognito: func(sessionKey string) bool {
			return sessionKey == "sess-incognito"
		},
	}
	handled := bridge.handleTurnEndAsync(
		EventMeta{SessionKey: "sess-incognito"},
		TurnEndPayload{Status: TurnEndStatusCompleted},
	)
	if handled {
		t.Fatalf("expected incognito turn to be skipped by evolutionBridge")
	}
}

func TestSeahorseContextManagerConfigAndIncognito(t *testing.T) {
	raw := json.RawMessage(`{
		"db_path": "/tmp/custom-seahorse.db",
		"per_agent_db": true,
		"summary_model": "openai/gpt-4o-mini",
		"summary_prompt_template": "custom {{source}}",
		"ignore_session_patterns": ["tmp:*"],
		"stateless_session_patterns": ["stateless:*"]
	}`)
	cfg, err := parseSeahorseManagerConfig(raw)
	if err != nil {
		t.Fatalf("parseSeahorseManagerConfig() error = %v", err)
	}
	if !cfg.PerAgentDB || cfg.SummaryModel != "openai/gpt-4o-mini" || cfg.DBPath != "/tmp/custom-seahorse.db" {
		t.Fatalf("unexpected parsed config: %+v", cfg)
	}

	// Verify session key lookup prefers seahorse.SessionKeyFromContext and falls back to legacy key.
	legacyCtx := context.WithValue(context.Background(), seahorseSessionKeyCtxKey{}, "legacy-key")
	if got := seahorseSessionKeyFromContext(legacyCtx); got != "legacy-key" {
		t.Fatalf("expected legacy fallback key, got %q", got)
	}
	preferredCtx := seahorse.WithSessionKey(legacyCtx, "new-key")
	if got := seahorseSessionKeyFromContext(preferredCtx); got != "new-key" {
		t.Fatalf("expected seahorse context key to take precedence, got %q", got)
	}

	// Verify incognito short-circuits Ingest/Assemble/Compact even with nil engine.
	mgr := &seahorseContextManager{}
	incognitoCtx := toolshared.WithToolIncognito(context.Background(), true)
	if err := mgr.Ingest(incognitoCtx, &IngestRequest{SessionKey: "s1"}); err != nil {
		t.Fatalf("incognito Ingest error = %v", err)
	}
	if resp, err := mgr.Assemble(incognitoCtx, &AssembleRequest{SessionKey: "s1"}); err != nil || resp == nil {
		t.Fatalf("incognito Assemble = (%+v, %v)", resp, err)
	}
	if err := mgr.Compact(incognitoCtx, &CompactRequest{SessionKey: "s1"}); err != nil {
		t.Fatalf("incognito Compact error = %v", err)
	}
}
