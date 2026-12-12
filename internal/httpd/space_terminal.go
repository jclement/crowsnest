// + Terminal (DESIGN.md 12.12): POST /spaces/{id}/terminal opens a shell tab in a Space's folder,
// or reuses an idle one crowsnest opened there, and answers with its pane and tab; the browser
// then opens that tab like any other (its pane through /term/pane/{id}). A POST, not the
// terminal's WebSocket, so a reconnecting terminal never opens another tab; it passes the Origin
// and X-Crowsnest checks like every change.

package httpd

import (
	"context"
	"errors"
	"net/http"
	"regexp"
)

// SpaceTerminal is what + Terminal opened or reused.
type SpaceTerminal struct {
	PaneID string `json:"pane_id"`
	TabID  string `json:"tab_id"`
	Label  string `json:"label"`
	Reused bool   `json:"reused"`
}

// ErrNoSpace is what Deps.SpaceTerminal returns for a workspace that is not open.
var ErrNoSpace = errors.New("no such Space")

var workspaceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_-]{0,63}$`)

func (s *Server) handleSpaceTerminal(w http.ResponseWriter, r *http.Request) {
	if s.deps.SpaceTerminal == nil {
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "Terminals are not available on this server.")
		return
	}
	id := r.PathValue("id")
	if !workspaceIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, codeValidation, "That is not a Space id.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), herdrCallTimeout)
	defer cancel()
	opened, err := s.deps.SpaceTerminal(ctx, id)
	switch {
	case errors.Is(err, ErrNoSpace):
		writeError(w, http.StatusNotFound, codeNotFound, "That Space is not open in herdr.")
		return
	case err != nil:
		s.deps.Logger.Warn("opening a terminal tab", "space", id, "err", err)
		writeHerdrUnavailable(w)
		return
	}
	if s.deps.Fleet != nil {
		s.deps.Fleet.Invalidate() // the new tab shows in the strip without waiting for the poll
	}
	writeData(w, http.StatusOK, opened)
}

// Only a signed-in browser can close a terminal. The pane ID ties the
// confirmation to the terminal the user saw, even if the view went stale.
func (s *Server) handleCloseTerminal(w http.ResponseWriter, r *http.Request) {
	if s.deps.CloseTerminal == nil {
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "Closing terminals is unavailable.")
		return
	}
	tab := r.PathValue("tab")
	var input struct {
		Pane string `json:"pane_id"`
	}
	if !decodeSmall(w, r, &input, "Choose a terminal to close.") {
		return
	}
	if !workspaceIDPattern.MatchString(tab) || !workspaceIDPattern.MatchString(input.Pane) {
		writeError(w, http.StatusBadRequest, codeValidation, "Choose a valid terminal tab and pane.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), herdrCallTimeout)
	defer cancel()
	closed, err := s.deps.CloseTerminal(ctx, tab, input.Pane)
	if err != nil {
		s.deps.Logger.Warn("closing a terminal tab", "tab", tab, "err", err)
		writeHerdrUnavailable(w)
		return
	}
	if s.deps.Fleet != nil {
		if err := s.deps.Fleet.Refresh(ctx); err != nil {
			s.deps.Fleet.Invalidate()
		}
	}
	if !closed {
		writeError(w, http.StatusConflict, codeConflict, "That terminal changed or is protected. Check the Space before trying again.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
