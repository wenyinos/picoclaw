package cron

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/adhocore/gronx"

	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

type CronSchedule struct {
	Kind    string `json:"kind"`
	AtMS    *int64 `json:"atMs,omitempty"`
	EveryMS *int64 `json:"everyMs,omitempty"`
	Expr    string `json:"expr,omitempty"`
	TZ      string `json:"tz,omitempty"`
}

type CronPayload struct {
	Kind     string `json:"kind"`
	Message  string `json:"message"`
	Command  string `json:"command,omitempty"`
	Channel  string `json:"channel,omitempty"`
	To       string `json:"to,omitempty"`
	ChatType string `json:"chat_type,omitempty"`
	Deliver  bool   `json:"deliver,omitempty"`
}

type CronJobState struct {
	NextRunAtMS *int64 `json:"nextRunAtMs,omitempty"`
	LastRunAtMS *int64 `json:"lastRunAtMs,omitempty"`
	LastStatus  string `json:"lastStatus,omitempty"`
	LastError   string `json:"lastError,omitempty"`
}

type CronJob struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Enabled        bool         `json:"enabled"`
	Schedule       CronSchedule `json:"schedule"`
	Payload        CronPayload  `json:"payload"`
	State          CronJobState `json:"state"`
	CreatedAtMS    int64        `json:"createdAtMs"`
	UpdatedAtMS    int64        `json:"updatedAtMs"`
	DeleteAfterRun bool         `json:"deleteAfterRun"`
}

type CronStore struct {
	Version int       `json:"version"`
	Jobs    []CronJob `json:"jobs"`
}

type JobHandler func(job *CronJob) (string, error)

type CronService struct {
	storePath string
	store     *CronStore
	onJob     JobHandler
	mu        sync.RWMutex
	running   bool
	stopChan  chan struct{}
	wakeChan  chan struct{}
	watchStop chan struct{}
	watchWG   sync.WaitGroup
	runWG     sync.WaitGroup
	jobWG     sync.WaitGroup

	lastStoreModTime time.Time
	lastStoreSize    int64

	gronx *gronx.Gronx
}

const storeReloadInterval = 500 * time.Millisecond

const storeLockTimeout = 5 * time.Second

func (cs *CronService) lockStore() (*resourcelock.Handle, error) {
	if strings.TrimSpace(cs.storePath) == "" {
		return nil, nil
	}
	lockDir := filepath.Join(filepath.Dir(cs.storePath), ".locks")
	handle, err := resourcelock.Acquire(
		context.Background(),
		lockDir,
		storeLockTimeout,
		resourcelock.PathSpec(cs.storePath, resourcelock.Exclusive),
	)
	if err != nil {
		return nil, fmt.Errorf("lock cron store: %w", err)
	}
	return handle, nil
}

// reloadStoreForWriteLocked refreshes the in-memory store from disk while the
// cross-process store lock is held. All mutating operations use it so a
// service with a stale snapshot does not overwrite jobs changed by another
// process.
func (cs *CronService) reloadStoreForWriteLocked() error {
	if strings.TrimSpace(cs.storePath) == "" {
		return nil
	}
	data, err := os.ReadFile(cs.storePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var next CronStore
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if next.Jobs == nil {
		next.Jobs = []CronJob{}
	}
	cs.store = &next
	return nil
}

func NewCronService(storePath string, onJob JobHandler) *CronService {
	cs := &CronService{
		storePath: storePath,
		onJob:     onJob,
		gronx:     gronx.New(),
		wakeChan:  make(chan struct{}, 1),
	}
	// Initialize and load store on creation
	cs.loadStore()
	return cs
}

func (cs *CronService) Start() error {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	if cs.running {
		return nil
	}

	lock, err := cs.lockStore()
	if err != nil {
		return err
	}
	defer lock.Release()

	if err := cs.loadStore(); err != nil {
		return fmt.Errorf("failed to load store: %w", err)
	}

	cs.ensureNextRunsLocked()
	if err := cs.saveStoreUnsafe(); err != nil {
		return fmt.Errorf("failed to save store: %w", err)
	}

	stopChan := make(chan struct{})
	cs.stopChan = stopChan
	cs.watchStop = make(chan struct{})
	if cs.wakeChan == nil {
		cs.wakeChan = make(chan struct{}, 1)
	}
	cs.running = true
	cs.runWG.Add(1)
	go func() {
		defer cs.runWG.Done()
		// Capture the channel before the goroutine starts. Reading
		// cs.stopChan inside the goroutine races with Stop setting it to nil
		// and can leave runLoop blocked forever.
		cs.runLoop(stopChan)
	}()
	cs.watchWG.Add(1)
	go cs.runWatcher(cs.watchStop)

	return nil
}

func (cs *CronService) Stop() {
	cs.mu.Lock()
	if !cs.running {
		cs.mu.Unlock()
		return
	}

	cs.running = false
	if cs.stopChan != nil {
		close(cs.stopChan)
		cs.stopChan = nil
	}
	watchStop := cs.watchStop
	cs.watchStop = nil
	cs.mu.Unlock()

	if watchStop != nil {
		close(watchStop)
		cs.watchWG.Wait()
	}
	cs.runWG.Wait()
	cs.jobWG.Wait()
}

func (cs *CronService) runLoop(stopChan chan struct{}) {
	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		<-timer.C
	}
	defer timer.Stop()

	for {
		// every loop, recalculate the next wake time
		cs.mu.RLock()
		nextWake := cs.getNextWakeMS()
		cs.mu.RUnlock()

		var delay time.Duration
		now := time.Now().UnixMilli()

		if nextWake == nil {
			// no jobs, sleep for a long time (or until a new job is added)
			delay = time.Hour
		} else {
			diff := *nextWake - now
			if diff <= 0 {
				delay = 0
			} else {
				delay = time.Duration(diff) * time.Millisecond
			}
		}

		timer.Reset(delay)

		select {
		case <-stopChan:
			return
		case <-cs.wakeChan: // wake on new job or update
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			continue
		case <-timer.C:
			cs.checkJobs()
		}
	}
}

func (cs *CronService) checkJobs() {
	cs.mu.Lock()

	if !cs.running {
		cs.mu.Unlock()
		return
	}

	lock, err := cs.lockStore()
	if err != nil {
		logger.ErrorCF("cron", "Failed to lock store", map[string]any{"error": err.Error()})
		cs.mu.Unlock()
		return
	}
	defer lock.Release()
	if err := cs.reloadStoreForWriteLocked(); err != nil {
		logger.ErrorCF("cron", "Failed to reload store", map[string]any{"error": err.Error()})
		cs.mu.Unlock()
		return
	}

	now := time.Now().UnixMilli()
	var dueJobIDs []string

	// Collect jobs that are due (we need to copy them to execute outside lock)
	for i := range cs.store.Jobs {
		job := &cs.store.Jobs[i]
		if job.Enabled && job.State.NextRunAtMS != nil && *job.State.NextRunAtMS <= now {
			dueJobIDs = append(dueJobIDs, job.ID)
		}
	}

	// Reset next run for due jobs before unlocking to avoid duplicate execution.
	dueMap := make(map[string]bool, len(dueJobIDs))
	for _, jobID := range dueJobIDs {
		dueMap[jobID] = true
	}
	for i := range cs.store.Jobs {
		if dueMap[cs.store.Jobs[i].ID] {
			cs.store.Jobs[i].State.NextRunAtMS = nil
		}
	}

	if err := cs.saveStoreUnsafe(); err != nil {
		logger.ErrorCF("cron", "Failed to save store", map[string]any{"error": err.Error()})
		// Restore in-memory schedule so the job is retried on the next tick instead
		// of running without persisted state.
		for i := range cs.store.Jobs {
			if dueMap[cs.store.Jobs[i].ID] {
				next := now
				cs.store.Jobs[i].State.NextRunAtMS = &next
			}
		}
		dueJobIDs = nil
	}

	lock.Release()
	cs.mu.Unlock()

	// Execute jobs asynchronously outside lock so a slow job does not block other due jobs.
	for _, jobID := range dueJobIDs {
		cs.jobWG.Add(1)
		go func(id string) {
			defer cs.jobWG.Done()
			cs.executeJobByID(id)
		}(jobID)
	}
}

func (cs *CronService) executeJobByID(jobID string) {
	startTime := time.Now().UnixMilli()

	cs.mu.RLock()
	var callbackJob *CronJob
	onJob := cs.onJob
	for i := range cs.store.Jobs {
		job := &cs.store.Jobs[i]
		if job.ID == jobID {
			jobCopy := *job
			callbackJob = &jobCopy
			break
		}
	}
	cs.mu.RUnlock()

	if callbackJob == nil {
		logger.WarnCF("cron", "Job not found; skipping", map[string]any{"job_id": jobID})
		return
	}

	logger.InfoCF("cron", "Executing job", map[string]any{
		"name":     callbackJob.Name,
		"job_id":   jobID,
		"schedule": callbackJob.Schedule.Kind,
		"channel":  callbackJob.Payload.Channel,
	})

	var err error
	if onJob == nil {
		err = fmt.Errorf("cron job handler is not configured")
	} else {
		_, err = onJob(callbackJob)
	}

	execDuration := time.Now().UnixMilli() - startTime

	// Now acquire the in-process and cross-process locks to merge the result
	// into the latest on-disk store.
	cs.mu.Lock()
	defer cs.mu.Unlock()

	lock, lockErr := cs.lockStore()
	if lockErr != nil {
		logger.ErrorCF("cron", "Failed to lock store", map[string]any{"job_id": jobID, "error": lockErr.Error()})
		return
	}
	defer lock.Release()
	if reloadErr := cs.reloadStoreForWriteLocked(); reloadErr != nil {
		logger.ErrorCF("cron", "Failed to reload store", map[string]any{"job_id": jobID, "error": reloadErr.Error()})
		return
	}

	var job *CronJob
	for i := range cs.store.Jobs {
		if cs.store.Jobs[i].ID == jobID {
			job = &cs.store.Jobs[i]
			break
		}
	}
	if job == nil {
		logger.WarnCF("cron", "Job disappeared before state update", map[string]any{"job_id": jobID})
		return
	}

	job.State.LastRunAtMS = &startTime
	job.UpdatedAtMS = time.Now().UnixMilli()

	if err != nil {
		job.State.LastStatus = "error"
		job.State.LastError = err.Error()
		logger.ErrorCF("cron", "Job failed", map[string]any{
			"name":        job.Name,
			"duration_ms": execDuration,
			"error":       err.Error(),
		})
	} else {
		job.State.LastStatus = "ok"
		job.State.LastError = ""
	}

	// Compute next run time. A failed one-time job is kept disabled so the
	// failure is visible and can be retried; deleting it would hide the error.
	var nextRunStr string
	if job.Schedule.Kind == "at" {
		if job.DeleteAfterRun && err == nil {
			cs.removeJobUnsafe(job.ID)
			nextRunStr = "(deleted)"
		} else {
			job.Enabled = false
			job.State.NextRunAtMS = nil
			nextRunStr = "(disabled)"
		}
	} else {
		nextRun := cs.computeNextRun(&job.Schedule, time.Now().UnixMilli())
		job.State.NextRunAtMS = nextRun
		if nextRun != nil {
			nextRunStr = time.UnixMilli(*nextRun).Format("2006-01-02 15:04:05")
		} else {
			nextRunStr = "(none)"
		}
	}

	if err == nil {
		logger.InfoCF("cron", "Job completed", map[string]any{
			"name":        job.Name,
			"duration_ms": execDuration,
			"next_run":    nextRunStr,
		})
	}

	if err := cs.saveStoreUnsafe(); err != nil {
		logger.ErrorCF("cron", "Failed to save store", map[string]any{"error": err.Error()})
	}
}

func (cs *CronService) nextRunAt(schedule *CronSchedule, nowMS int64) *int64 {
	next := cs.computeNextRun(schedule, nowMS)
	if next == nil && schedule.Kind == "at" && schedule.AtMS != nil {
		// Keep an overdue one-time job runnable instead of leaving it with no
		// next run forever. This is used on startup and when re-enabling a job.
		next = &nowMS
	}
	return next
}

func (cs *CronService) computeNextRun(schedule *CronSchedule, nowMS int64) *int64 {
	switch schedule.Kind {
	case "at":
		if schedule.AtMS != nil && *schedule.AtMS > nowMS {
			return schedule.AtMS
		}
		return nil
	case "every":
		if schedule.EveryMS == nil || *schedule.EveryMS <= 0 {
			return nil
		}
		next := nowMS + *schedule.EveryMS
		return &next
	case "cron":
		if schedule.Expr == "" {
			return nil
		}

		// Use gronx to calculate next run time in the configured timezone.
		now := time.UnixMilli(nowMS)
		if tz := strings.TrimSpace(schedule.TZ); tz != "" {
			loc, locErr := time.LoadLocation(tz)
			if locErr != nil {
				logger.ErrorCF("cron", "Invalid schedule timezone", map[string]any{
					"tz":    tz,
					"error": locErr.Error(),
				})
				return nil
			}
			now = now.In(loc)
		}
		nextTime, err := gronx.NextTickAfter(schedule.Expr, now, false)
		if err != nil {
			logger.ErrorCF("cron", "Failed to compute next run", map[string]any{
				"expr":  schedule.Expr,
				"error": err.Error(),
			})
			return nil
		}

		nextMS := nextTime.UnixMilli()
		return &nextMS
	default:
		logger.WarnCF("cron", "Unknown schedule kind", map[string]any{"kind": schedule.Kind})
		return nil
	}
}

// wake up the loop to re-evaluate next wake time immediately (e.g. after add/update/remove jobs)
func (cs *CronService) notify() {
	select {
	case cs.wakeChan <- struct{}{}:
	default:
		// if the channel is full, it means the loop will wake up soon anyway, so we can skip sending
	}
}

// ensureNextRunsLocked fills missing next-run values without postponing jobs
// that are already due. An overdue one-time job is set to now so it runs once
// immediately after a gateway restart instead of being skipped forever.
func (cs *CronService) ensureNextRunsLocked() {
	now := time.Now().UnixMilli()
	for i := range cs.store.Jobs {
		job := &cs.store.Jobs[i]
		if !job.Enabled || job.State.NextRunAtMS != nil {
			continue
		}
		job.State.NextRunAtMS = cs.nextRunAt(&job.Schedule, now)
	}
}

func (cs *CronService) runWatcher(stopChan chan struct{}) {
	defer cs.watchWG.Done()

	ticker := time.NewTicker(storeReloadInterval)
	defer ticker.Stop()

	for {
		select {
		case <-stopChan:
			return
		case <-ticker.C:
			cs.reloadIfStoreChanged()
		}
	}
}

func (cs *CronService) reloadIfStoreChanged() {
	info, err := os.Stat(cs.storePath)
	if err != nil {
		return
	}

	cs.mu.RLock()
	unchanged := info.ModTime().Equal(cs.lastStoreModTime) && info.Size() == cs.lastStoreSize
	cs.mu.RUnlock()
	if unchanged {
		return
	}

	if err := cs.Reload(); err != nil {
		logger.WarnCF("cron", "Failed to reload store", map[string]any{"error": err.Error()})
	}
}

// Reload reads jobs.json written by another process (for example the CLI)
// without discarding runtime state for jobs that did not change.
func (cs *CronService) Reload() error {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	data, err := os.ReadFile(cs.storePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	var next CronStore
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if next.Jobs == nil {
		next.Jobs = []CronJob{}
	}

	previous := make(map[string]CronJob)
	if cs.store != nil {
		previous = make(map[string]CronJob, len(cs.store.Jobs))
		for _, job := range cs.store.Jobs {
			previous[job.ID] = job
		}
	}
	for i := range next.Jobs {
		if old, ok := previous[next.Jobs[i].ID]; ok && old.UpdatedAtMS == next.Jobs[i].UpdatedAtMS {
			next.Jobs[i].State = old.State
		}
	}

	cs.store = &next
	cs.ensureNextRunsLocked()
	cs.updateStoreBaselineLocked()
	cs.notify()
	return nil
}

func (cs *CronService) getNextWakeMS() *int64 {
	var nextWake *int64
	for _, job := range cs.store.Jobs {
		if job.Enabled && job.State.NextRunAtMS != nil {
			if nextWake == nil || *job.State.NextRunAtMS < *nextWake {
				nextWake = job.State.NextRunAtMS
			}
		}
	}
	return nextWake
}

func (cs *CronService) Load() error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.loadStore()
}

func (cs *CronService) SetOnJob(handler JobHandler) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.onJob = handler
}

func (cs *CronService) loadStore() error {
	cs.store = &CronStore{
		Version: 1,
		Jobs:    []CronJob{},
	}

	data, err := os.ReadFile(cs.storePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	if err := json.Unmarshal(data, cs.store); err != nil {
		return err
	}
	if cs.store.Jobs == nil {
		cs.store.Jobs = []CronJob{}
	}
	return nil
}

func (cs *CronService) saveStoreUnsafe() error {
	data, err := json.MarshalIndent(cs.store, "", "  ")
	if err != nil {
		return err
	}

	// Use unified atomic write utility with explicit sync for flash storage reliability.
	if err := fileutil.WriteFileAtomic(cs.storePath, data, 0o600); err != nil {
		return err
	}
	cs.updateStoreBaselineLocked()
	return nil
}

func (cs *CronService) updateStoreBaselineLocked() {
	info, err := os.Stat(cs.storePath)
	if err != nil {
		cs.lastStoreModTime = time.Time{}
		cs.lastStoreSize = -1
		return
	}
	cs.lastStoreModTime = info.ModTime()
	cs.lastStoreSize = info.Size()
}

func (cs *CronService) AddJob(
	name string,
	schedule CronSchedule,
	message string,
	channel, to string,
) (*CronJob, error) {
	return cs.AddJobWithPayload(name, schedule, CronPayload{
		Kind:    "agent_turn",
		Message: message,
		Channel: channel,
		To:      to,
	})
}

// AddJobWithPayload creates a job with its complete payload in one atomic
// store commit. The job is only published to the in-memory store and the
// scheduler after the persistence succeeds.
func (cs *CronService) AddJobWithPayload(
	name string,
	schedule CronSchedule,
	payload CronPayload,
	enabled ...bool,
) (*CronJob, error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	lock, err := cs.lockStore()
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	if err := cs.reloadStoreForWriteLocked(); err != nil {
		return nil, fmt.Errorf("load cron store: %w", err)
	}

	if cs.store == nil {
		cs.store = &CronStore{Version: 1, Jobs: []CronJob{}}
	}
	if payload.Kind == "" {
		payload.Kind = "agent_turn"
	}

	enabledValue := true
	if len(enabled) > 0 {
		enabledValue = enabled[0]
	}
	now := time.Now().UnixMilli()
	job := CronJob{
		ID:       generateID(),
		Name:     name,
		Enabled:  enabledValue,
		Schedule: schedule,
		Payload:  payload,
		State: CronJobState{
			NextRunAtMS: cs.nextRunAt(&schedule, now),
		},
		CreatedAtMS:    now,
		UpdatedAtMS:    now,
		DeleteAfterRun: schedule.Kind == "at",
	}

	stored := cloneCronJob(job)
	next := cs.cloneStoreLocked()
	next.Jobs = append(next.Jobs, stored)

	if err := cs.saveStoreSnapshotLocked(next); err != nil {
		return nil, err
	}

	cs.store = next
	cs.updateStoreBaselineLocked()
	cs.notify()

	result := cloneCronJob(stored)
	return &result, nil
}

func (cs *CronService) cloneStoreLocked() *CronStore {
	version := 1
	if cs.store != nil && cs.store.Version != 0 {
		version = cs.store.Version
	}
	next := &CronStore{Version: version, Jobs: []CronJob{}}
	if cs.store != nil {
		next.Jobs = make([]CronJob, len(cs.store.Jobs))
		for i := range cs.store.Jobs {
			next.Jobs[i] = cloneCronJob(cs.store.Jobs[i])
		}
	}
	return next
}

func (cs *CronService) saveStoreSnapshotLocked(store *CronStore) error {
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	if err := fileutil.WriteFileAtomic(cs.storePath, data, 0o600); err != nil {
		return err
	}
	return nil
}

func (cs *CronService) GetJob(jobID string) (*CronJob, bool) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	for i := range cs.store.Jobs {
		if cs.store.Jobs[i].ID == jobID {
			jobCopy := cloneCronJob(cs.store.Jobs[i])
			return &jobCopy, true
		}
	}
	return nil, false
}

func (cs *CronService) UpdateJob(job *CronJob) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	lock, err := cs.lockStore()
	if err != nil {
		return err
	}
	defer lock.Release()
	if err := cs.reloadStoreForWriteLocked(); err != nil {
		return fmt.Errorf("load cron store: %w", err)
	}

	if cs.store == nil {
		return fmt.Errorf("job not found")
	}
	for i := range cs.store.Jobs {
		if cs.store.Jobs[i].ID == job.ID {
			previous := cs.store.Jobs[i]
			updated := cloneCronJob(*job)
			now := time.Now().UnixMilli()
			updated.CreatedAtMS = previous.CreatedAtMS
			if updated.UpdatedAtMS != previous.UpdatedAtMS {
				// Preserve state written by a newer execution or another process.
				updated.State = previous.State
			}
			updated.UpdatedAtMS = now
			if updated.Enabled {
				if previous.Enabled != updated.Enabled || !sameSchedule(previous.Schedule, updated.Schedule) {
					updated.State.NextRunAtMS = cs.nextRunAt(&updated.Schedule, now)
				}
			} else {
				updated.State.NextRunAtMS = nil
			}

			next := cs.cloneStoreLocked()
			next.Jobs[i] = updated
			if err := cs.saveStoreSnapshotLocked(next); err != nil {
				return err
			}

			cs.store = next
			cs.updateStoreBaselineLocked()
			cs.notify()
			return nil
		}
	}
	return fmt.Errorf("job not found")
}

func cloneCronJob(job CronJob) CronJob {
	clone := job
	if job.Schedule.AtMS != nil {
		atMS := *job.Schedule.AtMS
		clone.Schedule.AtMS = &atMS
	}
	if job.Schedule.EveryMS != nil {
		everyMS := *job.Schedule.EveryMS
		clone.Schedule.EveryMS = &everyMS
	}
	if job.State.NextRunAtMS != nil {
		nextRunAtMS := *job.State.NextRunAtMS
		clone.State.NextRunAtMS = &nextRunAtMS
	}
	if job.State.LastRunAtMS != nil {
		lastRunAtMS := *job.State.LastRunAtMS
		clone.State.LastRunAtMS = &lastRunAtMS
	}
	return clone
}

func sameSchedule(a, b CronSchedule) bool {
	return a.Kind == b.Kind &&
		sameInt64(a.AtMS, b.AtMS) &&
		sameInt64(a.EveryMS, b.EveryMS) &&
		a.Expr == b.Expr &&
		a.TZ == b.TZ
}

func sameInt64(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (cs *CronService) RemoveJob(jobID string) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	lock, err := cs.lockStore()
	if err != nil {
		logger.ErrorCF("cron", "Failed to lock store after remove", map[string]any{"error": err.Error()})
		return false
	}
	defer lock.Release()
	if err := cs.reloadStoreForWriteLocked(); err != nil {
		logger.ErrorCF("cron", "Failed to reload store after remove", map[string]any{"error": err.Error()})
		return false
	}
	return cs.removeJobUnsafe(jobID)
}

func (cs *CronService) removeJobUnsafe(jobID string) bool {
	before := len(cs.store.Jobs)
	jobs := make([]CronJob, 0, len(cs.store.Jobs))
	for _, job := range cs.store.Jobs {
		if job.ID != jobID {
			jobs = append(jobs, job)
		}
	}
	cs.store.Jobs = jobs
	removed := len(cs.store.Jobs) < before

	if removed {
		if err := cs.saveStoreUnsafe(); err != nil {
			logger.ErrorCF("cron", "Failed to save store after remove", map[string]any{"error": err.Error()})
		}
	}

	cs.notify()

	return removed
}

func (cs *CronService) EnableJob(jobID string, enabled bool) *CronJob {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	lock, err := cs.lockStore()
	if err != nil {
		logger.ErrorCF("cron", "Failed to lock store after enable", map[string]any{"error": err.Error()})
		return nil
	}
	defer lock.Release()
	if err := cs.reloadStoreForWriteLocked(); err != nil {
		logger.ErrorCF("cron", "Failed to reload store after enable", map[string]any{"error": err.Error()})
		return nil
	}

	for i := range cs.store.Jobs {
		job := &cs.store.Jobs[i]
		if job.ID == jobID {
			job.Enabled = enabled
			job.UpdatedAtMS = time.Now().UnixMilli()

			if enabled {
				job.State.NextRunAtMS = cs.nextRunAt(&job.Schedule, time.Now().UnixMilli())
			} else {
				job.State.NextRunAtMS = nil
			}

			if err := cs.saveStoreUnsafe(); err != nil {
				logger.ErrorCF("cron", "Failed to save store after enable", map[string]any{"error": err.Error()})
			}

			cs.notify()

			result := cloneCronJob(*job)
			return &result
		}
	}

	return nil
}

func (cs *CronService) ListJobs(includeDisabled bool) []CronJob {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	jobs := make([]CronJob, 0, len(cs.store.Jobs))
	for _, job := range cs.store.Jobs {
		if includeDisabled || job.Enabled {
			jobs = append(jobs, cloneCronJob(job))
		}
	}

	return jobs
}

func (cs *CronService) Status() map[string]any {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	var enabledCount int
	for _, job := range cs.store.Jobs {
		if job.Enabled {
			enabledCount++
		}
	}

	return map[string]any{
		"enabled":      cs.running,
		"jobs":         len(cs.store.Jobs),
		"nextWakeAtMS": cs.getNextWakeMS(),
	}
}

func generateID() string {
	// Use crypto/rand for better uniqueness under concurrent access
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		// Fallback to time-based if crypto/rand fails
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
