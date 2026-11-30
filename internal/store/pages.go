// Pages (migration 0024, DESIGN.md 24). internal/pages owns the rules (what may be published, the
// limits, who may publish what); the store only keeps the rows. The bytes are files named by
// SHA-256 under <data-dir>/pages, shared between versions; a blob no row names any more is
// removed by the pages sweep.

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PageRecord is one row of pages, with the viewer's mark.
type PageRecord struct {
	ID        int64
	JobID     int64 // 0: not a job's
	ProjectID int64 // 0: no project
	Name      string
	Title     string
	Kind      string
	Version   int // the newest
	CreatedAt time.Time
	UpdatedAt time.Time
	// Agent published the newest version.
	Agent string
	// ViewedVersion is the version the reader last marked viewed, 0 for none.
	ViewedVersion int
}

// PageVersionRecord is one row of page_versions, with its files when one version is read.
type PageVersionRecord struct {
	PageID      int64
	Version     int
	Title       string
	Kind        string
	Entry       string
	Agent       string
	Size        int64
	PublishedAt time.Time
	Files       []PageFileRecord
}

// PageFileRecord is one row of page_files.
type PageFileRecord struct {
	Path   string
	Type   string
	Size   int64
	SHA256 string
}

// PageFilter narrows ListPages. The zero value lists everything.
type PageFilter struct {
	JobID     int64
	ProjectID int64
	Limit     int
}

const pageSelect = `SELECT p.id, p.job_id, p.project_id, p.name, p.title, p.kind, p.version, p.created_at, p.updated_at,
	COALESCE(v.agent, ''), COALESCE(w.version, 0)
	FROM pages p
	LEFT JOIN page_versions v ON v.page_id = p.id AND v.version = p.version
	LEFT JOIN page_views w ON w.page_id = p.id AND w.reviewer = 'you'`

// PublishPage stores version as the next version of the page (owner, name) names, or of the page
// with id page.ID when it is not 0, creating the page when there is none. maxVersions bounds a
// page's versions: one past it is refused with ErrPageVersions. It returns the page as stored.
func (s *Store) PublishPage(ctx context.Context, page PageRecord, version PageVersionRecord, maxVersions int) (PageRecord, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PageRecord{}, fmt.Errorf("publishing a page: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	at := version.PublishedAt.Unix()
	id, next := page.ID, 0
	if id != 0 {
		err = tx.QueryRowContext(ctx, `SELECT version FROM pages WHERE id = ? AND job_id = ? AND project_id = ?`,
			id, page.JobID, page.ProjectID).Scan(&next)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT id, version FROM pages WHERE job_id = ? AND project_id = ? AND name = ?`,
			page.JobID, page.ProjectID, page.Name).Scan(&id, &next)
	}
	switch {
	case errors.Is(err, sql.ErrNoRows) && page.ID != 0:
		return PageRecord{}, ErrNotFound
	case errors.Is(err, sql.ErrNoRows):
		result, insertErr := tx.ExecContext(ctx, `INSERT INTO pages (job_id, project_id, name, title, kind, version, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 0, ?, ?)`, page.JobID, page.ProjectID, page.Name, version.Title, version.Kind, at, at)
		if insertErr != nil {
			return PageRecord{}, fmt.Errorf("creating a page: %w", insertErr)
		}
		if id, err = result.LastInsertId(); err != nil {
			return PageRecord{}, fmt.Errorf("creating a page: %w", err)
		}
	case err != nil:
		return PageRecord{}, fmt.Errorf("finding the page: %w", err)
	}
	next++
	if next > maxVersions {
		return PageRecord{}, ErrPageVersions
	}
	if _, err := tx.ExecContext(ctx, `UPDATE pages SET title = ?, kind = ?, version = ?, updated_at = ? WHERE id = ?`,
		version.Title, version.Kind, next, at, id); err != nil {
		return PageRecord{}, fmt.Errorf("updating a page: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO page_versions (page_id, version, title, kind, entry, agent, size, published_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, next, version.Title, version.Kind, version.Entry, version.Agent, version.Size, at); err != nil {
		return PageRecord{}, fmt.Errorf("storing a page version: %w", err)
	}
	for _, file := range version.Files {
		if _, err := tx.ExecContext(ctx, `INSERT INTO page_files (page_id, version, path, type, size, sha256) VALUES (?, ?, ?, ?, ?, ?)`,
			id, next, file.Path, file.Type, file.Size, file.SHA256); err != nil {
			return PageRecord{}, fmt.Errorf("storing a page file: %w", err)
		}
	}
	stored, err := scanPage(tx.QueryRowContext(ctx, pageSelect+` WHERE p.id = ?`, id))
	if err != nil {
		return PageRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return PageRecord{}, fmt.Errorf("publishing a page: %w", err)
	}
	return stored, nil
}

// ErrPageVersions refuses a version past the most a page may have.
var ErrPageVersions = errors.New("the page has as many versions as it may")

// GetPage returns one page, or ErrNotFound.
func (s *Store) GetPage(ctx context.Context, id int64) (PageRecord, error) {
	return scanPage(s.db.QueryRowContext(ctx, pageSelect+` WHERE p.id = ?`, id))
}

// ListPages returns the pages filter selects, the most recently published first.
func (s *Store) ListPages(ctx context.Context, filter PageFilter) ([]PageRecord, error) {
	var where []string
	var args []any
	if filter.JobID != 0 {
		where, args = append(where, `p.job_id = ?`), append(args, filter.JobID)
	}
	if filter.ProjectID != 0 {
		where, args = append(where, `p.project_id = ?`), append(args, filter.ProjectID)
	}
	query := pageSelect
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, ` AND `)
	}
	query += ` ORDER BY p.updated_at DESC, p.id DESC`
	if filter.Limit > 0 {
		query, args = query+` LIMIT ?`, append(args, filter.Limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing pages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	pages := []PageRecord{}
	for rows.Next() {
		page, err := scanPage(rows)
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	return pages, rows.Err()
}

// ListPageVersions returns a page's versions without their files, newest first.
func (s *Store) ListPageVersions(ctx context.Context, id int64) ([]PageVersionRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT page_id, version, title, kind, entry, agent, size, published_at
		FROM page_versions WHERE page_id = ? ORDER BY version DESC`, id)
	if err != nil {
		return nil, fmt.Errorf("listing page versions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	versions := []PageVersionRecord{}
	for rows.Next() {
		version, err := scanPageVersion(rows)
		if err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}

// GetPageVersion returns one version with its files, or ErrNotFound.
func (s *Store) GetPageVersion(ctx context.Context, id int64, version int) (PageVersionRecord, error) {
	record, err := scanPageVersion(s.db.QueryRowContext(ctx, `SELECT page_id, version, title, kind, entry, agent, size, published_at
		FROM page_versions WHERE page_id = ? AND version = ?`, id, version))
	if err != nil {
		return PageVersionRecord{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT path, type, size, sha256 FROM page_files WHERE page_id = ? AND version = ? ORDER BY path`, id, version)
	if err != nil {
		return PageVersionRecord{}, fmt.Errorf("listing page files: %w", err)
	}
	defer func() { _ = rows.Close() }()
	record.Files = []PageFileRecord{}
	for rows.Next() {
		var file PageFileRecord
		if err := rows.Scan(&file.Path, &file.Type, &file.Size, &file.SHA256); err != nil {
			return PageVersionRecord{}, err
		}
		record.Files = append(record.Files, file)
	}
	return record, rows.Err()
}

// SetPageViewed marks version viewed by the reader, or clears the mark when version is 0.
func (s *Store) SetPageViewed(ctx context.Context, id int64, version int, at time.Time) error {
	var err error
	if version == 0 {
		_, err = s.db.ExecContext(ctx, `DELETE FROM page_views WHERE page_id = ? AND reviewer = 'you'`, id)
	} else {
		_, err = s.db.ExecContext(ctx, `INSERT INTO page_views (page_id, reviewer, version, viewed_at) VALUES (?, 'you', ?, ?)
			ON CONFLICT (page_id, reviewer) DO UPDATE SET version = excluded.version, viewed_at = excluded.viewed_at`, id, version, at.Unix())
	}
	if err != nil {
		return fmt.Errorf("marking a page viewed: %w", err)
	}
	return nil
}

// DeletePage deletes a page with its versions, or returns ErrNotFound.
func (s *Store) DeletePage(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("deleting a page: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `DELETE FROM pages WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting a page: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	for _, statement := range pageChildren {
		if _, err := tx.ExecContext(ctx, statement+` = ?`, id); err != nil {
			return fmt.Errorf("deleting a page: %w", err)
		}
	}
	return tx.Commit()
}

// pageChildren delete what belongs to a page; each ends at the page_id to compare.
var pageChildren = []string{
	`DELETE FROM page_files WHERE page_id`, `DELETE FROM page_versions WHERE page_id`, `DELETE FROM page_views WHERE page_id`,
}

// deleteJobPages deletes a job's pages (retention, with the job's record).
func deleteJobPages(ctx context.Context, tx *sql.Tx, jobID int64) error {
	for _, statement := range pageChildren {
		if _, err := tx.ExecContext(ctx, statement+` IN (SELECT id FROM pages WHERE job_id = ?)`, jobID); err != nil {
			return fmt.Errorf("deleting the pages of j_%d: %w", jobID, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pages WHERE job_id = ?`, jobID); err != nil {
		return fmt.Errorf("deleting the pages of j_%d: %w", jobID, err)
	}
	return nil
}

// PageBytes is the total size of the page blobs, each counted once, for the quota.
func (s *Store) PageBytes(ctx context.Context) (int64, error) {
	var total sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT SUM(size) FROM (SELECT sha256, MAX(size) AS size FROM page_files GROUP BY sha256)`).Scan(&total); err != nil {
		return 0, fmt.Errorf("measuring pages: %w", err)
	}
	return total.Int64, nil
}

// PageBlobInUse reports whether any version holds the blob.
func (s *Store) PageBlobInUse(ctx context.Context, sha string) (bool, error) {
	count, err := s.count(ctx, `SELECT COUNT(*) FROM page_files WHERE sha256 = ?`, sha)
	return count > 0, err
}

// pageScanner is a *sql.Row or *sql.Rows.
type pageScanner interface{ Scan(dest ...any) error }

func scanPage(row pageScanner) (PageRecord, error) {
	var page PageRecord
	var created, updated int64
	err := row.Scan(&page.ID, &page.JobID, &page.ProjectID, &page.Name, &page.Title, &page.Kind, &page.Version, &created, &updated,
		&page.Agent, &page.ViewedVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return PageRecord{}, ErrNotFound
	}
	if err != nil {
		return PageRecord{}, fmt.Errorf("reading a page: %w", err)
	}
	page.CreatedAt, page.UpdatedAt = time.Unix(created, 0).UTC(), time.Unix(updated, 0).UTC()
	return page, nil
}

func scanPageVersion(row pageScanner) (PageVersionRecord, error) {
	var version PageVersionRecord
	var at int64
	err := row.Scan(&version.PageID, &version.Version, &version.Title, &version.Kind, &version.Entry, &version.Agent, &version.Size, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return PageVersionRecord{}, ErrNotFound
	}
	if err != nil {
		return PageVersionRecord{}, fmt.Errorf("reading a page version: %w", err)
	}
	version.PublishedAt = time.Unix(at, 0).UTC()
	return version, nil
}
