package tools

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/memstore"
	toolshared "github.com/sipeed/picoclaw/pkg/tools/shared"
)

// MemoryTool lets the model save and recall long-term memories.
type MemoryTool struct {
	workspace                string
	dbPath                   string
	reviewRequired           bool
	privateExclusions        []string
	injectFictional          bool
	semanticMin              float64
	retrievalMin             float64
	backupRetention          int
	boundaryProposalChannels []string
	// queryVector is the optional semantic query resolver. nil keeps the tool
	// on the lexical/temporal channels.
	queryVector func(ctx context.Context, query string) ([]float32, string, bool)
}

// NewMemoryTool creates a memory tool bound to a workspace.
func NewMemoryTool(workspace, dbPath string, reviewRequired bool) *MemoryTool {
	return &MemoryTool{workspace: workspace, dbPath: dbPath, reviewRequired: reviewRequired}
}

// WithQueryVector sets the optional semantic query resolver. The resolver is
// host-injected (agent layer); the model cannot supply vectors.
func (t *MemoryTool) WithQueryVector(fn func(ctx context.Context, query string) ([]float32, string, bool)) *MemoryTool {
	t.queryVector = fn
	return t
}

// WithChannels sets the per-channel exclusion policy: every channel is private
// by default and the listed ones are opted out (0.7.3 semantics).
func (t *MemoryTool) WithChannels(privateExclusions []string, injectFictional bool) *MemoryTool {
	t.privateExclusions = append([]string(nil), privateExclusions...)
	t.injectFictional = injectFictional
	return t
}

// WithRetrievalGuardrails sets the semantic and final-score floors used by the
// memory tool search path.
func (t *MemoryTool) WithRetrievalGuardrails(semanticMin, retrievalMin float64) *MemoryTool {
	t.semanticMin = semanticMin
	t.retrievalMin = retrievalMin
	return t
}

// WithBackupRetention keeps tool-created archives consistent with the owner's
// configured retention.
func (t *MemoryTool) WithBackupRetention(retention int) *MemoryTool {
	t.backupRetention = retention
	return t
}

// WithBoundaryProposalChannels sets the owner's web-chat allow-list for
// model-originated boundary change proposals.
func (t *MemoryTool) WithBoundaryProposalChannels(channels []string) *MemoryTool {
	t.boundaryProposalChannels = append([]string(nil), channels...)
	return t
}

func (t *MemoryTool) Name() string { return "memory" }

func (t *MemoryTool) Description() string {
	return "Manage long-term memory. action=add (text, optional realm/layer/subject/predicate/facet/value/importance), " +
		"action=search (query, optional limit/realm/layer/predicate/facet/status), action=inspect (id), " +
		"action=correct (id + text, non-core only), action=forget (id, preview only), " +
		"action=load_capsule (preset=t0|t0_compact or cluster_id), " +
		"action=propose_commitment (text, optional due_at/due_timezone), action=list_commitments (optional include_closed), " +
		"action=propose_preference (text, optional id/facet/layer/value), " +
		"action=backup (private chat only), action=list_backups, action=restore_backup (preview only). " +
		"Boundary add/correct from an allowed web chat and communication preference changes create a pending proposal; approve it in the dashboard. " +
		"Confirmation, archive/restore, backup restore and relationship state updates require owner approval in the dashboard."
}

func (t *MemoryTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{
				"type": "string",
				"enum": []string{
					"add", "search", "inspect", "correct", "forget", "load_capsule",
					"propose_commitment", "list_commitments", "propose_preference",
					"backup", "list_backups", "restore_backup",
				},
				"description": "Operation to perform",
			},
			"text": map[string]any{
				"type":        "string",
				"description": "Memory text for action=add or corrected text for action=correct",
			},
			"query": map[string]any{
				"type":        "string",
				"description": "Search query for action=search",
			},
			"limit": map[string]any{
				"type":        "integer",
				"description": "Max results for action=search (1-50, default 20)",
			},
			"id": map[string]any{
				"type":        "string",
				"description": "Memory id for inspect/confirm/correct/archive/restore/forget",
			},
			"realm": map[string]any{
				"type":        "string",
				"enum":        []string{"real", "fictional", "work"},
				"description": "real=user facts, fictional=role-play, work=procedural",
			},
			"layer": map[string]any{
				"type":        "string",
				"enum":        []string{"profile", "relationship", "episodic", "procedural", "boundary"},
				"description": "Memory category",
			},
			"status": map[string]any{
				"type":        "string",
				"enum":        []string{"active", "pending_review", "superseded", "archived", "all"},
				"description": "Status filter for action=search; defaults to active",
			},
			"subject": map[string]any{
				"type":        "string",
				"description": "Structured subject, e.g. user / ai / 姐弟故事",
			},
			"predicate": map[string]any{
				"type":        "string",
				"description": "Structured predicate from the controlled vocabulary",
			},
			"facet": map[string]any{
				"type":        "string",
				"description": "Optional facet within a predicate, e.g. 称呼 / 家庭压力",
			},
			"value": map[string]any{
				"type":        "string",
				"description": "Short scalar value for structured facts, or value for update_state",
			},
			"key": map[string]any{
				"type":        "string",
				"description": "Relationship state key for action=update_state",
			},
			"supersedes_id": map[string]any{
				"type":        "string",
				"description": "Explicitly supersede this active memory id",
			},
			"emotional_weight": map[string]any{
				"type":        "number",
				"description": "0..1 emotional weight",
			},
			"valence": map[string]any{
				"type":        "number",
				"description": "-1..1 emotional valence",
			},
			"ttl_seconds": map[string]any{
				"type":        "number",
				"description": "Optional TTL for action=update_state",
			},
			"importance": map[string]any{
				"type":        "number",
				"description": "0..1 importance",
			},
			"event_at": map[string]any{
				"type":        "string",
				"description": "Optional event timestamp in ISO-8601 format (RFC3339, YYYY-MM-DD, or YYYY-MM)",
			},
			"event_start": map[string]any{
				"type":        "string",
				"description": "Optional event range start in ISO-8601 format (RFC3339, YYYY-MM-DD, or YYYY-MM)",
			},
			"event_end": map[string]any{
				"type":        "string",
				"description": "Optional event range end in ISO-8601 format (RFC3339, YYYY-MM-DD, or YYYY-MM)",
			},
			"event_time_precision": map[string]any{
				"type":        "string",
				"enum":        []string{"exact", "date", "approximate", "range", "narrative", "planned", "unknown"},
				"description": "Optional event time precision",
			},
			"event_timezone": map[string]any{
				"type":        "string",
				"description": "Optional IANA timezone for interpreting date-only event times (e.g. Asia/Shanghai)",
			},
			"due_at": map[string]any{
				"type":        "string",
				"description": "Optional commitment due time in ISO-8601 format (RFC3339 or YYYY-MM-DD)",
			},
			"due_timezone": map[string]any{
				"type":        "string",
				"description": "Optional IANA timezone for commitment due_at (e.g. Asia/Shanghai)",
			},
			"include_closed": map[string]any{
				"type":        "boolean",
				"description": "Include fulfilled and canceled commitments for action=list_commitments",
			},
			"dry_run": map[string]any{
				"type":        "boolean",
				"description": "For action=forget: only report what would be removed",
			},
			"cluster_id": map[string]any{
				"type":        "string",
				"description": "Scene capsule id for action=load_capsule",
			},
			"preset": map[string]any{
				"type":        "string",
				"enum":        []string{"t0", "t0_compact"},
				"description": "Capsule preset: t0=full, t0_compact=compact",
			},
			"name": map[string]any{
				"type":        "string",
				"description": "Backup file name for action=restore_backup",
			},
		},
		"required": []string{"action"},
	}
}

func (t *MemoryTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	action, _ := args["action"].(string)
	action = strings.ToLower(strings.TrimSpace(action))
	store, err := memstore.OpenForWorkspace(t.workspace, memstore.Config{
		Enabled: true, DBPath: t.dbPath, ReviewRequired: t.reviewRequired,
		SemanticMinSimilarity: t.semanticMin, RetrievalMinScore: t.retrievalMin,
		CompanionMoodHalfLifeHours: 12, BackupRetention: t.backupRetention,
	})
	if err != nil {
		return ErrorResult(fmt.Sprintf("memory store unavailable: %v", err))
	}
	// Every model tool call goes through the governed service with the trusted
	// request context. The model cannot self-approve, widen the domain or write
	// personal memory from a group chat.
	domainID := toolshared.ToolDomainID(ctx)
	if strings.TrimSpace(domainID) == "" {
		domainID = memstore.DomainLegacyUnassigned
	}
	actorID := ""
	if scope := toolshared.ToolSessionScope(ctx); scope != nil && scope.Values != nil {
		actorID = strings.TrimSpace(scope.Values["sender"])
	}
	mc := memstore.MemoryContext{
		DomainID:    domainID,
		ActorID:     actorID,
		ChatKind:    toolshared.ToolChatKind(ctx),
		Channel:     toolshared.ToolChannel(ctx),
		ChannelType: toolshared.ToolChannelType(ctx),
		SessionKey:  toolshared.ToolSessionKey(ctx),
		Purpose:     "chat",
	}
	svc := memstore.NewMemoryService(store, memstore.Config{
		Enabled:                    true,
		DBPath:                     t.dbPath,
		ReviewRequired:             t.reviewRequired,
		PrivateChannelExclusions:   append([]string(nil), t.privateExclusions...),
		SemanticMinSimilarity:      t.semanticMin,
		RetrievalMinScore:          t.retrievalMin,
		CompanionMoodHalfLifeHours: 12,
		BoundaryProposalChannels:   append([]string(nil), t.boundaryProposalChannels...),
	})
	recordOrigin := func(action, text string) (string, error) {
		nativeID := toolshared.ToolMessageID(ctx)
		originID := memstore.BuildOriginEventID(
			mc.Channel, mc.SessionKey, nativeID, "memory_tool", action, text)
		if err := svc.RecordOriginEvent(ctx, mc, memstore.OriginEvent{
			EventID: originID, OriginRevision: 1, SourceBackend: "jsonl",
			SourceLocator: mc.SessionKey, SessionKey: mc.SessionKey,
			MessageID: nativeID, Role: "assistant", EventAt: time.Now().UnixMilli(),
			Available: true, DomainID: mc.DomainID,
		}); err != nil {
			return "", err
		}
		return originID, nil
	}

	switch action {
	case "add":
		if toolshared.ToolIncognito(ctx) {
			return ErrorResult("memory write is disabled in incognito session")
		}
		text, _ := args["text"].(string)
		if strings.TrimSpace(text) == "" {
			return ErrorResult("text is required for action=add")
		}
		realm, _ := args["realm"].(string)
		if realm == "" {
			realm = memstore.RealmReal
		}
		layer, _ := args["layer"].(string)
		if layer == "" {
			layer = memstore.LayerProfile
		}
		importance, _ := args["importance"].(float64)
		subject, _ := args["subject"].(string)
		predicate, _ := args["predicate"].(string)
		facet, _ := args["facet"].(string)
		value, _ := args["value"].(string)
		supersedesID, _ := args["supersedes_id"].(string)
		emotionalWeight, _ := args["emotional_weight"].(float64)
		valence, _ := args["valence"].(float64)
		originID, err := recordOrigin("add", text)
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory source unavailable: %v", err))
		}
		in := memstore.AddInput{
			Text: text, Realm: realm, Layer: layer, Importance: importance,
			Subject: subject, Predicate: predicate, Facet: facet, Value: value,
			SupersedesID: supersedesID, EmotionalWeight: emotionalWeight, Valence: valence,
			Audience: "private", SourceType: memstore.SourceInferred, EvidenceText: text,
			SessionKey: mc.SessionKey, EvidenceRootType: "jsonl.tool_text",
			OriginEventID: originID, OriginRevision: 1,
			// Model-driven writes follow the host-routed domain for this turn;
			// the classifier can only raise protection, never lower it.
			DomainID:    mc.DomainID,
			Sensitivity: memstore.SensitivityForText(text),
		}
		if err := applyTemporalArgs(args, &in); err != nil {
			return ErrorResult(fmt.Sprintf("memory invalid event time: %v", err))
		}
		proposalTargetID := ""
		if strings.TrimSpace(supersedesID) != "" {
			if target, getErr := svc.Get(
				ctx,
				mc,
				supersedesID,
			); getErr == nil &&
				target.Layer == memstore.LayerBoundary {
				proposalTargetID = supersedesID
			}
		}
		if strings.EqualFold(strings.TrimSpace(layer), memstore.LayerBoundary) || proposalTargetID != "" {
			plan, proposalErr := svc.ProposeBoundaryChange(ctx, mc, proposalTargetID, in)
			if proposalErr != nil {
				return ErrorResult(fmt.Sprintf("memory boundary proposal failed: %v", proposalErr))
			}
			return SilentResult(fmt.Sprintf(
				"boundary change proposed (plan %s); approve it in the dashboard memory page.",
				plan.PlanID))
		}
		prefTargetID := ""
		targetIsCommPref := false
		if strings.TrimSpace(supersedesID) != "" {
			if target, getErr := svc.Get(ctx, mc, supersedesID); getErr == nil &&
				memstore.IsCommunicationPreference(target.Layer, target.Predicate, target.Facet) {
				prefTargetID = supersedesID
				targetIsCommPref = true
			}
		}
		if memstore.IsCommunicationPreference(layer, predicate, facet) || targetIsCommPref {
			plan, proposalErr := svc.ProposePreferenceChange(ctx, mc, prefTargetID, in)
			if proposalErr != nil {
				return ErrorResult(fmt.Sprintf("memory preference proposal failed: %v", proposalErr))
			}
			return SilentResult(fmt.Sprintf(
				"communication preference change proposed (plan %s); approve it in the dashboard memory page.",
				plan.PlanID))
		}
		res, err := svc.Add(ctx, mc, in)
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory add failed: %v", err))
		}
		if res.Action == "blocked_forget" {
			return SilentResult("memory blocked: this content was explicitly forgotten")
		}
		if res.Entry != nil {
			return SilentResult(fmt.Sprintf("memory %s: %s (id: %s)", res.Action, res.Entry.Text, res.Entry.ID))
		}
		return SilentResult("memory " + res.Action)

	case "search":
		query, _ := args["query"].(string)
		realm, _ := args["realm"].(string)
		layer, _ := args["layer"].(string)
		predicate, _ := args["predicate"].(string)
		facet, _ := args["facet"].(string)
		status, _ := args["status"].(string)
		// The real channel comes from the request context, never from a model
		// parameter, so a public conversation cannot read private memory by
		// asking for it (B01).
		channel := toolshared.ToolChannel(ctx)
		if strings.TrimSpace(channel) == "" {
			return ErrorResult("memory search needs a trusted channel context")
		}
		// The model may paginate with limit; clamp it to the documented range
		// instead of failing the whole call on an out-of-range value.
		limit := 20
		if v, ok := args["limit"].(float64); ok {
			limit = int(v)
		}
		if limit < 1 {
			limit = 1
		}
		if limit > 50 {
			limit = 50
		}
		opts := memstore.SearchOptions{
			Query: query, Realm: realm, Layer: layer, Predicate: predicate,
			Facet: facet, Status: status, Limit: limit,
			AllLayers: true, IncludeFic: t.injectFictional,
		}
		// The semantic channel is opt-in and host-computed; failures degrade to
		// the lexical channels without failing the tool call.
		if t.queryVector != nil {
			if vector, model, ok := t.queryVector(ctx, query); ok {
				opts.QueryVector, opts.EmbeddingModel = vector, model
			}
		}
		entries, err := svc.Search(ctx, mc, opts)
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory search failed: %v", err))
		}
		if len(entries) == 0 {
			return SilentResult("No matching memories.")
		}
		var b strings.Builder
		for _, e := range entries {
			text := e.Text
			if strings.TrimSpace(e.MatchedChunk) != "" {
				text = e.MatchedChunk
			}
			b.WriteString("- [")
			b.WriteString(e.Realm)
			b.WriteString("/")
			b.WriteString(e.Layer)
			b.WriteString("] ")
			b.WriteString(text)
			b.WriteString(" (id: ")
			b.WriteString(e.ID)
			b.WriteString(")\n")
		}
		return SilentResult(b.String())

	case "inspect":
		id, _ := args["id"].(string)
		if strings.TrimSpace(id) == "" {
			return ErrorResult("id is required for action=inspect")
		}
		if strings.TrimSpace(toolshared.ToolChannel(ctx)) == "" {
			return ErrorResult("memory inspect needs a trusted channel context")
		}
		if _, err := svc.Get(ctx, mc, id); err != nil {
			// Same message for "missing" and "not visible": no enumeration.
			return ErrorResult("memory not found")
		}
		res, err := store.Inspect(ctx, id)
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory inspect failed: %v", err))
		}
		return SilentResult(formatInspect(res))

	case "propose_preference":
		if toolshared.ToolIncognito(ctx) {
			return ErrorResult("memory write is disabled in incognito session")
		}
		text, _ := args["text"].(string)
		if strings.TrimSpace(text) == "" {
			return ErrorResult("text is required for action=propose_preference")
		}
		targetID, _ := args["id"].(string)
		realm, _ := args["realm"].(string)
		if realm == "" {
			realm = memstore.RealmReal
		}
		layer, _ := args["layer"].(string)
		subject, _ := args["subject"].(string)
		facet, _ := args["facet"].(string)
		value, _ := args["value"].(string)
		importance, _ := args["importance"].(float64)
		emotionalWeight, _ := args["emotional_weight"].(float64)
		valence, _ := args["valence"].(float64)
		originID, err := recordOrigin("propose_preference", text)
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory source unavailable: %v", err))
		}
		in := memstore.AddInput{
			Text: text, Realm: realm, Layer: layer, Importance: importance,
			Subject: subject, Predicate: "偏好", Facet: facet, Value: value,
			EmotionalWeight: emotionalWeight, Valence: valence,
			Audience: "private", SourceType: memstore.SourceInferred, EvidenceText: text,
			SessionKey: mc.SessionKey, EvidenceRootType: "jsonl.tool_text",
			OriginEventID: originID, OriginRevision: 1,
			DomainID:    mc.DomainID,
			Sensitivity: memstore.SensitivityForText(text),
		}
		plan, proposalErr := svc.ProposePreferenceChange(ctx, mc, targetID, in)
		if proposalErr != nil {
			return ErrorResult(fmt.Sprintf("memory preference proposal failed: %v", proposalErr))
		}
		return SilentResult(fmt.Sprintf(
			"communication preference change proposed (plan %s); approve it in the dashboard memory page.",
			plan.PlanID))

	case "confirm":
		return ErrorResult("memory confirm requires owner approval in the dashboard or CLI")

	case "correct":
		if toolshared.ToolIncognito(ctx) {
			return ErrorResult("memory write is disabled in incognito session")
		}
		id, _ := args["id"].(string)
		text, _ := args["text"].(string)
		if strings.TrimSpace(id) == "" || strings.TrimSpace(text) == "" {
			return ErrorResult("id and text are required for action=correct")
		}
		realm, _ := args["realm"].(string)
		layer, _ := args["layer"].(string)
		predicate, _ := args["predicate"].(string)
		facet, _ := args["facet"].(string)
		value, _ := args["value"].(string)
		originID, err := recordOrigin("correct", text)
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory source unavailable: %v", err))
		}
		in := memstore.AddInput{
			Text: text, Realm: realm, Layer: layer, Predicate: predicate, Facet: facet,
			Value: value, SourceType: memstore.SourceInferred, EvidenceText: text,
			SessionKey: mc.SessionKey, EvidenceRootType: "jsonl.tool_text",
			OriginEventID: originID, OriginRevision: 1,
		}
		if err := applyTemporalArgs(args, &in); err != nil {
			return ErrorResult(fmt.Sprintf("memory invalid event time: %v", err))
		}
		target, targetErr := svc.Get(ctx, mc, id)
		if targetErr == nil &&
			(target.Layer == memstore.LayerBoundary ||
				strings.EqualFold(strings.TrimSpace(layer), memstore.LayerBoundary)) {
			plan, proposalErr := svc.ProposeBoundaryChange(ctx, mc, id, in)
			if proposalErr != nil {
				return ErrorResult(fmt.Sprintf("memory boundary proposal failed: %v", proposalErr))
			}
			return SilentResult(fmt.Sprintf(
				"boundary change proposed (plan %s); approve it in the dashboard memory page.",
				plan.PlanID))
		}
		isCommPref := memstore.IsCommunicationPreference(layer, predicate, facet)
		if !isCommPref && targetErr == nil {
			isCommPref = memstore.IsCommunicationPreference(target.Layer, target.Predicate, target.Facet)
		}
		if isCommPref {
			plan, proposalErr := svc.ProposePreferenceChange(ctx, mc, id, in)
			if proposalErr != nil {
				return ErrorResult(fmt.Sprintf("memory preference proposal failed: %v", proposalErr))
			}
			return SilentResult(fmt.Sprintf(
				"communication preference change proposed (plan %s); approve it in the dashboard memory page.",
				plan.PlanID))
		}
		res, err := svc.Correct(ctx, mc, id, in)
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory correct failed: %v", err))
		}
		if res.Action == "blocked_forget" {
			return SilentResult("memory blocked: this content was explicitly forgotten")
		}
		if res.Entry == nil {
			return SilentResult("memory corrected: " + id)
		}
		return SilentResult(fmt.Sprintf("memory corrected: %s (new id: %s)", id, res.Entry.ID))

	case "archive", "restore":
		return ErrorResult("memory archive/restore requires owner approval in the dashboard or CLI")

	case "forget":
		id, _ := args["id"].(string)
		if strings.TrimSpace(id) == "" {
			return ErrorResult("id is required for action=forget")
		}
		// Permanent forget is an owner decision. The model may only preview
		// the impact; a model-requested erase must be approved by the host
		// through the dashboard or CLI (FR-05).
		preview, err := svc.Forget(ctx, mc, id, true)
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory forget preview failed: %v", err))
		}
		if preview.AlreadyGone {
			return SilentResult("memory already gone: " + id)
		}
		return SilentResult(fmt.Sprintf(
			"forget preview only: %s would remove %d source(s), %d relation(s), %d summary(ies), relationship keys=%v. "+
				"Permanent erase needs owner approval in the memory dashboard.",
			id,
			preview.Sources,
			preview.Relations,
			preview.Summaries,
			preview.RelationshipKeys,
		))

	case "load_capsule":
		clusterID, _ := args["cluster_id"].(string)
		preset, _ := args["preset"].(string)
		if resolved := memstore.ResolveCapsulePresetID(mc.DomainID, preset); resolved != "" {
			clusterID = resolved
		}
		if strings.TrimSpace(clusterID) == "" {
			return ErrorResult("cluster_id or preset is required for action=load_capsule")
		}
		// Capsules are scoped to the actual request channel; selecting the
		// first configured private channel would leak into public chats (B01).
		if strings.TrimSpace(mc.Channel) == "" {
			return ErrorResult("memory load_capsule needs a trusted channel context")
		}
		capsule, err := svc.LoadCapsule(ctx, mc, clusterID, 1200)
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory load_capsule failed: %v", err))
		}
		if len(capsule.Items) == 0 {
			return SilentResult("capsule is empty for this channel")
		}
		return SilentResult(capsule.CapsuleText())

	case "backup":
		if !memoryBackupAllowed(ctx) {
			return ErrorResult("memory backup requires a private owner chat")
		}
		info, err := store.CreateBackup(ctx)
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory backup failed: %v", err))
		}
		message := fmt.Sprintf(
			"memory backup created: %s (%d bytes, schema v%d); retention follows memory.backup_retention.",
			info.Name, info.Size, info.SchemaVersion)
		if info.Warning != "" {
			message += " warning: " + info.Warning
		}
		return SilentResult(message)

	case "list_backups":
		if !memoryBackupAllowed(ctx) {
			return ErrorResult("memory backup listing requires a private owner chat")
		}
		backups, err := store.ListBackups()
		if err != nil {
			return ErrorResult(fmt.Sprintf("memory backup listing failed: %v", err))
		}
		if len(backups) == 0 {
			return SilentResult("No memory backups.")
		}
		var b strings.Builder
		for _, backup := range backups {
			fmt.Fprintf(&b, "- %s  %s  %d bytes  schema v%d",
				backup.Name, backup.CreatedAt, backup.Size, backup.SchemaVersion)
			if backup.Error != "" {
				fmt.Fprintf(&b, "  error=%s", backup.Error)
			}
			if backup.Warning != "" {
				fmt.Fprintf(&b, "  warning=%s", backup.Warning)
			}
			b.WriteString("\n")
		}
		return SilentResult(b.String())

	case "restore_backup":
		if !memoryBackupAllowed(ctx) {
			return ErrorResult("memory backup restore requires a private owner chat")
		}
		name, _ := args["name"].(string)
		if strings.TrimSpace(name) == "" {
			return ErrorResult("name is required for action=restore_backup")
		}
		info, err := store.VerifyBackup(ctx, name, true)
		if err != nil {
			return ErrorResult(fmt.Sprintf("backup %s failed verification: %v", name, err))
		}
		message := fmt.Sprintf(
			"backup %s is fully verified (schema v%d). Restoring replaces the live memory database and requires owner confirmation in the memory dashboard; restart PicoClaw afterwards to apply it.",
			name,
			info.SchemaVersion,
		)
		if info.SchemaVersion == 3 {
			message += " This archive is schema v3 and needs the migrate option during restore."
		}
		if info.Warning != "" {
			message += " warning: " + info.Warning
		}
		return ErrorResult(message)

	case "propose_commitment":
		if toolshared.ToolIncognito(ctx) {
			return ErrorResult("commitment proposal is disabled in incognito session")
		}
		text, _ := args["text"].(string)
		if strings.TrimSpace(text) == "" {
			return ErrorResult("text is required for action=propose_commitment")
		}
		dueTZ, _ := args["due_timezone"].(string)
		dueTZ = strings.TrimSpace(dueTZ)
		var dueAt *int64
		if rawDue, _ := args["due_at"].(string); strings.TrimSpace(rawDue) != "" {
			ms, _, parseErr := memstore.ParseEventTimeISO(rawDue, dueTZ)
			if parseErr != nil {
				return ErrorResult(fmt.Sprintf("invalid due_at: %v", parseErr))
			}
			dueAt = &ms
		}
		originID, originErr := recordOrigin("propose_commitment", text)
		if originErr != nil {
			return ErrorResult(fmt.Sprintf("memory source unavailable: %v", originErr))
		}
		created, propErr := svc.ProposeCommitment(ctx, mc, memstore.Commitment{
			Text:          text,
			DueAt:         dueAt,
			DueTimezone:   dueTZ,
			SourceEventID: originID,
		})
		if propErr != nil {
			return ErrorResult(fmt.Sprintf("commitment proposal failed: %v", propErr))
		}
		return SilentResult(fmt.Sprintf(
			"commitment proposed (id: %s, status: %s); owner confirmation in the dashboard is required before due reminders run.",
			created.ID,
			created.Status,
		))

	case "list_commitments":
		if strings.TrimSpace(toolshared.ToolChannel(ctx)) == "" {
			return ErrorResult("memory list_commitments needs a trusted channel context")
		}
		includeClosed, _ := args["include_closed"].(bool)
		items, listErr := svc.ListCommitments(ctx, mc, includeClosed)
		if listErr != nil {
			return ErrorResult(fmt.Sprintf("list commitments failed: %v", listErr))
		}
		if len(items) == 0 {
			return SilentResult("No commitments.")
		}
		var b strings.Builder
		for _, c := range items {
			fmt.Fprintf(&b, "- [%s] %s (id: %s", c.Status, c.Text, c.ID)
			if c.DueAt != nil {
				loc := time.Local
				if c.DueTimezone != "" {
					if loaded, loadErr := time.LoadLocation(c.DueTimezone); loadErr == nil {
						loc = loaded
					}
				}
				fmt.Fprintf(&b, ", due: %s", time.UnixMilli(*c.DueAt).In(loc).Format("2006-01-02"))
			}
			b.WriteString(")\n")
		}
		return SilentResult(b.String())

	case "update_state":
		return ErrorResult("memory update_state requires owner approval in the dashboard or CLI")

	default:
		return ErrorResult("unknown action: " + action)
	}
}

func memoryBackupAllowed(ctx context.Context) bool {
	return strings.EqualFold(strings.TrimSpace(toolshared.ToolChatKind(ctx)), "private")
}

func formatInspect(res *memstore.InspectResult) string {
	if res == nil {
		return "memory not found"
	}
	e := res.Entry
	var b strings.Builder
	fmt.Fprintf(&b, "memory %s\n", e.ID)
	fmt.Fprintf(&b, "realm/layer: %s/%s  status: %s  pinned: %v\n", e.Realm, e.Layer, e.Status, e.PinnedCore)
	fmt.Fprintf(&b, "subject/predicate/facet: %s / %s / %s\n", e.Subject, e.Predicate, e.Facet)
	if e.EventAt != nil {
		fmt.Fprintf(&b, "event_at: %d  precision: %s  source: %s\n",
			*e.EventAt, e.EventTimePrecision, e.EventTimeSource)
	}
	if e.ValidFrom != nil || e.ValidTo != nil {
		fmt.Fprintf(&b, "valid: %v .. %v\n", derefInt(e.ValidFrom), derefInt(e.ValidTo))
	}
	fmt.Fprintf(&b, "text: %s\n", e.Text)
	fmt.Fprintf(&b, "sources: %d\n", len(res.Sources))
	for _, s := range res.Sources {
		fmt.Fprintf(&b, "  - [%s] confidence=%.2f confirmed=%v %s\n",
			s.SourceType, s.Confidence, s.UserConfirmed, s.EvidenceText)
	}
	if len(res.Supersedes) > 0 {
		fmt.Fprintf(&b, "supersede edges: %d\n", len(res.Supersedes))
		for _, r := range res.Supersedes {
			fmt.Fprintf(&b, "  - %s -> %s\n", r.SourceID, r.TargetID)
		}
	}
	if len(res.Relations) > 0 {
		fmt.Fprintf(&b, "relations: %d\n", len(res.Relations))
		for _, r := range res.Relations {
			fmt.Fprintf(&b, "  - %s %s %s\n", r.SourceID, r.RelationType, r.TargetID)
		}
	}
	if len(res.Operations) > 0 {
		fmt.Fprintf(&b, "operations: %d\n", len(res.Operations))
		for _, op := range res.Operations {
			fmt.Fprintf(&b, "  - %s at %d reason=%s\n", op.Operation, op.CreatedAt, op.Reason)
		}
	}
	if len(res.Clusters) > 0 {
		fmt.Fprintf(&b, "clusters: %s\n", strings.Join(res.Clusters, ", "))
	}
	return b.String()
}

func applyTemporalArgs(args map[string]any, in *memstore.AddInput) error {
	if raw, _ := args["event_timezone"].(string); strings.TrimSpace(raw) != "" {
		in.EventTimezone = strings.TrimSpace(raw)
	}
	var inferredPrecision string
	if raw, _ := args["event_at"].(string); strings.TrimSpace(raw) != "" {
		ms, prec, err := memstore.ParseEventTimeISO(raw, in.EventTimezone)
		if err != nil {
			return fmt.Errorf("event_at: %w", err)
		}
		v := ms
		in.EventAt = &v
		inferredPrecision = prec
	}
	if raw, _ := args["event_start"].(string); strings.TrimSpace(raw) != "" {
		ms, _, err := memstore.ParseEventTimeISO(raw, in.EventTimezone)
		if err != nil {
			return fmt.Errorf("event_start: %w", err)
		}
		v := ms
		in.EventStart = &v
	}
	if raw, _ := args["event_end"].(string); strings.TrimSpace(raw) != "" {
		ms, _, err := memstore.ParseEventTimeISO(raw, in.EventTimezone)
		if err != nil {
			return fmt.Errorf("event_end: %w", err)
		}
		v := ms
		in.EventEnd = &v
	}
	if raw, _ := args["event_time_precision"].(string); strings.TrimSpace(raw) != "" {
		in.EventTimePrecision = strings.TrimSpace(raw)
	} else if inferredPrecision != "" {
		in.EventTimePrecision = inferredPrecision
	} else if in.EventStart != nil || in.EventEnd != nil {
		in.EventTimePrecision = memstore.PrecisionRange
	}
	return nil
}

func derefInt(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}
