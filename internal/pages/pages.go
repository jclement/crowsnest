// Package pages is what agents publish for the human to read (DESIGN.md 24): a report, a
// comparison, a mock-up or a patch, with the files it refers to, kept under the data directory so
// it outlives the worktree it was written in.
//
// A page belongs to a job, to a project (its lead's) or to the instance (the orchestrator's), and
// has a name within its owner. Publishing the same name again adds a version; versions are never
// changed, and older ones stay readable. Who may publish for whom is decided by the caller (the
// agent socket), never here.
//
// Storage: each file's bytes once, under <data>/pages/<sha256> (0600, in a 0700 directory), named
// by rows in the database. Nothing is ever served under a name an agent chose: the HTTP layer
// looks a path up in the version's rows.
package pages

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jclement/crowsnest/internal/attach"
	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/store"
)

// Kinds of page, decided by the entry file's extension.
const (
	KindMarkdown = "markdown"
	KindHTML     = "html"
	KindDiff     = "diff"
)

// The limits (DESIGN.md 24.1). The entry is rendered in the browser in one piece, so it is held
// to far less than a picture may be.
const (
	MaxEntryBytes   = 2 << 20
	MaxFileBytes    = 10 << 20
	MaxVersionBytes = 25 << 20
	MaxFiles        = 200
	MaxVersions     = 100
	// DefaultQuota is the most every page together may use.
	DefaultQuota = 2 << 30

	maxTitleRunes = 120
	maxNameRunes  = 120
)

// sweepInterval is how often blobs no version names are removed, and blobGrace how old one must
// be: a publish writes its blobs before its rows.
const (
	sweepInterval = time.Hour
	blobGrace     = time.Hour
)

// Errors a caller maps to a response. A RefusedError's text is for the agent.
var (
	ErrNotFound = errors.New("no such page")
)

// RefusedError is a publish that breaks a rule, said so the agent can fix it.
type RefusedError struct{ Message string }

func (e *RefusedError) Error() string { return e.Message }

func refuse(format string, args ...any) error {
	return &RefusedError{Message: fmt.Sprintf(format, args...)}
}

// Owner is who a page belongs to: a job (with its project), a project, or neither (the instance).
type Owner struct {
	JobID     int64
	ProjectID int64
}

// Publisher is an agent publishing: what its pages belong to, its name, and the directories it
// may publish files from.
type Publisher struct {
	Owner Owner
	Agent string
	Roots []string
}

// Input is one publish, as the CLI and the MCP tool send it.
type Input struct {
	// Path is the page (a .md, .html, .diff or .patch file), or a folder holding index.md or
	// index.html, whose files all go with it. Absolute: the client resolves it.
	Path  string `json:"path"`
	Title string `json:"title,omitempty"`
	// Name identifies the page within its owner; "" takes the file's name.
	Name string `json:"name,omitempty"`
	// PageID publishes a new version of that page whatever its name.
	PageID string `json:"page_id,omitempty"`
	// Include names more files beside the page that it loads but does not refer to by a path
	// crowsnest can read (data a script fetches): relative to the page's folder.
	Include []string `json:"include,omitempty"`
	JobID   string   `json:"job_id,omitempty"`
}

// Page is a page as the APIs show it.
type Page struct {
	ID        string    `json:"id"`     // pg_<n>
	JobID     string    `json:"job_id"` // "" when it is not a job's
	ProjectID int64     `json:"project_id"`
	Name      string    `json:"name"`
	Title     string    `json:"title"`
	Kind      string    `json:"kind"`
	Version   int       `json:"version"`
	Agent     string    `json:"agent"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// ViewedVersion is the version last marked viewed, 0 for none; Viewed says it is the newest.
	ViewedVersion int  `json:"viewed_version"`
	Viewed        bool `json:"viewed"`
}

// Version is one publish of a page.
type Version struct {
	Version     int       `json:"version"`
	Title       string    `json:"title"`
	Kind        string    `json:"kind"`
	Entry       string    `json:"entry"`
	Agent       string    `json:"agent"`
	Size        int64     `json:"size"`
	PublishedAt time.Time `json:"published_at"`
	Files       []File    `json:"files,omitempty"`
}

// File is one of a version's files, by the path the page refers to it with.
type File struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size"`
	sha  string
}

// Detail is a page with its versions, newest first (without their files).
type Detail struct {
	Page
	Versions []Version `json:"versions"`
}

// Published is a publish's result: the page, and the references that were left out and why.
type Published struct {
	Page    Page     `json:"page"`
	Files   int      `json:"files"`
	Skipped []string `json:"skipped"`
}

// Event is the data of a `page` hub event: published, viewed or deleted.
type Event struct {
	ID        string `json:"id"`
	JobID     string `json:"job_id,omitempty"`
	ProjectID int64  `json:"project_id,omitempty"`
	Title     string `json:"title"`
	Version   int    `json:"version"`
	Change    string `json:"change"`
}

// Options configure a Service. Store and Dir are required.
type Options struct {
	Store  *store.Store
	Dir    string // <data-dir>/pages
	Hub    *hub.Hub
	Logger *slog.Logger
	Quota  int64
	Now    func() time.Time
	// OnPublished, when set, is told of every publish (the job's timeline, the push notice).
	OnPublished func(ctx context.Context, page Page)
}

// Service stores and hands out pages. Safe for concurrent use.
type Service struct {
	opts Options
	// mu covers the quota check, the blobs' writing and the rows' insertion against the sweep.
	mu sync.Mutex
}

// New returns a Service, creating its directory.
func New(opts Options) (*Service, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Quota <= 0 {
		opts.Quota = DefaultQuota
	}
	if err := os.MkdirAll(opts.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("making the pages directory: %w", err)
	}
	if err := os.Chmod(opts.Dir, 0o700); err != nil { //nolint:gosec // a directory needs its x bit
		return nil, fmt.Errorf("making the pages directory private: %w", err)
	}
	return &Service{opts: opts}, nil
}

// ---- Publishing --------------------------------------------------------------------------

// kinds maps the entry's extension to its kind.
var kinds = map[string]string{
	".md": KindMarkdown, ".markdown": KindMarkdown, ".html": KindHTML, ".htm": KindHTML, ".diff": KindDiff, ".patch": KindDiff,
}

// entryNames are what a published folder's page may be called, in order.
var entryNames = []string{"index.md", "index.html", "README.md"}

// loaded is one file read for a publish.
type loaded struct {
	path string
	data []byte
}

// Publish reads the page and its files from the publisher's directories and stores them as a new
// version. Every file goes through attach's os.Root confinement, so a link out of the directories
// is refused however it is named.
func (s *Service) Publish(ctx context.Context, input Input, by Publisher) (Published, error) {
	collected, err := collect(input, by.Roots)
	if err != nil {
		return Published{}, err
	}
	entry := collected.files[0]
	kind := kinds[strings.ToLower(path.Ext(entry.path))]
	name := clean(input.Name, maxNameRunes)
	if name == "" {
		name = clean(collected.name, maxNameRunes)
	}
	title := clean(input.Title, maxTitleRunes)
	if title == "" {
		title = clean(titleOf(kind, entry.data), maxTitleRunes)
	}
	if title == "" {
		title = name
	}
	record := store.PageRecord{JobID: by.Owner.JobID, ProjectID: by.Owner.ProjectID, Name: name}
	if input.PageID != "" {
		if record.ID, err = ParseID(input.PageID); err != nil {
			return Published{}, refuse("%q is not a page id; they look like pg_12.", input.PageID)
		}
	}
	version := store.PageVersionRecord{Title: title, Kind: kind, Entry: entry.path, Agent: by.Agent, PublishedAt: s.opts.Now()}
	stored, err := s.commit(ctx, record, version, collected.files)
	if err != nil {
		return Published{}, err
	}
	page := view(stored)
	s.announce(page, "published")
	if s.opts.OnPublished != nil {
		s.opts.OnPublished(ctx, page)
	}
	s.opts.Logger.Info("page published", "page", page.ID, "version", page.Version, "job", page.JobID, "files", len(collected.files))
	return Published{Page: page, Files: len(collected.files), Skipped: collected.skipped}, nil
}

// commit writes the blobs that are not there yet and inserts the rows, under the quota.
func (s *Service) commit(ctx context.Context, record store.PageRecord, version store.PageVersionRecord, files []loaded) (store.PageRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	used, err := s.opts.Store.PageBytes(ctx)
	if err != nil {
		return store.PageRecord{}, err
	}
	fresh := int64(0)
	counted := map[string]bool{}
	for _, file := range files {
		sum := sha256.Sum256(file.data)
		sha := hex.EncodeToString(sum[:])
		version.Files = append(version.Files, store.PageFileRecord{Path: file.path, Type: typeOf(file.path), Size: int64(len(file.data)), SHA256: sha})
		version.Size += int64(len(file.data))
		known, err := s.opts.Store.PageBlobInUse(ctx, sha)
		if err != nil {
			return store.PageRecord{}, err
		}
		if !known && !counted[sha] {
			fresh, counted[sha] = fresh+int64(len(file.data)), true
		}
	}
	if used+fresh > s.opts.Quota {
		return store.PageRecord{}, refuse("Pages already use %s of the %s they may; ask the human to delete some.",
			attach.FormatSize(used), attach.FormatSize(s.opts.Quota))
	}
	for i, file := range files {
		if err := s.writeBlob(version.Files[i].SHA256, file.data); err != nil {
			return store.PageRecord{}, err
		}
	}
	stored, err := s.opts.Store.PublishPage(ctx, record, version, MaxVersions)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return store.PageRecord{}, refuse("%s is not one of your pages; leave page_id empty to publish by name.", FormatID(record.ID))
	case errors.Is(err, store.ErrPageVersions):
		return store.PageRecord{}, refuse("This page already has %d versions, the most one may have. Publish it under another name.", MaxVersions)
	}
	return stored, err
}

// writeBlob stores data as its hash, unless a whole copy is there already.
func (s *Service) writeBlob(sha string, data []byte) error {
	target := filepath.Join(s.opts.Dir, sha)
	if info, err := os.Lstat(target); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(data)) {
		now := s.opts.Now()
		_ = os.Chtimes(target, now, now) // young again, so a sweep running behind leaves it be
		return nil
	}
	temp, err := os.CreateTemp(s.opts.Dir, ".page-*")
	if err != nil {
		return fmt.Errorf("creating a page file: %w", err)
	}
	defer func() { _ = os.Remove(temp.Name()) }() // a no-op once renamed
	_, err = temp.Write(data)
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temp.Name(), target)
	}
	if err != nil {
		return fmt.Errorf("storing a page file: %w", err)
	}
	return nil
}

var (
	mdHeading = regexp.MustCompile(`(?m)^#[ \t]+(.+?)[ \t#]*$`)
	// inlineMarks are Markdown's emphasis and code marks, which a title shows as themselves.
	inlineMarks = strings.NewReplacer("*", "", "`", "")
	htmlTitle   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

// titleOf is the title a page gives itself: its first level-one heading, or its <title>.
func titleOf(kind string, data []byte) string {
	var match [][]byte
	switch kind {
	case KindMarkdown:
		match = mdHeading.FindSubmatch(data)
	case KindHTML:
		match = htmlTitle.FindSubmatch(data)
	}
	if match == nil {
		return ""
	}
	if kind == KindHTML {
		return html.UnescapeString(string(match[1]))
	}
	return inlineMarks.Replace(string(match[1]))
}

// clean makes a title or name one line of printable text, at most limit runes.
func clean(text string, limit int) string {
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "")
	}
	text = strings.Join(strings.Fields(text), " ")
	text = strings.Map(func(r rune) rune {
		if !strconv.IsPrint(r) { // control, bidirectional and invisible characters
			return -1
		}
		return r
	}, text)
	if runes := []rune(text); len(runes) > limit {
		text = strings.TrimSpace(string(runes[:limit]))
	}
	return text
}

// ---- Reading -----------------------------------------------------------------------------

// ListFilter narrows List.
type ListFilter struct {
	JobID     int64
	ProjectID int64
	Limit     int
}

// List returns the pages filter selects, the most recently published first.
func (s *Service) List(ctx context.Context, filter ListFilter) ([]Page, error) {
	records, err := s.opts.Store.ListPages(ctx, store.PageFilter(filter))
	if err != nil {
		return nil, err
	}
	out := make([]Page, 0, len(records))
	for _, record := range records {
		out = append(out, view(record))
	}
	return out, nil
}

// Get returns a page with its versions.
func (s *Service) Get(ctx context.Context, id string) (Detail, error) {
	record, err := s.page(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	versions, err := s.opts.Store.ListPageVersions(ctx, record.ID)
	if err != nil {
		return Detail{}, err
	}
	detail := Detail{Page: view(record), Versions: make([]Version, 0, len(versions))}
	for _, version := range versions {
		detail.Versions = append(detail.Versions, versionView(version))
	}
	return detail, nil
}

// Version returns one version with its files; version 0 is the newest.
func (s *Service) Version(ctx context.Context, id string, version int) (Version, error) {
	record, err := s.page(ctx, id)
	if err != nil {
		return Version{}, err
	}
	if version == 0 {
		version = record.Version
	}
	found, err := s.opts.Store.GetPageVersion(ctx, record.ID, version)
	if errors.Is(err, store.ErrNotFound) {
		return Version{}, ErrNotFound
	}
	if err != nil {
		return Version{}, err
	}
	return versionView(found), nil
}

// Open returns one of a version's files, found by its exact path in the version, and its bytes.
// The caller closes the file.
func (s *Service) Open(ctx context.Context, id string, version int, name string) (File, *os.File, error) {
	found, err := s.Version(ctx, id, version)
	if err != nil {
		return File{}, nil, err
	}
	for _, file := range found.Files {
		if file.Path != name {
			continue
		}
		opened, err := os.Open(filepath.Join(s.opts.Dir, file.sha)) //nolint:gosec // a hash from the database
		if errors.Is(err, fs.ErrNotExist) {
			return File{}, nil, ErrNotFound
		}
		return file, opened, err
	}
	return File{}, nil, ErrNotFound
}

// Text returns a version and its entry's text (the reader renders it).
func (s *Service) Text(ctx context.Context, id string, version int) (Version, string, error) {
	found, err := s.Version(ctx, id, version)
	if err != nil {
		return Version{}, "", err
	}
	_, file, err := s.Open(ctx, id, found.Version, found.Entry)
	if err != nil {
		return Version{}, "", err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, MaxEntryBytes))
	if err != nil {
		return Version{}, "", fmt.Errorf("reading a page: %w", err)
	}
	return found, strings.ToValidUTF8(string(data), "�"), nil
}

// ---- The human's changes -----------------------------------------------------------------

// SetViewed marks version viewed, or clears the mark when version is 0. A version the page does
// not have is ErrNotFound.
func (s *Service) SetViewed(ctx context.Context, id string, version int) (Page, error) {
	record, err := s.page(ctx, id)
	if err != nil {
		return Page{}, err
	}
	if version < 0 || version > record.Version {
		return Page{}, ErrNotFound
	}
	if err := s.opts.Store.SetPageViewed(ctx, record.ID, version, s.opts.Now()); err != nil {
		return Page{}, err
	}
	record.ViewedVersion = version
	page := view(record)
	s.announce(page, "viewed")
	return page, nil
}

// Delete deletes a page with every version. Its blobs go at the next sweep.
func (s *Service) Delete(ctx context.Context, id string) error {
	record, err := s.page(ctx, id)
	if err != nil {
		return err
	}
	if err := s.opts.Store.DeletePage(ctx, record.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	s.announce(view(record), "deleted")
	return nil
}

// ---- Upkeep ------------------------------------------------------------------------------

// blobFile is a blob's name, or a temporary file an interrupted publish left; anything else in
// the directory is not ours to remove.
var blobFile = regexp.MustCompile(`^([0-9a-f]{64}|\.page-[0-9]+)$`)

// Run sweeps at start and every sweepInterval until ctx ends.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()
	for {
		if removed, err := s.Sweep(ctx); err != nil {
			s.opts.Logger.Warn("sweeping pages", "err", err)
		} else if removed > 0 {
			s.opts.Logger.Info("swept pages", "blobs", removed)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Sweep removes the blobs no version names (their page was deleted, or retention deleted their
// job) and returns how many went.
func (s *Service) Sweep(ctx context.Context) (int, error) {
	entries, err := os.ReadDir(s.opts.Dir)
	if err != nil {
		return 0, fmt.Errorf("listing pages: %w", err)
	}
	removed := 0
	for _, entry := range entries {
		if ctx.Err() != nil {
			return removed, ctx.Err()
		}
		if !blobFile.MatchString(entry.Name()) {
			continue
		}
		gone, err := s.sweepOne(ctx, entry.Name())
		if err != nil {
			return removed, err
		}
		if gone {
			removed++
		}
	}
	return removed, nil
}

func (s *Service) sweepOne(ctx context.Context, name string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	target := filepath.Join(s.opts.Dir, name)
	info, err := os.Lstat(target)
	if err != nil || s.opts.Now().Sub(info.ModTime()) < blobGrace {
		return false, nil //nolint:nilerr // gone already, or too young
	}
	if used, err := s.opts.Store.PageBlobInUse(ctx, name); err != nil || used {
		return false, err
	}
	return os.Remove(target) == nil, nil
}

// ---- Ids and views -----------------------------------------------------------------------

// FormatID is a page's id as people and agents see it.
func FormatID(id int64) string { return "pg_" + strconv.FormatInt(id, 10) }

// ParseID reads a page id (pg_<n>).
func ParseID(id string) (int64, error) {
	number, found := strings.CutPrefix(strings.TrimSpace(id), "pg_")
	value, err := strconv.ParseInt(number, 10, 64)
	if !found || err != nil || value <= 0 {
		return 0, ErrNotFound
	}
	return value, nil
}

func (s *Service) page(ctx context.Context, id string) (store.PageRecord, error) {
	number, err := ParseID(id)
	if err != nil {
		return store.PageRecord{}, err
	}
	record, err := s.opts.Store.GetPage(ctx, number)
	if errors.Is(err, store.ErrNotFound) {
		return store.PageRecord{}, ErrNotFound
	}
	return record, err
}

func view(record store.PageRecord) Page {
	page := Page{
		ID: FormatID(record.ID), ProjectID: record.ProjectID, Name: record.Name, Title: record.Title, Kind: record.Kind,
		Version: record.Version, Agent: record.Agent, CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
		ViewedVersion: record.ViewedVersion, Viewed: record.ViewedVersion == record.Version,
	}
	if record.JobID != 0 {
		page.JobID = "j_" + strconv.FormatInt(record.JobID, 10)
	}
	return page
}

func versionView(record store.PageVersionRecord) Version {
	version := Version{
		Version: record.Version, Title: record.Title, Kind: record.Kind, Entry: record.Entry, Agent: record.Agent,
		Size: record.Size, PublishedAt: record.PublishedAt,
	}
	for _, file := range record.Files {
		version.Files = append(version.Files, File{Path: file.Path, Type: file.Type, Size: file.Size, sha: file.SHA256})
	}
	return version
}

func (s *Service) announce(page Page, change string) {
	if s.opts.Hub == nil {
		return
	}
	s.opts.Hub.Publish(hub.Event{Type: "page", Data: Event{
		ID: page.ID, JobID: page.JobID, ProjectID: page.ProjectID, Title: page.Title, Version: page.Version, Change: change,
	}})
}
