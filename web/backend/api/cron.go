package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/adhocore/gronx"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/cron"
	ppid "github.com/sipeed/picoclaw/pkg/pid"
)

type cronJobCreateRequest struct {
	Name     string            `json:"name"`
	Message  string            `json:"message"`
	Channel  string            `json:"channel"`
	ChatID   string            `json:"chat_id"`
	ChatType string            `json:"chat_type"`
	Schedule cron.CronSchedule `json:"schedule"`
	Deliver  bool              `json:"deliver"`
	Enabled  *bool             `json:"enabled"`
}

type cronJobUpdateRequest struct {
	Name     *string            `json:"name"`
	Message  *string            `json:"message"`
	Channel  *string            `json:"channel"`
	ChatID   *string            `json:"chat_id"`
	ChatType *string            `json:"chat_type"`
	Schedule *cron.CronSchedule `json:"schedule"`
	Deliver  *bool              `json:"deliver"`
	Enabled  *bool              `json:"enabled"`
}

// registerCronRoutes binds scheduled-job management endpoints. Jobs are read
// from and written to <workspace>/cron/jobs.json; the running gateway reloads
// that file through its existing CronService watcher.
func (h *Handler) registerCronRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cron/jobs", h.handleListCronJobs)
	mux.HandleFunc("GET /api/cron/jobs/{id}", h.handleGetCronJob)
	mux.HandleFunc("POST /api/cron/jobs", h.handleCreateCronJob)
	mux.HandleFunc("PATCH /api/cron/jobs/{id}", h.handleUpdateCronJob)
	mux.HandleFunc("DELETE /api/cron/jobs/{id}", h.handleDeleteCronJob)
	mux.HandleFunc("POST /api/cron/jobs/{id}/run", h.handleRunCronJob)
}

func (h *Handler) loadCronService() (*cron.CronService, error) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	storePath := filepath.Join(cfg.WorkspacePath(), "cron", "jobs.json")
	cs := cron.NewCronService(storePath, nil)
	if err := cs.Load(); err != nil {
		return nil, fmt.Errorf("load cron jobs: %w", err)
	}
	return cs, nil
}

func (h *Handler) handleListCronJobs(w http.ResponseWriter, r *http.Request) {
	h.cronMu.Lock()
	defer h.cronMu.Unlock()

	cs, err := h.loadCronService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	jobs := cs.ListJobs(true)
	if jobs == nil {
		jobs = []cron.CronJob{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (h *Handler) handleGetCronJob(w http.ResponseWriter, r *http.Request) {
	h.cronMu.Lock()
	defer h.cronMu.Unlock()

	cs, err := h.loadCronService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	job, ok := cs.GetJob(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": job})
}

func (h *Handler) handleCreateCronJob(w http.ResponseWriter, r *http.Request) {
	var req cronJobCreateRequest
	if err := decodeCronRequest(w, r, &req); err != nil {
		if isBodyTooLarge(err) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.Message = strings.TrimSpace(req.Message)
	req.Channel = strings.TrimSpace(req.Channel)
	req.ChatID = normalizeCronTarget(req.Channel, req.ChatID)
	req.ChatType = normalizeCronChatType(req.ChatType)
	if req.Name == "" || req.Message == "" || req.Channel == "" || req.ChatID == "" {
		writeError(w, http.StatusBadRequest, "name, message, channel and chat_id are required")
		return
	}
	if err := validateCronSchedule(&req.Schedule); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	h.cronMu.Lock()
	defer h.cronMu.Unlock()

	cs, err := h.loadCronService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	job, err := cs.AddJobWithPayload(req.Name, req.Schedule, cron.CronPayload{
		Kind:     "agent_turn",
		Message:  req.Message,
		Channel:  req.Channel,
		To:       req.ChatID,
		ChatType: req.ChatType,
		Deliver:  req.Deliver,
	}, enabled)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	created, _ := cs.GetJob(job.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"job": created})
}

func (h *Handler) handleUpdateCronJob(w http.ResponseWriter, r *http.Request) {
	var req cronJobUpdateRequest
	if err := decodeCronRequest(w, r, &req); err != nil {
		if isBodyTooLarge(err) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	h.cronMu.Lock()
	defer h.cronMu.Unlock()

	cs, err := h.loadCronService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	job, ok := cs.GetJob(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}

	patches := 0
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			writeError(w, http.StatusBadRequest, "name cannot be empty")
			return
		}
		job.Name = name
		patches++
	}
	if req.Message != nil {
		message := strings.TrimSpace(*req.Message)
		if message == "" {
			writeError(w, http.StatusBadRequest, "message cannot be empty")
			return
		}
		job.Payload.Message = message
		patches++
	}
	if req.Channel != nil || req.ChatID != nil {
		channel := job.Payload.Channel
		if req.Channel != nil {
			channel = strings.TrimSpace(*req.Channel)
		}
		chatID := job.Payload.To
		if req.ChatID != nil {
			chatID = normalizeCronTarget(channel, *req.ChatID)
		}
		if channel == "" || chatID == "" {
			writeError(w, http.StatusBadRequest, "channel and chat_id cannot be empty")
			return
		}
		job.Payload.Channel = channel
		job.Payload.To = chatID
		patches++
	}
	if req.ChatType != nil {
		job.Payload.ChatType = normalizeCronChatType(*req.ChatType)
		patches++
	}
	if req.Schedule != nil {
		if err := validateCronSchedule(req.Schedule); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		job.Schedule = *req.Schedule
		job.DeleteAfterRun = req.Schedule.Kind == "at"
		patches++
	}
	if req.Deliver != nil {
		job.Payload.Deliver = *req.Deliver
		if job.Payload.Command != "" && *req.Deliver {
			writeError(w, http.StatusBadRequest, "command jobs cannot deliver directly")
			return
		}
		patches++
	}
	if req.Enabled != nil {
		job.Enabled = *req.Enabled
		patches++
	}
	if patches == 0 {
		writeError(w, http.StatusBadRequest, "at least one field is required")
		return
	}
	if job.Payload.Command != "" {
		job.Payload.Deliver = false
	}

	if err := cs.UpdateJob(job); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := cs.GetJob(job.ID)
	writeJSON(w, http.StatusOK, map[string]any{"job": updated})
}

func (h *Handler) handleDeleteCronJob(w http.ResponseWriter, r *http.Request) {
	h.cronMu.Lock()
	defer h.cronMu.Unlock()

	cs, err := h.loadCronService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !cs.RemoveJob(r.PathValue("id")) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Handler) handleRunCronJob(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(r.PathValue("id"))
	if jobID == "" {
		writeError(w, http.StatusBadRequest, "job id is required")
		return
	}

	pidData := ppid.ReadPidFileWithCheck(globalConfigDir())
	if pidData == nil || pidData.Token == "" {
		writeError(w, http.StatusServiceUnavailable, "gateway is not running")
		return
	}

	payload, err := json.Marshal(map[string]string{"id": jobID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("marshal request: %v", err))
		return
	}

	host := pidData.Host
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	targetURL := "http://" + net.JoinHostPort(host, strconv.Itoa(pidData.Port)) + "/api/internal/cron/run"
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, targetURL, bytes.NewReader(payload))
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("build gateway request: %v", err))
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+pidData.Token)

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("failed to reach gateway: %v", err))
		return
	}
	defer resp.Body.Close()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func decodeCronRequest(w http.ResponseWriter, r *http.Request, target any) error {
	body, err := readBodyWithLimit(w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return fmt.Errorf("request body is required")
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("invalid request body: %w", err)
	}
	return nil
}

func validateCronSchedule(schedule *cron.CronSchedule) error {
	if schedule == nil {
		return fmt.Errorf("schedule is required")
	}
	if tz := strings.TrimSpace(schedule.TZ); tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return fmt.Errorf("invalid schedule.tz %q: %w", tz, err)
		}
	}
	switch schedule.Kind {
	case "at":
		if schedule.AtMS == nil || *schedule.AtMS <= time.Now().UnixMilli() {
			return fmt.Errorf("schedule.atMs must be a future timestamp")
		}
	case "every":
		if schedule.EveryMS == nil || *schedule.EveryMS <= 0 {
			return fmt.Errorf("schedule.everyMs must be positive")
		}
	case "cron":
		expr := strings.TrimSpace(schedule.Expr)
		if expr == "" {
			return fmt.Errorf("schedule.expr is required")
		}
		if !gronx.New().IsValid(expr) {
			return fmt.Errorf("invalid cron expression %q", expr)
		}
	default:
		return fmt.Errorf("schedule.kind must be at, every or cron")
	}
	return nil
}

func normalizeCronTarget(channel, chatID string) string {
	chatID = strings.TrimSpace(chatID)
	if !strings.EqualFold(strings.TrimSpace(channel), "qq") {
		return chatID
	}
	lower := strings.ToLower(chatID)
	switch {
	case strings.HasPrefix(lower, "group:"):
		return strings.TrimSpace(chatID[len("group:"):])
	case strings.HasPrefix(lower, "direct:"):
		return strings.TrimSpace(chatID[len("direct:"):])
	default:
		return chatID
	}
}

func normalizeCronChatType(chatType string) string {
	switch strings.ToLower(strings.TrimSpace(chatType)) {
	case "group":
		return "group"
	case "private", "direct":
		return "direct"
	case "public", "channel":
		return "channel"
	default:
		return ""
	}
}
