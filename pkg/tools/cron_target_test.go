package tools

import (
	"context"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/cron"
)

type typedStubJobExecutor struct {
	stubJobExecutor
	lastChatType      string
	publishedChatType string
}

func (s *typedStubJobExecutor) ProcessDirectWithChannelType(
	_ context.Context,
	content, sessionKey, channel, chatID, chatType string,
) (string, error) {
	s.lastPrompt = content
	s.lastKey = sessionKey
	s.lastChan = channel
	s.lastChatID = chatID
	s.lastChatType = chatType
	return s.response, s.err
}

func (s *typedStubJobExecutor) PublishResponseIfNeededWithChatType(
	_ context.Context,
	channel, chatID, chatType, sessionKey, response string,
) {
	s.publishedResp = response
	s.publishedChan = channel
	s.publishedChatID = chatID
	s.publishedChatType = chatType
	s.publishedKey = sessionKey
}

func TestCronAddJobStoresRawTargetAndChatType(t *testing.T) {
	tool := newTestCronTool(t)
	ctx := WithToolContext(context.Background(), "qq", "group:6A1B2C")
	ctx = WithToolChatKind(ctx, "group")

	result := tool.Execute(ctx, map[string]any{
		"action":        "add",
		"message":       "morning report",
		"every_seconds": float64(3600),
	})
	if result.IsError {
		t.Fatalf("add returned error: %s", result.ForLLM)
	}

	jobs := tool.cronService.ListJobs(true)
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(jobs))
	}
	if jobs[0].Payload.To != "6A1B2C" {
		t.Fatalf("payload.to = %q, want 6A1B2C", jobs[0].Payload.To)
	}
	if jobs[0].Payload.ChatType != "group" {
		t.Fatalf("payload.chat_type = %q, want group", jobs[0].Payload.ChatType)
	}
}

func TestCronAddJobRejectsGroupOutsideAllowedGroups(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Channels["qq"] = &config.Channel{
		Type:     "qq",
		Settings: config.RawNode(`{"app_id":"test","allowed_groups":["allowed-group"]}`),
	}
	if err := cfg.Channels["qq"].Decode(&config.QQSettings{}); err != nil {
		t.Fatalf("Decode() error = %v", err)
	}

	tool := newTestCronToolWithConfig(t, cfg)
	ctx := WithToolContext(context.Background(), "qq", "other-group")
	ctx = WithToolChatKind(ctx, "group")

	result := tool.Execute(ctx, map[string]any{
		"action":        "add",
		"message":       "morning report",
		"every_seconds": float64(3600),
	})
	if !result.IsError {
		t.Fatal("expected add to be rejected")
	}
	if len(tool.cronService.ListJobs(true)) != 0 {
		t.Fatal("rejected job must not be persisted")
	}
}

func TestCronExecuteJobPassesChatTypeToAgent(t *testing.T) {
	executor := &typedStubJobExecutor{}
	executor.response = "done"
	tool := newTestCronToolWithExecutorAndConfig(t, executor, config.DefaultConfig())
	tool.execTimeout = 0

	job := &cron.CronJob{
		ID: "job-1",
		Payload: cron.CronPayload{
			Kind:     "agent_turn",
			Message:  "hello",
			Channel:  "qq",
			To:       "group:6A1B2C",
			ChatType: "group",
		},
	}
	if _, err := tool.ExecuteJob(context.Background(), job); err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}
	if executor.lastChatID != "6A1B2C" {
		t.Fatalf("chat id = %q, want 6A1B2C", executor.lastChatID)
	}
	if executor.lastChatType != "group" {
		t.Fatalf("chat type = %q, want group", executor.lastChatType)
	}
	if executor.publishedChatType != "group" || executor.publishedChatID != "6A1B2C" {
		t.Fatalf(
			"published target = %s:%s (%s)",
			executor.publishedChan,
			executor.publishedChatID,
			executor.publishedChatType,
		)
	}
}
