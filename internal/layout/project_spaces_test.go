package layout

import (
	"errors"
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

	left := func(why string, shown []ProjectSpace) {
		t.Helper()
		if out, err := r.keeper.CloseProjectSpaces(r.ctx, alpha, shown); err != nil || len(out) != 1 || out[0].Err == nil || len(r.fake.Closed()) != 0 {
			t.Fatalf("closed over %s: %+v %v", why, out, err)
		}
	}
	left("a new tab", spaces)
	if err := r.fake.SetProcesses(opened.PaneID, herdr.Process{PID: 10, Name: "zsh"}, herdr.Process{PID: 12, Name: "make"}); err != nil {
		t.Fatal(err)
	}
	left("a new command", now)
	if err := r.fake.SetProcesses(opened.PaneID, herdr.Process{PID: 10, Name: "zsh"}, herdr.Process{PID: 13, Name: "/usr/bin/vim"}); err != nil {
		t.Fatal(err)
	}
	left("the same editor started again", now)
	r.fake.FailNext("pane.process_info", errors.New("timed out"))
	left("a pane herdr cannot read", now)
	// What was shown has ended since: fine.
	if err := r.fake.SetProcesses(opened.PaneID, herdr.Process{PID: 10, Name: "zsh"}); err != nil {
		t.Fatal(err)
	}
	if out, err := r.keeper.CloseProjectSpaces(r.ctx, alpha, now); err != nil || len(out) != 1 || out[0].Err != nil {
		t.Fatalf("close: %+v %v", out, err)
	}
	if closed := r.fake.Closed(); len(closed) != 1 || closed[0] != spaces[0].ID || closed[0] == mine {
		t.Fatalf("closed %v", closed)
	}
	if again, _ := r.keeper.ProjectSpaces(r.ctx, alpha); len(again) != 0 {
		t.Fatalf("still listed: %+v", again)
	}
	if other, _ := r.keeper.ProjectSpaces(r.ctx, beta); len(other) != 1 {
		t.Fatalf("Beta's Space went too: %+v", other)
	}
}

func TestCommandKeyTellsCommandsApart(t *testing.T) {
	key := func(group int, processes ...herdr.Process) string {
		return commandKey(herdr.ProcessInfo{ShellPID: 10, ForegroundGroup: group, ForegroundProcesses: processes})
	}
	shell, vim := herdr.Process{PID: 10, Name: "zsh"}, herdr.Process{PID: 11, Name: "vim"}
	if key(10, shell) != "" {
		t.Error("a prompt is a command")
	}
	maker := herdr.Process{PID: 20, Name: "make"}
	if key(20, maker, herdr.Process{PID: 21, Name: "cc"}) != key(20, maker, herdr.Process{PID: 22, Name: "ld"}) {
		t.Error("a build's children make it another command")
	}
	for why, other := range map[string]string{
		"another group":                key(12, herdr.Process{PID: 12, Name: "vim"}),
		"another program in its place": key(11, herdr.Process{PID: 11, Name: "less"}),
		"no job control":               key(10, shell, vim),
	} {
		if other == key(11, vim) {
			t.Errorf("%s reads as the same command", why)
		}
	}
	if key(10, shell, vim) == key(10, shell, herdr.Process{PID: 12, Name: "vim"}) {
		t.Error("without job control, the same editor started again reads as the same command")
	}
}
