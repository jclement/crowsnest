// Close a project (DESIGN.md 21.1.1): stop everything crowsnest runs for it and close its Spaces,
// and with archive put it away. Files, worktrees, branches and commits all stay on disk: removing a
// worktree is Tidy's.
//
//	GET  /projects/{ref}/close   what runs, what closes, what is unsaved, and a fingerprint of it
//	POST /projects/{ref}/close   {confirm, fingerprint, archive?}: each step's result

package httpd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/layout"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/store"
)

const (
	// closeTimeout bounds a close: the lead's exit and every agent's, a few at a time.
	closeTimeout = 5 * time.Minute
	// undoTimeout bounds taking an archive back.
	undoTimeout = 10 * time.Second
	// maxCheckouts is how many checkouts of the project's repository are read for unsaved work.
	maxCheckouts = 60
)

// ProjectSpaces is the layout keeper's part of a close.
type ProjectSpaces interface {
	ProjectSpaces(ctx context.Context, projectID int64) ([]layout.ProjectSpace, error)
	CloseProjectSpaces(ctx context.Context, projectID int64, shown []layout.ProjectSpace) ([]layout.SpaceClosed, error)
}

// closeJob names a job in the plan.
type closeJob struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state,omitempty"`
}

// unsavedWork is one checkout and what only it holds. It stays on disk.
type unsavedWork struct {
	Path   string    `json:"path"`
	Branch string    `json:"branch"`
	Main   bool      `json:"main"`
	Job    *closeJob `json:"job,omitempty"`
	Text   string    `json:"text"`
}

// projectClosePlan is what a close would do, as the human is shown it.
type projectClosePlan struct {
	Archived    bool                  `json:"archived"`
	LeadRunning bool                  `json:"lead_running"`
	LeadStart   string                `json:"lead_start"` // what may start the lead again
	Jobs        []closeJob            `json:"jobs"`       // not over: each is cancelled
	Checks      []closeJob            `json:"checks"`     // being checked by crowsnest: a close waits for them
	Spaces      []layout.ProjectSpace `json:"spaces"`
	Unsaved     []unsavedWork         `json:"unsaved"`
	Unread      int                   `json:"unread"` // checkouts past maxCheckouts, not looked at
	NoRemote    bool                  `json:"no_remote"`
	Holdings    store.ProjectHoldings `json:"holdings"`
	Fingerprint string                `json:"fingerprint"`
}

// closeStep is one thing a close did or could not do.
type closeStep struct {
	Text  string `json:"text"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// projectCloseResult is what a close did. Done: everything asked for happened.
type projectCloseResult struct {
	Done     bool        `json:"done"`
	Archived bool        `json:"archived"`
	Steps    []closeStep `json:"steps"`
}

func (r *projectCloseResult) add(text string, err error) bool {
	step := closeStep{Text: text, OK: err == nil}
	if err != nil {
		step.Error = err.Error()
	}
	r.Steps = append(r.Steps, step)
	return step.OK
}

func (s *Server) registerProjectCloseRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/projects/{ref}/close", s.requireAuth(http.HandlerFunc(s.handleProjectClosePlan)))
	mux.Handle("POST /api/v1/projects/{ref}/close", s.requireAuth(http.HandlerFunc(s.handleProjectClose)))
}

// closable finds the project of a close; ok is false when a response was written.
func (s *Server) closable(w http.ResponseWriter, r *http.Request) (projects.Project, bool) {
	if s.projectService(w) == nil || s.jobService(w) == nil {
		return projects.Project{}, false
	}
	if s.deps.ProjectSpaces == nil {
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "Closing a project needs herdr, which is not connected.")
		return projects.Project{}, false
	}
	return s.findProject(w, r)
}

func (s *Server) handleProjectClosePlan(w http.ResponseWriter, r *http.Request) {
	project, ok := s.closable(w, r)
	if !ok {
		return
	}
	plan, err := s.closePlan(r.Context(), project)
	if err != nil {
		s.internalError(w, r, "reading what a project runs", err)
		return
	}
	writeData(w, http.StatusOK, plan)
}

func (s *Server) closePlan(ctx context.Context, project projects.Project) (projectClosePlan, error) {
	plan := projectClosePlan{Archived: project.Archived, LeadStart: project.LeadStart, Jobs: []closeJob{}, Checks: []closeJob{}, Unsaved: []unsavedWork{}}
	plan.LeadRunning = s.deps.Leads != nil && s.deps.Leads.Get(project.ID) != nil
	live, err := s.deps.Jobs.ProjectLive(ctx, project.ID)
	if err != nil {
		return plan, err
	}
	for _, job := range live {
		plan.Jobs = append(plan.Jobs, closeJob{ID: job.ID, Title: job.Title, State: string(job.State)})
	}
	checks, err := s.deps.Jobs.ProjectChecks(ctx, project.ID)
	if err != nil {
		return plan, err
	}
	for _, job := range checks {
		plan.Checks = append(plan.Checks, closeJob{ID: job.ID, Title: job.Title})
	}
	if plan.Spaces, err = s.deps.ProjectSpaces.ProjectSpaces(ctx, project.ID); err != nil {
		return plan, err
	}
	if plan.Holdings, err = s.deps.Jobs.ProjectHoldings(ctx, project.ID); err != nil {
		return plan, err
	}
	if err := s.closeUnsaved(ctx, project, &plan); err != nil {
		return plan, err
	}
	plan.Fingerprint = plan.fingerprint()
	return plan, nil
}

// closeUnsaved fills in the checkouts that hold work, or whose work cannot be read.
func (s *Server) closeUnsaved(ctx context.Context, project projects.Project, plan *projectClosePlan) error {
	worktrees, err := s.deps.Jobs.ProjectWorktrees(ctx, project.ID)
	if err != nil {
		return err
	}
	byPath := map[string]jobs.Job{}
	for _, job := range worktrees {
		byPath[realPath(job.WorkDir)] = job
	}
	checkouts, more, err := landing.Checkouts(ctx, project.Dir, maxCheckouts)
	if err != nil {
		checkouts = []landing.Checkout{{Path: project.Dir, Unreadable: true}}
	}
	unread := map[string]bool{}
	for _, path := range more {
		unread[realPath(path)] = true
	}
	for _, checkout := range checkouts {
		plan.NoRemote = plan.NoRemote || checkout.NoRemote
	}
	// Jobs that worked in another repository, or past the limit.
	var others []string
	for _, path := range slices.Sorted(maps.Keys(byPath)) {
		if slices.ContainsFunc(checkouts, func(c landing.Checkout) bool { return realPath(c.Path) == path }) {
			continue
		}
		if len(others) == maxCheckouts {
			unread[path] = true
			continue
		}
		others = append(others, path)
		delete(unread, path)
	}
	plan.Unread = len(unread)
	elsewhere := landing.CheckoutsAt(ctx, others)
	home := realPath(project.Dir)
	for i, checkout := range slices.Concat(checkouts, elsewhere) {
		path := realPath(checkout.Path)
		work := unsavedWork{Path: checkout.Path, Branch: checkout.Branch, Main: path == home, Text: checkout.Words()}
		if i >= len(checkouts) && checkout.NoRemote && !plan.NoRemote {
			work.Text = joinWords(work.Text, "commits in a repository with no remote")
		}
		if job, ok := byPath[path]; ok {
			work.Job = &closeJob{ID: job.ID, Title: job.Title}
			if job.Sandbox { // its agent works in a clone inside the sandbox, which this cannot see
				work.Text = joinWords(work.Text, "work inside its sandbox not looked at")
			}
		}
		if work.Text != "" {
			plan.Unsaved = append(plan.Unsaved, work)
		}
	}
	slices.SortStableFunc(plan.Unsaved, func(a, b unsavedWork) int {
		if a.Main != b.Main {
			if a.Main {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	return nil
}

func joinWords(a, b string) string {
	if a == "" {
		return b
	}
	return a + ", " + b
}

func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

// fingerprint covers what a close ends. Unsaved work is not in it: a close keeps it,
// and a working agent changes it all the time.
func (p projectClosePlan) fingerprint() string {
	facts := []string{fmt.Sprintf("lead %t", p.LeadRunning)}
	for _, job := range p.Jobs {
		facts = append(facts, "job "+job.ID)
	}
	for _, space := range p.Spaces {
		facts = append(facts, "space "+space.ID)
		for _, pane := range space.Panes {
			facts = append(facts, fmt.Sprintf("pane %s %q %q %t", pane.ID, pane.Agent, pane.Command, pane.Unknown))
		}
	}
	slices.Sort(facts)
	sum := sha256.Sum256([]byte(strings.Join(facts, "\n")))
	return hex.EncodeToString(sum[:16])
}

type projectCloseRequest struct {
	Confirm     bool   `json:"confirm"`
	Fingerprint string `json:"fingerprint"`
	Archive     bool   `json:"archive"`
}

func (s *Server) handleProjectClose(w http.ResponseWriter, r *http.Request) {
	project, ok := s.closable(w, r)
	if !ok {
		return
	}
	var body projectCloseRequest
	if !decodeSmall(w, r, &body, `{"confirm":true,"fingerprint":"…","archive":false}`) {
		return
	}
	if !body.Confirm {
		writeError(w, http.StatusConflict, "CONFIRM_REQUIRED", "Confirm it explicitly: this stops the project's agents and closes its Spaces.")
		return
	}
	if _, busy := s.closing.LoadOrStore(project.ID, true); busy {
		writeError(w, http.StatusConflict, codeConflict, "This project is already being closed.")
		return
	}
	defer s.closing.Delete(project.ID)
	// A page that goes away does not leave the project half closed.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), closeTimeout)
	defer cancel()
	plan, err := s.closePlan(ctx, project)
	if err != nil {
		s.internalError(w, r, "reading what a project runs", err)
		return
	}
	if plan.Fingerprint != body.Fingerprint {
		writeError(w, http.StatusConflict, codeConflict, "What the project runs has changed since you looked. Nothing was closed: look again.")
		return
	}
	if len(plan.Checks) > 0 {
		writeError(w, http.StatusConflict, codeConflict, "crowsnest is still checking "+plan.Checks[0].ID+". Nothing was closed: try again when the check is done.")
		return
	}
	writeData(w, http.StatusOK, s.closeProject(ctx, project, plan, body))
}

// closeProject does it, the lead first so that it starts nothing more. What fails is reported and
// stops the steps that would hide it: a job still going keeps the Spaces open, and a project with
// anything left is not archived.
func (s *Server) closeProject(ctx context.Context, project projects.Project, plan projectClosePlan, ask projectCloseRequest) projectCloseResult {
	result := projectCloseResult{Archived: project.Archived, Steps: []closeStep{}}
	if plan.LeadRunning {
		if _, err := s.deps.Leads.Stop(ctx, project.ID); err != nil {
			// Closing its Space may still end it; what is left says so if not.
			s.deps.Logger.Warn("closing a project: its lead did not exit by itself", "project", project.Slug, "err", err)
		} else {
			result.add("Stopped the lead", nil)
		}
	}
	panes, ok := s.closeJobs(ctx, plan, &result)
	if !ok {
		return result
	}
	ok = s.closeSpaces(ctx, project.ID, plan, &result)
	for id, pane := range panes {
		if !s.deps.Jobs.PaneGone(ctx, pane) {
			ok = result.add("Stopped "+id+"'s agent", fmt.Errorf("it is still running in pane %s", pane))
		}
	}
	if !ok || !s.nothingLeft(ctx, project, &result) {
		return result
	}
	if ask.Archive && !project.Archived && !s.archiveClosed(ctx, project, &result) {
		return result
	}
	result.Done = true
	return result
}

// archiveClosed archives a project that was just closed. An archived project takes no work, so what
// slipped in did so before the archive: the look after it finds that, and takes the archive back.
func (s *Server) archiveClosed(ctx context.Context, project projects.Project, result *projectCloseResult) bool {
	yes := true
	archived, err := s.deps.Projects.Update(ctx, project.ID, projects.Input{Archived: &yes})
	if !result.add("Archived the project", err) {
		return false
	}
	result.Archived = true
	if s.nothingLeft(ctx, project, result) {
		return true
	}
	undoCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout) // ctx may be spent
	defer cancel()
	if err := s.deps.Projects.UndoArchive(undoCtx, archived); err != nil {
		result.add("Put it back in the tree", fmt.Errorf("it is archived with work still going; unarchive it by hand: %w", err))
		return false
	}
	result.Archived = false
	result.add("Put it back in the tree", nil)
	return false
}

// nothingLeft looks again for anything of the project's still going: a lead opened, a job a
// schedule gave or a Space opened while the rest was stopping.
func (s *Server) nothingLeft(ctx context.Context, project projects.Project, result *projectCloseResult) bool {
	ok := true
	left := func(what string, err error) { ok = result.add(what, err) && ok }
	leadUp := s.deps.Leads != nil && s.deps.Leads.Get(project.ID) != nil
	if !leadUp && s.deps.Herdr != nil {
		_, err := s.deps.Herdr.AgentGet(ctx, projects.AgentName(project.Slug))
		if err != nil && !herdr.IsNotFound(err) {
			left("Stopped the lead", fmt.Errorf("herdr did not say whether it is gone: %w", err))
		}
		leadUp = err == nil
	}
	if leadUp {
		left("Stopped the lead", errors.New("it is running"))
	}
	live, err := s.deps.Jobs.ProjectLive(ctx, project.ID)
	if err != nil {
		left("Stopped its jobs", err)
	}
	for _, job := range live {
		left("Stopped its jobs", fmt.Errorf("%s was started meanwhile", job.ID))
	}
	checks, err := s.deps.Jobs.ProjectChecks(ctx, project.ID)
	if err != nil {
		left("Finished its checks", err)
	}
	for _, job := range checks {
		left("Finished its checks", fmt.Errorf("crowsnest is checking %s", job.ID))
	}
	spaces, err := s.deps.ProjectSpaces.ProjectSpaces(ctx, project.ID)
	if err != nil {
		left("Closed its Spaces", err)
	}
	for _, space := range spaces {
		left("Closed its Spaces", fmt.Errorf("%s was opened meanwhile", space.Label))
	}
	return ok
}

// closeJobs cancels the plan's jobs. panes are those whose agent did not exit by itself.
func (s *Server) closeJobs(ctx context.Context, plan projectClosePlan, result *projectCloseResult) (panes map[string]string, ok bool) {
	ids := make([]string, 0, len(plan.Jobs))
	for _, job := range plan.Jobs {
		ids = append(ids, job.ID)
	}
	panes, ok = map[string]string{}, true
	for _, stopped := range s.deps.Jobs.StopJobs(ctx, ids) {
		ok = result.add("Cancelled "+stopped.ID, stopped.Err) && ok
		if stopped.AgentErr != nil {
			panes[stopped.ID] = stopped.PaneID
		}
	}
	return panes, ok
}

func (s *Server) closeSpaces(ctx context.Context, projectID int64, plan projectClosePlan, result *projectCloseResult) bool {
	closed, err := s.deps.ProjectSpaces.CloseProjectSpaces(ctx, projectID, plan.Spaces)
	ok := true
	for _, space := range closed {
		ok = result.add("Closed "+space.Label, space.Err) && ok
	}
	if err != nil {
		ok = result.add("Closed its Spaces", err)
	}
	return ok
}
