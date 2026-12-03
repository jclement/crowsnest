// Schedules made in the app and the run history of every scheduled task (DESIGN.md 7.8 and
// 21.4, migration 0013). internal/schedule owns validation and the due rules; the store keeps
// rows. The on/off switch and the stamps stay in kv schedule.state for file and app tasks alike.

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ScheduleRecord is one row of schedules.
type ScheduleRecord struct {
	ID        int64
	Name      string
	Every     string
	After     string
	RunAs     string // poke | job
	ProjectID int64
	BodyMD    string
	Dir       string
	Role      string
	Engine    string
	// At is a one-off's local date and time ("YYYY-MM-DD HH:MM", Every "once"), else "".
	At        string
	CreatedAt time.Time
	UpdatedAt time.Time
	// CreatedBy and UpdatedBy are who made and last changed it (migration 0025): "" the human,
	// "orchestrator", or "lead:<slug>".
	CreatedBy string
	UpdatedBy string
	// Approval is "" (made by the human: none needed), "pending", "approved" or "denied".
	Approval string
	// QuestionID is the open question asking the human to approve it (q_<n>), "" when none.
	QuestionID string
}

// Approval states of a schedule an agent made (ScheduleRecord.Approval).
const (
	ScheduleApprovalPending  = "pending"
	ScheduleApprovalApproved = "approved"
	ScheduleApprovalDenied   = "denied"
)

const scheduleSelect = `SELECT id, name, every, after, run_as, project_id, body_md, dir, role, engine, created_at, updated_at,
	at, created_by, updated_by, approval, question_id FROM schedules`

func scanSchedule(row interface{ Scan(...any) error }) (ScheduleRecord, error) {
	var r ScheduleRecord
	var created, updated int64
	err := row.Scan(&r.ID, &r.Name, &r.Every, &r.After, &r.RunAs, &r.ProjectID, &r.BodyMD, &r.Dir, &r.Role, &r.Engine, &created, &updated,
		&r.At, &r.CreatedBy, &r.UpdatedBy, &r.Approval, &r.QuestionID)
	r.CreatedAt, r.UpdatedAt = unixToTime(created), unixToTime(updated)
	return r, err
}

// InsertSchedule stores a new schedule; a taken name is ErrConflict.
func (s *Store) InsertSchedule(ctx context.Context, r ScheduleRecord) (int64, error) {
	result, err := s.db.ExecContext(ctx, `INSERT INTO schedules (name, every, after, run_as, project_id, body_md, dir, role, engine,
		created_at, updated_at, at, created_by, updated_by, approval, question_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Name, r.Every, r.After, r.RunAs, r.ProjectID, r.BodyMD, r.Dir, r.Role, r.Engine, unixSecondsOrZero(r.CreatedAt), unixSecondsOrZero(r.UpdatedAt),
		r.At, r.CreatedBy, r.UpdatedBy, r.Approval, r.QuestionID)
	if err := conflictOr(err, "inserting schedule "+r.Name); err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

// UpdateSchedule rewrites a schedule (every column but id, name, created_at and created_by).
func (s *Store) UpdateSchedule(ctx context.Context, r ScheduleRecord) error {
	result, err := s.db.ExecContext(ctx, `UPDATE schedules SET every = ?, after = ?, run_as = ?, project_id = ?, body_md = ?,
		dir = ?, role = ?, engine = ?, updated_at = ?, at = ?, updated_by = ?, approval = ?, question_id = ? WHERE id = ?`,
		r.Every, r.After, r.RunAs, r.ProjectID, r.BodyMD, r.Dir, r.Role, r.Engine, unixSecondsOrZero(r.UpdatedAt),
		r.At, r.UpdatedBy, r.Approval, r.QuestionID, r.ID)
	if err != nil {
		return fmt.Errorf("updating schedule %d: %w", r.ID, err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetScheduleApproval records a schedule's approval state and open question, only while the row
// still carries the question the caller decided on (expectQuestion; "" for none): an agent's edit
// in between asks a new question, which this decision was not about. ErrNotFound when the row is
// gone or was asked about again since.
func (s *Store) SetScheduleApproval(ctx context.Context, id int64, expectQuestion, approval, questionID string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE schedules SET approval = ?, question_id = ? WHERE id = ? AND question_id = ?`,
		approval, questionID, id, expectQuestion)
	if err != nil {
		return fmt.Errorf("recording schedule %d's approval: %w", id, err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSchedule removes a schedule (its run history stays, keyed by name).
func (s *Store) DeleteSchedule(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM schedules WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting schedule %d: %w", id, err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetScheduleByName returns one schedule.
func (s *Store) GetScheduleByName(ctx context.Context, name string) (ScheduleRecord, error) {
	r, err := scanSchedule(s.db.QueryRowContext(ctx, scheduleSelect+` WHERE name = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return ScheduleRecord{}, ErrNotFound
	}
	if err != nil {
		return ScheduleRecord{}, fmt.Errorf("reading schedule %q: %w", name, err)
	}
	return r, nil
}

// ListSchedules returns every schedule by name.
func (s *Store) ListSchedules(ctx context.Context) ([]ScheduleRecord, error) {
	rows, err := s.db.QueryContext(ctx, scheduleSelect+` ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("listing schedules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ScheduleRecord
	for rows.Next() {
		r, err := scanSchedule(rows)
		if err != nil {
			return nil, fmt.Errorf("reading a schedule: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ScheduleRun is one row of schedule_runs.
type ScheduleRun struct {
	ID      int64
	Name    string
	At      time.Time
	Outcome string
	JobID   string
}

// AddScheduleRun records a run and keeps only the newest keep runs of that task.
func (s *Store) AddScheduleRun(ctx context.Context, run ScheduleRun, keep int) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO schedule_runs (name, at, outcome, job_id) VALUES (?, ?, ?, ?)`,
		run.Name, run.At.Unix(), run.Outcome, run.JobID); err != nil {
		return fmt.Errorf("recording a run of %s: %w", run.Name, err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM schedule_runs WHERE name = ? AND id NOT IN
		(SELECT id FROM schedule_runs WHERE name = ? ORDER BY id DESC LIMIT ?)`, run.Name, run.Name, keep); err != nil {
		return fmt.Errorf("pruning the runs of %s: %w", run.Name, err)
	}
	return nil
}

// ListScheduleRuns returns a task's runs, newest first, at most limit.
func (s *Store) ListScheduleRuns(ctx context.Context, name string, limit int) ([]ScheduleRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, at, outcome, job_id FROM schedule_runs WHERE name = ? ORDER BY id DESC LIMIT ?`, name, limit)
	if err != nil {
		return nil, fmt.Errorf("listing the runs of %s: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	var out []ScheduleRun
	for rows.Next() {
		var r ScheduleRun
		var at int64
		if err := rows.Scan(&r.ID, &r.Name, &at, &r.Outcome, &r.JobID); err != nil {
			return nil, fmt.Errorf("reading a run: %w", err)
		}
		r.At = unixToTime(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- Task file reviews (migration 0018, R5-S3) ---------------------------------------------

// TaskReviewApproved is the state of an approved task file.
const TaskReviewApproved = "approved"

// TaskReviewIsApproved reports whether the human approved the task file at path with this content
// hash.
func (s *Store) TaskReviewIsApproved(ctx context.Context, path, hash string) (bool, error) {
	var state string
	err := s.db.QueryRowContext(ctx, `SELECT state FROM task_reviews WHERE path = ? AND hash = ?`, path, hash).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading a task review: %w", err)
	}
	return state == TaskReviewApproved, nil
}

// ApproveTaskFile records the human's approval of the task file at path with this content hash.
// Earlier hashes of the same path are forgotten: only the content approved last may run, so
// putting back an older file asks again.
func (s *Store) ApproveTaskFile(ctx context.Context, path, hash string, at time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("approving a task file: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM task_reviews WHERE path = ?`, path); err != nil {
		return fmt.Errorf("approving a task file: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_reviews (path, hash, state, question_id, at) VALUES (?, ?, ?, 0, ?)`,
		path, hash, TaskReviewApproved, at.Unix()); err != nil {
		return fmt.Errorf("approving a task file: %w", err)
	}
	return tx.Commit()
}

// ClearTaskReviews forgets every task file approval. A restore calls it on the database it is
// about to install: an approval is the human's word about a file on this machine, and a backup
// from elsewhere (or a crafted one) must not arrive with its own task files pre-approved.
func (s *Store) ClearTaskReviews(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM task_reviews`); err != nil {
		return fmt.Errorf("clearing task reviews: %w", err)
	}
	return nil
}
