package evolution_test

import (
	"context"
	"errors"
	"testing"

	"github.com/sipeed/picoclaw/pkg/evolution"
	"github.com/sipeed/picoclaw/pkg/providers"
)

type countingReceiverProvider struct {
	calls  int
	models []string
	resp   string
}

func (p *countingReceiverProvider) Chat(
	_ context.Context,
	_ []providers.Message,
	_ []providers.ToolDefinition,
	model string,
	_ map[string]any,
) (*providers.LLMResponse, error) {
	p.calls++
	p.models = append(p.models, model)
	return &providers.LLMResponse{Content: p.resp}, nil
}

func (p *countingReceiverProvider) GetDefaultModel() string { return "modelA" }

func TestAuthorizedProviderEnforcesDestinationsAndRecordSources(t *testing.T) {
	inner := &countingReceiverProvider{}
	auth := evolution.NewAuthorizedProvider(inner, "providerA", "modelA", []string{"providerA/modelA"})
	if _, err := auth.Chat(context.Background(), nil, nil, "modelA", nil); err != nil {
		t.Fatalf("authorized Chat: %v", err)
	}
	if _, err := auth.Chat(
		context.Background(),
		nil,
		nil,
		"modelB",
		nil,
	); !errors.Is(
		err,
		evolution.ErrLLMReceiverNotAuthorized,
	) {
		t.Fatalf("unauthorized Chat error = %v", err)
	}
	if inner.calls != 1 || len(inner.models) != 1 || inner.models[0] != "modelA" {
		t.Fatalf("inner calls = %d models=%v", inner.calls, inner.models)
	}
	base := evolution.LearningRecord{
		AgentID: "main", Audience: "shared", SourceProvider: "providerA", SourceModel: "modelA",
	}
	if !auth.AuthorizeRecord(base) {
		t.Fatal("allowlisted source record must be authorized")
	}
	otherSource := base
	otherSource.SourceProvider = "providerB"
	otherSource.SourceModel = "modelB"
	if auth.AuthorizeRecord(otherSource) {
		t.Fatal("record from another provider must be rejected")
	}
	private := base
	private.Private = true
	if auth.AuthorizeRecord(private) {
		t.Fatal("private record must be rejected")
	}
	missing := base
	missing.Audience = ""
	if auth.AuthorizeRecord(missing) {
		t.Fatal("record without a source marker must be rejected")
	}
	missingSource := base
	missingSource.SourceProvider = ""
	missingSource.SourceModel = ""
	if auth.AuthorizeRecord(missingSource) {
		t.Fatal("record without a source model/provider must be rejected")
	}
}

func TestEvolutionComponentsStayLocalForPrivateOrUnverifiedRecords(t *testing.T) {
	inner := &countingReceiverProvider{resp: `{"success":true,"reason":"ok"}`}
	auth := evolution.NewAuthorizedProvider(inner, "providerA", "modelA", []string{"*"})

	success := true
	privateTask := evolution.LearningRecord{
		ID: "task-private", WorkspaceID: "ws", Summary: "secret", FinalOutput: "secret output",
		Kind: evolution.RecordKindTask, Success: &success,
		AgentID: "main", Audience: "private", Private: true,
		SourceProvider: "providerA", SourceModel: "modelA",
	}
	judge := evolution.NewLLMTaskSuccessJudge(auth, "modelA", &evolution.HeuristicSuccessJudge{})
	decision, err := judge.JudgeTaskRecord(context.Background(), privateTask)
	if err != nil || !decision.Success {
		t.Fatalf("private judge fallback = %+v err=%v", decision, err)
	}
	generator := evolution.NewLLMDraftGenerator(auth, "modelA", evolution.NewDefaultDraftGenerator(t.TempDir()))
	if _, err := generator.GenerateDraft(context.Background(), privateTask, nil); err != nil {
		t.Fatalf("private draft fallback: %v", err)
	}
	clusterer := evolution.NewLLMPatternClusterer(auth, "modelA",
		evolution.NewHeuristicPatternClusterer(1, nil), 1, nil)
	unmarked := privateTask
	unmarked.Private = false
	unmarked.Audience = ""
	unmarked.AgentID = ""
	if _, _, err := clusterer.BuildPatterns(
		context.Background(),
		"ws",
		[]evolution.LearningRecord{unmarked},
		nil,
	); err != nil {
		t.Fatalf("unmarked cluster fallback: %v", err)
	}
	if inner.calls != 0 {
		t.Fatalf("private/unmarked records reached provider %d times: %v", inner.calls, inner.models)
	}

	// A shared, source-marked record with an authorized receiver is evaluated.
	shared := evolution.LearningRecord{
		ID: "task-shared", WorkspaceID: "ws", Summary: "weather task", FinalOutput: "sunny",
		Kind: evolution.RecordKindTask, Success: boolPtr(true),
		AgentID: "main", Audience: "shared", SourceProvider: "providerA", SourceModel: "modelA",
	}
	patterns, _, err := clusterer.BuildPatterns(context.Background(), "ws", []evolution.LearningRecord{shared}, nil)
	if err != nil {
		t.Fatalf("authorized cluster: %v", err)
	}
	if len(patterns) == 0 || inner.calls == 0 {
		t.Fatalf("authorized shared record was not evaluated: patterns=%d calls=%d", len(patterns), inner.calls)
	}
}

func boolPtr(v bool) *bool { return &v }

func TestAuthorizedProvider_EmptyProviderDoesNotMatchScopedEntry(t *testing.T) {
	inner := &countingReceiverProvider{}
	auth := evolution.NewAuthorizedProvider(inner, "", "gpt-4o", []string{"openai/gpt-4o"})
	if _, err := auth.Chat(
		context.Background(),
		nil,
		nil,
		"gpt-4o",
		nil,
	); !errors.Is(
		err,
		evolution.ErrLLMReceiverNotAuthorized,
	) {
		t.Fatalf("empty provider with scoped allowlist error = %v, want ErrLLMReceiverNotAuthorized", err)
	}
	if inner.calls != 0 {
		t.Fatalf("inner calls = %d, want 0", inner.calls)
	}
	rec := evolution.LearningRecord{
		AgentID: "main", Audience: "shared", SourceProvider: "", SourceModel: "gpt-4o",
	}
	if auth.AuthorizeRecord(rec) {
		t.Fatal("empty source provider must not match provider-scoped allowlist entry")
	}
}
