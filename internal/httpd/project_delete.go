// Delete a project, guarded (j_125 plan, step 10; q_55). Only an archived project whose lead is
// stopped and that holds no work may be deleted: no job unfinished, no open question or pending
// approval, no worktree on disk. It removes the project's row and its jobs' records, schedules,
// own pages, guidance (its instruction layer), approval rules and lead state. It never touches
// the folder on disk.
//
//	GET    /projects/{ref}/delete    {allowed, why, holdings}: what a delete would remove, or why not
//	DELETE /projects/{ref}           {confirm: true}

package httpd

import (
	"net/http"

	"github.com/jclement/crowsnest/internal/store"
)

func (s *Server) registerProjectDeleteRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/projects/{ref}/delete", s.requireAuth(http.HandlerFunc(s.handleProjectDeletePreview)))
	mux.Handle("DELETE /api/v1/projects/{ref}", s.requireAuth(http.HandlerFunc(s.handleProjectDelete)))
}

// projectDeleteView is Delete's preview.
type projectDeleteView struct {
	Allowed  bool                  `json:"allowed"`
	Why      string                `json:"why,omitempty"`
	Holdings store.ProjectHoldings `json:"holdings"`
	Dir      string                `json:"dir"` // kept on disk
}

// projectDeleteCheck reads the project and judges the delete; ok is false when a response was
// written.
func (s *Server) projectDeleteCheck(w http.ResponseWriter, r *http.Request) (projectDeleteView, int64, string, bool) {
	if s.projectService(w) == nil || s.jobService(w) == nil || s.ops(w) == nil {
		return projectDeleteView{}, 0, "", false
	}
	project, ok := s.findProject(w, r)
	if !ok {
		return projectDeleteView{}, 0, "", false
	}
	view := projectDeleteView{Dir: project.Dir}
	view.Holdings, view.Why = s.deps.Jobs.ProjectDeleteBlocked(r.Context(), project.ID)
	switch {
	case !project.Archived:
		view.Why = "only an archived project can be deleted: archive it first"
	case s.deps.Leads != nil && s.deps.Leads.Get(project.ID) != nil:
		view.Why = "its lead is still running: stop it first"
	}
	view.Allowed = view.Why == ""
	return view, project.ID, project.Slug, true
}

func (s *Server) handleProjectDeletePreview(w http.ResponseWriter, r *http.Request) {
	view, _, _, ok := s.projectDeleteCheck(w, r)
	if !ok {
		return
	}
	writeData(w, http.StatusOK, view)
}

func (s *Server) handleProjectDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if !decodeSmall(w, r, &body, `{"confirm":true}`) {
		return
	}
	if !body.Confirm {
		writeError(w, http.StatusConflict, "CONFIRM_REQUIRED", "Confirm it explicitly: this deletes the project and its jobs' records.")
		return
	}
	view, id, slug, ok := s.projectDeleteCheck(w, r)
	if !ok {
		return
	}
	if !view.Allowed {
		writeError(w, http.StatusConflict, codeConflict, "Not deleted: "+view.Why+".")
		return
	}
	deleted, err := s.deps.Ops.DeleteProject(r.Context(), id, slug)
	if err != nil {
		s.internalError(w, r, "deleting a project", err)
		return
	}
	s.deps.Projects.Deleted(r.Context(), id)
	writeData(w, http.StatusOK, deleted)
}
