package httpd

import (
	"errors"
	"testing"

	"github.com/jclement/crowsnest/internal/fleet"
	"github.com/jclement/crowsnest/internal/herdr"
)

// TestDuplicateLeadTab: crowsnest closes a second lead tab only when it can prove it is not the lead's own.
func TestDuplicateLeadTab(t *testing.T) {
	agent := func(status herdr.AgentStatus) *fleet.Agent { return &fleet.Agent{Name: "lead-hereish", Status: status} }
	view := fleet.Fleet{Workspaces: []fleet.Workspace{
		{ID: "w2", Kind: fleet.SpaceProject, ProjectID: 2, Tabs: []fleet.Tab{
			{ID: "w2:t1", Label: "lead", Panes: []fleet.Pane{{ID: "w2:p1", Agent: agent(herdr.StatusIdle)}}},
			{ID: "w2:t2", Label: "lead", Panes: []fleet.Pane{{ID: "w2:p2", Agent: agent(herdr.StatusIdle)}}},
			{ID: "w2:t3", Label: "lead", Panes: []fleet.Pane{{ID: "w2:p3", Agent: agent(herdr.StatusWorking)}}},
			{ID: "w2:t4", Label: "terminal", Panes: []fleet.Pane{{ID: "w2:p4"}}},
		}},
		{ID: "w3", Kind: fleet.SpaceProject, ProjectID: 3, Tabs: []fleet.Tab{{ID: "w3:t1", Label: "lead"}}},
	}}
	if tab, err := duplicateLeadTab(view, 2, "w2:p1", "w2:t2"); err != nil || tab.ID != "w2:t2" {
		t.Fatalf("the idle second lead tab: %v %v", tab.ID, err)
	}
	for _, refused := range []struct{ pane, tab, why string }{
		{"", "w2:t2", "the lead is not running"},
		{"w2:p1", "w2:t1", "the lead's own tab"},
		{"w2:p1", "w2:t3", "a working tab"},
		{"w2:p1", "w2:t4", "a tab not named lead"},
		{"w2:p1", "w3:t1", "another project's tab"},
	} {
		var refusal errNotDuplicate
		if _, err := duplicateLeadTab(view, 2, refused.pane, refused.tab); !errors.As(err, &refusal) {
			t.Errorf("%s: not refused (%v)", refused.why, err)
		}
	}
}
