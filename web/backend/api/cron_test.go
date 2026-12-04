package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sipeed/picoclaw/pkg/cron"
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
