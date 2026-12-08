package fleet

import (
	"testing"

	"github.com/jclement/crowsnest/internal/herdr"
)

// TestSpaceTree: each Space says what it is, and a worktree is listed under its repository's
// Space as herdr's sidebar groups it, or under its project's own when herdr's grouping cannot say.
func TestSpaceTree(t *testing.T) {
	repo := func(key string, linked bool) *herdr.Worktree {
		return &herdr.Worktree{RepoKey: key, IsLinked: linked, CheckoutPath: "/x/" + key}
	}
	snapshot := herdr.Snapshot{Workspaces: []herdr.Workspace{
		{ID: "w1", Label: "orchestrator"},
		{ID: "w2", Label: "Crowsnest", Worktree: repo("/src/crowsnest/.git", false)},
		{ID: "w3", Label: "Crowsnest: Design", Worktree: repo("/src/crowsnest/.git", true)},
		{ID: "w4", Label: "Hereish"},
		{ID: "w5", Label: "Hereish: Fix it", Worktree: repo("/src/hereish/.git", true)},
		{ID: "w6", Label: "Terminal"},
		{ID: "w7", Label: "a checkout by hand", Worktree: repo("/src/crowsnest/.git", true)},
		{ID: "w8", Label: "Loose: Unfiled"},
	}}
	spaces := []SpaceRef{
		{ID: "w1", Kind: SpaceHome},
		{ID: "w2", Kind: SpaceProject, ProjectID: 3},
		{ID: "w3", Kind: SpaceJob, ProjectID: 3, JobID: 125},
		{ID: "w4", Kind: SpaceProject, ProjectID: 4},
		{ID: "w5", Kind: SpaceJob, ProjectID: 4, JobID: 7},
		{ID: "w8", Kind: SpaceJob, JobID: 9},
	}
	fleet := buildFleet("s", snapshot, nil, spaces)
	type want struct {
		kind    SpaceKind
		project int64
		job     string
		parent  string
	}
	wants := map[string]want{
		"w1": {SpaceHome, 0, "", ""},
		"w2": {SpaceProject, 3, "", ""},
		"w3": {SpaceJob, 3, "j_125", "w2"},
		"w4": {SpaceProject, 4, "", ""},
		"w5": {SpaceJob, 4, "j_7", "w4"}, // herdr has no repository for Hereish: its project's Space
		"w6": {SpaceOther, 0, "", ""},    // the human's
		"w7": {SpaceOther, 0, "", "w2"},  // a worktree opened by hand still sits under its repository
		"w8": {SpaceJob, 0, "j_9", ""},   // unfiled: at the top
	}
	if len(fleet.Workspaces) != len(wants) {
		t.Fatalf("got %d workspaces", len(fleet.Workspaces))
	}
	for i, ws := range fleet.Workspaces {
		if ws.ID != snapshot.Workspaces[i].ID {
			t.Errorf("order changed at %d: %s", i, ws.ID)
		}
		w := wants[ws.ID]
		if ws.Kind != w.kind || ws.ProjectID != w.project || ws.JobID != w.job || ws.ParentID != w.parent {
			t.Errorf("%s: kind %s project %d job %q parent %q, want %+v", ws.ID, ws.Kind, ws.ProjectID, ws.JobID, ws.ParentID, w)
		}
	}
	// Without a source every Space is the human's, and the grouping by repository still holds.
	plain := buildFleet("s", snapshot, nil, nil)
	if plain.Workspaces[1].Kind != SpaceOther || plain.Workspaces[2].ParentID != "w2" || plain.Workspaces[4].ParentID != "" {
		t.Errorf("no source: %+v", plain.Workspaces)
	}
}
