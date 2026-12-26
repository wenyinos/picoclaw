package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"testing"

	"github.com/sipeed/picoclaw/pkg/cron"
	ppid "github.com/sipeed/picoclaw/pkg/pid"
)

func TestCronAPI_JobLifecycle(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerCronRoutes(mux)

	create := doJSON(t, mux, http.MethodPost, "/api/cron/jobs", map[string]any{
		"name":      "group report",
		"message":   "send the report",
		"channel":   "qq",
		"chat_id":   "group:6A1B2C",
		"chat_type": "group",
		"schedule":  map[string]any{"kind": "every", "everyMs": 3600000},
	})
	if create.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", create.Code, create.Body.String())
	}
	var created struct {
		Job cron.CronJob `json:"job"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.Job.Payload.To != "6A1B2C" || created.Job.Payload.ChatType != "group" {
		t.Fatalf("payload = %+v", created.Job.Payload)
	}

	list := doJSON(t, mux, http.MethodGet, "/api/cron/jobs", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d", list.Code)
	}
	var listed struct {
		Jobs []cron.CronJob `json:"jobs"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed.Jobs) != 1 || listed.Jobs[0].ID != created.Job.ID {
		t.Fatalf("jobs = %+v", listed.Jobs)
	}

	path := "/api/cron/jobs/" + created.Job.ID
	updated := doJSON(t, mux, http.MethodPatch, path, map[string]any{"enabled": false})
	if updated.Code != http.StatusOK {
		t.Fatalf("patch status = %d, body=%s", updated.Code, updated.Body.String())
	}
	var updatedBody struct {
		Job cron.CronJob `json:"job"`
	}
	if err := json.Unmarshal(updated.Body.Bytes(), &updatedBody); err != nil {
		t.Fatalf("decode update: %v", err)
	}
	if updatedBody.Job.Enabled || updatedBody.Job.State.NextRunAtMS != nil {
		t.Fatalf("disabled job state = %+v", updatedBody.Job)
	}

	deleted := doJSON(t, mux, http.MethodDelete, path, nil)
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete status = %d", deleted.Code)
	}
	missing := doJSON(t, mux, http.MethodGet, path, nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("get deleted status = %d", missing.Code)
	}
}

func TestCronAPI_RejectsPastOneTimeSchedule(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerCronRoutes(mux)

	rec := doJSON(t, mux, http.MethodPost, "/api/cron/jobs", map[string]any{
		"name":     "late",
		"message":  "too late",
		"channel":  "qq",
		"chat_id":  "6A1B2C",
		"schedule": map[string]any{"kind": "at", "atMs": 1},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
}

func TestCronAPI_RejectsInvalidCronAndTZ(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerCronRoutes(mux)

	badExpr := doJSON(t, mux, http.MethodPost, "/api/cron/jobs", map[string]any{
		"name":     "bad expr",
		"message":  "ping",
		"channel":  "qq",
		"chat_id":  "6A1B2C",
		"schedule": map[string]any{"kind": "cron", "expr": "not-valid"},
	})
	if badExpr.Code != http.StatusBadRequest {
		t.Fatalf("badExpr status = %d, body=%s", badExpr.Code, badExpr.Body.String())
	}

	badTZ := doJSON(t, mux, http.MethodPost, "/api/cron/jobs", map[string]any{
		"name":     "bad tz",
		"message":  "ping",
		"channel":  "qq",
		"chat_id":  "6A1B2C",
		"schedule": map[string]any{"kind": "cron", "expr": "0 9 * * *", "tz": "Invalid/TZ"},
	})
	if badTZ.Code != http.StatusBadRequest {
		t.Fatalf("badTZ status = %d, body=%s", badTZ.Code, badTZ.Body.String())
	}
}

func TestCronAPI_RunJobReturns503WhenGatewayStopped(t *testing.T) {
	t.Setenv("PICOCLAW_HOME", t.TempDir())
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerCronRoutes(mux)

	rec := doJSON(t, mux, http.MethodPost, "/api/cron/jobs/job-123/run", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503, body=%s", rec.Code, rec.Body.String())
	}
}

func TestCronAPI_RunJobProxiesToGateway(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PICOCLAW_HOME", home)

	var (
		gotAuth string
		gotID   string
	)
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/internal/cron/run" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		var body struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotID = body.ID
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"job": map[string]any{"id": body.ID}})
	}))
	defer gw.Close()

	parsed, err := url.Parse(gw.URL)
	if err != nil {
		t.Fatalf("parse gw url: %v", err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatalf("parse gw port: %v", err)
	}
	writeTestPidFile(t, ppid.PidFileData{
		PID:   os.Getpid(),
		Host:  parsed.Hostname(),
		Port:  port,
		Token: "secret-gw-token",
	})
	t.Cleanup(func() { ppid.RemovePidFile(globalConfigDir()) })

	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerCronRoutes(mux)

	rec := doJSON(t, mux, http.MethodPost, "/api/cron/jobs/job-42/run", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if gotAuth != "Bearer secret-gw-token" {
		t.Fatalf("Authorization = %q, want Bearer secret-gw-token", gotAuth)
	}
	if gotID != "job-42" {
		t.Fatalf("forwarded id = %q, want job-42", gotID)
	}
}
