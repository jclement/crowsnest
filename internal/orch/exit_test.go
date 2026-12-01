// Ending an agent that puts something up on its way out (exit.go): the failed restart of
// 2026-12-01, where a lead stopped at Claude's feedback dialog, was shown as idle two seconds
// later, and had messages typed into the dialog.

package orch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/fleet"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/herdr/fake"
	"github.com/jclement/crowsnest/internal/transcript"
)

// unknownExitScreen is a made-up dialog no detector knows.
const unknownExitScreen = "  Before you go\n\n  Something new wants an answer.\n\n  ❯ Share everything\n    Leave\n"

func feedbackScreen(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "fleet", "testdata", "screens", "claude_2.1.332_feedback_drafts.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// feedbackMenu plays the dialog: up and down move the cursor, Enter picks. It records each pick
// and draws the next screen, or exits the agent when none is left.
type feedbackMenu struct {
	mu      sync.Mutex
	screens []string // still to come
	picked  []string
}

func (m *feedbackMenu) play(f *fake.Fake, pane string, keys []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	read, err := f.PaneRead(context.Background(), pane, herdr.ReadOptions{Source: herdr.SourceVisible})
	if err != nil {
		return
	}
	dialog := fleet.DetectDialog(read.Text)
	if !dialog.Feedback {
		return
	}
	at := slices.IndexFunc(dialog.Options, func(o fleet.DialogOption) bool { return o.Selected })
	for _, key := range keys {
		switch key {
		case "up", "down":
			to := max(at-1, 0)
			if key == "down" {
				to = min(at+1, len(dialog.Options)-1)
			}
			_ = f.SetScreen(pane, moveCursor(read.Text, dialog.Options[at].Label, dialog.Options[to].Label), "")
			at = to
		case "Enter":
			m.picked = append(m.picked, dialog.Options[at].Label)
			if len(m.screens) == 0 {
				_ = f.ExitAgent(pane)
				return
			}
			_ = f.SetScreen(pane, m.screens[0], "")
			m.screens = m.screens[1:]
		}
	}
}

func (m *feedbackMenu) picks() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.picked)
}

func moveCursor(screen, from, to string) string {
	screen = strings.Replace(screen, "❯ "+from, "  "+from, 1)
	return strings.Replace(screen, "  "+to, "❯ "+to, 1)
}

// idleRig is a started agent at its empty input box, with a conversation to resume.
func idleRig(t *testing.T, f *fake.Fake, adjust ...func(*Options)) (*testRig, Status) {
	t.Helper()
	rig := newRig(t, f, adjust...)
	first, err := rig.orch.Ensure(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	path := transcript.Path(rig.claude, rig.opts.Dir, first.SessionID)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, []byte("{}\n"), 0o600)
	_ = f.SetStatus(first.PaneID, herdr.StatusIdle)
	_ = f.SetScreen(first.PaneID, fleet.StripANSI(emptyInput), emptyInput)
	return rig, first
}

func exitsTyped(f *fake.Fake) int {
	count := 0
	for _, prompt := range f.Prompts() {
		if prompt.Text == "/exit" {
			count++
		}
	}
	return count
}

func TestRestartAnswersTheFeedbackDialogNotNow(t *testing.T) {
	screen := feedbackScreen(t)
	second := strings.Replace(screen, "tidied a folder", "renamed a file", 1)
	for name, tc := range map[string]struct {
		first string
		more  []string
	}{
		"one draft":                      {first: screen},
		"two drafts":                     {first: screen, more: []string{second}},
		"the cursor is on a Send option": {first: moveCursor(screen, "Not now", "Send feedback with transcript")},
	} {
		t.Run(name, func(t *testing.T) {
			f := fake.New()
			rig, first := idleRig(t, f, func(o *Options) { o.ShellWait = 5 * time.Second })
			menu := &feedbackMenu{screens: tc.more}
			f.OnKeys(menu.play)
			f.HoldExit(first.PaneID, tc.first)
			status, err := rig.orch.Restart(context.Background())
			if err != nil || startsWithResume(f) != 1 {
				t.Fatalf("not restarted: %+v, %v", status, err)
			}
			picks := menu.picks()
			if len(picks) != 1+len(tc.more) {
				t.Fatalf("picked %q", picks)
			}
			for _, pick := range picks {
				if pick != fleet.FeedbackNotNow {
					t.Fatalf("picked %q: only Not now is crowsnest's to pick", picks)
				}
			}
		})
	}
}

// Restart on a pane already at the dialog: "/exit" and its Enter would have picked an option.
func TestRestartOfAnAgentAlreadyAtTheDialogTypesNothing(t *testing.T) {
	f := fake.New()
	rig, first := idleRig(t, f, func(o *Options) { o.ShellWait = 5 * time.Second })
	menu := &feedbackMenu{}
	f.OnKeys(menu.play)
	_ = f.SetScreen(first.PaneID, feedbackScreen(t), "")
	if _, err := rig.orch.Restart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if exitsTyped(f) != 0 || !slices.Equal(menu.picks(), []string{fleet.FeedbackNotNow}) || startsWithResume(f) != 1 {
		t.Fatalf("typed /exit %d times, picked %q, %d resumes", exitsTyped(f), menu.picks(), startsWithResume(f))
	}
}

// A dialog the human's own /exit brought up is theirs: shown, never answered.
func TestWatchLeavesTheHumansFeedbackDialog(t *testing.T) {
	f := fake.New()
	rig, first := idleRig(t, f)
	_ = f.SetScreen(first.PaneID, feedbackScreen(t), "")
	rig.orch.Watch(context.Background())
	if keys := f.SentKeys(); len(keys) != 0 {
		t.Fatalf("pressed %v", keys)
	}
	var blocked *BlockedError
	if _, err := Prompt(context.Background(), f, first.PaneID, PromptRequest{Text: "hello"}); !errors.As(err, &blocked) {
		t.Fatalf("a message went into the dialog: %v", err)
	}
}

func TestFailedExitStaysNeedsTerminalAndIsNotTypedInto(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	rig, first := idleRig(t, f)
	f.HoldExit(first.PaneID, unknownExitScreen)
	if status, err := rig.orch.Restart(ctx); !errors.Is(err, ErrStillRunning) || status.State != StateNeedsTerminal {
		t.Fatalf("restart: %+v, %v", status, err)
	}
	typed := len(f.Prompts())

	refused := func(when string, o *Orchestrator) {
		t.Helper()
		// herdr goes on calling it idle; the watch must not.
		o.Watch(ctx)
		if s := o.Status(); s.State != StateNeedsTerminal || !strings.Contains(s.Detail, "did not") || s.PaneID != first.PaneID {
			t.Fatalf("%s: %+v", when, s)
		}
		var blocked *BlockedError
		for _, force := range []bool{false, true} {
			if _, err := Prompt(ctx, f, first.PaneID, PromptRequest{Text: "hello", ForceOverDraft: force}); !errors.As(err, &blocked) {
				t.Fatalf("%s (force %v): %v", when, force, err)
			}
		}
	}
	refused("after the failure", rig.orch)

	// Another Restart does not type /exit into it either.
	if _, err := rig.orch.Restart(ctx); !errors.Is(err, ErrStillRunning) {
		t.Fatalf("second restart: %v", err)
	}
	if len(f.Prompts()) != typed {
		t.Fatalf("typed into the dialog: %+v", f.Prompts()[typed:])
	}

	// A restarted crowsnest has only the stored record.
	ClearExitStuck(f, first.PaneID)
	again := New(rig.opts)
	if _, err := again.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	refused("after crowsnest restarted", again)

	// The human answers it, Claude exits, and the watch brings it back on the same conversation.
	if err := f.ExitAgent(first.PaneID); err != nil {
		t.Fatal(err)
	}
	again.Watch(ctx)
	if startsWithResume(f) != 1 || again.Status().State == StateNeedsTerminal || exitMarked(f, first.PaneID) {
		t.Fatalf("not brought back: %+v, %d resumes", again.Status(), startsWithResume(f))
	}
}

func TestAgentThatStaysIsOrdinaryAgain(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	rig, first := idleRig(t, f)
	f.HoldExit(first.PaneID, unknownExitScreen)
	if _, err := rig.orch.Restart(ctx); !errors.Is(err, ErrStillRunning) {
		t.Fatal(err)
	}
	_ = f.SetScreen(first.PaneID, fleet.StripANSI(emptyInput), emptyInput) // the human chose to stay
	rig.orch.Watch(ctx)
	if s := rig.orch.Status(); s.State != StateIdle || s.Detail != "" {
		t.Fatalf("status %+v", s)
	}
	if _, err := Prompt(ctx, f, first.PaneID, PromptRequest{Text: "hello"}); err != nil {
		t.Fatalf("send refused: %v", err)
	}
}
