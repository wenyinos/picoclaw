package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

func (h *Handler) handleMemoryDomains(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	domains, err := store.ListDomains(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"domains": domains})
}

// handleMemoryCreateDomain registers a memory domain. Domain creation is an
// owner action: the model and ordinary chat requests cannot create domains,
// and domain_routes can only reference domains registered here.
func (h *Handler) handleMemoryCreateDomain(w http.ResponseWriter, r *http.Request) {
	svc, store, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	in, err := decodeBody[memstore.Domain](w, r)
	if err != nil {
		status := http.StatusBadRequest
		if isBodyTooLarge(err) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, err.Error())
		return
	}
	if err := svc.EnsureDomain(r.Context(), dashboardMemoryContext(), in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, err := store.GetDomain(r.Context(), in.DomainID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func (h *Handler) handleMemoryClusters(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	clusters, err := store.ListClusters(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clusters": clusters})
}

func (h *Handler) handleMemoryCreateCluster(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	in, err := decodeBody[memstore.Cluster](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, err := svc.CreateCluster(r.Context(), dashboardMemoryContext(), in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (h *Handler) handleMemorySuggestClusters(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	in, err := decodeBody[struct {
		DomainID   string `json:"domain_id"`
		MinMembers int    `json:"min_members"`
	}](w, r)
	if err != nil {
		status := http.StatusBadRequest
		if isBodyTooLarge(err) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, err.Error())
		return
	}
	clusters, err := store.SuggestTopicClusters(r.Context(), in.DomainID, in.MinMembers)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clusters": clusters})
}

func (h *Handler) handleMemoryApproveCluster(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := store.ApproveCluster(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "active", "id": r.PathValue("id")})
}

func (h *Handler) handleMemoryTimeline(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	opts := memstore.TimelineOptions{
		DomainID: q.Get("domain_id"),
		Realm:    q.Get("realm"),
		Audience: q.Get("audience"),
		Limit:    limit,
	}
	if raw := strings.TrimSpace(q.Get("start_at")); raw != "" {
		v, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid start_at")
			return
		}
		opts.StartAt = &v
	}
	if raw := strings.TrimSpace(q.Get("end_at")); raw != "" {
		v, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid end_at")
			return
		}
		opts.EndAt = &v
	}
	items, err := store.ListTimeline(r.Context(), opts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleMemoryClusterMembers(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	in, err := decodeBody[struct {
		EntryIDs []string `json:"entry_ids"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := svc.AddClusterMembers(r.Context(), dashboardMemoryContext(), r.PathValue("id"), in.EntryIDs); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": len(in.EntryIDs)})
}

func (h *Handler) handleMemoryGenerateSummary(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	v, err := svc.GenerateSummary(r.Context(), dashboardMemoryContext(), r.PathValue("id"), nil)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (h *Handler) handleMemoryListSummaries(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	versions, err := store.ListSummaries(r.Context(), r.PathValue("id"), 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"summaries": versions})
}

func (h *Handler) handleMemorySummaryEvidence(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid summary id")
		return
	}
	entries, err := store.ExpandSummaryEvidence(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (h *Handler) handleMemoryCommitments(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	includeClosed := strings.EqualFold(r.URL.Query().Get("include_closed"), "true")
	list, err := store.ListCommitments(r.Context(), r.URL.Query().Get("domain_id"), includeClosed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commitments": list})
}

func (h *Handler) handleMemoryCreateCommitment(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	in, err := decodeBody[memstore.Commitment](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, err := svc.CreateCommitment(r.Context(), dashboardMemoryContext(), in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (h *Handler) handleMemoryCommitmentStatus(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	in, err := decodeBody[struct {
		Status   string `json:"status"`
		Evidence string `json:"evidence"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, err := svc.UpdateCommitmentStatus(
		r.Context(),
		dashboardMemoryContext(),
		r.PathValue("id"),
		in.Status,
		in.Evidence,
	)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (h *Handler) handleMemoryRecalls(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list, err := store.ListRecalls(r.Context(), r.URL.Query().Get("domain_id"), 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recalls": list})
}

func (h *Handler) handleMemoryRecallFeedback(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	in, err := decodeBody[struct {
		Feedback string `json:"feedback"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := svc.RecordRecallFeedback(
		r.Context(),
		dashboardMemoryContext(),
		r.PathValue("id"),
		in.Feedback,
	); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) handleMemoryPlans(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list, err := svc.ListChangePlans(r.Context(), r.URL.Query().Get("status"), 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plans": list})
}

func (h *Handler) handleMemoryApprovePlan(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// The dashboard route is already authenticated; this is the owner context.
	plan, err := svc.ApproveChangePlan(r.Context(), dashboardMemoryContext(), r.PathValue("id"), "dashboard")
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) handleMemoryRejectPlan(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	plan, err := svc.RejectChangePlan(r.Context(), dashboardMemoryContext(), r.PathValue("id"), "dashboard")
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// memoryConfigFrom converts the loaded app config into a memstore config.
func memoryConfigFrom(cfg *config.Config) memstore.Config {
	return memstore.Config{
		Enabled:                    cfg.Memory.Enabled,
		DBPath:                     cfg.Memory.DBPath,
		BudgetTokens:               cfg.Memory.BudgetTokens,
		AutoExtract:                cfg.Memory.AutoExtract,
		PrivateChannelExclusions:   cfg.Memory.PrivateChannelExclusions,
		InjectFictional:            cfg.Memory.InjectFictional,
		ReviewRequired:             cfg.Memory.ReviewRequired,
		EpisodicRetentionDays:      cfg.Memory.EpisodicRetentionDays,
		SemanticMinSimilarity:      cfg.Memory.EffectiveSemanticMinSimilarity(),
		RetrievalMinScore:          cfg.Memory.EffectiveRetrievalMinScore(),
		CompanionMoodEnabled:       cfg.Memory.CompanionMoodEnabled,
		CompanionMoodHalfLifeHours: cfg.Memory.EffectiveCompanionMoodHalfLifeHours(),
		RelationshipStageEnabled:   cfg.Memory.RelationshipStageEnabled,
		NarrativeEnabled:           cfg.Memory.NarrativeEnabled,
		BackupRetention:            cfg.Memory.EffectiveBackupRetention(),
		BoundaryProposalChannels:   cfg.EffectiveBoundaryProposalChannels(),
		SummaryEnabled:             cfg.Memory.SummaryEnabled,
		AllowToolForwarding:        cfg.Memory.AllowToolForwarding,
	}
}

func (h *Handler) handleMemoryReview(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	entries, err := store.Review(r.Context(), r.URL.Query().Get("kind"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (h *Handler) handleMemoryResolveReview(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		Action   string `json:"action"`
		TargetID string `json:"target_id"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := svc.ResolveReview(r.Context(), dashboardMemoryContext(),
		r.PathValue("id"), body.Action, body.TargetID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func domainMemoryContext(domainID string) memstore.MemoryContext {
	mc := dashboardMemoryContext()
	if domain := strings.TrimSpace(domainID); domain != "" {
		mc.DomainID = domain
	}
	return mc
}

func firstNonEmptyDomain(bodyDomain, queryDomain string) string {
	if domain := strings.TrimSpace(bodyDomain); domain != "" {
		return domain
	}
	return strings.TrimSpace(queryDomain)
}

func (h *Handler) handleMemoryRelationship(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	mc := domainMemoryContext(r.URL.Query().Get("domain_id"))
	rel, err := store.GetRelationshipForContext(r.Context(), mc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"values": rel})
}

func (h *Handler) handleMemoryUpdateRelationship(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		Key        string  `json:"key"`
		Value      string  `json:"value"`
		Confidence float64 `json:"confidence"`
		DomainID   string  `json:"domain_id"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mc := domainMemoryContext(firstNonEmptyDomain(body.DomainID, r.URL.Query().Get("domain_id")))
	if err := svc.SetRelationshipState(r.Context(), mc, memstore.RelationshipUpdate{
		Key: body.Key, Value: body.Value, Confidence: body.Confidence,
		DomainID: mc.DomainID, Realm: memstore.RealmReal, Audience: "private",
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// A direct owner stage edit supersedes any pending candidate.
	if body.Key == memstore.RelationshipKeyStage {
		if err := svc.RemoveCompanionKey(r.Context(), mc,
			memstore.RelationshipKeyStageCandidate); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleMemoryRelationshipStage performs the owner-only stage actions:
// confirm/reject a candidate, exit the protective stage, or recompute one.
func (h *Handler) handleMemoryRelationshipStage(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		Action              string `json:"action"`
		TargetStage         string `json:"target_stage"`
		ExpectedEvaluatedAt int64  `json:"expected_evaluated_at"`
		DomainID            string `json:"domain_id"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mc := domainMemoryContext(firstNonEmptyDomain(body.DomainID, r.URL.Query().Get("domain_id")))
	if strings.EqualFold(strings.TrimSpace(body.Action), "evaluate") {
		cand, err := svc.EvaluateRelationshipStage(r.Context(), mc)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"candidate": cand})
		return
	}
	st, err := svc.ConfirmRelationshipStage(r.Context(), mc,
		body.ExpectedEvaluatedAt, body.Action, body.TargetStage)
	if err != nil {
		switch {
		case errors.Is(err, memstore.ErrStageCandidateConflict):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, memstore.ErrStageActionInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, memstore.ErrOwnerApprovalRequired):
			writeError(w, http.StatusForbidden, err.Error())
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stage": st})
}

// handleMemoryDeleteRelationship removes one derived companion key. User facts
// such as user_name/birthday are rejected by the store whitelist.
func (h *Handler) handleMemoryDeleteRelationship(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		Key      string `json:"key"`
		DomainID string `json:"domain_id"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mc := domainMemoryContext(firstNonEmptyDomain(body.DomainID, r.URL.Query().Get("domain_id")))
	if err := svc.RemoveCompanionKey(r.Context(), mc, body.Key); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) handleMemoryPersona(w http.ResponseWriter, r *http.Request) {
	store, cfg, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list, err := store.ListPersonas(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	active, _ := store.GetActivePersona(r.Context())
	if channel := strings.TrimSpace(r.URL.Query().Get("channel")); channel != "" {
		active, _ = store.GetActivePersonaForChannel(
			r.Context(), channel, cfg.Memory.PrivateChannelExclusions, cfg.Memory.InjectFictional,
		)
	}
	writeJSON(w, http.StatusOK, map[string]any{"personas": list, "active": active})
}

func (h *Handler) handleMemoryUpdatePersona(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Content  string `json:"content"`
		Activate bool   `json:"activate"`
		Realm    string `json:"realm"`
		Audience string `json:"audience"`
		Scope    string `json:"scope"`
		DomainID string `json:"domain_id"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.ID == "" {
		body.ID = "default"
	}
	mc := dashboardMemoryContext()
	if domain := strings.TrimSpace(body.DomainID); domain != "" {
		mc.DomainID = domain
	}
	p, err := svc.UpsertPersona(r.Context(), mc,
		body.ID, body.Name, body.Content, body.Activate,
		body.Realm, body.Audience, body.Scope,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// availableChannelNames lists the channel names for the settings UI: the
// built-in pico channel plus every configured adapter. The memory settings
// page renders them as opt-out checkboxes (private by default, 0.7.3).
func availableChannelNames(cfg *config.Config) []string {
	names := []string{"pico"}
	seen := map[string]bool{"pico": true}
	for name := range cfg.Channels {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Strings(names[1:])
	return names
}

// availableWebChannelNames lists only channel instances whose configured type
// is pico. Boundary proposals are intentionally restricted to these web chat
// channels; IM adapters are never offered in the dashboard picker.
func availableWebChannelNames(cfg *config.Config) []string {
	names := []string{}
	for name, bc := range cfg.Channels {
		if bc == nil || !strings.EqualFold(strings.TrimSpace(bc.Type), config.ChannelPico) {
			continue
		}
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		names = []string{config.ChannelPico}
	}
	return names
}

func (h *Handler) handleMemorySettings(w http.ResponseWriter, r *http.Request) {
	_, cfg, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct {
		config.MemoryConfig
		AvailableChannels    []string `json:"available_channels"`
		AvailableWebChannels []string `json:"available_web_channels"`
	}{cfg.Memory, availableChannelNames(cfg), availableWebChannelNames(cfg)})
}

func (h *Handler) handleMemoryUpdateSettings(w http.ResponseWriter, r *http.Request) {
	raw, err := readBodyWithLimit(w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		status := http.StatusBadRequest
		if isBodyTooLarge(err) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, err.Error())
		return
	}
	var patch map[string]json.RawMessage
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if err := dec.Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// available_channels and available_web_channels are computed by
	// handleMemorySettings. Clients that round-trip the whole GET response must
	// not trip strict decoding.
	delete(patch, "available_channels")
	delete(patch, "available_web_channels")

	var body config.MemoryConfig
	var badRequestErr error
	err = h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		baseRaw, marshalErr := json.Marshal(cfg.Memory)
		if marshalErr != nil {
			return marshalErr
		}
		var merged map[string]json.RawMessage
		if unmarshalErr := json.Unmarshal(baseRaw, &merged); unmarshalErr != nil {
			return unmarshalErr
		}
		for key, value := range patch {
			merged[key] = value
		}
		mergedRaw, marshalErr := json.Marshal(merged)
		if marshalErr != nil {
			return marshalErr
		}
		strict := json.NewDecoder(strings.NewReader(string(mergedRaw)))
		strict.DisallowUnknownFields()
		if decodeErr := strict.Decode(&body); decodeErr != nil {
			badRequestErr = decodeErr
			return errConfigValidationFailed
		}
		if body.DBPath == "" {
			body.DBPath = "memory/memory.db"
		}
		if body.BudgetTokens <= 0 {
			body.BudgetTokens = 1200
		}
		cfg.Memory = body
		return nil
	})
	if badRequestErr != nil {
		writeError(w, http.StatusBadRequest, badRequestErr.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, body)
}
