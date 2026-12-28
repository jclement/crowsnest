// Close a project (DESIGN.md 21.1.1): stop everything crowsnest runs for it and close its Spaces,
// and with archive put it away. Files, branches and commits stay on disk; only worktrees with
// nothing in them to lose are removed, and only when asked.
//
//	GET  /projects/{ref}/close   what runs, what closes, what is unsaved, and a fingerprint of it
//	POST /projects/{ref}/close   {confirm, fingerprint, archive?, remove_worktrees?}: each step's result

package httpd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/layout"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/store"
)

const (
	// closeTimeout bounds a close: the lead's exit and every agent's, a few at a time.
	closeTimeout = 5 * time.Minute
	// maxCheckouts is how many checkouts of the project's repository are read for unsaved work.
	maxCheckouts = 60
)

// ProjectSpaces is the layout keeper's part of a close.
type ProjectSpaces interface {
	ProjectSpaces(ctx context.Context, projectID int64) ([]layout.ProjectSpace, error)
	CloseProjectSpaces(ctx context.Context, projectID int64, seen map[string]bool) ([]layout.SpaceClosed, error)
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

// emptyWorktree is a finished job's worktree with nothing in it to lose.
type emptyWorktree struct {
	Job  closeJob `json:"job"`
	Path string   `json:"path"`
}

// projectClosePlan is what a close would do, as the human is shown it.
type projectClosePlan struct {
	Archived    bool                  `json:"archived"`
	LeadRunning bool                  `json:"lead_running"`
	LeadStart   string                `json:"lead_start"` // what may start the lead again
	Jobs        []closeJob            `json:"jobs"`       // not over: each is cancelled
	Spaces      []layout.ProjectSpace `json:"spaces"`
	Unsaved     []unsavedWork         `json:"unsaved"`
	Unread      int                   `json:"unread"` // checkouts past maxCheckouts, not looked at
	NoRemote    bool                  `json:"no_remote"`
	Empty       []emptyWorktree       `json:"empty"`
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
	plan := projectClosePlan{Archived: project.Archived, LeadStart: project.LeadStart, Jobs: []closeJob{}, Unsaved: []unsavedWork{}, Empty: []emptyWorktree{}}
	plan.LeadRunning = s.deps.Leads != nil && s.deps.Leads.Get(project.ID) != nil
	live, err := s.deps.Jobs.ProjectLive(ctx, project.ID)
	if err != nil {
		return plan, err
	}
	for _, job := range live {
		plan.Jobs = append(plan.Jobs, closeJob{ID: job.ID, Title: job.Title, State: string(job.State)})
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

// closeUnsaved fills in the checkouts that hold work, and the finished worktrees that hold none.
func (s *Server) closeUnsaved(ctx context.Context, project projects.Project, plan *projectClosePlan) error {
	worktrees, err := s.deps.Jobs.ProjectWorktrees(ctx, project.ID)
	if err != nil {
		return err
	}
	byPath := map[string]jobs.TidyItem{}
	for _, item := range worktrees {
		byPath[realPath(item.Job.WorkDir)] = item
		if item.Safe && slices.Contains(item.Actions, jobs.TidyRemove) {
			plan.Empty = append(plan.Empty, emptyWorktree{Job: closeJob{ID: item.Job.ID, Title: item.Job.Title}, Path: item.Job.WorkDir})
		}
	}
	checkouts, more, err := landing.Checkouts(ctx, project.Dir, maxCheckouts)
	if err != nil {
		// The folder is there but git cannot list it: say so rather than show nothing unsaved.
		checkouts = []landing.Checkout{{Path: project.Dir, Main: true, Unreadable: true}}
	}
	plan.Unread = more
	seen := map[string]bool{}
	for _, checkout := range checkouts {
		seen[realPath(checkout.Path)] = true
		plan.NoRemote = plan.NoRemote || checkout.NoRemote
		work := unsavedWork{Path: checkout.Path, Branch: checkout.Branch, Main: checkout.Main, Text: checkout.Words()}
		if item, ok := byPath[realPath(checkout.Path)]; ok {
			work.Job = &closeJob{ID: item.Job.ID, Title: item.Job.Title}
			if work.Text == "" { // no remote to compare with: the job's own record of its commits
				work.Text = item.LossText
			}
		}
		if work.Text != "" {
			plan.Unsaved = append(plan.Unsaved, work)
		}
	}
	for path, item := range byPath { // a job that worked in another repository, or past the limit
		if !seen[path] && item.LossText != "" {
			plan.Unsaved = append(plan.Unsaved, unsavedWork{Path: item.Job.WorkDir, Branch: item.Job.WorktreeBranch, Text: item.LossText,
				Job: &closeJob{ID: item.Job.ID, Title: item.Job.Title}})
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

func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

// fingerprint covers what a close ends or removes. Unsaved work is not in it: a close keeps it,
// and a working agent changes it all the time.
func (p projectClosePlan) fingerprint() string {
	facts := []string{fmt.Sprintf("lead %t", p.LeadRunning)}
	for _, job := range p.Jobs {
		facts = append(facts, "job "+job.ID)
	}
	for _, space := range p.Spaces {
		facts = append(facts, "space "+space.ID)
		for _, pane := range space.Panes {
			facts = append(facts, fmt.Sprintf("pane %s %q %q", pane.ID, pane.Agent, pane.Running))
		}
	}
	for _, worktree := range p.Empty {
		facts = append(facts, "empty "+worktree.Job.ID)
	}
	slices.Sort(facts)
	sum := sha256.Sum256([]byte(strings.Join(facts, "\n")))
	return hex.EncodeToString(sum[:16])
}

type projectCloseRequest struct {
	Confirm         bool   `json:"confirm"`
	Fingerprint     string `json:"fingerprint"`
	Archive         bool   `json:"archive"`
	RemoveWorktrees bool   `json:"remove_worktrees"`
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
	writeData(w, http.StatusOK, s.closeProject(ctx, project, plan, body))
}

// closeProject does it, the lead first so that it starts nothing more. What fails is reported and
// stops the steps that would hide it: a job still going keeps the Spaces open, and a project with
// anything still open is not archived.
func (s *Server) closeProject(ctx context.Context, project projects.Project, plan projectClosePlan, ask projectCloseRequest) projectCloseResult {
	result := projectCloseResult{Archived: project.Archived, Steps: []closeStep{}}
	if plan.LeadRunning {
		if _, err := s.deps.Leads.Stop(ctx, project.ID); err != nil {
			// Its Space closes below, which ends it; it is no longer supervised either way.
			s.deps.Logger.Warn("closing a project: its lead did not exit by itself", "project", project.Slug, "err", err)
		}
		result.add("Stopped the lead", nil)
	}
	panes, ok := s.closeJobs(ctx, plan, &result)
	if !ok {
		return result
	}
	if ask.RemoveWorktrees {
		ok = s.closeWorktrees(ctx, plan, &result)
	}
	ok = s.closeSpaces(ctx, project.ID, plan, &result) && ok
	for id, pane := range panes {
		if !s.deps.Jobs.PaneGone(ctx, pane) {
			ok = result.add("Stopped "+id+"'s agent", fmt.Errorf("it is still running in pane %s, which is in no Space of this project", pane))
		}
	}
	if !ok {
		return result
	}
	if ask.Archive && !project.Archived {
		archived := true
		_, err := s.deps.Projects.Update(ctx, project.ID, projects.Input{Archived: &archived})
		result.Archived = err == nil
		ok = result.add("Archived the project", err)
	}
	result.Done = ok
	return result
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

func (s *Server) closeWorktrees(ctx context.Context, plan projectClosePlan, result *projectCloseResult) bool {
	ids := make([]string, 0, len(plan.Empty))
	for _, worktree := range plan.Empty {
		ids = append(ids, worktree.Job.ID)
	}
	ok := true
	for _, outcome := range s.deps.Jobs.TidyApply(ctx, jobs.TidyRemove, ids, false) {
		var err error
		if !outcome.OK {
			err = fmt.Errorf("%s", outcome.Error)
		}
		ok = result.add("Removed "+outcome.ID+"'s worktree", err) && ok
	}
	return ok
}

func (s *Server) closeSpaces(ctx context.Context, projectID int64, plan projectClosePlan, result *projectCloseResult) bool {
	seen := map[string]bool{}
	for _, space := range plan.Spaces {
		for _, pane := range space.Panes {
			seen[pane.ID] = true
		}
	}
	closed, err := s.deps.ProjectSpaces.CloseProjectSpaces(ctx, projectID, seen)
	ok := true
	for _, space := range closed {
		ok = result.add("Closed "+space.Label, space.Err) && ok
	}
	if err != nil {
		ok = result.add("Closed its Spaces", err)
	}
	return ok
}
