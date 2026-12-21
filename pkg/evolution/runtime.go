package evolution

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
)

var ErrApplyDraftFailed = errors.New("apply draft failed")

type RuntimeOptions struct {
	Config              config.EvolutionConfig
	Now                 func() time.Time
	Store               *Store
	Organizer           *Organizer
	PatternClusterer    PatternClusterer
	SuccessJudge        SuccessJudge
	SkillsRecaller      *SkillsRecaller
	DraftGenerator      DraftGenerator
	GeneratorFactory    func(workspace string) DraftGenerator
	SuccessJudgeFactory func(workspace string) SuccessJudge
	Applier             *Applier
	ApplierFactory      func(workspace string) *Applier
}

type Runtime struct {
	cfg                 config.EvolutionConfig
	mu                  sync.Mutex
	now                 func() time.Time
	writer              *CaseWriter
	store               *Store
	organizer           *Organizer
	patternClusterer    PatternClusterer
	successJudge        SuccessJudge
	skillsRecaller      *SkillsRecaller
	draftGenerator      DraftGenerator
	generatorFactory    func(workspace string) DraftGenerator
	successJudgeFactory func(workspace string) SuccessJudge
	applier             *Applier
	applierFactory      func(workspace string) *Applier
}

type TurnCaseInput struct {
	Workspace             string
	WorkspaceID           string
	TurnID                string
	SessionKey            string
	AgentID               string
	Status                string
	UserMessage           string
	FinalContent          string
	ToolKinds             []string
	ToolExecutions        []ToolExecutionRecord
	ActiveSkillNames      []string
	AttemptedSkillNames   []string
	FinalSuccessfulPath   []string
	SkillContextSnapshots []SkillContextSnapshot
	Channel               string
	ChatType              string
	SourceProvider        string
	SourceModel           string
}

func NewRuntime(opts RuntimeOptions) (*Runtime, error) {
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	organizer := opts.Organizer
	if organizer == nil {
		organizer = NewOrganizer(OrganizerOptions{
			MinCaseCount:   opts.Config.EffectiveMinTaskCount(),
			MinSuccessRate: opts.Config.EffectiveMinSuccessRatio(),
			Now:            now,
		})
	}

	patternClusterer := opts.PatternClusterer
	if patternClusterer == nil {
		patternClusterer = NewHeuristicPatternClusterer(opts.Config.EffectiveMinTaskCount(), now)
	}

	return &Runtime{
		cfg:                 opts.Config,
		now:                 now,
		store:               opts.Store,
		organizer:           organizer,
		patternClusterer:    patternClusterer,
		successJudge:        opts.SuccessJudge,
		skillsRecaller:      opts.SkillsRecaller,
		draftGenerator:      opts.DraftGenerator,
		generatorFactory:    opts.GeneratorFactory,
		successJudgeFactory: opts.SuccessJudgeFactory,
		applier:             opts.Applier,
		applierFactory:      opts.ApplierFactory,
	}, nil
}

func (rt *Runtime) FinalizeTurn(ctx context.Context, input TurnCaseInput) error {
	if rt == nil || !rt.cfg.Enabled || input.Workspace == "" || shouldSkipLearningRecord(input) {
		return nil
	}

	success := input.Status == "completed"
	usedSkillNames := buildUsedSkillNames(input)
	workspaceID := input.Workspace
	createdAt := rt.now()

	audience := deriveEvolutionAudience(input.Channel, input.ChatType)
	record := LearningRecord{
		ID:             buildTaskRecordID(input, createdAt),
		Kind:           RecordKindTask,
		WorkspaceID:    workspaceID,
		CreatedAt:      createdAt,
		SessionKey:     input.SessionKey,
		Summary:        buildRecordSummary(input),
		FinalOutput:    summarizeText(input.FinalContent, 1200),
		Status:         RecordStatus("new"),
		Success:        &success,
		UsedSkillNames: append([]string(nil), usedSkillNames...),
		AgentID:        strings.TrimSpace(input.AgentID),
		Audience:       audience,
		Private:        audience == "private" || audience == "unknown",
		SourceProvider: strings.TrimSpace(input.SourceProvider),
		SourceModel:    strings.TrimSpace(input.SourceModel),
	}

	paths := NewPaths(input.Workspace, rt.cfg.StateDir)

	rt.mu.Lock()
	if rt.writer == nil || rt.writer.paths.RootDir != paths.RootDir {
		rt.writer = NewCaseWriter(paths)
	}
	writer := rt.writer
	rt.mu.Unlock()

	if err := writer.AppendCase(ctx, record); err != nil {
		return err
	}

	if err := rt.recordSkillUsage(input, success); err != nil {
		return err
	}

	logger.DebugCF("evolution", "Recorded hot path learning record", map[string]any{
		"workspace":   input.Workspace,
		"turn_id":     input.TurnID,
		"success":     success,
		"used_skills": len(record.UsedSkillNames),
	})
	return nil
}

func deriveEvolutionAudience(channel, chatType string) string {
	if strings.EqualFold(strings.TrimSpace(channel), "cli") {
		return "local"
	}
	switch strings.ToLower(strings.TrimSpace(chatType)) {
	case "direct", "private":
		return "private"
	case "group", "guild", "channel", "public", "room", "channel_group", "thread", "topic":
		return "shared"
	default:
		return "unknown"
	}
}

func buildTaskRecordID(input TurnCaseInput, createdAt time.Time) string {
	base := strings.TrimSpace(input.TurnID)
	if base == "" {
		base = "turn"
	}
	base = validSkillNameOrEmpty(base)
	if base == "" {
		base = "turn"
	}
	seed := strings.Join([]string{
		input.Workspace,
		input.SessionKey,
		input.AgentID,
		input.TurnID,
		createdAt.UTC().Format(time.RFC3339Nano),
	}, "\x00")
	sum := sha1.Sum([]byte(seed))
	return base + "-" + hex.EncodeToString(sum[:6])
}

func buildRecordSummary(input TurnCaseInput) string {
	if goal := summarizeText(input.UserMessage, 160); goal != "" {
		return goal
	}
	return fmt.Sprintf("turn %s finished with status=%s", input.TurnID, input.Status)
}

func summarizeText(text string, maxLen int) string {
	text = strings.TrimSpace(text)
	if text == "" || maxLen <= 0 {
		return text
	}
	if utf8.RuneCountInString(text) <= maxLen {
		return text
	}
	if maxLen <= 3 {
		runes := []rune(text)
		return string(runes[:maxLen])
	}
	runes := []rune(text)
	return string(runes[:maxLen-3]) + "..."
}

func buildUsedSkillNames(input TurnCaseInput) []string {
	if final := uniqueTrimmedNames(input.FinalSuccessfulPath); len(final) > 0 {
		return final
	}
	out := make([]string, 0)
	for _, exec := range input.ToolExecutions {
		if !exec.Success {
			continue
		}
		out = append(out, exec.SkillNames...)
	}
	return uniqueTrimmedNames(out)
}

func shouldSkipLearningRecord(input TurnCaseInput) bool {
	if strings.EqualFold(strings.TrimSpace(input.SessionKey), "heartbeat") {
		return true
	}
	return false
}

func uniqueTrimmedNames(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (rt *Runtime) RunColdPathOnce(ctx context.Context, workspace string) error {
	if rt == nil || !rt.cfg.Enabled || workspace == "" {
		return nil
	}

	mode := rt.cfg.EffectiveMode()
	runID := fmt.Sprintf("%d", rt.now().UnixNano())
	if mode == "" || mode == "observe" {
		logger.DebugCF("evolution", "Skipped cold path run", map[string]any{
			"workspace": workspace,
			"mode":      mode,
			"run_id":    runID,
		})
		return nil
	}

	logger.InfoCF("evolution", "Started cold path run", map[string]any{
		"workspace": workspace,
		"mode":      mode,
		"run_id":    runID,
	})

	store := rt.storeForWorkspace(workspace)
	taskRecords, err := store.LoadTaskRecords()
	if err != nil {
		return err
	}
	patternRecords, err := store.LoadPatternRecords()
	if err != nil {
		return err
	}
	logger.DebugCF("evolution", "Loaded evolution records", map[string]any{
		"workspace":     workspace,
		"task_count":    len(taskRecords),
		"pattern_count": len(patternRecords),
		"run_id":        runID,
	})

	admittedCount := 0
	newRuleCount := 0
	if rt.patternClusterer != nil {
		recordsForOrganizer, evidenceRecordsForOrganizer, judgedUpdates, inputErr := rt.recordsForColdPathInputs(
			ctx,
			workspace,
			taskRecords,
		)
		if inputErr != nil {
			return inputErr
		}
		if len(judgedUpdates) > 0 {
			if saveErr := store.SaveTaskJudgeResults(judgedUpdates); saveErr != nil {
				return saveErr
			}
			taskRecords = applyJudgeUpdates(taskRecords, judgedUpdates)
		}
		recordsForOrganizer = rt.filterRecordsByMinSuccessRatio(
			workspace,
			evidenceRecordsForOrganizer,
			recordsForOrganizer,
		)
		admittedCount = countTaskLearningRecords(recordsForOrganizer)
		logger.DebugCF("evolution", "Admitted task records for cold path", map[string]any{
			"workspace":       workspace,
			"admitted_tasks":  admittedCount,
			"organizer_input": len(recordsForOrganizer),
			"task_ids":        joinRecordIDs(recordsForOrganizer),
			"run_id":          runID,
		})
		var rules []LearningRecord
		var clusteredTaskIDs []string
		if clusterer, ok := rt.patternClusterer.(evidencePatternClusterer); ok {
			rules, clusteredTaskIDs, err = clusterer.BuildPatternsWithEvidence(
				ctx,
				workspace,
				recordsForOrganizer,
				evidenceRecordsForOrganizer,
				patternRecords,
				rt.cfg.EffectiveMinSuccessRatio(),
			)
		} else {
			rules, clusteredTaskIDs, err = rt.patternClusterer.BuildPatterns(
				ctx,
				workspace,
				recordsForOrganizer,
				patternRecords,
			)
		}
		if err != nil {
			return err
		}
		newRuleCount = countNewPatterns(patternRecords, rules, workspace)
		logger.DebugCF("evolution", "Built learning patterns", map[string]any{
			"workspace":      workspace,
			"pattern_count":  len(rules),
			"new_patterns":   newRuleCount,
			"admitted_tasks": admittedCount,
			"patterns":       summarizePatternRecords(rules),
			"run_id":         runID,
		})
		if len(rules) > 0 {
			merged := mergePatternRecords(patternRecords, rules, workspace)
			if mergeErr := store.MergePatternRecords(rules); mergeErr != nil {
				return mergeErr
			}
			patternRecords = merged
		}
		if len(clusteredTaskIDs) > 0 {
			if markErr := markTaskRecordsClustered(store, clusteredTaskIDs); markErr != nil {
				return markErr
			}
		}
	}

	generator := rt.draftGeneratorForWorkspace(workspace)
	if generator == nil {
		logger.DebugCF("evolution", "Skipped drafting because no draft generator is available", map[string]any{
			"workspace": workspace,
			"run_id":    runID,
		})
		return rt.runLifecycleMaintenance(workspace, store, runID)
	}

	recaller := rt.skillsRecallerForWorkspace(workspace)
	applier := rt.applierForWorkspace(workspace)
	readyRules := filterReadyRules(patternRecords, workspace)
	readyRules = enrichReadyRulesForDrafts(readyRules, taskRecords)
	if len(readyRules) == 0 {
		logger.DebugCF("evolution", "Finished cold path run without ready patterns", map[string]any{
			"workspace":      workspace,
			"record_count":   len(taskRecords),
			"new_patterns":   newRuleCount,
			"admitted_tasks": admittedCount,
			"run_id":         runID,
		})
		return rt.runLifecycleMaintenance(workspace, store, runID)
	}

	existingDrafts, err := store.LoadDrafts()
	if err != nil {
		return err
	}
	readyRuleByID := make(map[string]LearningRecord, len(readyRules))
	for _, rule := range readyRules {
		readyRuleByID[rule.ID] = rule
	}
	appliedExistingDrafts := 0
	changedExistingDrafts := false
	var dirtyExistingDrafts []SkillDraft
	for _, draft := range existingDrafts {
		if draft.WorkspaceID != workspace || draft.Status != DraftStatusCandidate {
			continue
		}
		rule, ok := readyRuleByID[draft.SourceRecordID]
		if !ok {
			logger.DebugCF(
				"evolution",
				"Skipped existing candidate draft because its source pattern is not ready",
				map[string]any{
					"workspace":        workspace,
					"draft_id":         draft.ID,
					"source_record_id": draft.SourceRecordID,
					"run_id":           runID,
				},
			)
			continue
		}
		matches, recallErr := recaller.RecallSimilarSkills(rule)
		if recallErr != nil {
			return recallErr
		}
		draft.MatchedSkillRefs = collectSkillRefs(matches)
		var normalizationNotes []string
		evidence := draftEvidenceForRule(rule, taskRecords)
		draft, normalizationNotes = rt.normalizeDraftForWorkspace(workspace, rule, matches, evidence, draft)
		review := ReviewDraft(draft)
		draft.Status = review.Status
		draft.ReviewNotes = appendUniqueStrings(draft.ReviewNotes, append(review.ReviewNotes, normalizationNotes...)...)
		draft.ScanFindings = appendUniqueStrings(draft.ScanFindings, review.Findings...)
		changedExistingDrafts = true
		if draft.Status != DraftStatusCandidate || mode != "apply" || applier == nil {
			dirtyExistingDrafts = append(dirtyExistingDrafts, draft)
			continue
		}
		updatedDraft, applyErr := rt.applyCandidateDraft(ctx, workspace, store, applier, draft, runID)
		if applyErr != nil {
			return applyErr
		}
		if updatedDraft.Status == DraftStatusAccepted {
			appliedExistingDrafts++
			changedExistingDrafts = true
		}
	}
	if len(dirtyExistingDrafts) > 0 {
		if saveErr := store.SaveDrafts(dirtyExistingDrafts); saveErr != nil {
			return saveErr
		}
	}
	if changedExistingDrafts {
		existingDrafts, err = store.LoadDrafts()
		if err != nil {
			return err
		}
	}
	existingBySource := existingDraftSourceSet(existingDrafts, workspace)
	logger.DebugCF("evolution", "Selected ready patterns for drafting", map[string]any{
		"workspace":            workspace,
		"ready_patterns":       len(readyRules),
		"existing_draft_count": len(existingBySource),
		"applied_existing":     appliedExistingDrafts,
		"ready_pattern_ids":    joinRecordIDs(readyRules),
		"ready_patterns_info":  summarizePatternRecords(readyRules),
		"run_id":               runID,
	})

	processedRules := 0
	var dirtyNewDrafts []SkillDraft
	flushDirtyNewDrafts := func() error {
		if len(dirtyNewDrafts) == 0 {
			return nil
		}
		saveErr := store.SaveDrafts(dirtyNewDrafts)
		if saveErr == nil {
			dirtyNewDrafts = nil
		}
		return saveErr
	}
	flushDirtyNewDraftsBestEffort := func() {
		if saveErr := flushDirtyNewDrafts(); saveErr != nil {
			logger.WarnCF("evolution", "Failed to flush queued skill drafts before early return", map[string]any{
				"workspace": workspace,
				"count":     len(dirtyNewDrafts),
				"error":     saveErr.Error(),
				"run_id":    runID,
			})
		}
	}
	for _, rule := range readyRules {
		select {
		case <-ctx.Done():
			flushDirtyNewDraftsBestEffort()
			return ctx.Err()
		default:
		}

		if _, exists := existingBySource[rule.ID]; exists {
			logger.DebugCF(
				"evolution",
				"Skipped pattern because a non-quarantined draft already exists",
				map[string]any{
					"workspace":    workspace,
					"pattern_id":   rule.ID,
					"pattern_info": summarizePatternRecord(rule),
					"run_id":       runID,
				},
			)
			continue
		}

		evidence := draftEvidenceForRule(rule, taskRecords)
		rule = enrichRuleWithDraftEvidence(rule, evidence)
		matches, err := recaller.RecallSimilarSkills(rule)
		if err != nil {
			flushDirtyNewDraftsBestEffort()
			return err
		}
		logger.DebugCF("evolution", "Generating skill draft", map[string]any{
			"workspace":           workspace,
			"pattern_id":          rule.ID,
			"matched_skill_count": len(matches),
			"pattern_info":        summarizePatternRecord(rule),
			"run_id":              runID,
		})

		draft, err := generateDraftWithEvidence(ctx, generator, rule, matches, evidence)
		if err != nil {
			flushDirtyNewDraftsBestEffort()
			return err
		}

		draft = rt.finalizeDraft(workspace, rule, matches, evidence, draft)
		draftSaved := false
		logger.DebugCF("evolution", "Finalized skill draft", map[string]any{
			"workspace":    workspace,
			"pattern_id":   rule.ID,
			"draft_id":     draft.ID,
			"target_skill": draft.TargetSkillName,
			"change_kind":  string(draft.ChangeKind),
			"status":       string(draft.Status),
			"run_id":       runID,
		})
		if mode == "apply" && applier != nil && draft.Status == DraftStatusCandidate {
			var err error
			draft, err = rt.applyCandidateDraft(ctx, workspace, store, applier, draft, runID)
			if err != nil {
				flushDirtyNewDraftsBestEffort()
				return err
			}
			draftSaved = true
		}

		if !draftSaved {
			dirtyNewDrafts = append(dirtyNewDrafts, draft)
		}
		logger.DebugCF("evolution", "Queued skill draft for save", map[string]any{
			"workspace":    workspace,
			"draft_id":     draft.ID,
			"target_skill": draft.TargetSkillName,
			"status":       string(draft.Status),
			"run_id":       runID,
		})
		existingBySource[rule.ID] = struct{}{}
		processedRules++
	}
	if err := flushDirtyNewDrafts(); err != nil {
		return err
	}

	logger.InfoCF("evolution", "Finished cold path run", map[string]any{
		"workspace":          workspace,
		"ready_patterns":     len(readyRules),
		"processed_patterns": processedRules,
		"new_patterns":       newRuleCount,
		"run_id":             runID,
	})
	return rt.runLifecycleMaintenance(workspace, store, runID)
}

func (rt *Runtime) recordsForColdPathInputs(
	ctx context.Context,
	workspace string,
	records []LearningRecord,
) ([]LearningRecord, []LearningRecord, []LearningRecord, error) {
	admitted := make([]LearningRecord, 0, len(records))
	evidence := make([]LearningRecord, 0, len(records))
	var judgedUpdates []LearningRecord
	judge := rt.successJudgeForWorkspace(workspace)

	for _, record := range records {
		if !isTaskRecordKind(record.Kind) || record.WorkspaceID != workspace {
			continue
		}
		if reason := coldPathEvidenceRejectReason(record); reason != "" {
			logger.DebugCF("evolution", "Rejected task record for cold path", map[string]any{
				"workspace": workspace,
				"record_id": record.ID,
				"reason":    reason,
			})
			continue
		}

		evidenceRecord := record
		if !record.SuccessJudged && record.Success != nil && *record.Success && judge != nil {
			decision, err := judge.JudgeTaskRecord(ctx, record)
			if err != nil {
				return nil, nil, nil, err
			}
			judgedSuccess := decision.Success
			evidenceRecord.Success = &judgedSuccess
			evidenceRecord.SuccessJudged = true
			evidenceRecord.SuccessJudgeReason = strings.TrimSpace(decision.Reason)
			judgedUpdates = append(judgedUpdates, evidenceRecord)
			if !decision.Success {
				logger.DebugCF("evolution", "Rejected task record by success judge", map[string]any{
					"workspace": workspace,
					"record_id": record.ID,
					"reason":    evidenceRecord.SuccessJudgeReason,
				})
			}
		}
		evidence = append(evidence, evidenceRecord)
		if evidenceRecord.Success == nil || !*evidenceRecord.Success {
			continue
		}
		admitted = append(admitted, evidenceRecord)
	}
	return admitted, evidence, judgedUpdates, nil
}

func applyJudgeUpdates(records, updates []LearningRecord) []LearningRecord {
	if len(updates) == 0 {
		return records
	}
	updateByKey := make(map[string]LearningRecord, len(updates))
	for _, update := range updates {
		key := learningRecordMergeKey(update)
		if key == "" {
			continue
		}
		updateByKey[key] = update
	}
	out := append([]LearningRecord(nil), records...)
	for i := range out {
		key := learningRecordMergeKey(out[i])
		update, ok := updateByKey[key]
		if !ok {
			continue
		}
		out[i].Success = update.Success
		out[i].SuccessJudged = update.SuccessJudged
		out[i].SuccessJudgeReason = update.SuccessJudgeReason
	}
	return out
}

func (rt *Runtime) filterRecordsByMinSuccessRatio(
	workspace string,
	allRecords []LearningRecord,
	admittedRecords []LearningRecord,
) []LearningRecord {
	minRatio := rt.cfg.EffectiveMinSuccessRatio()
	if minRatio <= 0 {
		return admittedRecords
	}

	type successStats struct {
		success int
		total   int
	}
	statsByKey := make(map[string]successStats)
	for _, record := range allRecords {
		key, ok := coldPathSuccessRatioKey(workspace, record)
		if !ok {
			continue
		}
		stats := statsByKey[key]
		stats.total++
		if record.Success != nil && *record.Success {
			stats.success++
		}
		statsByKey[key] = stats
	}

	out := make([]LearningRecord, 0, len(admittedRecords))
	for _, record := range admittedRecords {
		if !isTaskRecordKind(record.Kind) {
			out = append(out, record)
			continue
		}
		key, ok := coldPathSuccessRatioKey(workspace, record)
		if !ok {
			continue
		}
		stats := statsByKey[key]
		if stats.total == 0 {
			continue
		}
		ratio := float64(stats.success) / float64(stats.total)
		if ratio < minRatio {
			logger.DebugCF("evolution", "Rejected task record below cold path success ratio", map[string]any{
				"workspace":         workspace,
				"record_id":         record.ID,
				"success_ratio":     ratio,
				"min_success_ratio": minRatio,
				"success_count":     stats.success,
				"total_count":       stats.total,
			})
			continue
		}
		out = append(out, record)
	}
	return out
}

func coldPathSuccessRatioKey(workspace string, record LearningRecord) (string, bool) {
	if !isTaskRecordKind(record.Kind) || record.WorkspaceID != workspace {
		return "", false
	}
	if record.Status != "" && record.Status != RecordStatus("new") {
		return "", false
	}
	if strings.EqualFold(strings.TrimSpace(record.SessionKey), "heartbeat") {
		return "", false
	}
	if strings.EqualFold(strings.TrimSpace(record.FinalOutput), "HEARTBEAT_OK") {
		return "", false
	}
	if strings.TrimSpace(record.Summary) == "" {
		return "", false
	}
	key := heuristicClusterKey(record)
	if key == "" {
		return "", false
	}
	return key, true
}

func coldPathEvidenceRejectReason(record LearningRecord) string {
	if !isTaskRecordKind(record.Kind) {
		return "not a task record"
	}
	if record.Success == nil {
		return "task success unknown"
	}
	if record.Status != "" && record.Status != RecordStatus("new") {
		return "task already processed"
	}
	if strings.EqualFold(strings.TrimSpace(record.SessionKey), "heartbeat") {
		return "heartbeat session"
	}
	if strings.EqualFold(strings.TrimSpace(record.FinalOutput), "HEARTBEAT_OK") {
		return "heartbeat output"
	}
	if strings.TrimSpace(record.Summary) == "" {
		return "missing summary"
	}
	if strings.TrimSpace(record.FinalOutput) == "" {
		return "missing final output"
	}
	return ""
}

func (rt *Runtime) storeForWorkspace(workspace string) *Store {
	paths := NewPaths(workspace, rt.cfg.StateDir)
	if rt.store != nil && rt.store.paths.RootDir == paths.RootDir && rt.store.paths.Workspace == paths.Workspace {
		return rt.store
	}
	return NewStore(paths)
}

func (rt *Runtime) skillsRecallerForWorkspace(workspace string) *SkillsRecaller {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	if rt.skillsRecaller == nil || rt.skillsRecaller.workspace != workspace {
		rt.skillsRecaller = NewSkillsRecaller(workspace)
	}
	return rt.skillsRecaller
}

func (rt *Runtime) draftGeneratorForWorkspace(workspace string) DraftGenerator {
	if rt.generatorFactory != nil {
		if generator := rt.generatorFactory(workspace); generator != nil {
			return generator
		}
	}
	if rt.draftGenerator != nil {
		return rt.draftGenerator
	}
	return NewDefaultDraftGenerator(workspace)
}

func (rt *Runtime) successJudgeForWorkspace(workspace string) SuccessJudge {
	if rt.successJudgeFactory != nil {
		if judge := rt.successJudgeFactory(workspace); judge != nil {
			return judge
		}
	}
	if rt.successJudge != nil {
		return rt.successJudge
	}
	return &HeuristicSuccessJudge{}
}

func (rt *Runtime) applierForWorkspace(workspace string) *Applier {
	if rt.applierFactory != nil {
		if applier := rt.applierFactory(workspace); applier != nil {
			return applier
		}
	}
	return rt.applier
}
