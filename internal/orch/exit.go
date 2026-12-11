// Ending an agent (DESIGN.md 7.5): the one way crowsnest makes an agent exit, for the standing
// agents' restarts and for job agents alike. Typing /exit is not enough to count on:
//
//   - Claude can put up a dialog on its way out. The one crowsnest knows, "Feedback drafts", is
//     answered "Not now" (never either Send: that is the human's decision), and only here, where
//     crowsnest's own exit brought it up.
//   - Whatever is on the screen may already be a dialog, where "/exit" and its Enter would pick
//     an option. The screen is read first, and nothing is typed into a dialog.
//   - An agent that still does not leave is at something crowsnest does not know. Its pane is
//     marked, and Prompt types nothing there until Claude's input box is back (ExitStuck).

package orch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jclement/crowsnest/internal/fleet"
	"github.com/jclement/crowsnest/internal/herdr"
)

const (
	// exitPollInterval is how often an exiting agent's pane is looked at.
	exitPollInterval = 250 * time.Millisecond
	// feedbackRepeat is how long the same screen is left alone after a key, so one slow redraw
	// is not answered twice. A second draft is a different screen and is answered at once.
	feedbackRepeat = 3 * time.Second
	// escSettle lets a dialog close after Esc before the screen is read again.
	escSettle = 300 * time.Millisecond
)

// ErrStillRunning is EndAgent's answer when the agent did not exit.
var ErrStillRunning = errors.New("the agent did not exit")

// Ending is one agent to end. Client, PaneID and AtShell are required.
type Ending struct {
	Client herdr.Client
	PaneID string
	// Blocked is herdr's view before the exit: the agent is at a dialog.
	Blocked bool
	// AtShell reports whether the pane is back at a bare shell.
	AtShell func(ctx context.Context) bool
	Wait    time.Duration // for the shell, after /exit and again after Ctrl+C
	Logger  *slog.Logger
	Now     func() time.Time
}

// EndAgent ends the agent and waits for its shell: Esc if a dialog is up, /exit if that is safe
// to type, "Not now" to Claude's feedback dialog, and Ctrl+C twice if it is still there. It holds
// the pane's typing lock throughout, so no message is typed into an exiting agent. On
// ErrStillRunning the pane is marked (ExitStuck).
func EndAgent(ctx context.Context, e Ending) error {
	unlock, err := lockPane(ctx, e.Client, e.PaneID)
	if err != nil {
		return err
	}
	defer unlock()
	if e.safeToType(ctx) {
		callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
		var err error
		if IsSandboxPane(e.Client, e.PaneID) {
			err = e.Client.PaneRun(callCtx, e.PaneID, "/exit") // herdr's agent verbs refuse it (sandboxpanes.go)
		} else {
			_, err = e.Client.AgentPrompt(callCtx, e.PaneID, "/exit", nil)
		}
		if err != nil && !herdr.IsNotFound(err) {
			e.Logger.Warn("typing /exit", "pane", e.PaneID, "err", err)
		}
		cancel()
	}
	var answers feedbackAnswers
	gone, err := e.waitGone(ctx, &answers)
	if err == nil && !gone {
		e.interrupt(ctx)
		gone, err = e.waitGone(ctx, &answers)
	}
	if gone {
		ClearExitStuck(e.Client, e.PaneID)
		return nil
	}
	MarkExitStuck(e.Client, e.PaneID)
	if err != nil {
		return fmt.Errorf("pane %s: %w: %w", e.PaneID, ErrStillRunning, err)
	}
	return fmt.Errorf("pane %s: %w", e.PaneID, ErrStillRunning)
}

// safeToType reports whether /exit may be typed: the screen was read and shows no dialog, after
// an Esc if there was one. Claude's feedback dialog gets no Esc: the agent is already on its way
// out, and waitGone answers it.
func (e Ending) safeToType(ctx context.Context) bool {
	screen, err := readScreen(ctx, e.Client, e.PaneID)
	if err != nil || screen.dialog.Feedback {
		return false
	}
	if e.Blocked || screen.dialog.Present {
		keyCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
		_ = AgentKeys(keyCtx, e.Client, e.PaneID, []string{"esc"})
		cancel()
		time.Sleep(escSettle)
		if screen, err = readScreen(ctx, e.Client, e.PaneID); err != nil {
			return false
		}
	}
	return !screen.dialog.Present && (screen.draft.InputFound || !exitMarked(e.Client, e.PaneID))
}

// waitGone polls until the pane is at its shell, answering the feedback dialog meanwhile. False
// with no error means the wait ran out.
func (e Ending) waitGone(ctx context.Context, answers *feedbackAnswers) (bool, error) {
	deadline := e.Now().Add(e.Wait)
	for {
		if e.AtShell(ctx) {
			return true, nil
		}
		if e.Now().After(deadline) {
			return false, nil
		}
		if screen, err := readScreen(ctx, e.Client, e.PaneID); err == nil && answers.answer(ctx, e.Client, e.PaneID, screen) {
			e.Logger.Info("answered Claude's feedback dialog while it exits: Not now", "pane", e.PaneID)
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(exitPollInterval):
		}
	}
}

func (e Ending) interrupt(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
	defer cancel()
	for range 2 {
		_ = e.Client.PaneSendKeys(ctx, e.PaneID, []string{"ctrl+c"})
		time.Sleep(300 * time.Millisecond)
	}
}

// feedbackAnswers remembers the last key sent to the feedback dialog.
type feedbackAnswers struct {
	hash string
	at   time.Time
}

// answer takes one step towards "Not now" if screen shows the feedback dialog, and reports
// whether it pressed Enter. Enter is sent only to a screen that shows "Not now" selected;
// otherwise the cursor moves one option and the next look decides, so a dropped key or a menu
// in another order cannot end on a Send option.
func (a *feedbackAnswers) answer(ctx context.Context, client herdr.Client, paneID string, screen screenRead) bool {
	if !screen.dialog.Feedback || (screen.hash == a.hash && time.Since(a.at) < feedbackRepeat) {
		return false
	}
	for _, option := range screen.dialog.Options {
		if option.Label != fleet.FeedbackNotNow || len(option.Keys) == 0 {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
		defer cancel()
		// The pane, not the agent: herdr may already have let go of an exiting agent.
		err := client.PaneSendKeys(ctx, paneID, option.Keys[:1])
		a.hash, a.at = screen.hash, time.Now()
		return err == nil && option.Selected
	}
	return false
}

// ---- Panes whose agent did not exit --------------------------------------------------------

var (
	exitStuckMu sync.Mutex
	exitStuck   = map[paneTypistKey]bool{}
)

// MarkExitStuck records that the pane's agent was asked to exit and did not.
func MarkExitStuck(client herdr.Client, paneID string) {
	exitStuckMu.Lock()
	defer exitStuckMu.Unlock()
	exitStuck[paneTypistKey{client: client, pane: paneID}] = true
}

// ClearExitStuck forgets that: the agent left, or another is started in the pane.
func ClearExitStuck(client herdr.Client, paneID string) {
	exitStuckMu.Lock()
	defer exitStuckMu.Unlock()
	delete(exitStuck, paneTypistKey{client: client, pane: paneID})
}

func exitMarked(client herdr.Client, paneID string) bool {
	exitStuckMu.Lock()
	defer exitStuckMu.Unlock()
	return exitStuck[paneTypistKey{client: client, pane: paneID}]
}

// ExitStuck reports whether the pane's agent was asked to exit, did not, and is still not back at
// its input box. Seeing the box with no dialog clears the mark. An unreadable screen keeps it.
func ExitStuck(ctx context.Context, client herdr.Client, paneID string) bool {
	if !exitMarked(client, paneID) {
		return false
	}
	screen, err := readScreen(ctx, client, paneID)
	return err != nil || stillStuck(client, paneID, screen)
}

// stillStuck is ExitStuck for a screen already read.
func stillStuck(client herdr.Client, paneID string, screen screenRead) bool {
	if !exitMarked(client, paneID) {
		return false
	}
	if screen.dialog.Present || !screen.draft.InputFound {
		return true
	}
	ClearExitStuck(client, paneID)
	return false
}

// ---- A standing agent's unfinished exit ----------------------------------------------------

// kvExiting is the pane in which crowsnest asked the agent to exit, from before /exit until the
// agent is gone (or back at its input box), so a crowsnest restarted in between still knows.
const kvExiting = "orchestrator.exiting"

// exitDetail is the reason shown for an agent that did not exit.
func (o *Orchestrator) exitDetail() string {
	return "crowsnest asked " + o.agentName() + " to exit so it could restart it, and it did not: something in its terminal is waiting for an answer. " +
		"Open its terminal and answer it. Nothing is typed there meanwhile; once Claude has exited, crowsnest starts it again on the same conversation."
}

// stop ends a running agent and waits for its pane to show a shell.
func (o *Orchestrator) stop(ctx context.Context, agent herdr.Agent) error {
	if err := o.opts.KV.SetKV(ctx, o.kvKey(kvExiting), agent.PaneID); err != nil {
		o.opts.Logger.Warn("recording that the agent is being stopped", "agent", o.agentName(), "err", err)
	}
	err := EndAgent(ctx, Ending{
		Client: o.opts.Client, PaneID: agent.PaneID, Blocked: agent.AgentStatus == herdr.StatusBlocked,
		AtShell: func(ctx context.Context) bool { return o.atShell(ctx, agent.PaneID) },
		Wait:    o.opts.ShellWait, Logger: o.opts.Logger, Now: o.opts.Now,
	})
	if err != nil {
		return fmt.Errorf("stopping %s: %w", o.agentName(), err)
	}
	o.forgetExit(ctx)
	return nil
}

// forgetExit drops the record of an exit: it is over.
func (o *Orchestrator) forgetExit(ctx context.Context) {
	pane, err := o.opts.KV.GetKV(ctx, o.kvKey(kvExiting))
	if err != nil || pane == "" {
		return
	}
	ClearExitStuck(o.opts.Client, pane)
	if err := o.opts.KV.DeleteKV(ctx, o.kvKey(kvExiting)); err != nil {
		o.opts.Logger.Warn("forgetting that the agent was being stopped", "agent", o.agentName(), "err", err)
	}
}

// followExit looks after a live agent whose exit is unfinished, and reports whether there is one.
// herdr calls such an agent idle, so its word is not followed: that hid a failed restart two
// seconds after it was reported, and messages were then typed into the dialog. The feedback
// dialog is answered here too, since it came up for crowsnest's exit. The agent's input box means
// it stayed, and is an ordinary agent again.
func (o *Orchestrator) followExit(ctx context.Context, agent herdr.Agent) bool {
	pane, err := o.opts.KV.GetKV(ctx, o.kvKey(kvExiting))
	if err != nil || pane == "" {
		return false
	}
	if pane != agent.PaneID {
		o.forgetExit(ctx) // it runs somewhere else now
		return false
	}
	MarkExitStuck(o.opts.Client, pane)
	if screen, err := readScreen(ctx, o.opts.Client, pane); err == nil {
		if !stillStuck(o.opts.Client, pane, screen) {
			o.forgetExit(ctx)
			return false
		}
		o.exitAnswers.answer(ctx, o.opts.Client, pane, screen)
	}
	o.update(func(s *Status) { s.State, s.Detail, s.PaneID = StateNeedsTerminal, o.exitDetail(), pane })
	return true
}
