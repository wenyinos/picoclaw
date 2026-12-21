package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/statebackup"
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
	mux.HandleFunc("POST /api/memory/clusters/{id}/members", h.handleMemoryClusterMembers)
	mux.HandleFunc("POST /api/memory/clusters/{id}/summaries", h.handleMemoryGenerateSummary)
	mux.HandleFunc("GET /api/memory/clusters/{id}/summaries", h.handleMemoryListSummaries)
	mux.HandleFunc("GET /api/memory/summaries/{id}/evidence", h.handleMemorySummaryEvidence)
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

func (h *Handler) handleMemoryLedgerHealth(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	health, err := store.LedgerHealth(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, health)
}

func (h *Handler) handleMemoryLedgerReplay(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dryRun := true
	if raw, readErr := readBodyWithLimit(w, r, defaultMaxJSONBodyBytes); readErr != nil && !errors.Is(readErr, io.EOF) {
		status := http.StatusBadRequest
		if isBodyTooLarge(readErr) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, readErr.Error())
		return
	} else if len(strings.TrimSpace(string(raw))) > 0 {
		var parsed struct {
			DryRun  *bool `json:"dry_run"`
			Confirm bool  `json:"confirm"`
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
		if parsed.Confirm {
			dryRun = false
		} else if parsed.DryRun != nil {
			dryRun = *parsed.DryRun
		}
	}
	ctx := memstore.WithAudit(r.Context(), "dashboard@owner", "")
	if dryRun {
		preview, err := store.PreviewForgetReplay(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, preview)
		return
	}
	result, err := store.ExecuteForgetReplay(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Main-database replay is synchronous, but requeued derived-store cleanup is
	// asynchronous; 202 keeps that contract visible.
	writeJSON(w, http.StatusAccepted, result)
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
	c, err := svc.UpdateCommitmentStatus(r.Context(), dashboardMemoryContext(), r.PathValue("id"), in.Status, in.Evidence)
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
	if err := svc.RecordRecallFeedback(r.Context(), dashboardMemoryContext(), r.PathValue("id"), in.Feedback); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) handleMemoryJobs(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	jobs, err := store.ListJobs(r.Context(), r.URL.Query().Get("state"), 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stats, err := store.JobStats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	receipts := map[string]map[string]int{}
	for _, job := range jobs {
		if job.Kind != "forget_cleanup" {
			continue
		}
		if summary, summaryErr := store.ReceiptSummaryForJob(r.Context(), job.JobID); summaryErr == nil {
			receipts[job.JobID] = summary
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs, "stats": stats, "receipts": receipts})
}

func (h *Handler) handleMemoryRequeueJob(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		Confirm bool `json:"confirm"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !body.Confirm {
		writeError(w, http.StatusBadRequest, "requeue requires confirm=true")
		return
	}
	ctx := memstore.WithAudit(r.Context(), "dashboard@owner", "")
	job, err := svc.RequeueJob(ctx, dashboardMemoryContext(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (h *Handler) handleMemoryRecovery(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	status, err := store.RecoveryStatus(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) handleMemoryOriginUnavailable(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		Confirm bool `json:"confirm"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !body.Confirm {
		writeError(w, http.StatusBadRequest, "marking a source unavailable requires confirm=true")
		return
	}
	ctx := memstore.WithAudit(r.Context(), "dashboard@owner", "")
	if err := svc.MarkOriginUnavailable(ctx, dashboardMemoryContext(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusConflict, err.Error())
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
	}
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

func (h *Handler) handleMemoryRelationship(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rel, err := store.GetRelationship(r.Context())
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
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := svc.SetRelationshipState(r.Context(), dashboardMemoryContext(), memstore.RelationshipUpdate{
		Key: body.Key, Value: body.Value, Confidence: body.Confidence,
		DomainID: memstore.DomainLegacyUnassigned, Realm: memstore.RealmReal, Audience: "private",
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// A direct owner stage edit supersedes any pending candidate.
	if body.Key == memstore.RelationshipKeyStage {
		if err := svc.RemoveCompanionKey(r.Context(), dashboardMemoryContext(),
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
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.EqualFold(strings.TrimSpace(body.Action), "evaluate") {
		cand, err := svc.EvaluateRelationshipStage(r.Context(), dashboardMemoryContext())
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"candidate": cand})
		return
	}
	st, err := svc.ConfirmRelationshipStage(r.Context(), dashboardMemoryContext(),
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
		Key string `json:"key"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := svc.RemoveCompanionKey(r.Context(), dashboardMemoryContext(), body.Key); err != nil {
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

func (h *Handler) handleMemoryBackups(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	backups, err := memstore.ListBackupsFor(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	restore, err := memstore.PendingRestoreFor(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lastRestore, err := memstore.LastRestoreReport(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	fullBackups, fullErr := statebackup.ListFullBackups(config.GetHome())
	if fullErr != nil {
		writeError(w, http.StatusInternalServerError, fullErr.Error())
		return
	}
	fullRestore, err := statebackup.FullRestoreStatusFor(config.GetHome())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lastFullRestore, err := statebackup.LastReport(config.GetHome())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"backups":           backups,
		"restore":           restore,
		"last_restore":      lastRestore,
		"full_backups":      fullBackups,
		"full_restore":      fullRestore,
		"last_full_restore": lastFullRestore,
	})
}

func (h *Handler) handleMemoryCreateBackup(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	scope := "memory"
	if raw, readErr := readBodyWithLimit(w, r, 1<<16); readErr != nil && !errors.Is(readErr, io.EOF) {
		status := http.StatusBadRequest
		if isBodyTooLarge(readErr) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, readErr.Error())
		return
	} else if len(strings.TrimSpace(string(raw))) > 0 {
		var body struct {
			Scope string `json:"scope"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(body.Scope) != "" {
			scope = strings.ToLower(strings.TrimSpace(body.Scope))
		}
	}
	if scope == "full" {
		info, err := statebackup.CreateFullBackup(r.Context(), statebackup.BackupOptions{
			Home:         config.GetHome(),
			ConfigPath:   h.configPath,
			Workspace:    cfg.Agents.Defaults.Workspace,
			MemoryDBPath: cfg.Memory.DBPath,
			Retention:    cfg.Memory.EffectiveBackupRetention(),
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		backups, _ := statebackup.ListFullBackups(config.GetHome())
		writeJSON(w, http.StatusOK, map[string]any{"full_backup": info, "full_backups": backups})
		return
	}
	if scope != "memory" {
		writeError(w, http.StatusBadRequest, "scope must be memory or full")
		return
	}
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	info, err := store.CreateBackup(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	backups, err := store.ListBackups()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"backup":  info,
		"backups": backups,
	})
}

func (h *Handler) handleMemoryRestoreBackup(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		Name    string `json:"name"`
		Scope   string `json:"scope"`
		Migrate bool   `json:"migrate"`
		Confirm bool   `json:"confirm"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !body.Confirm {
		writeError(w, http.StatusBadRequest, "restore requires confirm=true")
		return
	}
	scope := strings.ToLower(strings.TrimSpace(body.Scope))
	if scope == "" {
		scope = "memory"
	}
	if scope == "full" {
		status, err := statebackup.RequestFullRestore(r.Context(), statebackup.BackupOptions{
			Home:         config.GetHome(),
			ConfigPath:   h.configPath,
			Workspace:    cfg.Agents.Defaults.Workspace,
			MemoryDBPath: cfg.Memory.DBPath,
		}, body.Name, body.Migrate)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, status)
		return
	}
	if scope != "memory" {
		writeError(w, http.StatusBadRequest, "scope must be memory or full")
		return
	}
	if full, _ := statebackup.FullRestoreStatusFor(config.GetHome()); full.Pending {
		writeError(w, http.StatusConflict, "cancel the pending full restore first")
		return
	}
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	status, err := store.RequestRestore(r.Context(), body.Name, body.Migrate)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) handleMemoryCancelRestore(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("scope")), "full") {
		if err := statebackup.CancelFullRestore(config.GetHome()); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, statebackup.RestoreStatus{})
		return
	}
	if _, err := memstore.CancelPendingRestore(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, memstore.RestoreStatus{})
}

// handleMemoryEmbeddingBackfill manually indexes pending memories. It refuses
// to run when the optional entry_embeddings table is missing.
func (h *Handler) handleMemoryEmbeddingBackfill(w http.ResponseWriter, r *http.Request) {
	if !h.embeddingBackfillMu.TryLock() {
		writeError(w, http.StatusConflict, "embedding backfill is already running")
		return
	}
	defer h.embeddingBackfillMu.Unlock()

	store, cfg, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !store.HasEmbeddingTable(r.Context()) {
		writeError(w, http.StatusBadRequest, agent.ErrEmbeddingTableMissing.Error())
		return
	}
	if !store.HasEmbeddingChunkTable(r.Context()) {
		writeError(w, http.StatusBadRequest, agent.ErrEmbeddingChunkTableMissing.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	report, err := agent.BackfillEmbeddingVectors(ctx, cfg, 0)
	if err != nil {
		switch {
		case errors.Is(err, agent.ErrMemoryDisabled),
			errors.Is(err, agent.ErrEmbeddingModelNotConfigured),
			errors.Is(err, agent.ErrEmbeddingProviderUnavailable),
			errors.Is(err, agent.ErrEmbeddingTableMissing),
			errors.Is(err, agent.ErrEmbeddingChunkTableMissing):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *Handler) handleMemoryCompact(w http.ResponseWriter, r *http.Request) {
	svc, _, cfg, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, err := svc.Compact(r.Context(), dashboardMemoryContext(), cfg.Memory.EpisodicRetentionDays)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"archived": n})
}

func (h *Handler) handleMemoryMigrationStatus(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	status, err := store.MigrationStatus(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) handleMemoryMigrationApply(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		Confirm bool `json:"confirm"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !body.Confirm {
		writeError(w, http.StatusBadRequest, "migration apply requires confirm=true")
		return
	}
	report, err := svc.ApplyMigration(r.Context(), dashboardMemoryContext())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *Handler) handleMemoryOps(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	ops, err := store.ListOperations(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"operations": ops})
}

func (h *Handler) handleMemoryCapsule(w http.ResponseWriter, r *http.Request) {
	store, cfg, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "capsule id is required")
		return
	}
	channel := strings.TrimSpace(r.URL.Query().Get("channel"))
	inject := cfg.Memory.InjectFictional
	if raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("inject_fictional"))); raw == "1" || raw == "true" {
		inject = true
	}
	capsule, err := store.LoadCapsule(r.Context(), id, channel,
		cfg.Memory.PrivateChannelExclusions, inject, cfg.Memory.BudgetTokens)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, capsule)
}

func (h *Handler) handleMemoryImport(w http.ResponseWriter, r *http.Request) {
	// Import reads a host filesystem path and persists quarantined legacy facts.
	// It is a maintenance operation with its own report and audit trail, not an
	// HTTP capability that should accept an arbitrary server path.
	writeError(w, http.StatusGone,
		"HTTP memory import is disabled; run `picoclaw memory import --from <workspace>` from the host")
}

func (h *Handler) handleMemoryExport(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	entries, err := store.ExportEntries(r.Context(), memstore.SearchOptions{})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	enc := json.NewEncoder(w)
	for _, e := range entries {
		_ = enc.Encode(e)
	}
}

func (h *Handler) handleMemoryStats(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, map[string]any{"overview": o, "db_path": store.Path(), "db_size": o.DBSize})
}

func (h *Handler) handleMemoryRepairPreview(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	filter, err := decodeBody[memstore.RepairFilter](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid repair filter: "+err.Error())
		return
	}
	preview, err := store.PreviewRepair(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *Handler) handleMemoryRepairApply(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		Filter            memstore.RepairFilter `json:"filter"`
		Target            memstore.RepairTarget `json:"target"`
		FilterFingerprint string                `json:"filter_fingerprint"`
		ExpectedCount     *int                  `json:"expected_count"`
		ExpectedRevision  int64                 `json:"expected_revision"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid repair request: "+err.Error())
		return
	}
	if strings.TrimSpace(body.FilterFingerprint) == "" || body.ExpectedCount == nil {
		writeError(w, http.StatusBadRequest, "repair apply requires a preview guard (filter_fingerprint and expected_count)")
		return
	}
	updated, backup, err := svc.ApplyRepairGuarded(r.Context(), dashboardMemoryContext(), body.Filter, body.Target, &memstore.RepairGuard{
		FilterFingerprint: body.FilterFingerprint,
		ExpectedCount:     *body.ExpectedCount,
		ExpectedRevision:  body.ExpectedRevision,
	})
	if err != nil {
		if errors.Is(err, memstore.ErrRepairPreviewMismatch) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated, "backup": backup})
}

func (h *Handler) handleMemoryUpgradePreview(w http.ResponseWriter, r *http.Request) {
	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	preview, err := store.PreviewUpgrade(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *Handler) handleMemoryUpgradeApply(w http.ResponseWriter, r *http.Request) {
	svc, _, _, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := decodeBody[struct {
		Confirm bool `json:"confirm"`
	}](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !body.Confirm {
		writeError(w, http.StatusBadRequest, "one-time upgrade requires confirm=true")
		return
	}
	ctx := memstore.WithAudit(r.Context(), "dashboard@owner", "")
	report, err := svc.ApplyUpgrade(ctx, dashboardMemoryContext())
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}
