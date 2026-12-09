// Close a duplicate lead tab (DESIGN.md 12.13): POST /projects/{ref}/lead-tabs/{tab}/close. A
// project has one lead; a second herdr tab named "lead" in its Space is a fault the tree reports.
// crowsnest closes such a tab only when it can prove it is not the lead's own: the lead is running,
// its pane is known, the tab is in the project's own Space, is named "lead", does not hold the
// lead's pane, and nothing in it is working. Anything else is refused in words, and the human
// closes it in herdr if they are sure. The human confirms in the browser before this is sent.

package httpd

import (
	"context"
	"errors"
	"net/http"

	"github.com/jclement/crowsnest/internal/fleet"
	"github.com/jclement/crowsnest/internal/herdr"
)

// errNotDuplicate is a refusal whose message is said to the human as it is.
type errNotDuplicate string

func (e errNotDuplicate) Error() string { return string(e) }

// duplicateLeadTab finds tabID among the project's lead tabs and proves it is not the lead's own.
func duplicateLeadTab(view fleet.Fleet, projectID int64, leadPane, tabID string) (fleet.Tab, error) {
	if leadPane == "" {
		return fleet.Tab{}, errNotDuplicate("The lead is not running, so crowsnest cannot tell which lead tab is its own. Start the lead, or close the tab in herdr.")
	}
	for _, workspace := range view.Workspaces {
		if workspace.Kind != fleet.SpaceProject || workspace.ProjectID != projectID {
			continue
		}
		for _, tab := range workspace.Tabs {
			if tab.ID != tabID {
				continue
			}
			if tab.Label != "lead" {
				return fleet.Tab{}, errNotDuplicate("That tab is not named lead.")
			}
			for _, pane := range tab.Panes {
				if pane.ID == leadPane {
					return fleet.Tab{}, errNotDuplicate("That tab is the lead's own.")
				}
				if pane.Agent != nil && pane.Agent.Status == herdr.StatusWorking {
					return fleet.Tab{}, errNotDuplicate("Something in that tab is working. Look at it first, and close it in herdr if it is not needed.")
				}
			}
			return tab, nil
		}
	}
	return fleet.Tab{}, errNotDuplicate("That tab is not in the project's Space.")
}

func (s *Server) handleCloseDuplicateLead(w http.ResponseWriter, r *http.Request) {
	if s.deps.Leads == nil || s.deps.Fleet == nil || s.deps.Herdr == nil {
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "Leads are not available on this server.")
		return
	}
	project, ok := s.findProject(w, r)
	if !ok {
		return
	}
	tabID := r.PathValue("tab")
	if !workspaceIDPattern.MatchString(tabID) {
		writeError(w, http.StatusBadRequest, codeValidation, "That is not a tab id.")
		return
	}
	leadPane := ""
	if lead := s.deps.Leads.Get(project.ID); lead != nil {
		leadPane = lead.Agent.Status().PaneID
	}
	ctx, cancel := context.WithTimeout(r.Context(), herdrCallTimeout)
	defer cancel()
	view, err := s.deps.Fleet.Fleet(ctx)
	if err != nil {
		writeHerdrUnavailable(w)
		return
	}
	tab, err := duplicateLeadTab(view, project.ID, leadPane, tabID)
	var refusal errNotDuplicate
	if errors.As(err, &refusal) {
		writeError(w, http.StatusConflict, codeConflict, refusal.Error())
		return
	}
	if err := s.deps.Herdr.TabClose(ctx, tab.ID); err != nil {
		s.deps.Logger.Warn("closing a duplicate lead tab", "project", project.Slug, "tab", tab.ID, "err", err)
		writeHerdrUnavailable(w)
		return
	}
	s.deps.Logger.Info("closed a duplicate lead tab", "project", project.Slug, "tab", tab.ID)
	s.deps.Fleet.Invalidate()
	w.WriteHeader(http.StatusNoContent)
}
