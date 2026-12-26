package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

func (h *Handler) registerMemoryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/memory/overview", h.handleMemoryOverview)
	mux.HandleFunc("GET /api/memory/entries", h.handleMemoryEntries)
	mux.HandleFunc("POST /api/memory/entries", h.handleMemoryAddEntry)
	mux.HandleFunc("GET /api/memory/entries/{id}", h.handleMemoryGetEntry)
	mux.HandleFunc("GET /api/memory/entries/{id}/inspect", h.handleMemoryInspectEntry)
	mux.HandleFunc("PUT /api/memory/entries/{id}", h.handleMemoryUpdateEntry)
	mux.HandleFunc("POST /api/memory/entries/{id}/correct", h.handleMemoryCorrectEntry)
	mux.HandleFunc("POST /api/memory/entries/{id}/forget", h.handleMemoryForgetEntry)
	mux.HandleFunc("POST /api/memory/entries/{id}/archive", h.handleMemoryArchiveEntry)
	mux.HandleFunc("POST /api/memory/entries/{id}/restore", h.handleMemoryRestoreEntry)
	mux.HandleFunc("GET /api/memory/domains", h.handleMemoryDomains)
	mux.HandleFunc("POST /api/memory/domains", h.handleMemoryCreateDomain)
	mux.HandleFunc("GET /api/memory/ledger/health", h.handleMemoryLedgerHealth)
	mux.HandleFunc("POST /api/memory/ledger/replay", h.handleMemoryLedgerReplay)
	mux.HandleFunc("GET /api/memory/clusters", h.handleMemoryClusters)
	mux.HandleFunc("POST /api/memory/clusters", h.handleMemoryCreateCluster)
	mux.HandleFunc("POST /api/memory/clusters/suggest", h.handleMemorySuggestClusters)
	mux.HandleFunc("POST /api/memory/clusters/{id}/approve", h.handleMemoryApproveCluster)
	mux.HandleFunc("POST /api/memory/clusters/{id}/members", h.handleMemoryClusterMembers)
	mux.HandleFunc("POST /api/memory/clusters/{id}/summaries", h.handleMemoryGenerateSummary)
	mux.HandleFunc("GET /api/memory/clusters/{id}/summaries", h.handleMemoryListSummaries)
	mux.HandleFunc("GET /api/memory/summaries/{id}/evidence", h.handleMemorySummaryEvidence)
	mux.HandleFunc("GET /api/memory/timeline", h.handleMemoryTimeline)
	mux.HandleFunc("GET /api/memory/commitments", h.handleMemoryCommitments)
	mux.HandleFunc("POST /api/memory/commitments", h.handleMemoryCreateCommitment)
	mux.HandleFunc("POST /api/memory/commitments/{id}/status", h.handleMemoryCommitmentStatus)
	mux.HandleFunc("GET /api/memory/recalls", h.handleMemoryRecalls)
	mux.HandleFunc("POST /api/memory/recalls/{id}/feedback", h.handleMemoryRecallFeedback)
	mux.HandleFunc("GET /api/memory/jobs", h.handleMemoryJobs)
	mux.HandleFunc("POST /api/memory/jobs/{id}/requeue", h.handleMemoryRequeueJob)
	mux.HandleFunc("GET /api/memory/recovery", h.handleMemoryRecovery)
	mux.HandleFunc("POST /api/memory/origins/{id}/unavailable", h.handleMemoryOriginUnavailable)
	mux.HandleFunc("GET /api/memory/plans", h.handleMemoryPlans)
	mux.HandleFunc("POST /api/memory/plans/{id}/approve", h.handleMemoryApprovePlan)
	mux.HandleFunc("POST /api/memory/plans/{id}/reject", h.handleMemoryRejectPlan)
	mux.HandleFunc("GET /api/memory/review", h.handleMemoryReview)
	mux.HandleFunc("POST /api/memory/review/{id}/resolve", h.handleMemoryResolveReview)
	mux.HandleFunc("GET /api/memory/relationship", h.handleMemoryRelationship)
	mux.HandleFunc("PUT /api/memory/relationship", h.handleMemoryUpdateRelationship)
	mux.HandleFunc("POST /api/memory/relationship/stage", h.handleMemoryRelationshipStage)
	mux.HandleFunc("DELETE /api/memory/relationship", h.handleMemoryDeleteRelationship)
	mux.HandleFunc("GET /api/memory/persona", h.handleMemoryPersona)
	mux.HandleFunc("PUT /api/memory/persona", h.handleMemoryUpdatePersona)
	mux.HandleFunc("GET /api/memory/settings", h.handleMemorySettings)
	mux.HandleFunc("PUT /api/memory/settings", h.handleMemoryUpdateSettings)
	mux.HandleFunc("GET /api/memory/backups", h.handleMemoryBackups)
	mux.HandleFunc("POST /api/memory/backups", h.handleMemoryCreateBackup)
	mux.HandleFunc("GET /api/memory/backups/{name}/download", h.handleMemoryDownloadBackup)
	mux.HandleFunc("POST /api/memory/backups/upload", h.handleMemoryUploadBackup)
	mux.HandleFunc("POST /api/memory/backups/restore", h.handleMemoryRestoreBackup)
	mux.HandleFunc("DELETE /api/memory/backups/restore", h.handleMemoryCancelRestore)
	mux.HandleFunc("POST /api/memory/embeddings/backfill", h.handleMemoryEmbeddingBackfill)
	mux.HandleFunc("POST /api/memory/compact", h.handleMemoryCompact)
	mux.HandleFunc("POST /api/memory/repair/preview", h.handleMemoryRepairPreview)
	mux.HandleFunc("POST /api/memory/repair/apply", h.handleMemoryRepairApply)
	mux.HandleFunc("GET /api/memory/upgrade/preview", h.handleMemoryUpgradePreview)
	mux.HandleFunc("POST /api/memory/upgrade/apply", h.handleMemoryUpgradeApply)
	mux.HandleFunc("GET /api/memory/migration/status", h.handleMemoryMigrationStatus)
	mux.HandleFunc("POST /api/memory/migration/apply", h.handleMemoryMigrationApply)
	mux.HandleFunc("GET /api/memory/ops", h.handleMemoryOps)
	mux.HandleFunc("GET /api/memory/capsule/{id}", h.handleMemoryCapsule)
	mux.HandleFunc("POST /api/memory/import", h.handleMemoryImport)
	mux.HandleFunc("GET /api/memory/export", h.handleMemoryExport)
	mux.HandleFunc("GET /api/memory/stats", h.handleMemoryStats)
}

func (h *Handler) memoryStore() (*memstore.Store, *config.Config, error) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		return nil, nil, err
	}
	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memoryConfigFrom(cfg))
	if err != nil {
		return nil, nil, err
	}
	return store, cfg, nil
}

func (h *Handler) memoryService() (*memstore.MemoryService, *memstore.Store, *config.Config, error) {
	store, cfg, err := h.memoryStore()
	if err != nil {
		return nil, nil, nil, err
	}
	return memstore.NewMemoryService(store, memoryConfigFrom(cfg)), store, cfg, nil
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeAPIError(w, status, msg)
}

func (h *Handler) handleMemoryOverview(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	o, err := store.Overview(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (h *Handler) handleMemoryEntries(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	entries, err := store.List(r.Context(), memstore.SearchOptions{
		Query: q.Get("q"), Realm: q.Get("realm"), Layer: q.Get("layer"),
		Status: q.Get("status"), Audience: q.Get("audience"), Scope: q.Get("scope"),
		Limit: limit, Offset: offset,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (h *Handler) handleMemoryGetEntry(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	e, err := store.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func decodeBody[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var v T
	body, err := readBodyWithLimit(w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		return v, err
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return v, fmt.Errorf("unexpected trailing JSON value")
	}
	return v, nil
}

// memoryEntryRequest is the owner-facing write DTO. Governance fields such as
// Force, BypassForgetTombstone, domain, confirmations and origin identities are
// deliberately absent: only the host may set them.
type memoryEntryRequest struct {
	Text            string         `json:"text"`
	Realm           string         `json:"realm"`
	Layer           string         `json:"layer"`
	Scope           string         `json:"scope"`
	Audience        string         `json:"audience"`
	Subject         string         `json:"subject"`
	Predicate       string         `json:"predicate"`
	Facet           string         `json:"facet"`
	Value           string         `json:"value"`
	Importance      float64        `json:"importance"`
	EmotionalWeight float64        `json:"emotional_weight"`
	Valence         float64        `json:"valence"`
	Confidence      float64        `json:"confidence"`
	ExpiresAt       *int64         `json:"expires_at"`
	EventAt         *int64         `json:"event_at"`
	EventStart      *int64         `json:"event_start"`
	EventEnd        *int64         `json:"event_end"`
	TemplateKey     string         `json:"template_key"`
	SupersedesID    string         `json:"supersedes_id"`
	EvidenceText    string         `json:"evidence_text"`
	EventPrecision  string         `json:"event_time_precision"`
	EventTimezone   string         `json:"event_timezone"`
	EventTimeSource string         `json:"event_time_source"`
	ValidFrom       *int64         `json:"valid_from"`
	ValidTo         *int64         `json:"valid_to"`
	Qualifiers      string         `json:"qualifiers"`
	Attributes      map[string]any `json:"attributes"`
}

func (dto memoryEntryRequest) addInput() memstore.AddInput {
	return memstore.AddInput{
		Text: dto.Text, Realm: dto.Realm, Layer: dto.Layer, Scope: dto.Scope,
		Audience: dto.Audience, Subject: dto.Subject, Predicate: dto.Predicate,
		Facet: dto.Facet, Value: dto.Value, Importance: dto.Importance,
		EmotionalWeight: dto.EmotionalWeight, Valence: dto.Valence,
		Confidence: dto.Confidence, ExpiresAt: dto.ExpiresAt, EventAt: dto.EventAt,
		EventStart: dto.EventStart, EventEnd: dto.EventEnd, TemplateKey: dto.TemplateKey,
		SupersedesID: dto.SupersedesID, EvidenceText: dto.EvidenceText,
		EventTimePrecision: dto.EventPrecision, EventTimezone: dto.EventTimezone,
		EventTimeSource: dto.EventTimeSource, ValidFrom: dto.ValidFrom,
		ValidTo: dto.ValidTo, Qualifiers: dto.Qualifiers, Attributes: dto.Attributes,
		SourceType: memstore.SourceManual, DomainID: memstore.DomainLegacyUnassigned,
	}
}

func dashboardMemoryContext() memstore.MemoryContext {
	return memstore.MemoryContext{
		DomainID: memstore.DomainLegacyUnassigned,
		ChatKind: memstore.ChatKindAdmin,
		Purpose:  "dashboard",
	}
}

func (h *Handler) handleMemoryAddEntry(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dto, err := decodeBody[memoryEntryRequest](w, r)
	if err != nil {
		status := http.StatusBadRequest
		if isBodyTooLarge(err) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, err.Error())
		return
	}
	in := dto.addInput()
	if in.Facet == memstore.FacetMilestone {
		if in.Layer == "" {
			in.Layer = memstore.LayerEpisodic
		}
		if in.Attributes == nil {
			in.Attributes = map[string]any{}
		}
		if _, ok := in.Attributes["milestone_kind"]; !ok {
			in.Attributes["milestone_kind"] = memstore.MilestoneKindManual
		}
		if in.Importance == 0 {
			in.Importance = 0.9
		}
		if in.Audience == "" {
			in.Audience = "private"
		}
	}
	res, err := svc.Add(r.Context(), dashboardMemoryContext(), in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if res.Action == "blocked_forget" {
		writeError(w, http.StatusConflict, "content was permanently forgotten")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleMemoryInspectEntry(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	res, err := store.Inspect(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "memory not found")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleMemoryUpdateEntry(w http.ResponseWriter, r *http.Request) {
	svc, store, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id := r.PathValue("id")
	dto, err := decodeBody[memoryEntryRequest](w, r)
	if err != nil {
		status := http.StatusBadRequest
		if isBodyTooLarge(err) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, err.Error())
		return
	}
	old, err := store.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "memory not found")
		return
	}
	in := dto.addInput()
	// A body change is a correction, not an in-place overwrite: it gets a new
	// version and keeps the old evidence. Metadata-only edits stay governed too.
	if strings.TrimSpace(in.Text) != "" && strings.TrimSpace(in.Text) != old.Text {
		res, err := svc.Correct(r.Context(), dashboardMemoryContext(), id, in)
		if err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if res.Action == "blocked_forget" {
			writeError(w, http.StatusConflict, "content was permanently forgotten")
			return
		}
		writeJSON(w, http.StatusOK, res.Entry)
		return
	}
	e, err := svc.UpdateMetadata(r.Context(), dashboardMemoryContext(), id, in)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (h *Handler) handleMemoryCorrectEntry(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dto, err := decodeBody[memoryEntryRequest](w, r)
	if err != nil {
		status := http.StatusBadRequest
		if isBodyTooLarge(err) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, err.Error())
		return
	}
	res, err := svc.Correct(r.Context(), dashboardMemoryContext(), r.PathValue("id"), dto.addInput())
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if res.Action == "blocked_forget" {
		writeError(w, http.StatusConflict, "content was permanently forgotten")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleMemoryForgetEntry(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dryRun := true
	expectedRevision := int64(0)
	if raw, readErr := readBodyWithLimit(w, r, defaultMaxJSONBodyBytes); readErr != nil && !errors.Is(readErr, io.EOF) {
		status := http.StatusBadRequest
		if isBodyTooLarge(readErr) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, readErr.Error())
		return
	} else if len(strings.TrimSpace(string(raw))) > 0 {
		var parsed struct {
			DryRun           *bool `json:"dry_run"`
			Confirm          bool  `json:"confirm"`
			ExpectedRevision int64 `json:"expected_revision"`
		}
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&parsed); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		var extra any
		if err := dec.Decode(&extra); err != io.EOF {
			writeError(w, http.StatusBadRequest, "unexpected trailing JSON value")
			return
		}
		expectedRevision = parsed.ExpectedRevision
		if parsed.Confirm {
			dryRun = false
		} else if parsed.DryRun != nil {
			dryRun = *parsed.DryRun
		}
	}
	if !dryRun && expectedRevision <= 0 {
		writeError(w, http.StatusBadRequest, "permanent forget requires confirm=true and expected_revision")
		return
	}
	preview, err := svc.ForgetAtRevision(
		r.Context(), dashboardMemoryContext(), r.PathValue("id"), dryRun, expectedRevision)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "changed since preview") {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	status := http.StatusOK
	if !dryRun && !preview.AlreadyGone {
		// The journal entry is durable before this response, but derived
		// stores are cleaned asynchronously: accepted, not "completed".
		status = http.StatusAccepted
	}
	writeJSON(w, status, preview)
}

func (h *Handler) handleMemoryArchiveEntry(w http.ResponseWriter, r *http.Request) {
	h.memorySetStatus(w, r, memstore.StatusArchived)
}

func (h *Handler) handleMemoryRestoreEntry(w http.ResponseWriter, r *http.Request) {
	h.memorySetStatus(w, r, memstore.StatusActive)
}

func (h *Handler) memorySetStatus(w http.ResponseWriter, r *http.Request, status string) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := svc.SetStatus(r.Context(), dashboardMemoryContext(), r.PathValue("id"), status); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}
