// Project rows (DESIGN.md 21.1, migration 0013). internal/projects owns validation, slugs, the
// directory rules and the leads; the store reads and writes rows. Projects are archived; an
// archived one holding no work may be deleted with its jobs (DeleteProject), so a job's project_id
// always names a row.

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ProjectRecord is one row of projects.
type ProjectRecord struct {
	ID             int64
	Slug           string
	Name           string
	Dir            string
	RootDir        string
	Description    string
	DefaultRole    string
	DefaultEngine  string
	DefaultModel   string
	DefaultIsolate int // -1 the role's default, 0 no, 1 yes
	PermissionMode string
	LeadStart      string // manual | open | job | always
	ArchivedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// ErrConflict is returned when a unique rule refuses a write (a slug or a live directory taken).
var ErrConflict = errors.New("conflict")

const projectSelect = `SELECT id, slug, name, dir, root_dir, description, default_role, default_engine,
	default_model, default_isolate, permission_mode, lead_start, archived_at, created_at, updated_at FROM projects`

func scanProject(row interface{ Scan(...any) error }) (ProjectRecord, error) {
	var r ProjectRecord
	var archived, created, updated int64
	err := row.Scan(&r.ID, &r.Slug, &r.Name, &r.Dir, &r.RootDir, &r.Description, &r.DefaultRole, &r.DefaultEngine,
		&r.DefaultModel, &r.DefaultIsolate, &r.PermissionMode, &r.LeadStart, &archived, &created, &updated)
	r.ArchivedAt, r.CreatedAt, r.UpdatedAt = unixToTime(archived), unixToTime(created), unixToTime(updated)
	return r, err
}

// conflictOr maps SQLite's unique-constraint failure to ErrConflict.
func conflictOr(err error, what string) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return fmt.Errorf("%s: %w", what, ErrConflict)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

// InsertProject stores a new project and returns its id. A taken slug or a live project in the
// same root directory is ErrConflict.
func (s *Store) InsertProject(ctx context.Context, r ProjectRecord) (int64, error) {
	result, err := s.db.ExecContext(ctx, `INSERT INTO projects (slug, name, dir, root_dir, description,
		default_role, default_engine, default_model, default_isolate, permission_mode, lead_start, archived_at,
		created_at, updated_at, position) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
		(SELECT COALESCE(MAX(position), 0) + 1 FROM projects))`,
		r.Slug, r.Name, r.Dir, r.RootDir, r.Description, r.DefaultRole, r.DefaultEngine, r.DefaultModel,
		r.DefaultIsolate, r.PermissionMode, r.LeadStart, unixSecondsOrZero(r.ArchivedAt), unixSecondsOrZero(r.CreatedAt), unixSecondsOrZero(r.UpdatedAt))
	if err := conflictOr(err, "inserting project "+r.Slug); err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

// UpdateProject rewrites a project row (every column but id, slug and created_at).
func (s *Store) UpdateProject(ctx context.Context, r ProjectRecord) error {
	result, err := s.db.ExecContext(ctx, `UPDATE projects SET name = ?, dir = ?, root_dir = ?, description = ?,
		default_role = ?, default_engine = ?, default_model = ?, default_isolate = ?, permission_mode = ?,
		lead_start = ?, archived_at = ?, updated_at = ? WHERE id = ?`,
		r.Name, r.Dir, r.RootDir, r.Description, r.DefaultRole, r.DefaultEngine, r.DefaultModel, r.DefaultIsolate,
		r.PermissionMode, r.LeadStart, unixSecondsOrZero(r.ArchivedAt), unixSecondsOrZero(r.UpdatedAt), r.ID)
	if err := conflictOr(err, fmt.Sprintf("updating project %d", r.ID)); err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UndoArchive makes a project live again if it is still archived as of archivedAt, touching nothing
// else of it. ErrNotFound: it was changed since. ErrConflict: another live project has its folder.
func (s *Store) UndoArchive(ctx context.Context, id int64, archivedAt time.Time) error {
	result, err := s.db.ExecContext(ctx, `UPDATE projects SET archived_at = 0 WHERE id = ? AND archived_at = ?`, id, unixSecondsOrZero(archivedAt))
	if err := conflictOr(err, fmt.Sprintf("unarchiving project %d", id)); err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetProject returns one project by id.
func (s *Store) GetProject(ctx context.Context, id int64) (ProjectRecord, error) {
	r, err := scanProject(s.db.QueryRowContext(ctx, projectSelect+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectRecord{}, ErrNotFound
	}
	if err != nil {
		return ProjectRecord{}, fmt.Errorf("reading project %d: %w", id, err)
	}
	return r, nil
}

// GetProjectBySlug returns one project by slug.
func (s *Store) GetProjectBySlug(ctx context.Context, slug string) (ProjectRecord, error) {
	r, err := scanProject(s.db.QueryRowContext(ctx, projectSelect+` WHERE slug = ?`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectRecord{}, ErrNotFound
	}
	if err != nil {
		return ProjectRecord{}, fmt.Errorf("reading project %q: %w", slug, err)
	}
	return r, nil
}

// ListProjects returns projects in the human's order (ReorderProjects; new ones last); archived
// ones only when includeArchived.
func (s *Store) ListProjects(ctx context.Context, includeArchived bool) ([]ProjectRecord, error) {
	query := projectSelect
	if !includeArchived {
		query += ` WHERE archived_at = 0`
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY position, id`)
	if err != nil {
		return nil, fmt.Errorf("listing projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ProjectRecord
	for rows.Next() {
		r, err := scanProject(rows)
		if err != nil {
			return nil, fmt.Errorf("reading a project: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ErrOrderStale is ReorderProjects' refusal of a list that is not exactly the live projects.
var ErrOrderStale = errors.New("not the list of live projects")

// ReorderProjects puts the live projects in the order of ids, which must name each of them once
// and nothing else (ErrOrderStale). They trade the places they already hold among themselves, so
// an archived project keeps its place and returns there if unarchived.
func (s *Store) ReorderProjects(ctx context.Context, ids []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("reordering projects: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	live, err := idsOf(ctx, tx, `SELECT id FROM projects WHERE archived_at = 0`)
	if err != nil {
		return err
	}
	places, err := idsOf(ctx, tx, `SELECT position FROM projects WHERE archived_at = 0 ORDER BY position, id`)
	if err != nil {
		return err
	}
	want := slices.Clone(ids)
	slices.Sort(want)
	slices.Sort(live)
	if !slices.Equal(want, live) {
		return ErrOrderStale
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE projects SET position = ? WHERE id = ?`, places[i], id); err != nil {
			return fmt.Errorf("reordering projects: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reordering projects: %w", err)
	}
	return nil
}

// JobStateCount is how many of one project's jobs are in one state, stuck or not. Which live
// count that makes (need you, running, queued) is jobs.CountOf's, the one rule (R11 Opus N-B3).
type JobStateCount struct {
	ProjectID int64
	State     string
	Stuck     bool
	N         int
}

// CountJobsByProjectState counts every job by project id (0 is Unfiled), state and stuck.
func (s *Store) CountJobsByProjectState(ctx context.Context) ([]JobStateCount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project_id, state, stuck, COUNT(*) FROM jobs GROUP BY project_id, state, stuck`)
	if err != nil {
		return nil, fmt.Errorf("counting jobs by project: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []JobStateCount
	for rows.Next() {
		var c JobStateCount
		if err := rows.Scan(&c.ProjectID, &c.State, &c.Stuck, &c.N); err != nil {
			return nil, fmt.Errorf("reading job counts: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// OldestUnassignedQueuedIn is OldestUnassignedQueued for one project: the next job its lead
// takes (a queued job with no directory and no agent, not held for approval).
func (s *Store) OldestUnassignedQueuedIn(ctx context.Context, projectID int64) (JobRecord, bool, error) {
	jobs, err := s.queryJobs(ctx, jobSelect+" WHERE state = 'queued' AND dir = '' AND agent_name = '' AND cause != 'approval' AND project_id = ? ORDER BY id LIMIT 1", projectID)
	if err != nil || len(jobs) == 0 {
		return JobRecord{}, false, err
	}
	return jobs[0], true, nil
}

func unixSecondsOrZero(at time.Time) int64 {
	if at.IsZero() {
		return 0
	}
	return at.Unix()
}

// ProjectDeletion is what DeleteProject removed.
type ProjectDeletion struct {
	Jobs      int      `json:"jobs"`
	Schedules int      `json:"schedules"`
	Pages     int      `json:"pages"`
	Orphans   []string `json:"-"` // attachment blobs no row refers to any more (the caller removes the files)
}

// DeleteProject deletes an archived project's row and everything that is only its (j_125 plan,
// step 10; q_55): its jobs' records (as retention deletes them), its schedules, its own pages, its
// instruction layer and revisions, its approval rules, and its lead's loaded instructions and kv
// state. Spend rows stay: they are what was spent, and the totals keep counting them. One transaction: a job that is not settled stops it, and nothing is deleted.
// It never touches a folder on disk; the caller has checked that no job holds work.
func (s *Store) DeleteProject(ctx context.Context, id int64, slug string) (ProjectDeletion, error) {
	var out ProjectDeletion
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, fmt.Errorf("deleting project %d: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	var archivedAt int64
	if err := tx.QueryRowContext(ctx, `SELECT archived_at FROM projects WHERE id = ?`, id).Scan(&archivedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, ErrNotFound
		}
		return out, fmt.Errorf("deleting project %d: %w", id, err)
	}
	if archivedAt == 0 {
		return out, fmt.Errorf("project %d is not archived", id)
	}
	ids, err := idsOf(ctx, tx, `SELECT id FROM jobs WHERE project_id = ?`, id)
	if err != nil {
		return out, err
	}
	var touched []string
	for _, jobID := range ids {
		ok, shas, err := deleteJob(ctx, tx, jobID)
		if err != nil {
			return out, err
		}
		if !ok {
			return out, fmt.Errorf("job j_%d is not settled", jobID)
		}
		out.Jobs++
		touched = append(touched, shas...)
		if _, err := tx.ExecContext(ctx, `DELETE FROM kv WHERE key = ?`, "layout.worktree."+strconv.FormatInt(jobID, 10)); err != nil {
			return out, fmt.Errorf("deleting j_%d's mark: %w", jobID, err)
		}
	}
	pages, err := idsOf(ctx, tx, `SELECT id FROM pages WHERE job_id = 0 AND project_id = ?`, id)
	if err != nil {
		return out, err
	}
	for _, pageID := range pages {
		for _, statement := range pageChildren {
			if _, err := tx.ExecContext(ctx, statement+` = ?`, pageID); err != nil {
				return out, fmt.Errorf("deleting a page: %w", err)
			}
		}
	}
	out.Pages = len(pages)
	subject := "lead:" + slug
	key := strconv.FormatInt(id, 10)
	result, err := tx.ExecContext(ctx, `DELETE FROM schedules WHERE project_id = ?`, id)
	if err != nil {
		return out, fmt.Errorf("deleting project %d's schedules: %w", id, err)
	}
	schedules, _ := result.RowsAffected()
	out.Schedules = int(schedules)
	statements := []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM pages WHERE job_id = 0 AND project_id = ?`, []any{id}},
		{`DELETE FROM instruction_layers WHERE scope = 'project' AND key = ?`, []any{key}},
		{`DELETE FROM instruction_revisions WHERE scope = 'project' AND key = ?`, []any{key}},
		{`DELETE FROM approval_rules WHERE project_id = ?`, []any{id}},
		{`DELETE FROM agent_layers WHERE subject = ?`, []any{subject}},
		{`DELETE FROM agent_instructions WHERE subject = ?`, []any{subject}},
		{`DELETE FROM kv WHERE substr(key, 1, ?) = ?`, []any{len("lead." + slug + "."), "lead." + slug + "."}},
		{`DELETE FROM projects WHERE id = ?`, []any{id}},
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement.sql, statement.args...); err != nil {
			return out, fmt.Errorf("deleting project %d: %w", id, err)
		}
	}
	if out.Orphans, err = orphanBlobs(ctx, tx, touched); err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, fmt.Errorf("deleting project %d: %w", id, err)
	}
	return out, nil
}

func idsOf(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing ids: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ProjectHoldings counts what DeleteProject would delete, and what stops it: jobs that are not
// settled, open questions and pending approvals of its jobs.
type ProjectHoldings struct {
	Jobs      int `json:"jobs"`
	Live      int `json:"live"`
	Schedules int `json:"schedules"`
	Pages     int `json:"pages"`
	Questions int `json:"questions"`
	Approvals int `json:"approvals"`
}

// ListProjectLive returns project id's jobs that are not settled, newest first, with the reviewers
// and fix jobs of any of its jobs: those work in the job's worktree and may be filed nowhere.
func (s *Store) ListProjectLive(ctx context.Context, id int64) ([]JobRecord, error) {
	return s.queryJobs(ctx, `WITH RECURSIVE ours(id) AS (
			SELECT id FROM jobs WHERE project_id = ?
			UNION SELECT j.id FROM jobs j JOIN ours ON j.review_of = ours.id OR j.fix_of = ours.id)
		`+jobSelect+` WHERE id IN (SELECT id FROM ours) AND state NOT IN `+settledStates+` ORDER BY id DESC`, id)
}

// ListProjectWorktrees returns project id's jobs, of any state, that made a worktree of their own
// which has not been torn down, newest first.
func (s *Store) ListProjectWorktrees(ctx context.Context, id int64) ([]JobRecord, error) {
	return s.queryJobs(ctx, jobSelect+` WHERE project_id = ? AND worktree_branch != '' AND work_dir != ''
		AND torn_down_at = 0 AND review_of = 0 AND fix_of = 0 ORDER BY id DESC`, id)
}

// ProjectHoldingsOf counts project id's rows for Delete's preview.
func (s *Store) ProjectHoldingsOf(ctx context.Context, id int64) (ProjectHoldings, error) {
	var h ProjectHoldings
	ofJobs := `(SELECT 'j_' || id FROM jobs WHERE project_id = ?)`
	for _, c := range []struct {
		into  *int
		query string
	}{
		{&h.Jobs, `SELECT COUNT(*) FROM jobs WHERE project_id = ?`},
		{&h.Live, `SELECT COUNT(*) FROM jobs WHERE project_id = ? AND state NOT IN ` + settledStates},
		{&h.Schedules, `SELECT COUNT(*) FROM schedules WHERE project_id = ?`},
		{&h.Pages, `SELECT COUNT(*) FROM pages WHERE job_id = 0 AND project_id = ?`},
		{&h.Questions, `SELECT COUNT(*) FROM questions WHERE status = 'open' AND job_id IN ` + ofJobs},
		{&h.Approvals, `SELECT COUNT(*) FROM approvals WHERE status = 'pending' AND job_id IN ` + ofJobs},
	} {
		n, err := s.count(ctx, c.query, id)
		if err != nil {
			return h, err
		}
		*c.into = n
	}
	return h, nil
}
