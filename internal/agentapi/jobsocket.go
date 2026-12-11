// One agent socket per sandboxed job (DESIGN.md 25.3).
//
// A sandboxed worker reaches crowsnest only through a unix socket in a directory mounted into its
// VM (proven in pg_24: no network rule is needed, so none is made). crowsnest's main agent socket
// and herdr's are never mounted. The job's socket serves the same routes as the main one, but its
// caller is fixed to the job: a request whose token does not resolve to that job (another job's
// token, the orchestrator's, none at all) is refused before any route sees it. So a token the
// worker could read gains nothing anywhere else, which for the first time makes the token a wall
// (DESIGN.md 4, R2-M2).

package agentapi

import (
	"context"
	"net/http"
	"sync"

	"github.com/jclement/crowsnest/internal/agentid"
)

// PinnedHandler is the routes with every caller pinned to job jobID.
func (s *Server) PinnedHandler(jobID string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/health" {
			s.handler.ServeHTTP(w, r)
			return
		}
		if s.identity == nil || jobID == "" {
			writeError(w, http.StatusForbidden, codeForbidden, "This socket belongs to one sandboxed job, and crowsnest cannot check tokens here.")
			return
		}
		binding, ok, err := s.identity.Resolve(r.Context(), r.Header.Get(agentid.HeaderToken))
		if err != nil || !ok || binding.JobID != jobID {
			writeError(w, http.StatusForbidden, codeForbidden, "This socket belongs to job "+jobID+" only; your token is not that job's.")
			return
		}
		s.handler.ServeHTTP(w, r)
	})
}

// JobSockets serves PinnedHandler on one socket per job. It implements jobs.JobSockets.
type JobSockets struct {
	server *Server
	parent context.Context

	mu   sync.Mutex
	open map[string]func()
}

// NewJobSockets serves s's routes on per-job sockets until parent ends.
func NewJobSockets(parent context.Context, s *Server) *JobSockets {
	return &JobSockets{server: s, parent: parent, open: map[string]func(){}}
}

// Open listens at path for job jobID, replacing any listener the job had.
func (j *JobSockets) Open(_ context.Context, jobID, path string) error {
	j.Close(jobID)
	ctx, cancel := context.WithCancel(j.parent)
	listener, err := Listen(ctx, path)
	if err != nil {
		cancel()
		return err
	}
	pinned := &Server{handler: j.server.PinnedHandler(jobID)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := pinned.Serve(ctx, listener); err != nil {
			j.server.logger.Warn("a job's agent socket stopped", "job", jobID, "err", err)
		}
	}()
	j.mu.Lock()
	j.open[jobID] = func() { cancel(); <-done }
	j.mu.Unlock()
	return nil
}

// Close stops job jobID's listener (Serve removes its socket).
func (j *JobSockets) Close(jobID string) {
	j.mu.Lock()
	stop := j.open[jobID]
	delete(j.open, jobID)
	j.mu.Unlock()
	if stop != nil {
		stop()
	}
}
