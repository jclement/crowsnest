// Self-update from the browser (DESIGN.md section 16.1). crowsnest has one user, so "admin" is
// anyone signed in (or anyone at all under --no-auth, who has a shell already).
//
//	POST /api/v1/admin/update        verify and install the newer release, answer, then restart
//	POST /api/v1/admin/update/check  ask GitHub now (at most every update.CheckCooldown)
//
// How it restarts is cmd/crowsnest/restart.go's: the process replaces itself with the new binary,
// or exits for the service manager to start it. herdr and every agent keep running either way.

package httpd

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jclement/crowsnest/internal/update"
)

// Updater is what the HTTP server needs from self-update; cmd/crowsnest implements it.
type Updater interface {
	// Available is the newer release the background check found, if any.
	Available() (update.Release, bool)
	// Check asks GitHub now, unless it was asked a moment ago, and says when it was last asked
	// and how that went.
	Check(ctx context.Context) (time.Time, error)
	// Apply re-checks GitHub, verifies and installs the newer release, and returns it. A
	// *update.Refusal says why nothing was done in words fit to show (a container, a
	// development build, a Homebrew install, already current).
	Apply(ctx context.Context) (update.Release, error)
	// Restart starts the new version after a successful update, once the response is out.
	Restart()
}

// updateApplyTimeout bounds the whole download-verify-install step.
const updateApplyTimeout = 5 * time.Minute

// restartDelay lets the success response reach the browser before the server stops.
const restartDelay = 500 * time.Millisecond

// AdminUpdateResponse is the success body of POST /admin/update.
type AdminUpdateResponse struct {
	Updated    bool   `json:"updated"`
	Version    string `json:"version"`    // the version now installed
	Restarting bool   `json:"restarting"` // the server is stopping, and the new version starts
}

func (s *Server) handleAdminUpdate(w http.ResponseWriter, r *http.Request) {
	if s.deps.Updater == nil {
		writeError(w, http.StatusConflict, "UNSUPPORTED", "Self-update is off for this build (a development build, --demo or a container). Update it the way it was installed.")
		return
	}
	// One at a time, and none after one that worked: that one is about to restart the server.
	if !s.updating.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, "IN_PROGRESS", "An update is already being installed.")
		return
	}
	restarting := false
	defer func() {
		if !restarting {
			s.updating.Store(false)
		}
	}()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), updateApplyTimeout)
	defer cancel()
	installed, err := s.deps.Updater.Apply(ctx)
	var refusal *update.Refusal
	switch {
	case errors.As(err, &refusal):
		writeError(w, http.StatusConflict, "REFUSED", refusal.Error())
		return
	case err != nil:
		// The detail (URLs, verification internals) goes to the log, not the response (4.9).
		s.deps.Logger.Error("self-update failed", "err", err)
		writeError(w, http.StatusBadGateway, "UPDATE_FAILED", "The update could not be downloaded, verified or installed; nothing was changed. The server log says why.")
		return
	}
	restarting = true
	s.deps.Logger.Info("self-update installed; restarting into the new version", "version", installed.TagName)
	writeData(w, http.StatusOK, AdminUpdateResponse{Updated: true, Version: installed.TagName, Restarting: true})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	time.AfterFunc(restartDelay, s.deps.Updater.Restart)
}

// UpdateCheckResponse is the body of POST /admin/update/check: /health as it now stands, and when
// GitHub was last asked.
type UpdateCheckResponse struct {
	HealthResponse
	CheckedAt time.Time `json:"checked_at"`
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if s.deps.Updater == nil {
		writeError(w, http.StatusConflict, "UNSUPPORTED", "This crowsnest does not check for updates (a development build, --demo or a container).")
		return
	}
	// Not the request's context: a page closed mid-check would leave "cancelled" as the answer
	// that everybody gets until the cooldown ends.
	checkedAt, err := s.deps.Updater.Check(context.WithoutCancel(r.Context()))
	if err != nil {
		s.deps.Logger.Warn("checking for an update", "err", err)
		writeError(w, http.StatusBadGateway, "CHECK_FAILED", "GitHub could not be asked for the latest release. Check this machine's network and try again in a couple of minutes; the server log says why.")
		return
	}
	writeData(w, http.StatusOK, UpdateCheckResponse{HealthResponse: s.health(), CheckedAt: checkedAt})
}
