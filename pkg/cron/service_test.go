package cron

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSaveStore_FilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file permission bits are not enforced on Windows")
	}

	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "cron", "jobs.json")

	cs := NewCronService(storePath, nil)

	_, err := cs.AddJob("test", CronSchedule{Kind: "every", EveryMS: int64Ptr(60000)}, "hello", "cli", "direct")
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}

	info, err := os.Stat(storePath)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}

	perm := info.Mode().Perm()
	if perm != 0o600 {
		t.Errorf("cron store has permission %04o, want 0600", perm)
	}
}

func int64Ptr(v int64) *int64 {
	return &v
}

func setupService(t *testing.T, handler JobHandler) (*CronService, string) {
	t.Helper()
	tmpFile := filepath.Join(t.TempDir(), "cron", "jobs.json")
	cs := NewCronService(tmpFile, handler)
	return cs, tmpFile
}

func TestCronService_CRUD(t *testing.T) {
	cs, path := setupService(t, nil)
	defer os.Remove(path)

	// Test AddJob
	at := time.Now().Add(time.Hour).UnixMilli()
	job, err := cs.AddJob("Task1", CronSchedule{Kind: "at", AtMS: &at}, "msg", "ch", "to")
	if err != nil || job.ID == "" {
		t.Fatalf("AddJob failed: %v", err)
	}

	// Test ListJobs
	if len(cs.ListJobs(true)) != 1 {
		t.Error("ListJobs should return 1 job")
	}

	// Test UpdateJob
	job.Name = "UpdatedName"
	err = cs.UpdateJob(job)
	if err != nil || cs.store.Jobs[0].Name != "UpdatedName" {
		t.Error("UpdateJob failed")
	}

	// Test EnableJob
	cs.EnableJob(job.ID, false)
	if cs.store.Jobs[0].Enabled != false || cs.store.Jobs[0].State.NextRunAtMS != nil {
		t.Error("EnableJob(false) failed to clear state")
	}

	// Test RemoveJob
	removed := cs.RemoveJob(job.ID)
	if !removed || len(cs.store.Jobs) != 0 {
		t.Error("RemoveJob failed")
	}
}

func TestCronService_GetJobReturnsCopy(t *testing.T) {
	cs, path := setupService(t, nil)
	defer os.Remove(path)

	everyMS := int64(60_000)
	job, err := cs.AddJob("Task1", CronSchedule{Kind: "every", EveryMS: &everyMS}, "msg", "ch", "to")
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}
	if job.State.NextRunAtMS == nil {
		t.Fatal("expected initial next run")
	}
	nextRun := *job.State.NextRunAtMS

	got, ok := cs.GetJob(job.ID)
	if !ok {
		t.Fatal("GetJob should find job")
	}
	got.Name = "mutated"
	got.Payload.Message = "changed"
	if got.Schedule.EveryMS != nil {
		*got.Schedule.EveryMS = 120_000
	}
	if got.State.NextRunAtMS != nil {
		*got.State.NextRunAtMS = time.Now().Add(3 * time.Hour).UnixMilli()
	}

	again, ok := cs.GetJob(job.ID)
	if !ok {
		t.Fatal("GetJob should still find job")
	}
	if again.Name != "Task1" || again.Payload.Message != "msg" {
		t.Fatalf("GetJob should return a copy, got %+v", again)
	}
	if again.Schedule.EveryMS == nil || *again.Schedule.EveryMS != everyMS {
		t.Fatalf("GetJob should not alias schedule pointers, got %+v", again.Schedule)
	}
	if again.State.NextRunAtMS == nil || *again.State.NextRunAtMS != nextRun {
		t.Fatalf("GetJob should not alias state pointers, got %+v", again.State)
	}
}

func TestCronService_UpdateJobRecomputesNextRunOnScheduleOrEnabledChange(t *testing.T) {
	cs, path := setupService(t, nil)
	defer os.Remove(path)

	at := time.Now().Add(time.Hour).UnixMilli()
	job, err := cs.AddJob("Task1", CronSchedule{Kind: "at", AtMS: &at}, "msg", "ch", "to")
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}
	if job.State.NextRunAtMS == nil {
		t.Fatal("expected initial next run")
	}
	initialNextRun := *job.State.NextRunAtMS

	everyMS := int64(30_000)
	job.Schedule = CronSchedule{Kind: "every", EveryMS: &everyMS}
	if err := cs.UpdateJob(job); err != nil {
		t.Fatalf("UpdateJob schedule failed: %v", err)
	}
	updated, ok := cs.GetJob(job.ID)
	if !ok {
		t.Fatal("updated job not found")
	}
	if updated.State.NextRunAtMS == nil {
		t.Fatal("expected recomputed next run after schedule change")
	}
	if *updated.State.NextRunAtMS == initialNextRun {
		t.Fatalf("next run should be recomputed, still %d", initialNextRun)
	}

	if disabled := cs.EnableJob(job.ID, false); disabled == nil {
		t.Fatal("EnableJob(false) returned nil")
	}
	disabled, ok := cs.GetJob(job.ID)
	if !ok {
		t.Fatal("disabled job not found")
	}
	disabled.Enabled = true
	if err := cs.UpdateJob(disabled); err != nil {
		t.Fatalf("UpdateJob enabled failed: %v", err)
	}
	reenabled, ok := cs.GetJob(job.ID)
	if !ok {
		t.Fatal("reenabled job not found")
	}
	if !reenabled.Enabled || reenabled.State.NextRunAtMS == nil {
		t.Fatalf("expected enabled job with next run, got %+v", reenabled)
	}
}

func TestCronService_UpdateJobPreservesRunStateOnPayloadOnlyChange(t *testing.T) {
	cs, path := setupService(t, nil)
	defer os.Remove(path)

	everyMS := int64(60_000)
	job, err := cs.AddJob("Task1", CronSchedule{Kind: "every", EveryMS: &everyMS}, "msg", "ch", "to")
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}
	lastRun := time.Now().Add(-time.Minute).UnixMilli()
	job.State.LastRunAtMS = &lastRun
	job.State.LastStatus = "ok"
	job.State.LastError = "previous"
	if job.State.NextRunAtMS == nil {
		t.Fatal("expected next run before update")
	}
	nextRun := *job.State.NextRunAtMS

	job.Payload.Message = "updated msg"
	if err := cs.UpdateJob(job); err != nil {
		t.Fatalf("UpdateJob failed: %v", err)
	}

	updated, ok := cs.GetJob(job.ID)
	if !ok {
		t.Fatal("updated job not found")
	}
	if updated.State.LastRunAtMS == nil || *updated.State.LastRunAtMS != lastRun {
		t.Fatalf("last run changed: %+v", updated.State)
	}
	if updated.State.LastStatus != "ok" || updated.State.LastError != "previous" {
		t.Fatalf("last status changed: %+v", updated.State)
	}
	if updated.State.NextRunAtMS == nil || *updated.State.NextRunAtMS != nextRun {
		t.Fatalf("next run should be preserved: before=%d after=%+v", nextRun, updated.State.NextRunAtMS)
	}
}

// 2. Test Cron Expression Calculation Logic
func TestCronService_ComputeNextRun(t *testing.T) {
	cs, path := setupService(t, nil)
	defer os.Remove(path)

	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC).UnixMilli()

	tests := []struct {
		name     string
		schedule CronSchedule
		wantNil  bool
	}{
		{"Valid Cron", CronSchedule{Kind: "cron", Expr: "0 * * * *"}, false},
		{"Invalid Cron", CronSchedule{Kind: "cron", Expr: "invalid"}, true},
		{"Every MS", CronSchedule{Kind: "every", EveryMS: int64Ptr(5000)}, false},
		{"At Future", CronSchedule{Kind: "at", AtMS: int64Ptr(now + 1000)}, false},
		{"At Past", CronSchedule{Kind: "at", AtMS: int64Ptr(now - 1000)}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cs.computeNextRun(&tt.schedule, now)
			if (got == nil) != tt.wantNil {
				t.Errorf("%s: got %v, wantNil %v", tt.name, got, tt.wantNil)
			}
		})
	}
}

// 3. Test Execution Flow
func TestCronService_ExecutionFlow(t *testing.T) {
	var mu sync.Mutex
	executedJobs := make(map[string]bool)

	handler := func(job *CronJob) (string, error) {
		mu.Lock()
		executedJobs[job.ID] = true
		mu.Unlock()
		return "ok", nil
	}

	cs, path := setupService(t, handler)
	defer os.Remove(path)

	// Start the service
	if err := cs.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer cs.Stop()

	// Add a job then runs 100ms from now
	target := time.Now().Add(100 * time.Millisecond).UnixMilli()
	job, _ := cs.AddJob("FastJob", CronSchedule{Kind: "at", AtMS: &target}, "", "", "")

	// Check for job execution with a timeout
	success := false
	for range 20 {
		mu.Lock()
		if executedJobs[job.ID] {
			success = true
			mu.Unlock()
			break
		}
		mu.Unlock()
		time.Sleep(100 * time.Millisecond)
	}

	if !success {
		t.Error("Job was not executed in time")
	}

	// check that the job is removed after execution (DeleteAfterRun = true)
	status := cs.Status()
	if status["jobs"].(int) != 0 {
		t.Errorf("Job should be deleted after run, got count: %v", status["jobs"])
	}
}

func TestCronService_PersistenceIntegrity(t *testing.T) {
	tmpFile := filepath.Join(t.TempDir(), "cron", "jobs.json")

	// write a job and persist
	cs1 := NewCronService(tmpFile, nil)
	at := int64(2000000000000)
	cs1.AddJob("PersistMe", CronSchedule{Kind: "at", AtMS: &at}, "payload", "ch1", "")

	// check file exists
	if _, err := os.Stat(tmpFile); os.IsNotExist(err) {
		t.Fatal("Store file was not created")
	}

	// reload and check data integrity
	cs2 := NewCronService(tmpFile, nil)
	if err := cs2.Load(); err != nil {
		t.Fatalf("Failed to load store: %v", err)
	}

	jobs := cs2.ListJobs(true)
	if len(jobs) != 1 || jobs[0].Name != "PersistMe" {
		t.Errorf("Data corruption after reload. Got: %+v", jobs)
	}

	// test loading invalid JSON
	os.WriteFile(tmpFile, []byte("{invalid json}"), 0o644)
	cs3 := NewCronService(tmpFile, nil)
	err := cs3.loadStore()
	if err == nil {
		t.Error("Should return error when loading invalid JSON")
	}
}

func TestCronService_ConcurrentAccess(t *testing.T) {
	cs, path := setupService(t, nil)
	defer os.Remove(path)

	cs.Start()
	defer cs.Stop()

	var wg sync.WaitGroup
	workers := 10
	iterations := 50

	wg.Add(workers * 2)

	// add jobs concurrently
	for i := range workers {
		go func(id int) {
			defer wg.Done()
			for j := range iterations {
				at := time.Now().Add(time.Hour).UnixMilli()
				cs.AddJob(fmt.Sprintf("Job-%d-%d", id, j), CronSchedule{Kind: "at", AtMS: &at}, "", "", "")
				time.Sleep(100 * time.Microsecond)
			}
		}(i)
	}

	// read and update jobs concurrently
	for range workers {
		go func() {
			defer wg.Done()
			for j := range iterations {
				jobs := cs.ListJobs(true)
				if len(jobs) > 0 {
					cs.EnableJob(jobs[0].ID, j%2 == 0)
				}
				time.Sleep(100 * time.Microsecond)
			}
		}()
	}

	wg.Wait()
}

func TestCronService_MutationsMergeAcrossServiceInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	first := NewCronService(path, nil)
	second := NewCronService(path, nil)
	everyMS := int64(60_000)

	jobA, err := first.AddJob("A", CronSchedule{Kind: "every", EveryMS: &everyMS}, "a", "cli", "direct")
	if err != nil {
		t.Fatalf("first AddJob failed: %v", err)
	}
	jobB, err := second.AddJob("B", CronSchedule{Kind: "every", EveryMS: &everyMS}, "b", "cli", "direct")
	if err != nil {
		t.Fatalf("second AddJob failed: %v", err)
	}

	loaded := NewCronService(path, nil)
	jobs := loaded.ListJobs(true)
	if len(jobs) != 2 {
		t.Fatalf("jobs after concurrent service adds = %d, want 2: %+v", len(jobs), jobs)
	}
	seen := map[string]bool{}
	for _, job := range jobs {
		seen[job.ID] = true
	}
	if !seen[jobA.ID] || !seen[jobB.ID] {
		t.Fatalf("missing jobs after cross-service adds: %+v", seen)
	}

	// A service that loaded before B existed must still preserve B when it
	// mutates its own job.
	stale := NewCronService(path, nil)
	jobA.Name = "A-updated"
	if err := stale.UpdateJob(jobA); err != nil {
		t.Fatalf("stale UpdateJob failed: %v", err)
	}
	loaded = NewCronService(path, nil)
	if len(loaded.ListJobs(true)) != 2 {
		t.Fatalf("stale update lost a concurrent job: %+v", loaded.ListJobs(true))
	}
	if got, ok := loaded.GetJob(jobA.ID); !ok || got.Name != "A-updated" {
		t.Fatalf("updated job = %+v, ok=%v", got, ok)
	}
	if _, ok := loaded.GetJob(jobB.ID); !ok {
		t.Fatal("concurrent job B disappeared after stale update")
	}
}

func TestCronService_ConcurrentAddsAcrossServicesDoNotLoseJobs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	seed := NewCronService(path, nil)
	everyMS := int64(60_000)
	if _, err := seed.AddJob(
		"seed",
		CronSchedule{Kind: "every", EveryMS: &everyMS},
		"seed",
		"cli",
		"direct",
	); err != nil {
		t.Fatalf("seed AddJob failed: %v", err)
	}

	const services = 4
	const perService = 8
	var wg sync.WaitGroup
	errs := make(chan error, services*perService)
	for i := range services {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			cs := NewCronService(path, nil)
			for j := range perService {
				_, err := cs.AddJob(
					fmt.Sprintf("job-%d-%d", id, j),
					CronSchedule{Kind: "every", EveryMS: &everyMS},
					"msg",
					"cli",
					"direct",
				)
				if err != nil {
					errs <- err
					return
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent AddJob failed: %v", err)
	}
	loaded := NewCronService(path, nil)
	if got, want := len(loaded.ListJobs(true)), 1+services*perService; got != want {
		t.Fatalf("jobs after concurrent adds = %d, want %d", got, want)
	}
}

func TestCronService_ReloadPicksUpExternalJobs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	cs := NewCronService(path, nil)
	if err := cs.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer cs.Stop()

	external := NewCronService(path, nil)
	job, err := external.AddJob(
		"external",
		CronSchedule{Kind: "every", EveryMS: int64Ptr(60_000)},
		"created by CLI",
		"cli",
		"direct",
	)
	if err != nil {
		t.Fatalf("external AddJob failed: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := cs.GetJob(job.ID); ok {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("running service did not reload externally added job")
}

func TestCronService_StartRunsOverdueOneTimeJob(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	past := time.Now().Add(-time.Minute).UnixMilli()
	store := CronStore{
		Version: 1,
		Jobs: []CronJob{{
			ID:      "overdue",
			Name:    "overdue",
			Enabled: true,
			Schedule: CronSchedule{
				Kind: "at",
				AtMS: &past,
			},
			Payload:     CronPayload{Kind: "agent_turn", Message: "run me", Channel: "cli", To: "direct"},
			State:       CronJobState{},
			CreatedAtMS: past,
			UpdatedAtMS: past,
		}},
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	executed := make(chan string, 1)
	cs := NewCronService(path, func(job *CronJob) (string, error) {
		executed <- job.ID
		return "ok", nil
	})
	if err := cs.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer cs.Stop()

	select {
	case id := <-executed:
		if id != "overdue" {
			t.Fatalf("executed job = %q, want overdue", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("overdue one-time job was not executed after start")
	}
}

func TestCronService_FailedOneTimeJobIsKeptDisabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	cs := NewCronService(path, func(job *CronJob) (string, error) {
		return "", fmt.Errorf("simulated failure")
	})
	if err := cs.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer cs.Stop()

	at := time.Now().Add(100 * time.Millisecond).UnixMilli()
	job, err := cs.AddJob("failing", CronSchedule{Kind: "at", AtMS: &at}, "run", "cli", "direct")
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got, ok := cs.GetJob(job.ID)
		if ok && got.State.LastStatus == "error" {
			if got.Enabled {
				t.Fatal("failed one-time job should be disabled")
			}
			if !strings.Contains(got.State.LastError, "simulated failure") {
				t.Fatalf("last error = %q, want simulated failure", got.State.LastError)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("failed one-time job was not updated with an error state")
}

func TestCronService_RemoveLastJobWritesEmptyArray(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	cs := NewCronService(path, nil)
	everyMS := int64(60_000)
	job, err := cs.AddJob("only", CronSchedule{Kind: "every", EveryMS: &everyMS}, "msg", "cli", "direct")
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}
	if !cs.RemoveJob(job.ID) {
		t.Fatal("RemoveJob failed")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"jobs": null`) {
		t.Fatalf("store should not use null jobs: %s", data)
	}
	if !strings.Contains(string(data), `"jobs": []`) {
		t.Fatalf("store should contain an empty jobs array: %s", data)
	}
}

func TestCronService_EnableOverdueOneTimeJobSchedulesImmediately(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	cs := NewCronService(path, nil)
	past := time.Now().Add(-time.Minute).UnixMilli()
	job, err := cs.AddJob(
		"retry",
		CronSchedule{Kind: "at", AtMS: &past},
		"retry me",
		"cli",
		"direct",
	)
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}

	job.Enabled = false
	if err := cs.UpdateJob(job); err != nil {
		t.Fatalf("disable failed: %v", err)
	}
	if got, _ := cs.GetJob(job.ID); got.State.NextRunAtMS != nil {
		t.Fatal("disabled job should have no next run")
	}

	reenabled := cs.EnableJob(job.ID, true)
	if reenabled == nil || reenabled.State.NextRunAtMS == nil {
		t.Fatal("overdue one-time job should be scheduled for immediate retry")
	}
	if *reenabled.State.NextRunAtMS > time.Now().UnixMilli() {
		t.Fatal("retry next run should not be in the future")
	}
}

func makeStoreUnwritable(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Mkdir(path, 0o755)
}

func assertNoWakeNotification(t *testing.T, cs *CronService) {
	t.Helper()
	select {
	case <-cs.wakeChan:
		t.Fatal("unexpected scheduler wake notification after failed persistence")
	default:
	}
}

func TestCronService_AddJobWithPayloadSuccessIsComplete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	cs := NewCronService(path, nil)
	at := time.Now().Add(30 * time.Second).UnixMilli()
	job, err := cs.AddJobWithPayload(
		"command-job",
		CronSchedule{Kind: "at", AtMS: &at},
		CronPayload{
			Kind:     "agent_turn",
			Message:  "run",
			Command:  "df -h",
			Channel:  "cli",
			To:       "direct",
			ChatType: "direct",
			Deliver:  false,
		},
	)
	if err != nil {
		t.Fatalf("AddJobWithPayload failed: %v", err)
	}
	if job.Payload.Command != "df -h" || job.Payload.ChatType != "direct" || job.Payload.Deliver {
		t.Fatalf("payload incomplete: %+v", job.Payload)
	}
	if !job.DeleteAfterRun {
		t.Fatal("at job should set DeleteAfterRun")
	}
	if job.State.NextRunAtMS == nil || *job.State.NextRunAtMS != at {
		t.Fatalf("next run = %v, want %d", job.State.NextRunAtMS, at)
	}
	got, ok := cs.GetJob(job.ID)
	if !ok || got.Payload.Command != "df -h" || got.Payload.Channel != "cli" {
		t.Fatalf("stored job mismatch: %+v", got)
	}
}

func TestCronService_AddJobWithPayloadSaveFailureKeepsStateAndDoesNotNotify(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	cs := NewCronService(path, nil)
	cs.wakeChan = make(chan struct{}, 1)

	everyMS := int64(60_000)
	initial, err := cs.AddJob("initial", CronSchedule{Kind: "every", EveryMS: &everyMS}, "msg", "cli", "direct")
	if err != nil {
		t.Fatalf("initial AddJob failed: %v", err)
	}
	<-cs.wakeChan // drain the success notification

	if err := makeStoreUnwritable(path); err != nil {
		t.Fatalf("failed to make store unwritable: %v", err)
	}

	_, err = cs.AddJobWithPayload(
		"failed-add",
		CronSchedule{Kind: "every", EveryMS: &everyMS},
		CronPayload{Kind: "agent_turn", Message: "never", Channel: "cli", To: "direct"},
	)
	if err == nil {
		t.Fatal("expected AddJobWithPayload to fail when store cannot be saved")
	}

	jobs := cs.ListJobs(true)
	if len(jobs) != 1 || jobs[0].ID != initial.ID {
		t.Fatalf("jobs after failed add = %+v, want only %s", jobs, initial.ID)
	}
	assertNoWakeNotification(t, cs)
}

func TestCronService_AddJobWithPayloadInitialSaveFailureLeavesNoJob(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("failed to create directory at store path: %v", err)
	}
	cs := NewCronService(path, nil)
	cs.wakeChan = make(chan struct{}, 1)

	everyMS := int64(60_000)
	if _, err := cs.AddJob(
		"failed",
		CronSchedule{Kind: "every", EveryMS: &everyMS},
		"msg",
		"cli",
		"direct",
	); err == nil {
		t.Fatal("expected AddJob to fail when store path is a directory")
	}
	if jobs := cs.ListJobs(true); len(jobs) != 0 {
		t.Fatalf("jobs after failed add = %+v, want none", jobs)
	}
	assertNoWakeNotification(t, cs)
}

func TestCronService_UpdateJobSaveFailureKeepsOldStateAndDoesNotNotify(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	cs := NewCronService(path, nil)
	cs.wakeChan = make(chan struct{}, 1)
	everyMS := int64(60_000)
	job, err := cs.AddJob("original", CronSchedule{Kind: "every", EveryMS: &everyMS}, "msg", "cli", "direct")
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}
	<-cs.wakeChan

	before, _ := cs.GetJob(job.ID)
	if err := makeStoreUnwritable(path); err != nil {
		t.Fatalf("failed to make store unwritable: %v", err)
	}

	updated := *before
	updated.Name = "changed"
	updated.Payload.Message = "changed message"
	if err := cs.UpdateJob(&updated); err == nil {
		t.Fatal("expected UpdateJob to fail when store cannot be saved")
	}

	after, ok := cs.GetJob(job.ID)
	if !ok {
		t.Fatal("job disappeared after failed update")
	}
	if after.Name != before.Name || after.Payload.Message != before.Payload.Message {
		t.Fatalf("job changed in memory after failed update: before=%+v after=%+v", before, after)
	}
	if after.State.NextRunAtMS == nil || before.State.NextRunAtMS == nil ||
		*after.State.NextRunAtMS != *before.State.NextRunAtMS {
		t.Fatalf(
			"next run changed after failed update: before=%v after=%v",
			before.State.NextRunAtMS,
			after.State.NextRunAtMS,
		)
	}
	assertNoWakeNotification(t, cs)
}

func TestCronServiceStopImmediatelyAfterStart(t *testing.T) {
	for i := 0; i < 100; i++ {
		cs, _ := setupService(t, nil)
		if err := cs.Start(); err != nil {
			t.Fatalf("Start failed: %v", err)
		}
		done := make(chan struct{})
		go func() {
			cs.Stop()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Stop blocked after immediate Start")
		}
	}
}

func TestComputeNextRunUsesScheduleTimezone(t *testing.T) {
	cs := NewCronService("", nil)
	// 2026-01-01 00:00:00 UTC; 09:00 in Asia/Shanghai is 01:00 UTC.
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	sched := &CronSchedule{Kind: "cron", Expr: "0 9 * * *", TZ: "Asia/Shanghai"}
	next := cs.computeNextRun(sched, now)
	if next == nil {
		t.Fatal("expected next run")
	}
	got := time.UnixMilli(*next).UTC()
	want := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("next = %v, want %v", got, want)
	}
}

func TestCronService_RapidAddJobsDoNotLoseWake(t *testing.T) {
	cs, _ := setupService(t, nil)
	if cap(cs.wakeChan) < 1 {
		t.Fatalf("wakeChan capacity = %d, want >= 1", cap(cs.wakeChan))
	}

	const count = 10
	everyMS := int64(60_000)
	for i := range count {
		if _, err := cs.AddJob(
			fmt.Sprintf("rapid-%d", i),
			CronSchedule{Kind: "every", EveryMS: &everyMS},
			"msg",
			"cli",
			"direct",
		); err != nil {
			t.Fatalf("AddJob %d failed: %v", i, err)
		}
	}

	select {
	case <-cs.wakeChan:
	default:
		t.Fatal("expected buffered wake notification after rapid AddJob calls")
	}
}

func TestCronService_SlowJobDoesNotBlockConcurrentDueJobs(t *testing.T) {
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	fastDone := make(chan struct{}, 1)

	cs, _ := setupService(t, func(job *CronJob) (string, error) {
		switch job.Name {
		case "slow":
			close(slowStarted)
			<-releaseSlow
		case "fast":
			fastDone <- struct{}{}
		}
		return "ok", nil
	})
	if err := cs.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer func() {
		close(releaseSlow)
		cs.Stop()
	}()

	due := time.Now().Add(-50 * time.Millisecond).UnixMilli()
	if _, err := cs.AddJob("slow", CronSchedule{Kind: "at", AtMS: &due}, "slow", "cli", "direct"); err != nil {
		t.Fatalf("AddJob slow failed: %v", err)
	}
	if _, err := cs.AddJob("fast", CronSchedule{Kind: "at", AtMS: &due}, "fast", "cli", "direct"); err != nil {
		t.Fatalf("AddJob fast failed: %v", err)
	}

	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("slow job did not start")
	}
	select {
	case <-fastDone:
	case <-time.After(2 * time.Second):
		t.Fatal("fast due job was blocked by slow job")
	}
}

func TestCronService_ListAndEnableReturnDeepCopies(t *testing.T) {
	cs, _ := setupService(t, nil)
	everyMS := int64(60_000)
	job, err := cs.AddJob("copy-test", CronSchedule{Kind: "every", EveryMS: &everyMS}, "msg", "cli", "direct")
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}

	list := cs.ListJobs(true)
	if len(list) != 1 || list[0].Schedule.EveryMS == nil || list[0].State.NextRunAtMS == nil {
		t.Fatalf("unexpected list: %+v", list)
	}
	*list[0].Schedule.EveryMS = 999
	*list[0].State.NextRunAtMS = 123

	enabled := cs.EnableJob(job.ID, true)
	if enabled == nil || enabled.Schedule.EveryMS == nil || enabled.State.NextRunAtMS == nil {
		t.Fatalf("unexpected enabled job: %+v", enabled)
	}
	if *enabled.Schedule.EveryMS != 60_000 {
		t.Fatalf("ListJobs mutation leaked into store: got %d", *enabled.Schedule.EveryMS)
	}
	*enabled.Schedule.EveryMS = 888
	*enabled.State.NextRunAtMS = 456

	stored, ok := cs.GetJob(job.ID)
	if !ok {
		t.Fatal("job not found")
	}
	if *stored.Schedule.EveryMS != 60_000 {
		t.Fatalf("EnableJob mutation leaked into store: got %d", *stored.Schedule.EveryMS)
	}

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := range 20 {
				jobs := cs.ListJobs(j%2 == 0)
				for k := range jobs {
					_ = jobs[k].Name
					if jobs[k].State.NextRunAtMS != nil {
						_ = *jobs[k].State.NextRunAtMS
					}
				}
				_ = cs.EnableJob(job.ID, (n+j)%2 == 0)
			}
		}(i)
	}
	wg.Wait()
}

func TestCronService_SlowJobReloadDoesNotReenter(t *testing.T) {
	var runs atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})

	cs, path := setupService(t, func(job *CronJob) (string, error) {
		if runs.Add(1) == 1 {
			close(started)
			<-release
		}
		return "ok", nil
	})
	everyMS := int64(50)
	due := time.Now().Add(-time.Second).UnixMilli()
	writeSeedStore(t, path, CronJob{
		ID:          "slow-periodic",
		Name:        "slow-periodic",
		Enabled:     true,
		Schedule:    CronSchedule{Kind: "every", EveryMS: &everyMS},
		Payload:     CronPayload{Kind: "agent_turn", Message: "tick", Channel: "cli", To: "direct"},
		State:       CronJobState{NextRunAtMS: &due},
		CreatedAtMS: due,
		UpdatedAtMS: due,
	})

	if err := cs.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
		cs.Stop()
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("slow job did not start")
	}

	if err := cs.Reload(); err != nil {
		t.Fatalf("Reload during slow job failed: %v", err)
	}
	cs.checkJobs()

	cs.mu.RLock()
	nextWake := cs.getNextWakeMS()
	cs.mu.RUnlock()
	if nextWake != nil {
		t.Fatalf("running job should be skipped by getNextWakeMS, got %d", *nextWake)
	}

	time.Sleep(120 * time.Millisecond)
	if got := runs.Load(); got != 1 {
		t.Fatalf("slow job re-entered while running: runs=%d, want 1", got)
	}
}

func waitJobIdle(t *testing.T, cs *CronService, jobID string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cs.mu.RLock()
		running := cs.isJobRunningLocked(jobID)
		cs.mu.RUnlock()
		if !running {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish in time", jobID)
}

func writeSeedStore(t *testing.T, path string, jobs ...CronJob) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(CronStore{Version: 1, Jobs: jobs}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func startBlockingJob(t *testing.T, job CronJob) (*CronService, string, chan struct{}) {
	t.Helper()
	started := make(chan struct{})
	release := make(chan struct{})
	cs, path := setupService(t, func(job *CronJob) (string, error) {
		close(started)
		<-release
		return "ok", nil
	})
	writeSeedStore(t, path, job)
	if err := cs.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		cs.Stop()
	})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatalf("job %s did not start in time", job.ID)
	}
	return cs, path, release
}

func TestCronService_SlowJobDisableAndRemoveDoNotResurrect(t *testing.T) {
	t.Run("disable", func(t *testing.T) {
		everyMS := int64(60_000)
		due := time.Now().Add(-time.Second).UnixMilli()
		cs, _, release := startBlockingJob(t, CronJob{
			ID:          "disable-me",
			Name:        "disable-me",
			Enabled:     true,
			Schedule:    CronSchedule{Kind: "every", EveryMS: &everyMS},
			Payload:     CronPayload{Kind: "agent_turn", Message: "m", Channel: "cli", To: "direct"},
			State:       CronJobState{NextRunAtMS: &due},
			CreatedAtMS: due,
			UpdatedAtMS: due,
		})
		if disabled := cs.EnableJob("disable-me", false); disabled == nil {
			t.Fatal("EnableJob(false) returned nil")
		}
		close(release)
		waitJobIdle(t, cs, "disable-me")

		got, ok := cs.GetJob("disable-me")
		if !ok {
			t.Fatal("disabled job disappeared")
		}
		if got.Enabled || got.State.NextRunAtMS != nil {
			t.Fatalf("disabled job should stay disabled with nil next run: %+v", got)
		}
		if got.State.LastStatus != "ok" {
			t.Fatalf("expected last status ok, got %q", got.State.LastStatus)
		}
	})

	t.Run("remove", func(t *testing.T) {
		everyMS := int64(60_000)
		due := time.Now().Add(-time.Second).UnixMilli()
		cs, path, release := startBlockingJob(t, CronJob{
			ID:          "remove-me",
			Name:        "remove-me",
			Enabled:     true,
			Schedule:    CronSchedule{Kind: "every", EveryMS: &everyMS},
			Payload:     CronPayload{Kind: "agent_turn", Message: "m", Channel: "cli", To: "direct"},
			State:       CronJobState{NextRunAtMS: &due},
			CreatedAtMS: due,
			UpdatedAtMS: due,
		})
		if !cs.RemoveJob("remove-me") {
			t.Fatal("RemoveJob returned false")
		}
		close(release)
		waitJobIdle(t, cs, "remove-me")

		if _, ok := cs.GetJob("remove-me"); ok {
			t.Fatal("removed job resurrected in memory")
		}
		reloaded := NewCronService(path, nil)
		if _, ok := reloaded.GetJob("remove-me"); ok {
			t.Fatal("removed job resurrected on disk")
		}
	})

	t.Run("reschedule_at", func(t *testing.T) {
		due := time.Now().Add(-time.Second).UnixMilli()
		cs, _, release := startBlockingJob(t, CronJob{
			ID:             "at-reschedule",
			Name:           "at-reschedule",
			Enabled:        true,
			Schedule:       CronSchedule{Kind: "at", AtMS: &due},
			Payload:        CronPayload{Kind: "agent_turn", Message: "m", Channel: "cli", To: "direct"},
			State:          CronJobState{NextRunAtMS: &due},
			CreatedAtMS:    due,
			UpdatedAtMS:    due,
			DeleteAfterRun: true,
		})
		job, ok := cs.GetJob("at-reschedule")
		if !ok {
			t.Fatal("job not found while running")
		}
		futureAt := time.Now().Add(time.Hour).UnixMilli()
		job.Schedule = CronSchedule{Kind: "at", AtMS: &futureAt}
		if err := cs.UpdateJob(job); err != nil {
			t.Fatalf("UpdateJob failed: %v", err)
		}
		close(release)
		waitJobIdle(t, cs, "at-reschedule")

		got, ok := cs.GetJob("at-reschedule")
		if !ok {
			t.Fatal("rescheduled one-time job was deleted after previous run completed")
		}
		if !got.Enabled || got.State.NextRunAtMS == nil || *got.State.NextRunAtMS != futureAt {
			t.Fatalf("rescheduled one-time job lost new schedule: %+v", got)
		}
	})
}

func TestCronService_PeriodicJobWakesRunLoopAfterCompletion(t *testing.T) {
	runs := make(chan time.Time, 4)
	cs, _ := setupService(t, func(job *CronJob) (string, error) {
		runs <- time.Now()
		return "ok", nil
	})
	if err := cs.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer cs.Stop()

	everyMS := int64(120)
	if _, err := cs.AddJob(
		"periodic",
		CronSchedule{Kind: "every", EveryMS: &everyMS},
		"tick",
		"cli",
		"direct",
	); err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}

	timeout := time.After(2 * time.Second)
	for range 2 {
		select {
		case <-runs:
		case <-timeout:
			t.Fatal("periodic job did not wake runLoop for subsequent execution")
		}
	}
}

func TestCronService_RemoveAndEnableSaveFailureKeepStateAndDoNotNotify(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cron", "jobs.json")
	cs := NewCronService(path, nil)
	cs.wakeChan = make(chan struct{}, 1)

	everyMS := int64(60_000)
	job, err := cs.AddJob("keep", CronSchedule{Kind: "every", EveryMS: &everyMS}, "msg", "cli", "direct")
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}
	<-cs.wakeChan

	if err := makeStoreUnwritable(path); err != nil {
		t.Fatalf("makeStoreUnwritable failed: %v", err)
	}

	if cs.RemoveJob(job.ID) {
		t.Fatal("expected RemoveJob to fail when store cannot be read/saved")
	}
	if _, ok := cs.GetJob(job.ID); !ok {
		t.Fatal("job removed from memory after failed RemoveJob")
	}
	assertNoWakeNotification(t, cs)

	if cs.EnableJob(job.ID, false) != nil {
		t.Fatal("expected EnableJob to fail when store cannot be read/saved")
	}
	got, ok := cs.GetJob(job.ID)
	if !ok || !got.Enabled || got.State.NextRunAtMS == nil {
		t.Fatalf("job mutated in memory after failed EnableJob: %+v, ok=%v", got, ok)
	}
	assertNoWakeNotification(t, cs)
}

func TestCronService_ValidateScheduleRejectsInvalidCronAndTZ(t *testing.T) {
	cs, _ := setupService(t, nil)

	if _, err := cs.AddJobWithPayload("bad cron", CronSchedule{Kind: "cron", Expr: "invalid-expr"}, CronPayload{
		Kind:    "agent_turn",
		Message: "ping",
	}); err == nil {
		t.Fatal("expected invalid cron expression to be rejected")
	}

	if _, err := cs.AddJobWithPayload("bad tz", CronSchedule{
		Kind: "cron",
		Expr: "0 9 * * *",
		TZ:   "Invalid/Zone",
	}, CronPayload{
		Kind:    "agent_turn",
		Message: "ping",
	}); err == nil {
		t.Fatal("expected invalid timezone to be rejected")
	}

	valid, err := cs.AddJobWithPayload("valid tz", CronSchedule{
		Kind: "cron",
		Expr: "0 9 * * *",
		TZ:   "Asia/Shanghai",
	}, CronPayload{
		Kind:    "agent_turn",
		Message: "ping",
	})
	if err != nil {
		t.Fatalf("expected valid cron+tz to succeed, got error: %v", err)
	}

	valid.Schedule.Expr = "not a cron"
	if err := cs.UpdateJob(valid); err == nil {
		t.Fatal("expected UpdateJob to reject invalid cron expression")
	}

	valid.Schedule.Expr = "0 9 * * *"
	valid.Schedule.TZ = "Mars/Olympus"
	if err := cs.UpdateJob(valid); err == nil {
		t.Fatal("expected UpdateJob to reject invalid timezone")
	}
}

func TestCronService_RunJobNowAndHistoryRingBuffer(t *testing.T) {
	var runs atomic.Int32
	cs, _ := setupService(t, func(job *CronJob) (string, error) {
		n := runs.Add(1)
		if n%2 == 0 {
			return "", errors.New("boom")
		}
		return "ok", nil
	})

	job, err := cs.AddJob("hist", CronSchedule{Kind: "every", EveryMS: int64Ptr(60_000)}, "msg", "cli", "direct")
	if err != nil {
		t.Fatalf("AddJob failed: %v", err)
	}

	var latest *CronJob
	for i := range maxCronRunHistory + 5 {
		latest, err = cs.RunJobNow(context.Background(), job.ID)
		if err != nil {
			t.Fatalf("RunJobNow iteration %d failed: %v", i, err)
		}
	}

	if latest == nil {
		t.Fatal("expected RunJobNow to return job")
	}
	if len(latest.State.History) != maxCronRunHistory {
		t.Fatalf("history len = %d, want %d", len(latest.State.History), maxCronRunHistory)
	}
	if got := latest.State.History[len(latest.State.History)-1]; got.Status != "ok" {
		t.Fatalf("last history status = %q, want ok", got.Status)
	}
	if prev := latest.State.History[len(latest.State.History)-2]; prev.Status != "error" || prev.Error != "boom" {
		t.Fatalf("prev history record = %+v, want error boom", prev)
	}

	// Verify RunJobNow rejects unknown job IDs.
	if _, err := cs.RunJobNow(context.Background(), "missing"); err == nil {
		t.Fatal("expected error for missing job")
	}

	// Verify re-entrancy guard rejects concurrent RunJobNow calls.
	started := make(chan struct{})
	release := make(chan struct{})
	cs.SetOnJob(func(job *CronJob) (string, error) {
		close(started)
		<-release
		return "ok", nil
	})

	done := make(chan error, 1)
	go func() {
		_, runErr := cs.RunJobNow(context.Background(), job.ID)
		done <- runErr
	}()
	<-started

	if _, err := cs.RunJobNow(context.Background(), job.ID); err == nil {
		t.Fatal("expected re-entrant RunJobNow to fail")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("first concurrent RunJobNow failed: %v", err)
	}
}
