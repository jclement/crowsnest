// A project's Sandbox card (DESIGN.md 25.2):
//
//	GET /api/v1/projects/{id}/sandbox   the settings, whether this server can run sandboxes, and
//	                                    the read-only detection (it never starts sbx's daemon)
//	PUT /api/v1/projects/{id}/sandbox   save them (the switch, pre-approved hosts, caps, prepare)

package httpd

import (
	"net/http"
	"runtime"

	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/sandbox"
)

func (s *Server) registerSandboxRoutes(mux *http.ServeMux) {
	auth := func(handler http.HandlerFunc) http.Handler { return s.requireAuth(handler) }
	mux.Handle("GET /api/v1/sandbox/status", auth(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if r.URL.Query().Get("refresh") == "1" {
			ctx = sandbox.Refresh(ctx)
		}
		if s.deps.SandboxStatus == nil {
			writeError(w, http.StatusServiceUnavailable, codeValidation, "Sandbox detection unavailable")
			return
		}
		writeData(w, http.StatusOK, map[string]any{"host": s.instanceName(), "platform": runtime.GOOS + "/" + runtime.GOARCH, "status": s.deps.SandboxStatus(ctx)})
	}))
	mux.Handle("GET /api/v1/projects/{id}/sandbox", auth(s.handleProjectSandbox))
	mux.Handle("GET /api/v1/projects/{id}/placement", auth(func(w http.ResponseWriter, r *http.Request) {
		service := s.jobService(w)
		if service == nil {
			return
		}
		id, _, ok := s.projectID(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		vm, err := service.Placement(r.Context(), jobs.CreateInput{ProjectID: id, To: "job", Role: q.Get("role"), Dir: q.Get("dir"), Engine: q.Get("engine")})
		if err != nil {
			s.writeJobError(w, r, err)
			return
		}
		writeData(w, http.StatusOK, map[string]bool{"sandbox": vm})
	}))
	mux.Handle("POST /api/v1/projects/{id}/sandbox/rebuild", auth(func(w http.ResponseWriter, r *http.Request) {
		service := s.jobService(w)
		if service == nil {
			return
		}
		id, _, ok := s.projectID(w, r)
		if !ok {
			return
		}
		if err := service.RebuildSandbox(r.Context(), id); err != nil {
			s.writeJobError(w, r, err)
			return
		}
		s.handleProjectSandbox(w, r)
	}))
	mux.Handle("PUT /api/v1/projects/{id}/sandbox", auth(s.handleProjectSandboxSave))
}

func (s *Server) handleProjectSandbox(w http.ResponseWriter, r *http.Request) {
	service := s.jobService(w)
	if service == nil {
		return
	}
	id, _, ok := s.projectID(w, r)
	if !ok {
		return
	}
	view, err := service.ProjectSandboxOf(r.Context(), id)
	if err != nil {
		s.writeJobError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, s.withSandboxStatus(r, view))
}

func (s *Server) handleProjectSandboxSave(w http.ResponseWriter, r *http.Request) {
	service := s.jobService(w)
	if service == nil {
		return
	}
	id, _, ok := s.projectID(w, r)
	if !ok {
		return
	}
	var body jobs.ProjectSandbox
	if !decodeSmall(w, r, &body, `{"enabled":true,"hosts":"registry.npmjs.org","cpus":4,"memory":"8g"}`) {
		return
	}
	view, err := service.SetProjectSandbox(r.Context(), id, body)
	if err != nil {
		s.writeJobError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, s.withSandboxStatus(r, view))
}

// sandboxView is the card with the detection.
type sandboxView struct {
	jobs.ProjectSandbox
	Status any `json:"status,omitempty"`
}

func (s *Server) withSandboxStatus(r *http.Request, view jobs.ProjectSandbox) sandboxView {
	out := sandboxView{ProjectSandbox: view}
	if s.deps.SandboxStatus != nil {
		ctx := r.Context()
		if r.URL.Query().Get("refresh") == "1" {
			ctx = sandbox.Refresh(ctx)
		}
		out.Status = s.deps.SandboxStatus(ctx)
	}
	return out
}
