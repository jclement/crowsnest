package layout

import (
	"testing"

	"github.com/jclement/crowsnest/internal/herdr"
)

// TestCloseProjectSpaces: only the project's own Spaces are listed and closed, with what runs in
// them; one that gained a pane nobody was shown stays open.
func TestCloseProjectSpaces(t *testing.T) {
	r := newRig(t)
	alpha, beta := r.project("Alpha", "alpha"), r.project("Beta", "beta")
	for id, slug := range map[int64]string{alpha: "alpha", beta: "beta"} {
		if _, err := r.keeper.LeadPane(id)(r.ctx, r.dir(slug), nil); err != nil {
			t.Fatal(err)
		}
	}
	mine, _, _ := r.fake.AddWorkspace("by hand", r.dir("alpha"))
	spaces, err := r.keeper.ProjectSpaces(r.ctx, alpha)
	if err != nil || len(spaces) != 1 || spaces[0].Kind != KindProject || len(spaces[0].Panes) != 1 {
		t.Fatalf("spaces %+v %v", spaces, err)
	}
	opened, err := r.keeper.OpenTerminal(r.ctx, spaces[0].ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.fake.SetProcesses(opened.PaneID, herdr.Process{PID: 10, Name: "zsh"}, herdr.Process{PID: 11, Name: "/usr/bin/vim"}); err != nil {
		t.Fatal(err)
	}
	now, _ := r.keeper.ProjectSpaces(r.ctx, alpha)
	if last := now[0].Panes[len(now[0].Panes)-1]; last.Tab != "terminal" || len(last.Running) != 1 || last.Running[0] != "vim" {
		t.Fatalf("the terminal: %+v", last)
	}

	// The terminal was not in what the human saw.
	seen := map[string]bool{spaces[0].Panes[0].ID: true}
	if out, err := r.keeper.CloseProjectSpaces(r.ctx, alpha, seen); err != nil || len(out) != 1 || out[0].Err == nil || len(r.fake.Closed()) != 0 {
		t.Fatalf("closed over a new tab: %+v %v", out, err)
	}
	seen[opened.PaneID] = true
	if out, err := r.keeper.CloseProjectSpaces(r.ctx, alpha, seen); err != nil || len(out) != 1 || out[0].Err != nil {
		t.Fatalf("close: %+v %v", out, err)
	}
	if closed := r.fake.Closed(); len(closed) != 1 || closed[0] != spaces[0].ID || closed[0] == mine {
		t.Fatalf("closed %v", closed)
	}
	if left, _ := r.keeper.ProjectSpaces(r.ctx, alpha); len(left) != 0 {
		t.Fatalf("still listed: %+v", left)
	}
	if other, _ := r.keeper.ProjectSpaces(r.ctx, beta); len(other) != 1 {
		t.Fatalf("Beta's Space went too: %+v", other)
	}
}
