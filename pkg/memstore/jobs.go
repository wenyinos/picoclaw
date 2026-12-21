package memstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Job states. Accepted forget work never gets dropped by capacity pressure.
const (
	JobPending    = "pending"
	JobRunning    = "running"
	JobDone       = "done"
	JobFailed     = "failed"
	JobBlocked    = "blocked"
	JobCancelled  = "cancelled"
	JobSuperseded = "superseded"
	// JobLegacyClosed is a terminal maintenance state for pre-upgrade cleanup
	// obligations whose original locator can no longer be verified. It records
	// that deletion was not proven; recovery must not treat it as done.
	JobLegacyClosed = "legacy_closed"
)

// ErrJobLeaseLost is returned when a worker tries to renew or finalize a job
// after another worker has reclaimed the expired lease.
var ErrJobLeaseLost = errors.New("memstore: job lease lost")

const leaseTokenSeparator = "\x1f"

// Job is one durable background unit: extraction, summary rebuild, cleanup or
// proactive-recall preparation. The payload stores references, never memory
// text.
type Job struct {
	ID               int64  `json:"id"`
	JobID            string `json:"job_id"`
	Kind             string `json:"kind"`
	InputFingerprint string `json:"input_fingerprint,omitempty"`
	Generation       int64  `json:"generation,omitempty"`
	PolicyRevision   int64  `json:"policy_revision,omitempty"`
	LeaseOwner       string `json:"lease_owner,omitempty"`
	LeaseToken       string `json:"-"`
	LeaseUntil       *int64 `json:"lease_until,omitempty"`
	State            string `json:"state"`
	Attempts         int    `json:"attempts"`
	NextRunAt        *int64 `json:"next_run_at,omitempty"`
	Priority         int    `json:"priority"`
	LastError        string `json:"last_error,omitempty"`
	Payload          string `json:"payload,omitempty"`
	CreatedAt        int64  `json:"created_at"`
	UpdatedAt        int64  `json:"updated_at"`
}

func encodeLeaseOwner(owner, token string) string {
	cleanOwner := strings.ReplaceAll(owner, leaseTokenSeparator, "")
	return cleanOwner + leaseTokenSeparator + token
}

func splitLeaseOwner(raw string) (owner, token string) {
	if i := strings.LastIndex(raw, leaseTokenSeparator); i >= 0 {
		return raw[:i], raw[i+len(leaseTokenSeparator):]
	}
	return raw, ""
}

func leaseFenceNeedle(token string) string {
	return leaseTokenSeparator + token
}

var jobPriorities = map[string]int{
	"forget_cleanup": 0,
	"revoke_cleanup": 1,
	"recovery":       1,
	"explicit_save":  2,
	"extraction":     5,
	"summary":        8,
	"embedding":      9,
}

// EnqueueJob adds a durable job. The job_id is caller-supplied and unique, so
// a reload or retry of the same request cannot double-schedule.
func (s *Store) EnqueueJob(ctx context.Context, j Job) error {
	j.JobID = strings.TrimSpace(j.JobID)
	j.Kind = strings.TrimSpace(j.Kind)
	if j.JobID == "" || j.Kind == "" {
		return fmt.Errorf("memstore: job needs id and kind")
	}
	if j.State == "" {
		j.State = JobPending
	}
	if j.Priority == 0 {
		if p, ok := jobPriorities[j.Kind]; ok {
			j.Priority = p
		} else {
			j.Priority = 5
		}
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO memory_jobs
		 (job_id,job_kind,input_fingerprint,generation,policy_revision,state,attempts,
		  next_run_at,priority,payload,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,0,?,?,?,?,?)`,
		j.JobID, j.Kind, j.InputFingerprint, j.Generation, j.PolicyRevision, j.State,
		j.NextRunAt, j.Priority, j.Payload, now, now)
	if err != nil {
		return err
	}
	return s.bumpRevisionLocked(ctx)
}

// LeaseJob atomically claims one runnable job for owner.
func (s *Store) LeaseJob(ctx context.Context, owner string, leaseFor time.Duration) (*Job, error) {
	return s.leaseJob(ctx, owner, "", leaseFor)
}

// LeaseJobKind claims one runnable job of a specific kind. Cleanup workers use
// it so an extraction backlog cannot delay accepted forget obligations.
func (s *Store) LeaseJobKind(ctx context.Context, owner, kind string, leaseFor time.Duration) (*Job, error) {
	if strings.TrimSpace(kind) == "" {
		return nil, fmt.Errorf("memstore: job kind is required")
	}
	return s.leaseJob(ctx, owner, kind, leaseFor)
}

func (s *Store) leaseJob(ctx context.Context, owner, kind string, leaseFor time.Duration) (*Job, error) {
	if leaseFor <= 0 {
		leaseFor = 2 * time.Minute
	}
	now := s.now()
	until := now + leaseFor.Milliseconds()
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	q := `SELECT id,job_id,job_kind,input_fingerprint,generation,policy_revision,
		        lease_owner,lease_until,state,attempts,next_run_at,priority,last_error,payload,
		        created_at,updated_at
		 FROM memory_jobs
		 WHERE state IN ('pending','running')
		   AND (next_run_at IS NULL OR next_run_at <= ?)
		   AND (lease_until IS NULL OR lease_until < ?)`
	args := []any{now, now}
	if kind != "" {
		q += ` AND job_kind=?`
		args = append(args, kind)
	}
	q += ` ORDER BY priority ASC, COALESCE(next_run_at, created_at) ASC, id ASC LIMIT 1`
	row := tx.QueryRowContext(ctx, q, args...)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	token := randomUUID()
	encodedOwner := encodeLeaseOwner(owner, token)
	if _, err := tx.ExecContext(ctx,
		`UPDATE memory_jobs SET state='running', lease_owner=?, lease_until=?, attempts=attempts+1,
		 updated_at=? WHERE id=?`, encodedOwner, until, now, j.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	j.State, j.LeaseOwner, j.LeaseToken, j.LeaseUntil = JobRunning, owner, token, &until
	j.Attempts++
	return j, nil
}

// RenewJobLease extends an active lease without allowing an expired or
// reclaimed attempt to resurrect itself.
func (s *Store) RenewJobLease(ctx context.Context, jobID, leaseToken string, leaseFor time.Duration) error {
	if strings.TrimSpace(jobID) == "" || strings.TrimSpace(leaseToken) == "" {
		return ErrJobLeaseLost
	}
	if leaseFor <= 0 {
		leaseFor = 2 * time.Minute
	}
	now := s.now()
	until := now + leaseFor.Milliseconds()
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx,
		`UPDATE memory_jobs SET lease_until=?, updated_at=?
		 WHERE job_id=? AND state='running' AND instr(lease_owner, ?) > 0 AND lease_until > ?`,
		until, now, jobID, leaseFenceNeedle(leaseToken), now)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrJobLeaseLost
	}
	return nil
}

// CompleteJob marks a leased job done only while the caller still holds the
// lease token that produced the attempt.
func (s *Store) CompleteJob(ctx context.Context, jobID, leaseToken string) error {
	if strings.TrimSpace(leaseToken) == "" {
		return ErrJobLeaseLost
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx,
		`UPDATE memory_jobs SET state='done', lease_owner='', lease_until=NULL, updated_at=?
		 WHERE job_id=? AND state='running' AND instr(lease_owner, ?) > 0`,
		now, jobID, leaseFenceNeedle(leaseToken))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.jobLeaseWriteErrorLocked(ctx, jobID)
	}
	return s.bumpRevisionLocked(ctx)
}

func (s *Store) jobLeaseWriteErrorLocked(ctx context.Context, jobID string) error {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM memory_jobs WHERE job_id=?`, jobID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("memstore: job %q not found", jobID)
	}
	if err != nil {
		return err
	}
	return ErrJobLeaseLost
}

// FailJob schedules a retry with backoff for the current lease holder.
// Exhausted attempts keep the job in blocked state instead of deleting an
// accepted obligation (FR-34).
func (s *Store) FailJob(
	ctx context.Context,
	jobID, leaseToken, errMsg string,
	backoff time.Duration,
	maxAttempts int,
) error {
	if strings.TrimSpace(leaseToken) == "" {
		return ErrJobLeaseLost
	}
	now := s.now()
	if backoff <= 0 {
		backoff = 30 * time.Second
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var attempts int
	if err := tx.QueryRowContext(ctx,
		`SELECT attempts FROM memory_jobs
		 WHERE job_id=? AND state='running' AND instr(lease_owner, ?) > 0`,
		jobID, leaseFenceNeedle(leaseToken)).Scan(&attempts); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			var one int
			existsErr := tx.QueryRowContext(ctx, `SELECT 1 FROM memory_jobs WHERE job_id=?`, jobID).Scan(&one)
			if errors.Is(existsErr, sql.ErrNoRows) {
				return fmt.Errorf("memstore: job %q not found", jobID)
			}
			if existsErr != nil {
				return existsErr
			}
			return ErrJobLeaseLost
		}
		return fmt.Errorf("memstore: job %q: %w", jobID, err)
	}
	state := JobPending
	var next *int64
	if maxAttempts > 0 && attempts >= maxAttempts {
		state = JobBlocked
	} else {
		v := now + backoff.Milliseconds()
		next = &v
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE memory_jobs SET state=?, lease_owner='', lease_until=NULL, last_error=?,
		 next_run_at=?, updated_at=?
		 WHERE job_id=? AND state='running' AND instr(lease_owner, ?) > 0`,
		state, truncateRunes(strings.TrimSpace(errMsg), 200), next, now,
		jobID, leaseFenceNeedle(leaseToken))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrJobLeaseLost
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.bumpRevisionLocked(ctx)
}

// BlockJob parks a leased job for human attention; the obligation stays
// visible.
func (s *Store) BlockJob(ctx context.Context, jobID, leaseToken, reason string) error {
	if strings.TrimSpace(leaseToken) == "" {
		return ErrJobLeaseLost
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx,
		`UPDATE memory_jobs SET state='blocked', last_error=?, lease_owner='', lease_until=NULL, updated_at=?
		 WHERE job_id=? AND state='running' AND instr(lease_owner, ?) > 0`,
		truncateRunes(reason, 200), s.now(), jobID, leaseFenceNeedle(leaseToken))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.jobLeaseWriteErrorLocked(ctx, jobID)
	}
	return s.bumpRevisionLocked(ctx)
}

// RequeueJob creates a successor projection for a blocked, cancelled or failed
// job without mutating the original audit row. The independent ledger intent
// and its approval remain unchanged; only the cleanup execution is retried.
func (s *Store) RequeueJob(ctx context.Context, jobID string) (*Job, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return nil, fmt.Errorf("memstore: job id is required")
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var old Job
	var nextRun sql.NullInt64
	var leaseUntil sql.NullInt64
	err = tx.QueryRowContext(ctx,
		`SELECT id,job_id,job_kind,input_fingerprint,generation,policy_revision,
		        lease_owner,lease_until,state,attempts,next_run_at,priority,last_error,payload,
		        created_at,updated_at
		 FROM memory_jobs WHERE job_id=?`, jobID).
		Scan(&old.ID, &old.JobID, &old.Kind, &old.InputFingerprint, &old.Generation,
			&old.PolicyRevision, &old.LeaseOwner, &leaseUntil, &old.State, &old.Attempts,
			&nextRun, &old.Priority, &old.LastError, &old.Payload, &old.CreatedAt, &old.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("memstore: job %q not found", jobID)
	}
	if err != nil {
		return nil, err
	}
	switch old.State {
	case JobBlocked, JobCancelled, JobFailed:
	default:
		return nil, fmt.Errorf("memstore: job %q is %s and cannot be requeued", jobID, old.State)
	}
	newID := old.Kind + ":requeue:" + randomUUID()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO memory_jobs
		 (job_id,job_kind,input_fingerprint,generation,policy_revision,state,attempts,
		  next_run_at,priority,last_error,payload,created_at,updated_at)
		 VALUES(?,?,?,?,?,'pending',0,?,?,'',?,?,?)`,
		newID, old.Kind, old.InputFingerprint, old.Generation, old.PolicyRevision,
		now, old.Priority, old.Payload, now, now)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE memory_jobs SET state='superseded', last_error=?, updated_at=? WHERE job_id=?`,
		"requeued as "+newID, now, jobID); err != nil {
		return nil, err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation: "job_requeue", TargetEntryID: jobID, Reason: "owner requeue of blocked cleanup",
		AffectedCount: 1, CreatedAt: now, ReasonCode: "job_requeue",
	}); err != nil {
		return nil, err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &Job{
		ID: id, JobID: newID, Kind: old.Kind, InputFingerprint: old.InputFingerprint,
		Generation: old.Generation, PolicyRevision: old.PolicyRevision, State: JobPending,
		Priority: old.Priority, Payload: old.Payload, CreatedAt: now, UpdatedAt: now,
	}, nil
}

// ListJobs returns jobs, optionally filtered by state.
func (s *Store) ListJobs(ctx context.Context, state string, limit int) ([]Job, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT id,job_id,job_kind,input_fingerprint,generation,policy_revision,
	             lease_owner,lease_until,state,attempts,next_run_at,priority,last_error,payload,
	             created_at,updated_at
	      FROM memory_jobs`
	args := []any{}
	if strings.TrimSpace(state) != "" {
		q += ` WHERE state=?`
		args = append(args, state)
	}
	q += ` ORDER BY priority ASC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// JobStats returns counts per state for the dashboard.
func (s *Store) JobStats(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT state, COUNT(*) FROM memory_jobs GROUP BY state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			return nil, err
		}
		out[state] = n
	}
	return out, rows.Err()
}

func scanJob(row scanner) (*Job, error) {
	var j Job
	var rawLeaseOwner string
	var leaseUntil, nextRun sql.NullInt64
	err := row.Scan(&j.ID, &j.JobID, &j.Kind, &j.InputFingerprint, &j.Generation,
		&j.PolicyRevision, &rawLeaseOwner, &leaseUntil, &j.State, &j.Attempts,
		&nextRun, &j.Priority, &j.LastError, &j.Payload, &j.CreatedAt, &j.UpdatedAt)
	if err != nil {
		return nil, err
	}
	j.LeaseOwner, j.LeaseToken = splitLeaseOwner(rawLeaseOwner)
	if leaseUntil.Valid {
		v := leaseUntil.Int64
		j.LeaseUntil = &v
	}
	if nextRun.Valid {
		v := nextRun.Int64
		j.NextRunAt = &v
	}
	return &j, nil
}
