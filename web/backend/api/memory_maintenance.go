package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/statebackup"
)

const (
	maxBackupUploadBytes    int64 = 256 << 20 // 256 MiB
	memoryBackupFilePrefix        = "memory-backup-"
	fullBackupFilePrefix          = "full-backup-"
	backupArchiveFileSuffix       = ".tar.gz"
)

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

func validateBackupArchiveName(name, scope string) (string, error) {
	cleaned := strings.TrimSpace(name)
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "", fmt.Errorf("invalid backup file name")
	}
	if filepath.Base(cleaned) != cleaned || strings.Contains(cleaned, "..") ||
		strings.ContainsAny(cleaned, `/\`) {
		return "", fmt.Errorf("invalid backup file name")
	}
	prefix := memoryBackupFilePrefix
	if scope == "full" {
		prefix = fullBackupFilePrefix
	}
	if !strings.HasPrefix(cleaned, prefix) || !strings.HasSuffix(cleaned, backupArchiveFileSuffix) {
		return "", fmt.Errorf("invalid backup file name")
	}
	return cleaned, nil
}

func backupDirectoryForScope(cfg *config.Config, scope string) string {
	if scope == "full" {
		return filepath.Join(config.GetHome(), "backups")
	}
	return memstore.BackupDirFor(memstore.ResolveDBPath(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath))
}

func normalizeBackupScope(raw string) (string, error) {
	scope := strings.ToLower(strings.TrimSpace(raw))
	if scope == "" {
		return "memory", nil
	}
	if scope != "memory" && scope != "full" {
		return "", fmt.Errorf("scope must be memory or full")
	}
	return scope, nil
}

func (h *Handler) handleMemoryDownloadBackup(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	scope, err := normalizeBackupScope(r.URL.Query().Get("scope"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, err := validateBackupArchiveName(r.PathValue("name"), scope)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	backupDir := filepath.Clean(backupDirectoryForScope(cfg, scope))
	fullPath := filepath.Clean(filepath.Join(backupDir, name))
	if filepath.Dir(fullPath) != backupDir {
		writeError(w, http.StatusBadRequest, "invalid backup path")
		return
	}
	info, err := os.Lstat(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "backup not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !info.Mode().IsRegular() {
		writeError(w, http.StatusBadRequest, "backup path is not a regular file")
		return
	}

	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, fullPath)
}

func (h *Handler) handleMemoryUploadBackup(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBackupUploadBytes)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		status := http.StatusBadRequest
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, "invalid upload form: "+err.Error())
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	scopeRaw := r.URL.Query().Get("scope")
	if strings.TrimSpace(scopeRaw) == "" {
		scopeRaw = r.FormValue("scope")
	}
	scope, err := normalizeBackupScope(scopeRaw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "backup file field 'file' is required")
		return
	}
	defer func() { _ = file.Close() }()

	backupDir := backupDirectoryForScope(cfg, scope)
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "create backup dir: "+err.Error())
		return
	}

	tmp, err := os.CreateTemp(backupDir, ".upload-*.tar.gz")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create temp upload file: "+err.Error())
		return
	}
	tmpPath := tmp.Name()
	keepFile := false
	defer func() {
		if !keepFile {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		writeError(w, http.StatusInternalServerError, "chmod upload file: "+err.Error())
		return
	}
	written, err := io.Copy(tmp, io.LimitReader(file, maxBackupUploadBytes+1))
	if err != nil {
		_ = tmp.Close()
		writeError(w, http.StatusInternalServerError, "write upload file: "+err.Error())
		return
	}
	if written > maxBackupUploadBytes {
		_ = tmp.Close()
		writeError(w, http.StatusRequestEntityTooLarge, "backup archive exceeds size limit")
		return
	}
	if written == 0 {
		_ = tmp.Close()
		writeError(w, http.StatusBadRequest, "uploaded backup archive is empty")
		return
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		writeError(w, http.StatusInternalServerError, "sync upload file: "+err.Error())
		return
	}
	if err := tmp.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "close upload file: "+err.Error())
		return
	}

	prefix := memoryBackupFilePrefix
	if scope == "full" {
		prefix = fullBackupFilePrefix
	}
	targetName := fmt.Sprintf(
		"%supload-%s%s",
		prefix,
		time.Now().UTC().Format("20060102-150405"),
		backupArchiveFileSuffix,
	)
	if header != nil {
		if candidate, nameErr := validateBackupArchiveName(header.Filename, scope); nameErr == nil {
			if _, statErr := os.Stat(filepath.Join(backupDir, candidate)); errors.Is(statErr, os.ErrNotExist) {
				targetName = candidate
			}
		}
	}
	finalPath := filepath.Join(backupDir, targetName)
	if _, statErr := os.Stat(finalPath); statErr == nil {
		targetName = fmt.Sprintf(
			"%supload-%d%s",
			prefix,
			time.Now().UTC().UnixNano(),
			backupArchiveFileSuffix,
		)
		finalPath = filepath.Join(backupDir, targetName)
	}

	if scope == "full" {
		if _, err := statebackup.VerifyArchive(tmpPath); err != nil {
			writeError(w, http.StatusBadRequest, "backup verification failed: "+err.Error())
			return
		}
		if err := os.Rename(tmpPath, finalPath); err != nil {
			writeError(w, http.StatusInternalServerError, "store backup archive: "+err.Error())
			return
		}
		keepFile = true
		info, _ := statebackup.InspectArchive(finalPath)
		backups, _ := statebackup.ListFullBackups(config.GetHome())
		writeJSON(w, http.StatusOK, map[string]any{"full_backup": info, "full_backups": backups})
		return
	}

	store, _, err := h.memoryStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	verified, err := store.VerifyBackupArchiveFile(r.Context(), tmpPath, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "backup verification failed: "+err.Error())
		return
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		writeError(w, http.StatusInternalServerError, "store backup archive: "+err.Error())
		return
	}
	keepFile = true
	verified.Name = targetName
	backups, _ := store.ListBackups()
	writeJSON(w, http.StatusOK, map[string]any{"backup": verified, "backups": backups})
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
	_, store, cfg, err := h.memoryService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "capsule id is required")
		return
	}
	mcfg := memoryConfigFrom(cfg)
	if raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("inject_fictional"))); raw == "1" || raw == "true" {
		mcfg.InjectFictional = true
	}
	svc := memstore.NewMemoryService(store, mcfg)
	mc := domainMemoryContext(r.URL.Query().Get("domain_id"))
	mc.Channel = strings.TrimSpace(r.URL.Query().Get("channel"))
	capsule, err := svc.LoadCapsule(r.Context(), mc, id, cfg.Memory.BudgetTokens)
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
	q := r.URL.Query()
	entries, err := store.ExportEntries(r.Context(), memstore.SearchOptions{
		Query:    strings.TrimSpace(q.Get("q")),
		Realm:    strings.TrimSpace(q.Get("realm")),
		Layer:    strings.TrimSpace(q.Get("layer")),
		Status:   strings.TrimSpace(q.Get("status")),
		Audience: strings.TrimSpace(q.Get("audience")),
		Scope:    strings.TrimSpace(q.Get("scope")),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="memory-export.ndjson"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	enc := json.NewEncoder(w)
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			return
		}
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
		writeError(
			w,
			http.StatusBadRequest,
			"repair apply requires a preview guard (filter_fingerprint and expected_count)",
		)
		return
	}
	updated, backup, err := svc.ApplyRepairGuarded(
		r.Context(),
		dashboardMemoryContext(),
		body.Filter,
		body.Target,
		&memstore.RepairGuard{
			FilterFingerprint: body.FilterFingerprint,
			ExpectedCount:     *body.ExpectedCount,
			ExpectedRevision:  body.ExpectedRevision,
		},
	)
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
