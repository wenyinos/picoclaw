package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/heartbeat"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/state"
)

func TestProactiveChatAllowed(t *testing.T) {
	allowed := []string{"direct", "private", "DIRECT"}
	for _, ct := range allowed {
		if !proactiveChatAllowed(ct) {
			t.Errorf("chat type %q must be allowed", ct)
		}
	}
	blocked := []string{"", "unknown", "c2c", "group", "Group", "guild", "channel", "room", "public"}
	for _, ct := range blocked {
		if proactiveChatAllowed(ct) {
			t.Errorf("chat type %q must be blocked", ct)
		}
	}
}

func TestRecallStatusForOutcome(t *testing.T) {
	cases := map[heartbeat.ProactiveOutcome]string{
		heartbeat.ProactiveSent:    memstore.RecallSent,
		heartbeat.ProactiveSilent:  memstore.RecallCancelled,
		heartbeat.ProactiveUnknown: memstore.RecallUnknown,
		heartbeat.ProactiveFailed:  memstore.RecallFailed,
	}
	for outcome, want := range cases {
		if got := recallStatusForOutcome(outcome); got != want {
			t.Errorf("outcome %d: got %q want %q", outcome, got, want)
		}
	}
}

func TestBuildSilencePromptSection(t *testing.T) {
	section := buildSilencePromptSection(72)
	if !strings.Contains(section, "72 hours") {
		t.Fatalf("section must mention idle hours: %q", section)
	}
	if !strings.Contains(section, "HEARTBEAT_OK") {
		t.Fatalf("section must allow a silent answer: %q", section)
	}
}

func TestSilenceProactiveProvider_Disabled(t *testing.T) {
	al, _, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()

	section, settle := al.ProactiveRecallProvider()(context.Background())
	if section != "" || settle != nil {
		t.Fatalf("disabled provider must return nothing, got %q", section)
	}
}

func TestSilenceProactiveProvider_SharedChatSkipped(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 1}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "group", time.Now().Add(-3*time.Hour))

	section, _ := al.ProactiveRecallProvider()(context.Background())
	if section != "" {
		t.Fatalf("shared chat must not receive proactive section, got %q", section)
	}
}

func TestSilenceProactiveProvider_NotYetIdle(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 72}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-time.Hour))

	section, _ := al.ProactiveRecallProvider()(context.Background())
	if section != "" {
		t.Fatalf("recent activity must not trigger, got %q", section)
	}
}

func TestSilenceProactiveProvider_DueCreatesOnceAndSettles(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 1}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-3*time.Hour))

	provider := al.ProactiveRecallProvider()
	section, settle := provider(context.Background())
	if section == "" || settle == nil {
		t.Fatal("expected a proactive section and settle callback")
	}

	// Same-day second evaluation must be deduplicated.
	if section2, _ := provider(context.Background()); section2 != "" {
		t.Fatalf("duplicate recall must not produce a section, got %q", section2)
	}

	settle(heartbeat.ProactiveSent)

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	recalls, err := store.ListRecalls(context.Background(), memstore.DomainLegacyUnassigned, 10)
	if err != nil {
		t.Fatalf("list recalls: %v", err)
	}
	if len(recalls) != 1 {
		t.Fatalf("expected 1 recall, got %d", len(recalls))
	}
	if recalls[0].Status != memstore.RecallSent {
		t.Fatalf("expected sent status, got %q", recalls[0].Status)
	}
	if recalls[0].TriggerKind != "silence" {
		t.Fatalf("expected silence trigger, got %q", recalls[0].TriggerKind)
	}
}

// seedState writes a state.json with an old timestamp and reloads the loop's
// state manager so silence thresholds can be tested deterministically.
func seedState(t *testing.T, al *AgentLoop, workspace, lastChannel, chatType string, seen time.Time) {
	t.Helper()
	dir := filepath.Join(workspace, "state")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir state: %v", err)
	}
	data, err := json.Marshal(state.State{
		LastChannel:  lastChannel,
		LastChatType: chatType,
		Timestamp:    seen,
	})
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), data, 0o600); err != nil {
		t.Fatalf("write state: %v", err)
	}
	al.state = state.NewManager(workspace)
}

func TestProactiveRecallProvider_DueCommitment(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 72}
	// Recent activity so the silence trigger does not compete.
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-time.Hour))

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	due := time.Now().Add(-time.Hour).UnixMilli()
	if _, err := store.CreateCommitment(context.Background(), memstore.Commitment{
		Text: "提醒用户晚上吃药", Status: memstore.CommitmentConfirmed, DueAt: &due,
	}); err != nil {
		t.Fatalf("create commitment: %v", err)
	}

	section, settle := al.ProactiveRecallProvider()(context.Background())
	if !strings.Contains(section, "due promise") || !strings.Contains(section, "吃药") {
		t.Fatalf("expected due-promise section, got %q", section)
	}
	if settle == nil {
		t.Fatal("expected settle callback")
	}
	settle(heartbeat.ProactiveSent)

	recalls, err := store.ListRecalls(context.Background(), memstore.DomainLegacyUnassigned, 10)
	if err != nil || len(recalls) != 1 {
		t.Fatalf("recalls = %d, %v", len(recalls), err)
	}
	if recalls[0].TriggerKind != "commitment" || recalls[0].Status != memstore.RecallSent {
		t.Fatalf("recall = %+v", recalls[0])
	}

	// Second evaluation must not duplicate the same commitment.
	if section2, _ := al.ProactiveRecallProvider()(context.Background()); section2 != "" {
		t.Fatalf("duplicate commitment recall, got %q", section2)
	}
}

func TestProactiveRecallProvider_ScheduledCandidate(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 72}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-time.Hour))

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	past := time.Now().Add(-time.Minute).UnixMilli()
	if _, err := store.CreateRecall(context.Background(), memstore.Recall{
		Topic: "结婚纪念日", TriggerKind: "scheduled", ScheduledAt: &past,
		DedupKey: "scheduled:anniversary-1",
	}); err != nil {
		t.Fatalf("create recall: %v", err)
	}

	section, settle := al.ProactiveRecallProvider()(context.Background())
	if !strings.Contains(section, "结婚纪念日") {
		t.Fatalf("expected scheduled section, got %q", section)
	}
	settle(heartbeat.ProactiveSilent)
	recalls, _ := store.ListRecalls(context.Background(), memstore.DomainLegacyUnassigned, 10)
	if len(recalls) != 1 || recalls[0].Status != memstore.RecallCancelled {
		t.Fatalf("recall status = %+v", recalls)
	}
}

func TestProactiveRecallProvider_MoodCandidate(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 72}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-time.Hour))

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if _, err := store.CreateRecall(context.Background(), memstore.Recall{
		Topic: "mood_check", TriggerKind: "mood_check", DedupKey: "mood:oe_test",
	}); err != nil {
		t.Fatalf("create recall: %v", err)
	}
	section, settle := al.ProactiveRecallProvider()(context.Background())
	if !strings.Contains(section, "gentle check-in") {
		t.Fatalf("expected mood section, got %q", section)
	}
	settle(heartbeat.ProactiveSent)
}

func TestProactiveRecallProvider_DailyLimit(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{
		Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 1,
		ProactiveDailyLimit: 1,
	}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-3*time.Hour))

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	// One proactive message already sent today exhausts the default cap of 1.
	sent, err := store.CreateRecall(context.Background(), memstore.Recall{
		Topic: "earlier_greeting", TriggerKind: "silence", DedupKey: "earlier:today",
	})
	if err != nil {
		t.Fatalf("create recall: %v", err)
	}
	if err := store.MarkRecallStatus(context.Background(), sent.ID, memstore.RecallSent); err != nil {
		t.Fatalf("mark sent: %v", err)
	}

	section, _ := al.ProactiveRecallProvider()(context.Background())
	if section != "" {
		t.Fatalf("daily limit must suppress outreach, got %q", section)
	}
}

func TestProactiveRecallProvider_TopicCooldown(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 1}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-3*time.Hour))

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	// A silence greeting was sent yesterday: topic cooldown (3 days) applies.
	sent, err := store.CreateRecall(context.Background(), memstore.Recall{
		Topic: "silence_greeting", TriggerKind: "silence", DedupKey: "yesterday:greeting",
	})
	if err != nil {
		t.Fatalf("create recall: %v", err)
	}
	if err := store.MarkRecallStatus(context.Background(), sent.ID, memstore.RecallSent); err != nil {
		t.Fatalf("mark sent: %v", err)
	}

	section, _ := al.ProactiveRecallProvider()(context.Background())
	if section != "" {
		t.Fatalf("topic cooldown must suppress the same topic, got %q", section)
	}
}

func TestProactiveRecallProvider_MoodHighGivesSpace(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 72}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-time.Hour))

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if _, err := store.CreateRecall(context.Background(), memstore.Recall{
		Topic: "mood_check:high", TriggerKind: "mood_check", DedupKey: "mood:oe_high",
	}); err != nil {
		t.Fatalf("create recall: %v", err)
	}
	section, _ := al.ProactiveRecallProvider()(context.Background())
	if !strings.Contains(section, "give space") {
		t.Fatalf("expected high-concern section, got %q", section)
	}
	if strings.Contains(section, "gentle check-in") {
		t.Fatalf("high concern must not reuse the gentle prompt: %q", section)
	}
}

func TestMoodLevelFromTopicCompatibility(t *testing.T) {
	cases := map[string]string{
		"mood_check":      "low",
		"mood_check:low":  "low",
		"mood_check:high": "high",
		"silence":         "",
	}
	for topic, want := range cases {
		if got := moodLevelFromTopic(topic); got != want {
			t.Fatalf("moodLevelFromTopic(%q) = %q, want %q", topic, got, want)
		}
	}
	if moodRecallTopic("HIGH") != "mood_check:high" || moodRecallTopic("") != "mood_check:low" {
		t.Fatalf("moodRecallTopic mapping drifted")
	}
}

func TestProactiveRecallProvider_UnknownChatTypeFailsClosed(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 1}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "", time.Now().Add(-3*time.Hour))
	if section, _ := al.ProactiveRecallProvider()(context.Background()); section != "" {
		t.Fatalf("unknown chat type must not receive proactive section: %q", section)
	}
}

func TestProactiveRecallFailedDeliveryRetriesWithBackoffAndLimit(t *testing.T) {
	oldBackoff := recallRetryBackoff
	recallRetryBackoff = 0
	t.Cleanup(func() { recallRetryBackoff = oldBackoff })

	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 72}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-time.Hour))
	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(-time.Hour).UnixMilli()
	if _, err := store.CreateCommitment(context.Background(), memstore.Commitment{
		Text: "提醒用户吃药", Status: memstore.CommitmentConfirmed, DueAt: &due,
	}); err != nil {
		t.Fatal(err)
	}
	provider := al.ProactiveRecallProvider()
	section, settle := provider(context.Background())
	if section == "" || settle == nil {
		t.Fatal("expected initial due commitment section")
	}
	settle(heartbeat.ProactiveFailed)
	for attempt := 1; attempt <= maxRecallRetries; attempt++ {
		sec, st := provider(context.Background())
		if sec == "" || st == nil {
			t.Fatalf("retry %d did not produce a section", attempt)
		}
		recalls, _ := store.ListRecalls(context.Background(), memstore.DomainLegacyUnassigned, 10)
		if len(recalls) != 1 || recalls[0].TargetRef != "retry:"+strconv.Itoa(attempt) {
			t.Fatalf("retry %d recall = %+v", attempt, recalls)
		}
		st(heartbeat.ProactiveFailed)
	}
	if extra, _ := provider(context.Background()); extra != "" {
		t.Fatalf("retry limit exceeded: %q", extra)
	}
	recalls, _ := store.ListRecalls(context.Background(), memstore.DomainLegacyUnassigned, 10)
	if len(recalls) != 1 || recalls[0].Status != memstore.RecallFailed {
		t.Fatalf("final recall = %+v", recalls)
	}
}

func TestProactiveRecallFailedDeliveryBacksOff(t *testing.T) {
	oldBackoff := recallRetryBackoff
	recallRetryBackoff = time.Hour
	t.Cleanup(func() { recallRetryBackoff = oldBackoff })

	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 72}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-time.Hour))
	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(-time.Hour).UnixMilli()
	if _, err := store.CreateCommitment(context.Background(), memstore.Commitment{
		Text: "提醒用户喝水", Status: memstore.CommitmentConfirmed, DueAt: &due,
	}); err != nil {
		t.Fatal(err)
	}
	provider := al.ProactiveRecallProvider()
	section, settle := provider(context.Background())
	if section == "" {
		t.Fatal("expected initial due commitment section")
	}
	settle(heartbeat.ProactiveFailed)
	retrySection, retrySettle := provider(context.Background())
	if retrySection == "" || retrySettle == nil {
		t.Fatal("expected first retry section")
	}
	retrySettle(heartbeat.ProactiveFailed)
	if blocked, _ := provider(context.Background()); blocked != "" {
		t.Fatalf("retry fired before backoff elapsed: %q", blocked)
	}
}

func TestNextAnniversaryDistanceAndParsing(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, loc)
	year, days := nextAnniversaryDistance(now, time.January, 1)
	if year != 2027 || days != 2 {
		t.Fatalf("cross-year = (%d, %d), want (2027, 2)", year, days)
	}

	eCN := memstore.Entry{Predicate: "日期", Text: "好朋友的生日是 1月1日"}
	if !isAnniversaryEntry(eCN) {
		t.Fatal("expected Chinese birthday entry to match")
	}
	m, d, ok := parseAnniversaryMonthDay(eCN, loc)
	if !ok || m != time.January || d != 1 {
		t.Fatalf("parse CN = (%v, %d, %v), want (Jan, 1, true)", m, d, ok)
	}

	eMD := memstore.Entry{Predicate: "anniversary", Value: "05-20"}
	if !isAnniversaryEntry(eMD) {
		t.Fatal("expected anniversary predicate to match")
	}
	m, d, ok = parseAnniversaryMonthDay(eMD, loc)
	if !ok || m != time.May || d != 20 {
		t.Fatalf("parse MM-DD = (%v, %d, %v), want (May, 20, true)", m, d, ok)
	}
}

func TestAnniversaryProactiveTriggersWithinWindowAndDedupsByYear(t *testing.T) {
	workspace := t.TempDir()
	store, err := memstore.OpenForWorkspace(workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	if _, err := store.Add(context.Background(), memstore.AddInput{
		Text:      "小明的生日是 1995-01-01",
		Realm:     memstore.RealmReal,
		Layer:     memstore.LayerProfile,
		Audience:  "private",
		Predicate: "birthday",
		Value:     "1995-01-01",
		DomainID:  memstore.DomainLegacyUnassigned,
	}); err != nil {
		t.Fatal(err)
	}

	recalls, err := store.ListRecalls(context.Background(), memstore.DomainLegacyUnassigned, 20)
	if err != nil {
		t.Fatal(err)
	}
	section, settle := anniversaryProactive(
		context.Background(), store, memstore.DomainLegacyUnassigned, recalls, now, 3, 3)
	if section == "" || settle == nil {
		t.Fatal("expected anniversary reminder inside 3-day cross-year window")
	}
	if !strings.Contains(section, "in 2 day(s)") {
		t.Fatalf("section = %q, want 'in 2 day(s)'", section)
	}
	settle(heartbeat.ProactiveSent)

	recalls, _ = store.ListRecalls(context.Background(), memstore.DomainLegacyUnassigned, 20)
	if len(recalls) != 1 || recalls[0].DedupKey == "" || !strings.HasSuffix(recalls[0].DedupKey, ":2027") {
		t.Fatalf("recalls = %+v, want :2027 dedup key", recalls)
	}
	if dup, _ := anniversaryProactive(
		context.Background(), store, memstore.DomainLegacyUnassigned, recalls, now, 3, 3); dup != "" {
		t.Fatalf("duplicate anniversary reminder fired: %q", dup)
	}
}

func TestProactiveRecallForDestProvider_RespectsQuietHoursAndDomainIsolation(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{
		Enabled:                true,
		ProactiveRecallEnabled: true,
		ProactiveSilenceHours:  72,
		DomainRoutes: []config.DomainRoute{
			{Channel: "telegram", ChatID: "1", DomainID: "dom-a"},
			{Channel: "discord", ChatID: "2", DomainID: "dom-b"},
		},
	}
	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(-time.Hour).UnixMilli()
	if _, err := store.CreateCommitment(context.Background(), memstore.Commitment{
		DomainID: "dom-a",
		Text:     "域A承诺",
		Status:   memstore.CommitmentConfirmed,
		DueAt:    &due,
	}); err != nil {
		t.Fatal(err)
	}

	// Quiet hours covering all day must block direct calls too.
	cfg.Heartbeat.QuietHours = &config.QuietHoursConfig{Enabled: true, Start: "00:00", End: "23:59", Timezone: "UTC"}
	if s, _ := al.ProactiveRecallForDestProvider()(context.Background(), heartbeat.Destination{
		Channel: "telegram", ChatID: "1", ChatType: "direct",
	}); s != "" {
		t.Fatalf("quiet hours did not block proactive recall: %q", s)
	}
	cfg.Heartbeat.QuietHours = nil

	// dom-b must not see dom-a's commitment.
	if s, _ := al.ProactiveRecallForDestProvider()(context.Background(), heartbeat.Destination{
		Channel: "discord", ChatID: "2", ChatType: "direct",
	}); s != "" {
		t.Fatalf("dom-b leaked dom-a commitment: %q", s)
	}
	// dom-a must see its own commitment.
	s, settle := al.ProactiveRecallForDestProvider()(context.Background(), heartbeat.Destination{
		Channel: "telegram", ChatID: "1", ChatType: "direct",
	})
	if s == "" || settle == nil || !strings.Contains(s, "域A承诺") {
		t.Fatalf("dom-a section = %q, want 域A承诺", s)
	}
}
