package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ProjectSandbox is a project's sandbox settings (migration 0029, DESIGN.md 25.2).
type ProjectSandbox struct {
	Enabled bool   // run the project's workers in a sandbox (experimental, off by default)
	Hosts   string // pre-approved hosts, one per line
	CPUs    int    // 0: crowsnest's default
	Memory  string // '': crowsnest's default
	Prepare string // the toolchain template's prepare script ('' for none)
}

// GetProjectSandbox reads a project's sandbox settings (ErrNotFound for an unknown project).
func (s *Store) GetProjectSandbox(ctx context.Context, id int64) (ProjectSandbox, error) {
	var r ProjectSandbox
	err := s.db.QueryRowContext(ctx, `SELECT sandbox, sandbox_hosts, sandbox_cpus, sandbox_memory, sandbox_prepare FROM projects WHERE id = ?`, id).
		Scan(&r.Enabled, &r.Hosts, &r.CPUs, &r.Memory, &r.Prepare)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectSandbox{}, ErrNotFound
	}
	if err != nil {
		return ProjectSandbox{}, fmt.Errorf("reading project %d's sandbox settings: %w", id, err)
	}
	return r, nil
}

// SetProjectSandbox writes a project's sandbox settings.
func (s *Store) SetProjectSandbox(ctx context.Context, id int64, r ProjectSandbox) error {
	result, err := s.db.ExecContext(ctx, `UPDATE projects SET sandbox = ?, sandbox_hosts = ?, sandbox_cpus = ?, sandbox_memory = ?, sandbox_prepare = ? WHERE id = ?`,
		r.Enabled, r.Hosts, r.CPUs, r.Memory, r.Prepare, id)
	if err != nil {
		return fmt.Errorf("writing project %d's sandbox settings: %w", id, err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AnySandboxProject reports whether any project has sandboxed workers switched on.
func (s *Store) AnySandboxProject(ctx context.Context) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE sandbox = 1`).Scan(&n); err != nil {
		return false, fmt.Errorf("counting sandboxed projects: %w", err)
	}
	return n > 0, nil
}

// ListSandboxedJobs returns every job with a sandbox name, oldest first (the startup sweep and
// the approval watcher read them).
func (s *Store) ListSandboxedJobs(ctx context.Context) ([]JobRecord, error) {
	return s.queryJobs(ctx, jobSelect+` WHERE sandbox = 1 AND sandbox_name != '' ORDER BY id`)
}
