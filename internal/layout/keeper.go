// The keeper applies the rules to the live session. It keeps a record of the workspaces crowsnest
// made (kv "layout.spaces"), opens the project's workspace when a lead or a job needs it, and on
// start and every Interval gives each recorded workspace its name and, once, its place.
//
// What proves a workspace is crowsnest's: the record, written when it is made, while the
// workspace still has the name crowsnest gave it; or, for one made before there was a record (or
// renamed since), what is in it (adopt and proven). Nothing is ever taken by its name alone.

package layout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/store"
)

// KVPrefix starts every kv key this package writes. A restore drops them: they name workspaces of
// the session the backup was made in.
const KVPrefix = "layout."

const kvSpaces = KVPrefix + "spaces"

const (
	// DefaultInterval is how often names are brought up to date (a project or job renamed).
	DefaultInterval = 15 * time.Second
	// firstRetry is how soon the first pass is tried again while herdr does not answer.
	firstRetry = 2 * time.Second
	// callTimeout bounds one pass over the session.
	callTimeout = 10 * time.Second
)

// Store is what the keeper reads and writes (store.Store).
type Store interface {
	GetKV(ctx context.Context, key string) (string, error)
	SetKV(ctx context.Context, key, value string) error
	GetJob(ctx context.Context, id int64) (store.JobRecord, error)
	ListProjects(ctx context.Context, includeArchived bool) ([]store.ProjectRecord, error)
}

// Options configure a Keeper. Herdr and Store are required.
type Options struct {
	TerminalEnv map[string]string // for new shells when attaching to a pre-existing server
	Herdr       herdr.Client
	Store       Store
	// OrchestratorDir is where the orchestrator runs (--dir), which tells crowsnest's
	// "orchestrator" workspace from one the human made with that name. Empty: it is not moved.
	OrchestratorDir string
	// HomeDir is where a terminal opened in Home starts (the user's home directory: Home is the
	// Space "on ~", DESIGN.md 12.12). Empty: OrchestratorDir.
	HomeDir  string
	Logger   *slog.Logger
	Interval time.Duration // DefaultInterval when zero
}

// Keeper keeps the session's shape. Make one per session: its lock is what stops a lead and a job
// starting together from each opening their project's workspace.
type Keeper struct {
	opts Options
	mu   sync.Mutex
	// open is the last reading's spaces that are crowsnest's and open (OpenSpaces).
	open atomic.Pointer[[]Space]
}

// New returns a keeper; Run starts its passes.
func New(opts Options) *Keeper {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Interval == 0 {
		opts.Interval = DefaultInterval
	}
	return &Keeper{opts: opts}
}

// Run arranges the session now (as soon as herdr answers) and every Interval until ctx ends.
func (k *Keeper) Run(ctx context.Context) {
	wait := firstRetry
	for {
		if err := k.Arrange(ctx); err != nil {
			k.opts.Logger.Debug("arranging the herdr session", "err", err)
		} else {
			wait = k.opts.Interval
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Arrange brings the session into shape: names, tab names, and the place of each workspace that
// has not been placed yet. Run twice, the second changes nothing.
func (k *Keeper) Arrange(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.arrangeLocked(ctx)
}

func (k *Keeper) arrangeLocked(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	s, err := k.read(ctx)
	if err != nil {
		return err
	}
	// Whatever was done is recorded, also when a later step failed: the next pass goes on.
	return errors.Join(k.rename(ctx, s), k.renameTabs(ctx, s), k.place(ctx, s), k.save(ctx, s))
}

// ---- Opening -------------------------------------------------------------------------------

// TabRequest asks for a pane in the workspace it belongs in.
type TabRequest struct {
	ProjectID int64  // 0: none
	JobID     int64  // 0: a project's lead, which always runs in its project's workspace
	Title     string // the job's title, for a workspace of its own
	Dir       string
	Label     string // the tab's name
	Env       map[string]string
}

// OpenTab opens a tab where the request belongs and returns its pane. In order: the workspace
// open on the worktree Dir is (a reviewer or a fix job beside the builder); the project's
// workspace, opened when there is none, for a lead and for a job in the project's directory; a
// workspace with a pane already in Dir; else a new workspace named for the job.
func (k *Keeper) OpenTab(ctx context.Context, req TabRequest) (herdr.Pane, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s, err := k.read(ctx)
	if err != nil {
		return herdr.Pane{}, fmt.Errorf("reading the herdr session: %w", err)
	}
	project, inProject := s.projects[req.ProjectID]
	if req.JobID != 0 {
		if id := s.worktreeAt(req.Dir); id != "" {
			return k.tabIn(ctx, id, req)
		}
		inProject = inProject && (inside(project.RootDir, req.Dir) || inside(project.Dir, req.Dir))
	}
	if inProject {
		if id := s.home(project.ID); id != "" {
			return k.tabIn(ctx, id, req)
		}
		return k.openSpace(ctx, s, homeSpace(project), project.Dir, req)
	}
	if req.JobID == 0 {
		return herdr.Pane{}, fmt.Errorf("no project %d to open its workspace for", req.ProjectID)
	}
	for _, pane := range s.snapshot.Panes {
		if filepath.Clean(pane.Cwd) == req.Dir {
			return k.tabIn(ctx, pane.WorkspaceID, req)
		}
	}
	label := WorkLabel(project.Name, req.Title, formatJob(req.JobID))
	return k.openSpace(ctx, s, Space{Kind: KindJob, ProjectID: req.ProjectID, JobID: req.JobID, Label: label}, req.Dir, req)
}

// LeadPane opens a pane for a project's lead (orch.Options.OpenPane).
func (k *Keeper) LeadPane(projectID int64) func(ctx context.Context, dir string, env map[string]string) (string, error) {
	return func(ctx context.Context, dir string, env map[string]string) (string, error) {
		pane, err := k.OpenTab(ctx, TabRequest{ProjectID: projectID, Dir: dir, Label: TabLead, Env: env})
		return pane.ID, err
	}
}

// HomePane opens a pane for the orchestrator (orch.Options.OpenPane): a tab "orchestrator" in Home,
// the Space crowsnest records as the orchestrator's, or Home itself, opened in dir with the
// orchestrator as its first pane, when there is none. Home is found by the record and by the
// orchestrator's own pane (adopt), never by its name.
func (k *Keeper) HomePane() func(ctx context.Context, dir string, env map[string]string) (string, error) {
	return func(ctx context.Context, dir string, env map[string]string) (string, error) {
		k.mu.Lock()
		defer k.mu.Unlock()
		s, err := k.read(ctx)
		if err != nil {
			return "", fmt.Errorf("reading the herdr session: %w", err)
		}
		if id := s.homeOfOrchestrator(); id != "" {
			pane, err := k.tabIn(ctx, id, TabRequest{Dir: dir, Label: TabOrchestrator, Env: env})
			return pane.ID, err
		}
		_, pane, err := k.create(ctx, s, Space{Kind: KindOrchestrator, Label: HomeLabel}, dir, env, TabOrchestrator)
		if err != nil {
			return "", err
		}
		k.settle(ctx)
		return pane.ID, nil
	}
}

func (k *Keeper) tabIn(ctx context.Context, workspaceID string, req TabRequest) (herdr.Pane, error) {
	tab, err := k.opts.Herdr.TabCreate(ctx, herdr.TabCreateParams{WorkspaceID: workspaceID, Label: req.Label, Cwd: req.Dir, Env: req.Env})
	if err != nil {
		return herdr.Pane{}, fmt.Errorf("opening a tab: %w", err)
	}
	return tab.RootPane, nil
}

// openSpace opens a new workspace in dir and the pane asked for in it: its first when that is in
// dir too; otherwise the first tab is a terminal there and the request gets a tab of its own.
func (k *Keeper) openSpace(ctx context.Context, s *session, space Space, dir string, req TabRequest) (herdr.Pane, error) {
	first := sameDir(dir, req.Dir)
	env, label := req.Env, req.Label
	if !first {
		env, label = nil, TabTerminal
	}
	id, pane, err := k.create(ctx, s, space, dir, env, label)
	if err != nil {
		return herdr.Pane{}, err
	}
	if !first {
		if pane, err = k.tabIn(ctx, id, req); err != nil {
			return herdr.Pane{}, err
		}
	}
	k.settle(ctx)
	return pane, nil
}

// create opens a workspace and records it before anything else can fail. herdr gives its env to
// its first pane only (verified on 0.9.5), so no agent's token reaches another's tab.
func (k *Keeper) create(ctx context.Context, s *session, space Space, dir string, env map[string]string, tab string) (string, herdr.Pane, error) {
	created, err := k.opts.Herdr.WorkspaceCreate(ctx, herdr.WorkspaceCreateParams{Label: space.Label, Cwd: dir, Env: env})
	if err != nil {
		return "", herdr.Pane{}, fmt.Errorf("opening a workspace for %s: %w", dir, err)
	}
	space.ID = created.Workspace.ID
	s.spaces = append(s.spaces, space)
	k.record(ctx, s)
	k.nameTab(ctx, created.Tab.ID, tab)
	return space.ID, created.RootPane, nil
}

// record saves the record after something was opened. A failure is logged: the pane is open.
func (k *Keeper) record(ctx context.Context, s *session) {
	if err := k.save(ctx, s); err != nil {
		k.opts.Logger.Warn("recording a workspace crowsnest opened", "err", err)
	}
}

func homeSpace(project store.ProjectRecord) Space {
	return Space{Kind: KindProject, ProjectID: project.ID, Label: ProjectLabel(project.Name, project.Slug)}
}

// OpenWorktree makes a job's worktree (params, without its label) and opens its workspace, named
// for the work, after its project's. The project's workspace is opened first when there is none:
// herdr's worktree.create otherwise opens one of its own on the repository (verified on 0.9.5),
// and the project would have two.
func (k *Keeper) OpenWorktree(ctx context.Context, params herdr.WorktreeCreateParams, projectID, jobID int64, title string) (herdr.WorktreeCreated, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s, err := k.read(ctx)
	if err != nil {
		return herdr.WorktreeCreated{}, fmt.Errorf("reading the herdr session: %w", err)
	}
	project, ok := s.projects[projectID]
	if ok && s.home(projectID) == "" {
		if _, _, err := k.create(ctx, s, homeSpace(project), project.Dir, nil, TabTerminal); err != nil {
			return herdr.WorktreeCreated{}, err
		}
	}
	params.Label = WorkLabel(project.Name, title, formatJob(jobID))
	created, err := k.opts.Herdr.WorktreeCreate(ctx, params)
	if err != nil {
		return created, err
	}
	s.spaces = append(s.spaces, Space{ID: created.Workspace.ID, Kind: KindJob, ProjectID: projectID, JobID: jobID, Label: params.Label})
	k.record(ctx, s)
	k.markCreated(ctx, created, params.Branch, jobID)
	k.nameTab(ctx, created.Tab.ID, TabTerminal)
	k.settle(ctx)
	return created, nil
}

// markCreated writes the job's creation mark from what herdr reported for the checkout it made.
// A failure is logged: the job runs, but nothing will remove its worktree for it later.
func (k *Keeper) markCreated(ctx context.Context, created herdr.WorktreeCreated, asked string, jobID int64) {
	mark := Mark{Path: created.Worktree.Path, Branch: created.Worktree.Branch, At: time.Now().UTC()}
	if mark.Path == "" && created.Workspace.Worktree != nil {
		mark.Path = created.Workspace.Worktree.CheckoutPath
	}
	if mark.Branch == "" {
		mark.Branch = asked // herdr made the branch it was asked for
	}
	if err := WriteMark(ctx, k.opts.Store, jobID, mark); err != nil {
		k.opts.Logger.Warn("recording the worktree crowsnest made; it will not be removed automatically", "job", jobID, "err", err)
	}
}

// ReopenJobSpace opens a Space again on a job's worktree whose Space was closed, by the branch its
// creation mark names: herdr finds the checkout in git's own list of worktrees, never from the
// job's record, and groups it under its project's Space (opened first when there is none; repo,
// the job's repository, names it for a job with no project). The
// caller checks that the checkout herdr returns is the marked one before using it.
func (k *Keeper) ReopenJobSpace(ctx context.Context, projectID, jobID int64, title, repo, branch string) (herdr.WorktreeOpened, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s, err := k.read(ctx)
	if err != nil {
		return herdr.WorktreeOpened{}, fmt.Errorf("reading the herdr session: %w", err)
	}
	project, ok := s.projects[projectID]
	home := s.home(projectID)
	if ok && home == "" {
		if home, _, err = k.create(ctx, s, homeSpace(project), project.Dir, nil, TabTerminal); err != nil {
			return herdr.WorktreeOpened{}, err
		}
	}
	label := WorkLabel(project.Name, title, formatJob(jobID))
	opened, err := k.opts.Herdr.WorktreeOpen(ctx, herdr.WorktreeOpenParams{WorkspaceID: home, Cwd: repo, Branch: branch, Label: label})
	if err != nil {
		return opened, fmt.Errorf("reopening the worktree of branch %s: %w", branch, err)
	}
	if !slices.ContainsFunc(s.spaces, func(space Space) bool { return space.ID == opened.Workspace.ID }) {
		s.spaces = append(s.spaces, Space{ID: opened.Workspace.ID, Kind: KindJob, ProjectID: projectID, JobID: jobID, Label: label})
		k.record(ctx, s)
	}
	k.settle(ctx)
	return opened, nil
}

// Claim records a workspace as crowsnest's. Only for one the caller knows crowsnest made.
func (k *Keeper) Claim(ctx context.Context, space Space) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := &session{spaces: k.recorded(ctx)}
	s.spaces = append(slices.DeleteFunc(s.spaces, func(other Space) bool { return other.ID == space.ID }), space)
	k.record(ctx, s)
}

func (k *Keeper) nameTab(ctx context.Context, tabID, label string) {
	if err := k.opts.Herdr.TabRename(ctx, tabID, label); err != nil {
		k.opts.Logger.Debug("naming a tab", "tab", tabID, "err", err)
	}
}

// settle arranges right after something was opened. A failure is left to the next pass: the pane
// is open, and its place in the list is not worth failing a launch over.
func (k *Keeper) settle(ctx context.Context) {
	if err := k.arrangeLocked(ctx); err != nil {
		k.opts.Logger.Debug("arranging the herdr session", "err", err)
	}
}

// ---- Reading the session -------------------------------------------------------------------

// session is one reading of herdr, the store and the record.
type session struct {
	snapshot herdr.Snapshot
	projects map[int64]store.ProjectRecord
	jobs     map[int64]store.JobRecord // the jobs something in the session names
	paneOf   map[string]herdr.Pane
	spaces   []Space           // crowsnest's workspaces that are open
	adopted  map[string]bool   // those recorded by this reading
	labels   map[string]string // what each space should be called, by id
	saved    string            // the record as it is stored
}

func (k *Keeper) recorded(ctx context.Context) []Space {
	raw, err := k.opts.Store.GetKV(ctx, kvSpaces)
	if err != nil {
		return nil
	}
	var spaces []Space
	if err := json.Unmarshal([]byte(raw), &spaces); err != nil {
		k.opts.Logger.Warn("the record of crowsnest's workspaces cannot be read; starting it again", "err", err)
		return nil
	}
	return spaces
}

func (k *Keeper) save(ctx context.Context, s *session) error {
	raw, err := json.Marshal(s.spaces)
	if err != nil || string(raw) == s.saved {
		return err
	}
	if err := k.opts.Store.SetKV(ctx, kvSpaces, string(raw)); err != nil {
		return err
	}
	s.saved = string(raw)
	return nil
}

func (k *Keeper) read(ctx context.Context) (*session, error) {
	snapshot, err := k.opts.Herdr.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	projects, err := k.opts.Store.ListProjects(ctx, true)
	if err != nil {
		return nil, err
	}
	s := &session{
		snapshot: snapshot, projects: map[int64]store.ProjectRecord{}, jobs: map[int64]store.JobRecord{},
		paneOf: map[string]herdr.Pane{}, adopted: map[string]bool{},
	}
	for _, project := range projects {
		s.projects[project.ID] = project
	}
	for _, pane := range snapshot.Panes {
		s.paneOf[pane.ID] = pane
	}
	recorded := k.recorded(ctx)
	if raw, err := json.Marshal(recorded); err == nil {
		s.saved = string(raw)
	}
	if err := k.readJobs(ctx, s, recorded); err != nil {
		return nil, err
	}
	for _, space := range recorded {
		ws, open := s.workspace(space.ID)
		if !open || (ws.Label != space.Label && !k.proven(ctx, s, space, ws)) {
			continue // closed, or the human's now: renamed, with nothing of crowsnest's in it
		}
		if job, ok := s.jobs[space.JobID]; ok && space.Kind == KindJob && job.ProjectID != space.ProjectID {
			space.ProjectID, space.Placed = job.ProjectID, false
		}
		s.spaces = append(s.spaces, space)
	}
	k.adopt(ctx, s)
	s.labels = s.wanted()
	for i, space := range s.spaces {
		// A rename whose record was lost (crowsnest stopped in between) is still crowsnest's.
		if ws, _ := s.workspace(space.ID); ws.Label == s.labels[space.ID] {
			s.spaces[i].Label = ws.Label
		}
	}
	open := slices.Clone(s.spaces)
	k.open.Store(&open)
	return s, nil
}

// OpenSpaces is what the last reading of the session found: the workspaces that are crowsnest's
// and open, each with what it is for (DESIGN.md 5.2). The Space tree (fleet) reads it; it is as
// fresh as the last pass (every Interval, and right after anything is opened). Nil before the
// first pass.
func (k *Keeper) OpenSpaces() []Space {
	if open := k.open.Load(); open != nil {
		return slices.Clone(*open)
	}
	return nil
}

var jobName = regexp.MustCompile(`^job-([0-9]{1,18})$`)

// readJobs reads the jobs the session names: by an agent, by an old label, or in the record.
func (k *Keeper) readJobs(ctx context.Context, s *session, recorded []Space) error {
	ids := map[int64]bool{}
	named := func(name string) {
		if match := jobName.FindStringSubmatch(name); match != nil {
			if id, err := strconv.ParseInt(match[1], 10, 64); err == nil {
				ids[id] = true
			}
		}
	}
	for _, agent := range s.snapshot.Agents {
		named(agent.Name)
	}
	for _, ws := range s.snapshot.Workspaces {
		named(ws.Label)
	}
	for _, tab := range s.snapshot.Tabs {
		named(tab.Label)
	}
	for _, space := range recorded {
		if space.JobID != 0 {
			ids[space.JobID] = true
		}
	}
	for id := range ids {
		switch job, err := k.opts.Store.GetJob(ctx, id); {
		case err == nil:
			s.jobs[id] = job
		case !errors.Is(err, store.ErrNotFound):
			return err
		}
	}
	return nil
}

func (s *session) workspace(id string) (herdr.Workspace, bool) {
	for _, ws := range s.snapshot.Workspaces {
		if ws.ID == id {
			return ws, true
		}
	}
	return herdr.Workspace{}, false
}

// home is the workspace of a project, "" when it has none.
func (s *session) home(projectID int64) string {
	for _, space := range s.spaces {
		if space.Kind == KindProject && space.ProjectID == projectID {
			return space.ID
		}
	}
	return ""
}

// homeOfOrchestrator is Home, the orchestrator's workspace, "" when it has none open.
func (s *session) homeOfOrchestrator() string {
	for _, space := range s.spaces {
		if space.Kind == KindOrchestrator {
			return space.ID
		}
	}
	return ""
}

// worktreeAt is the workspace open on the linked worktree dir.
func (s *session) worktreeAt(dir string) string {
	for _, ws := range s.snapshot.Workspaces {
		if ws.Worktree != nil && ws.Worktree.IsLinked && sameDir(ws.Worktree.CheckoutPath, dir) {
			return ws.ID
		}
	}
	return ""
}

// standingPane is the pane of a standing agent: where herdr has its agent, else (it is stopped)
// where its kv record says it last ran.
func (k *Keeper) standingPane(ctx context.Context, s *session, agentName, kvPane string) (herdr.Pane, bool) {
	for _, agent := range s.snapshot.Agents {
		if agent.Name == agentName {
			pane, ok := s.paneOf[agent.PaneID]
			return pane, ok
		}
	}
	id, err := k.opts.Store.GetKV(ctx, kvPane)
	if err != nil {
		return herdr.Pane{}, false
	}
	pane, ok := s.paneOf[id]
	return pane, ok
}

func (k *Keeper) leadPane(ctx context.Context, s *session, slug string) (herdr.Pane, bool) {
	return k.standingPane(ctx, s, "lead-"+slug, "lead."+slug+".pane_id")
}

func (k *Keeper) orchestratorPane(ctx context.Context, s *session) (herdr.Pane, bool) {
	return k.standingPane(ctx, s, "orchestrator", "orchestrator.pane_id")
}

// ---- What is crowsnest's -------------------------------------------------------------------

// proven reports whether a recorded workspace that no longer has crowsnest's name is still
// crowsnest's, by what is in it: the project's lead, or the job's own worktree.
func (k *Keeper) proven(ctx context.Context, s *session, space Space, ws herdr.Workspace) bool {
	switch space.Kind {
	case KindProject:
		pane, ok := k.leadPane(ctx, s, s.projects[space.ProjectID].Slug)
		return ok && pane.WorkspaceID == ws.ID
	case KindJob:
		return worktreeOf(s.jobs[space.JobID], ws)
	case KindOrchestrator:
		pane, ok := k.orchestratorPane(ctx, s)
		return ok && pane.WorkspaceID == ws.ID
	}
	return false
}

// worktreeOf reports whether ws is the workspace herdr opened on job's own worktree: the id in
// the job's record, and herdr's word that it is open on that checkout (as Land's teardown
// requires, R10 new-H1).
func worktreeOf(job store.JobRecord, ws herdr.Workspace) bool {
	return job.WorkspaceID == ws.ID && ws.Worktree != nil && ws.Worktree.IsLinked && sameDir(ws.Worktree.CheckoutPath, job.WorkDir)
}

// adopt records the open workspaces crowsnest made before it kept a record. Each needs proof from
// what is in it as well as its old name:
//
//   - Home: the workspace the orchestrator's pane is in (found by its agent name, else its kv
//     pane), in the orchestrator's directory, whatever it is called; its name is crowsnest's
//     only while it is "orchestrator" (its name before Home) or "Home";
//   - "lead <slug>" (or already the project's name), with that lead's pane in it;
//   - a workspace open on a job's own worktree;
//   - one named after a directory, whose unnamed tab holds a job's running agent in that
//     directory: a job that joined a workspace always got a named tab, so it opened this one. It
//     is the project's workspace when there is no other, else the work's.
func (k *Keeper) adopt(ctx context.Context, s *session) {
	known := map[string]bool{}
	home := map[int64]bool{}
	for _, space := range s.spaces {
		known[space.ID] = true
		if space.Kind == KindProject {
			home[space.ProjectID] = true
		}
	}
	add := func(ws herdr.Workspace, space Space, names ...string) {
		space.ID = ws.ID
		if slices.Contains(names, ws.Label) {
			space.Label = ws.Label // crowsnest's own name for it; any other is the human's
		}
		if space.Kind == KindProject {
			home[space.ProjectID] = true
		}
		known[ws.ID], s.adopted[ws.ID] = true, true
		s.spaces = append(s.spaces, space)
	}
	if pane, ok := k.orchestratorPane(ctx, s); ok && !known[pane.WorkspaceID] && sameDir(pane.Cwd, k.opts.OrchestratorDir) {
		if ws, open := s.workspace(pane.WorkspaceID); open {
			add(ws, Space{Kind: KindOrchestrator}, TabOrchestrator, HomeLabel)
		}
	}
	for _, id := range sortedIDs(s.projects) {
		project := s.projects[id]
		pane, ok := k.leadPane(ctx, s, project.Slug)
		if !ok || home[id] || known[pane.WorkspaceID] {
			continue
		}
		old, now := "lead "+project.Slug, ProjectLabel(project.Name, project.Slug)
		if ws, open := s.workspace(pane.WorkspaceID); open && (ws.Label == old || ws.Label == now) {
			add(ws, Space{Kind: KindProject, ProjectID: id}, ws.Label)
		}
	}
	for _, id := range sortedIDs(s.jobs) {
		job := s.jobs[id]
		if ws, open := s.workspace(job.WorkspaceID); open && !known[ws.ID] && worktreeOf(job, ws) {
			add(ws, Space{Kind: KindJob, ProjectID: job.ProjectID, JobID: id},
				oldTabLabel(id), WorkLabel(s.projects[job.ProjectID].Name, job.Title, formatJob(id)))
		}
	}
	for _, id := range sortedIDs(s.jobs) {
		job := s.jobs[id]
		ws, opened := s.openedPlain(job)
		if !opened || known[ws.ID] {
			continue
		}
		if _, live := s.projects[job.ProjectID]; live && !home[job.ProjectID] {
			add(ws, Space{Kind: KindProject, ProjectID: job.ProjectID}, ws.Label)
		} else {
			add(ws, Space{Kind: KindJob, ProjectID: job.ProjectID, JobID: id}, ws.Label)
		}
	}
}

// openedPlain is the workspace a job without a worktree opened for itself (adopt's last case).
func (s *session) openedPlain(job store.JobRecord) (herdr.Workspace, bool) {
	pane, ok := s.paneOf[job.PaneID]
	if !ok || job.WorkspaceID != "" || job.AgentName != oldTabLabel(job.ID) || !sameDir(pane.Cwd, job.WorkDir) {
		return herdr.Workspace{}, false
	}
	if !slices.ContainsFunc(s.snapshot.Agents, func(agent herdr.Agent) bool {
		return agent.PaneID == pane.ID && agent.Name == job.AgentName
	}) {
		return herdr.Workspace{}, false
	}
	if !slices.ContainsFunc(s.snapshot.Tabs, func(tab herdr.Tab) bool { return tab.ID == pane.TabID && tab.Label == "1" }) {
		return herdr.Workspace{}, false
	}
	ws, open := s.workspace(pane.WorkspaceID)
	return ws, open && ws.Label == filepath.Base(job.Dir)
}

// ---- Applying ------------------------------------------------------------------------------

// wanted is what each workspace should be called; a job or project no longer in the store leaves
// its workspace's name as it is.
func (s *session) wanted() map[string]string {
	var work []Work
	for _, space := range s.spaces {
		if job, ok := s.jobs[space.JobID]; ok && space.Kind == KindJob {
			work = append(work, Work{JobID: job.ID, Project: s.projects[job.ProjectID].Name, Title: job.Title})
		}
	}
	jobLabels := WorkLabels(work)
	labels := map[string]string{}
	for _, space := range s.spaces {
		switch space.Kind {
		case KindProject:
			if project, ok := s.projects[space.ProjectID]; ok {
				labels[space.ID] = ProjectLabel(project.Name, project.Slug)
			}
		case KindJob:
			labels[space.ID] = jobLabels[space.JobID]
		case KindOrchestrator:
			labels[space.ID] = HomeLabel
		}
	}
	return labels
}

func (k *Keeper) rename(ctx context.Context, s *session) error {
	var failed error
	for i, space := range s.spaces {
		ws, _ := s.workspace(space.ID)
		want := s.labels[space.ID]
		if want == "" || ws.Label == want || ws.Label != space.Label {
			continue // right already, or the human's own name for it
		}
		if err := k.opts.Herdr.WorkspaceRename(ctx, space.ID, want); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		s.spaces[i].Label = want
	}
	return failed
}

// renameTabs names crowsnest's own tabs that still have the name they were opened with before
// tabs were named by role. Anything else is the human's.
func (k *Keeper) renameTabs(ctx context.Context, s *session) error {
	kinds := map[string]Space{}
	for _, space := range s.spaces {
		kinds[space.ID] = space
	}
	standing := map[string]string{} // tab id → its name
	if pane, ok := k.orchestratorPane(ctx, s); ok {
		standing[pane.TabID] = TabOrchestrator
	}
	for _, project := range s.projects {
		if pane, ok := k.leadPane(ctx, s, project.Slug); ok {
			standing[pane.TabID] = TabLead
		}
	}
	var failed error
	for _, tab := range s.snapshot.Tabs {
		space, ours := kinds[tab.WorkspaceID]
		if !ours {
			continue
		}
		if want := s.tabName(tab, space, standing[tab.ID]); want != "" && want != tab.Label {
			failed = errors.Join(failed, k.opts.Herdr.TabRename(ctx, tab.ID, want))
		}
	}
	return failed
}

// tabName is the new name of a tab in space, or "" to leave it. standing is the standing agent's
// name for it, when one is in it.
func (s *session) tabName(tab herdr.Tab, space Space, standing string) string {
	unnamed := tab.Label == "1" // herdr numbers a tab nobody named
	if standing != "" {
		if unnamed || (space.Kind == KindProject && tab.Label == "lead "+s.projects[space.ProjectID].Slug) {
			return standing
		}
		return ""
	}
	for id, job := range s.jobs {
		if s.paneOf[job.PaneID].TabID != tab.ID || isStanding(job.AgentName) {
			continue
		}
		if tab.Label == oldTabLabel(id) || (unnamed && s.adopted[space.ID]) {
			return TabLabel(job.Role, id)
		}
		return ""
	}
	if unnamed && s.adopted[space.ID] && space.Kind == KindJob && !s.hasAgent(tab.ID) {
		return TabTerminal
	}
	return ""
}

func (s *session) hasAgent(tabID string) bool {
	return slices.ContainsFunc(s.snapshot.Agents, func(agent herdr.Agent) bool { return agent.TabID == tabID })
}

// isStanding reports whether an agent name is the orchestrator's or a lead's: a job one of
// them holds is in its conversation, not in a tab of the job's own.
func isStanding(name string) bool {
	return name == "orchestrator" || strings.HasPrefix(name, "lead-")
}

// place moves each workspace not placed yet. When a move fails nothing is marked placed, and the
// next pass works it out again from where things are then.
func (k *Keeper) place(ctx context.Context, s *session) error {
	order := make([]string, 0, len(s.snapshot.Workspaces))
	for _, ws := range s.snapshot.Workspaces {
		order = append(order, ws.ID)
	}
	for _, move := range Moves(order, s.spaces) {
		if err := k.opts.Herdr.WorkspaceMove(ctx, move.ID, move.Before); err != nil {
			return err
		}
	}
	for i := range s.spaces {
		s.spaces[i].Placed = true
	}
	return nil
}

// ---- Helpers -------------------------------------------------------------------------------

func sortedIDs[V any](m map[int64]V) []int64 {
	ids := make([]int64, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func resolved(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return filepath.Clean(dir)
}

// sameDir reports whether two paths name the same directory once links are resolved.
func sameDir(a, b string) bool { return a != "" && b != "" && resolved(a) == resolved(b) }

// inside reports whether dir is root or in it.
func inside(root, dir string) bool {
	if root == "" || dir == "" {
		return false
	}
	rel, err := filepath.Rel(resolved(root), resolved(dir))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
