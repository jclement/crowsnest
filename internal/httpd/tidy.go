// Tidy and the board's bulk actions (j_125 plan, step 9). Every change needs `"confirm": true`;
// a Discard that loses work also needs `"confirm_loss": true` and names one job (the UI repeats
// what would be lost before it sends that).
//
//	GET  /api/v1/tidy[?project=<slug|id|unfiled>]  {safe: [...], work: [...]}
//	POST /api/v1/tidy  {action: close|remove|discard|archive, ids: [...], confirm: true, confirm_loss?: true}

package httpd

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jclement/crowsnest/internal/jobs"
)

func (s *Server) registerTidyRoutes(mux *http.ServeMux) {
	auth := func(h http.HandlerFunc) http.Handler { return s.requireAuth(h) }
	mux.Handle("GET /api/v1/tidy", auth(s.handleTidy))
	mux.Handle("POST /api/v1/tidy", auth(s.handleTidyApply))
}

// tidyProject reads ?project=: nil for every project, 0 for Unfiled, else the project's id.
func (s *Server) tidyProject(r *http.Request) (*int64, bool) {
	ref := r.URL.Query().Get("project")
	switch ref {
	case "", "all":
		return nil, true
	case "unfiled":
		zero := int64(0)
		return &zero, true
	}
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		return &id, true
	}
	if s.deps.Projects == nil {
		return nil, false
	}
	project, err := s.deps.Projects.Get(r.Context(), ref)
	if err != nil {
		return nil, false
	}
	return &project.ID, true
}

func (s *Server) handleTidy(w http.ResponseWriter, r *http.Request) {
	service := s.jobService(w)
	if service == nil {
		return
	}
	project, ok := s.tidyProject(r)
	if !ok {
		writeError(w, http.StatusNotFound, codeNotFound, "No such project.")
		return
	}
	view, err := service.Tidy(r.Context(), project)
	if err != nil {
		s.writeJobError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, view)
}

type tidyBody struct {
	Action      string   `json:"action"`
	IDs         []string `json:"ids"`
	Confirm     bool     `json:"confirm"`
	ConfirmLoss bool     `json:"confirm_loss"`
}

func (s *Server) handleTidyApply(w http.ResponseWriter, r *http.Request) {
	service := s.jobService(w)
	if service == nil {
		return
	}
	var body tidyBody
	if !decodeSmall(w, r, &body, `{"action":"remove","ids":["j_3"],"confirm":true}`) {
		return
	}
	switch body.Action {
	case jobs.TidyClose, jobs.TidyRemove, jobs.TidyDiscard, jobs.TidyArchive:
	default:
		writeError(w, http.StatusBadRequest, codeValidation, "Give an action: close, remove, discard or archive.")
		return
	}
	if !body.Confirm {
		confirmRequired(w)
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > 100 {
		writeError(w, http.StatusBadRequest, codeValidation, "Name between 1 and 100 jobs.")
		return
	}
	if body.ConfirmLoss && len(body.IDs) != 1 {
		writeError(w, http.StatusBadRequest, codeValidation, "A discard that loses work names one job at a time.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), landTimeout)
	defer cancel()
	out := service.TidyApply(ctx, body.Action, body.IDs, body.ConfirmLoss)
	writeList(w, out, ListMeta{Total: len(out)})
}
