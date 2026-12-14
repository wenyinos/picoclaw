package evolution_test

import (
	"context"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/evolution"
)

func TestRuntimeRecordsSourceAudienceAndPrivateMarkers(t *testing.T) {
	for _, tc := range []struct {
		name        string
		channel     string
		chatType    string
		wantPrivate bool
		wantAud     string
		wantEval    bool
	}{
		{"private chat", "telegram", "direct", true, "private", false},
		{"shared group", "telegram", "group", false, "shared", true},
		{"unknown", "telegram", "", true, "unknown", false},
		{"local cli", "cli", "direct", false, "local", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			store := evolution.NewStore(evolution.NewPaths(root, ""))
			rt, err := evolution.NewRuntime(evolution.RuntimeOptions{
				Config: config.EvolutionConfig{Enabled: true, Mode: "observe"},
				Store:  store,
				Now:    func() time.Time { return time.Unix(1700000000, 0).UTC() },
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := rt.FinalizeTurn(context.Background(), evolution.TurnCaseInput{
				Workspace: root, WorkspaceID: root, TurnID: "turn-1", SessionKey: "session-1",
				AgentID: "agent-a", Status: "completed", UserMessage: "hello", FinalContent: "ok",
				Channel: tc.channel, ChatType: tc.chatType,
				SourceProvider: "providerA", SourceModel: "modelA",
			}); err != nil {
				t.Fatal(err)
			}
			records, err := store.LoadTaskRecords()
			if err != nil {
				t.Fatal(err)
			}
			if len(records) != 1 {
				t.Fatalf("records = %d", len(records))
			}
			rec := records[0]
			if rec.AgentID != "agent-a" || rec.Audience != tc.wantAud || rec.Private != tc.wantPrivate {
				t.Fatalf("markers = agent:%q audience:%q private:%v", rec.AgentID, rec.Audience, rec.Private)
			}
			if rec.ExternallyEvaluable() != tc.wantEval {
				t.Fatalf("ExternallyEvaluable = %v, want %v", rec.ExternallyEvaluable(), tc.wantEval)
			}
		})
	}
}
