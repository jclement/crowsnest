package layout

import (
	"context"
	"errors"
	"testing"

	"github.com/jclement/crowsnest/internal/herdr"
)

// TestOpenTerminal: + Terminal opens a shell tab in the Space's folder, with no token, and reuses
// only an idle one it opened itself.
func TestOpenTerminal(t *testing.T) {
	r := newRig(t)
	alpha := r.project("Alpha", "alpha")
	if _, err := r.keeper.LeadPane(alpha)(r.ctx, r.dir("alpha"), map[string]string{"CROWSNEST_TOKEN": "lead"}); err != nil {
		t.Fatal(err)
	}
	home := ""
	for _, space := range r.keeper.OpenSpaces() {
		if space.Kind == KindProject {
			home = space.ID
		}
	}
	open := func(workspace string, agentPane func(context.Context, string) (bool, error)) TerminalOpened {
		t.Helper()
		opened, err := r.keeper.OpenTerminal(r.ctx, workspace, agentPane)
		if err != nil {
			t.Fatal(err)
		}
		return opened
	}
	first := open(home, nil)
	if first.Reused || first.Label != "terminal" {
		t.Fatalf("first: %+v", first)
	}
	pane, err := r.fake.PaneGet(r.ctx, first.PaneID)
	if err != nil || pane.Cwd != r.dir("alpha") || len(r.fake.PaneEnv(first.PaneID)) != 0 {
		t.Errorf("the terminal's pane %+v (env %v, %v)", pane, r.fake.PaneEnv(first.PaneID), err)
	}
	r.want("Alpha [lead, terminal]")

	// Idle: reused.
	if again := open(home, nil); !again.Reused || again.PaneID != first.PaneID {
		t.Errorf("an idle terminal is not reused: %+v", again)
	}
	// Something runs in it: a new one.
	if err := r.fake.SetProcesses(first.PaneID, herdr.Process{PID: 10, Name: "zsh"}, herdr.Process{PID: 11, Name: "vim"}); err != nil {
		t.Fatal(err)
	}
	busy := open(home, nil)
	if busy.Reused || busy.Label != "terminal 2" {
		t.Errorf("a busy terminal: %+v", busy)
	}
	// A pane crowsnest knows as an agent's is never reused, idle or not.
	agent := func(_ context.Context, pane string) (bool, error) { return pane == busy.PaneID, nil }
	if next := open(home, agent); next.Reused || next.Label != "terminal 3" {
		t.Errorf("an agent's pane was offered: %+v", next)
	}
	// A Space of the human's gets one too, where its first pane is.
	mine, _, _ := r.fake.AddWorkspace("mine", r.dir("elsewhere"))
	other := open(mine, nil)
	if pane, _ := r.fake.PaneGet(r.ctx, other.PaneID); pane.Cwd != r.dir("elsewhere") || other.Label != "terminal" {
		t.Errorf("the human's Space: %+v in %s", other, pane.Cwd)
	}
	if _, err := r.keeper.OpenTerminal(r.ctx, "w99", nil); !errors.Is(err, ErrNoSpace) {
		t.Errorf("a closed Space: %v", err)
	}
}
