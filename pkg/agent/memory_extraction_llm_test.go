package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/providers"
)

type scriptedProvider struct {
	content string
}

func (p *scriptedProvider) Chat(
	ctx context.Context,
	messages []providers.Message,
	tools []providers.ToolDefinition,
	model string,
	opts map[string]any,
) (*providers.LLMResponse, error) {
	return &providers.LLMResponse{Content: p.content, ToolCalls: []providers.ToolCall{}}, nil
}

func (p *scriptedProvider) GetDefaultModel() string { return "scripted-model" }

func TestParseLLMExtractionResponse(t *testing.T) {
	result, err := parseLLMExtractionResponse("```json\n" +
		`{"candidates":[{"text":"用户喜欢乌龙茶","subject":"user","predicate":"preference","facet":"饮品","layer":"profile","importance":0.8,"confidence":0.9},{"text":"用户上周去杭州","layer":"episodic","importance":0.5,"confidence":0.6}],"mood_concern":"HIGH"}` +
		"\n```")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(result.Candidates))
	}
	if result.MoodConcern != "high" {
		t.Fatalf("mood = %q, want high", result.MoodConcern)
	}

	if _, err := parseLLMExtractionResponse("not json at all"); err == nil {
		t.Fatal("expected parse error for garbage output")
	}
}

func TestParseLLMExtractionResponseTrimsCandidates(t *testing.T) {
	raw := `{"candidates":[` + strings.Repeat(`{"text":"x","layer":"profile"},`, 8) + `{}],"mood_concern":"none"}`
	result, err := parseLLMExtractionResponse(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Candidates) > extractionMaxCandidates {
		t.Fatalf("candidates = %d, want <= %d", len(result.Candidates), extractionMaxCandidates)
	}
}

func TestBuildExtractionMessages(t *testing.T) {
	msgs := buildExtractionMessages("我养了一只猫叫团子")
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want 2", len(msgs))
	}
	if !strings.Contains(msgs[0].Content, "JSON") {
		t.Fatal("system prompt must define the JSON contract")
	}
	if !strings.Contains(msgs[1].Content, "团子") {
		t.Fatal("user message must carry the source text")
	}
}

func TestRunExtractionJobs_LLMPath(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, AutoExtract: true, LLMExtractionEnabled: true}

	agent := al.agentForSession("llm-worker-session")
	if agent == nil {
		t.Fatal("no agent for session")
	}
	agent.Provider = &scriptedProvider{
		content: `{"candidates":[{"text":"用户喜欢喝乌龙茶","layer":"profile","importance":0.8,"confidence":0.9}],"mood_concern":"none"}`,
	}
	agent.Sessions.AddMessage("llm-worker-session", "user", "我真的很喜欢喝乌龙茶")

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	source := memstore.ExtractSource{
		EventID:    memstore.BuildOriginEventID("pico", "llm-worker-session", "m1", "user"),
		SessionKey: "llm-worker-session", MessageID: "m1", DomainID: memstore.DomainLegacyUnassigned,
	}
	if _, err := store.EnqueueExtractionJob(context.Background(), source, "我真的很喜欢喝乌龙茶"); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	al.runExtractionJobs(context.Background())

	entries, err := store.SearchEntries(context.Background(), memstore.SearchOptions{
		Query: "乌龙茶", DomainID: memstore.DomainLegacyUnassigned, Channel: "pico", Limit: 10,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected LLM-extracted entry")
	}
}

func TestRunExtractionJobs_LLMFallbackToRules(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, AutoExtract: true, LLMExtractionEnabled: true}

	agent := al.agentForSession("fallback-session")
	if agent == nil {
		t.Fatal("no agent for session")
	}
	agent.Provider = &scriptedProvider{content: "sorry, I cannot comply"}
	userText := "以后叫我小林"
	agent.Sessions.AddMessage("fallback-session", "user", userText)

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	source := memstore.ExtractSource{
		EventID:    memstore.BuildOriginEventID("pico", "fallback-session", "m1", "user"),
		SessionKey: "fallback-session", MessageID: "m1", DomainID: memstore.DomainLegacyUnassigned,
	}
	if _, err := store.EnqueueExtractionJob(context.Background(), source, userText); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	al.runExtractionJobs(context.Background())

	entries, err := store.SearchEntries(context.Background(), memstore.SearchOptions{
		Query: "小林", DomainID: memstore.DomainLegacyUnassigned, Channel: "pico", Limit: 10,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected rule-based fallback entry after LLM parse failure")
	}
}

func TestRunExtractionJobs_CreatesMoodRecall(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{
		Enabled: true, AutoExtract: true, LLMExtractionEnabled: true,
		ProactiveRecallEnabled: true,
	}

	agent := al.agentForSession("mood-session")
	if agent == nil {
		t.Fatal("no agent for session")
	}
	agent.Provider = &scriptedProvider{content: `{"candidates":[],"mood_concern":"high"}`}
	userText := "今天真的撑不住了，好累"
	agent.Sessions.AddMessage("mood-session", "user", userText)

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	source := memstore.ExtractSource{
		EventID:    memstore.BuildOriginEventID("pico", "mood-session", "m1", "user"),
		SessionKey: "mood-session", MessageID: "m1", DomainID: memstore.DomainLegacyUnassigned,
	}
	if _, err := store.EnqueueExtractionJob(context.Background(), source, userText); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	al.runExtractionJobs(context.Background())

	recalls, err := store.ListRecalls(context.Background(), memstore.DomainLegacyUnassigned, 10)
	if err != nil {
		t.Fatalf("list recalls: %v", err)
	}
	if len(recalls) != 1 {
		t.Fatalf("recalls = %d, want 1 mood check", len(recalls))
	}
	if recalls[0].TriggerKind != "mood_check" || recalls[0].Status != memstore.RecallCandidate {
		t.Fatalf("recall = %+v", recalls[0])
	}
}

func TestParseLLMExtractionResponse_MilestoneAndFlexibleEmotion(t *testing.T) {
	raw := `{"candidates":[{"text":"第一次深夜长谈","layer":"episodic","milestone_kind":"first_deep_talk","milestone_at":"1765000000000"}],"mood_concern":"none","user_valence":"0.7","user_arousal":0.8}`
	res, err := parseLLMExtractionResponse(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if res.UserValence != 0.7 || res.UserArousal != 0.8 {
		t.Fatalf("emotion = %v/%v", res.UserValence, res.UserArousal)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].MilestoneKind != "first_deep_talk" {
		t.Fatalf("candidates = %+v", res.Candidates)
	}
	if res.Candidates[0].MilestoneAt == nil || *res.Candidates[0].MilestoneAt != 1765000000000 {
		t.Fatalf("milestone_at = %+v", res.Candidates[0].MilestoneAt)
	}

	// A malformed optional field must not invalidate the whole response.
	res, err = parseLLMExtractionResponse(`{"candidates":[],"user_valence":"abc","user_arousal":null}`)
	if err != nil {
		t.Fatalf("malformed optional field killed parse: %v", err)
	}
	if res.UserValence != 0 || res.UserArousal != 0 {
		t.Fatalf("malformed optional values = %v/%v", res.UserValence, res.UserArousal)
	}
}

func TestExtractWithLLM_EgressDeniedBeforeProviderCall(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{
		Enabled:               true,
		AutoExtract:           true,
		LLMExtractionEnabled:  true,
		AllowedChatRecipients: []string{"openai/allowed-model"},
	}

	agent := al.agentForSession("extract-denied-session")
	if agent == nil {
		t.Fatal("no agent for session")
	}
	counting := &egressCountingProvider{}
	agent.Provider = counting
	agent.Candidates = []providers.FallbackCandidate{
		{Provider: "openai", Model: "denied-model"},
	}

	_, _, err := al.extractWithLLM(context.Background(), agent, "我喜欢喝乌龙茶")
	if !errors.Is(err, ErrMemoryEgressDenied) {
		t.Fatalf("extractWithLLM error = %v, want ErrMemoryEgressDenied", err)
	}
	if counting.calls != 0 {
		t.Fatalf("extractWithLLM reached provider %d times, want 0", counting.calls)
	}
}

func TestBuildExtractionMessagesAt_InjectsReferenceTimeAndTimezone(t *testing.T) {
	ref := time.Date(2026, 11, 4, 10, 30, 0, 0, time.UTC)
	msgs := buildExtractionMessagesAt("我下周五出差", ref, "Asia/Shanghai")
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want 2", len(msgs))
	}
	sys := msgs[0].Content
	if !strings.Contains(sys, "2026-11-04T18:30:00+08:00") {
		t.Fatalf("system prompt missing localized reference time: %s", sys)
	}
	if !strings.Contains(sys, "Asia/Shanghai") {
		t.Fatalf("system prompt missing timezone: %s", sys)
	}
	for _, field := range []string{"event_at_iso", "event_start_iso", "event_end_iso", "event_time_precision", "event_timezone"} {
		if !strings.Contains(sys, field) {
			t.Fatalf("system prompt missing field %q", field)
		}
	}
}

func TestParseLLMExtractionResponse_EventTimeISOFields(t *testing.T) {
	raw := `{"candidates":[{"text":"用户去杭州出差","layer":"episodic","importance":0.8,"confidence":0.9,"event_at_iso":"2026-11-05","event_start_iso":"2026-11-05","event_end_iso":"2026-11-08","event_time_precision":"range","event_timezone":"Asia/Shanghai"}],"mood_concern":"none"}`
	res, err := parseLLMExtractionResponse(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(res.Candidates) != 1 {
		t.Fatalf("candidates = %d, want 1", len(res.Candidates))
	}
	c := res.Candidates[0]
	if c.EventAtISO != "2026-11-05" || c.EventStartISO != "2026-11-05" || c.EventEndISO != "2026-11-08" {
		t.Fatalf("iso fields = %+v", c)
	}
	if c.EventTimePrecision != "range" || c.EventTimezone != "Asia/Shanghai" {
		t.Fatalf("precision/tz = %q/%q", c.EventTimePrecision, c.EventTimezone)
	}
}
