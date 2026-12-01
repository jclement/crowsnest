// What the browser does to a job (DESIGN.md section 10): message its agent, cancel it, nudge it,
// resume it after it stuck; plus the questions hook (a question asked or settled under a job)
// and NudgeIfDue, the entry point M8's herdr-side backstop calls for agents without hooks.

package jobs

import (
	"context"
	"errors"
	"fmt"
	"github.com/jclement/crowsnest/internal/engines"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/store"
)

// ErrNoAgent means the job has no agent to talk to (not launched yet, or finished).
var ErrNoAgent = errors.New("the job has no agent to talk to yet")

// MessageInput is POST /jobs/{id}/message.
type MessageInput struct {
	Text           string `json:"text"`
	ForceOverDraft bool   `json:"force_over_draft"`
}

// Message types the human's text into the job's agent under a header, and journals it. A human
// message counts as new input: it resets the nudge streak. Errors are orch's (BlockedError,
// DraftError) so the API can answer them like a Chat send.
func (s *Service) Message(ctx context.Context, id string, input MessageInput) (orch.PromptResult, error) {
	text := strings.TrimSpace(input.Text)
	if text == "" {
		return orch.PromptResult{}, invalid("text is required")
	}
	detail, err := s.Get(ctx, id)
	if err != nil {
		return orch.PromptResult{}, err
	}
	if detail.PaneID == "" || s.opts.Herdr == nil {
		return orch.PromptResult{}, ErrNoAgent
	}
	result, err := orch.Prompt(ctx, s.opts.Herdr, detail.PaneID, orch.PromptRequest{
		Text: fmt.Sprintf("[crowsnest message %s] %s", detail.ID, text), ForceOverDraft: input.ForceOverDraft,
		ExpectAgent: detail.AgentName, // a reused pane id holding another agent is left alone (R2-I5)
	})
	if err != nil {
		return result, err
	}
	_, _ = s.mutate(ctx, id, func(r *store.JobRecord, c *change) error {
		r.NudgeStreak = 0
		if r.Stuck && Cause(r.Cause) == CauseUnresponsive {
			r.Stuck, r.Cause, r.CauseDetail = false, "", ""
		}
		if liftHoldLocked(r, c, HoldReview, LiftHuman, nil) {
			// A message is the human's decision to send the job back after its review (R5-C07):
			// it runs again, and its next done is accepted (the reviewer's verdict stays on it).
			c.event(EventReview, "You sent it back to the builder after its review", nil)
		}
		c.event(EventMessage, "You: "+oneLine(text, 200), nil)
		return nil
	})
	return result, nil
}

// Cancel stops the job: cancelled first, which takes the claim from any step acting on it (a
// restart, a retry, a brief: none of them types or starts anything after that, R2-C08), then Esc
// to interrupt the agent's turn. The pane and agent are left alone (the human may want to look),
// never killed.
func (s *Service) Cancel(ctx context.Context, id string) (Job, error) {
	job, err := s.mutate(ctx, id, func(r *store.JobRecord, c *change) error {
		if State(r.State).Terminal() {
			return invalid("job %s is already %s", id, r.State)
		}
		r.State, r.Stuck, r.Cause, r.CauseDetail, r.RetryAt = string(StateCancelled), false, "", "", zeroTime
		c.event(EventState, "Cancelled by you (Esc sent to the agent)", nil)
		return nil
	})
	if err != nil {
		return Job{}, err
	}
	// A step typing into the agent right now is stopped, and sends the Esc itself once it has
	// returned, so the interrupt comes after anything it typed (R2-C08 residual).
	if !s.cancelEffect(job.ID) {
		s.interrupt(ctx, job.PaneID)
	}
	s.afterSettled(ctx, job)
	return job, nil
}

// Nudge sends the nudge text by hand. It does not count against the automatic budget, and it
// clears an unresponsive flag (the human is giving it another go).
func (s *Service) Nudge(ctx context.Context, id string) (Job, error) {
	if s.opts.Herdr == nil {
		return Job{}, ErrNoAgent
	}
	cl, err := s.claimStep(ctx, id, opNudge, func(r *store.JobRecord, _ *change) error {
		if r.PaneID == "" {
			return ErrNoAgent
		}
		return nil
	})
	switch {
	case errors.Is(err, errClaimLost):
		detail, getErr := s.Get(ctx, id)
		if getErr != nil {
			return Job{}, getErr
		}
		return Job{}, invalid("job %s is already %s", id, detail.State)
	case errors.Is(err, errBusy):
		return Job{}, invalid("crowsnest is typing into job %s's agent right now; try again in a moment", id)
	case err != nil:
		return Job{}, err
	}
	detail, err := s.Get(ctx, id)
	if err != nil {
		s.finishQuietly(ctx, cl, nil)
		return Job{}, err
	}
	var sendErr error
	if err := s.effect(ctx, cl, detail.PaneID, func(ctx context.Context) {
		_, sendErr = orch.Prompt(ctx, s.opts.Herdr, detail.PaneID, orch.PromptRequest{Text: "[crowsnest nudge] " + NudgeText(detail.ID), ExpectAgent: detail.AgentName})
	}); err != nil {
		s.finishQuietly(ctx, cl, nil)
		return Job{}, err
	}
	if sendErr != nil && typedOutcome(orch.PromptResult{}, sendErr) == typedNo {
		s.finishQuietly(ctx, cl, nil)
		return Job{}, sendErr
	}
	return s.finish(ctx, cl, func(r *store.JobRecord, c *change) {
		r.Nudges++
		r.NudgeStreak = 0
		if r.Stuck && (Cause(r.Cause) == CauseUnresponsive || Cause(r.Cause) == CauseIdle) {
			r.Stuck, r.Cause, r.CauseDetail = false, "", ""
		}
		c.event(EventNudge, "Nudged by you", map[string]any{"manual": true})
	})
}

// Resume gets a stuck job moving: a due-or-not retry for a limit or API error, a restart for an
// agent that is gone, otherwise a nudge.
func (s *Service) Resume(ctx context.Context, id string) (Job, error) {
	detail, err := s.Get(ctx, id)
	if err != nil {
		return Job{}, err
	}
	if detail.State.Terminal() {
		return Job{}, invalid("job %s is already %s; give it again as a new job", id, detail.State)
	}
	if detail.PaneID == "" || s.opts.Herdr == nil {
		return Job{}, ErrNoAgent
	}
	switch {
	case detail.Stuck && (detail.Cause == CauseLimit || detail.Cause == CauseServerError):
		s.RetryNow(ctx, id)
	case !IsStanding(detail.AgentName) && s.gone(ctx, detail.PaneID):
		record, err := s.opts.Store.GetJob(ctx, mustParse(id))
		if err != nil {
			return Job{}, err
		}
		s.restart(ctx, record, true) // a manual resume clears the hourly budget
	default:
		return s.Nudge(ctx, id)
	}
	refreshed, err := s.Get(ctx, id)
	return refreshed.Job, err
}

// gone reports whether the agent in paneID is confirmed gone.
func (s *Service) gone(ctx context.Context, paneID string) bool {
	_, seen := s.observeAgent(ctx, paneID)
	return seen == livenessGone
}

func mustParse(id string) int64 {
	numeric, _ := ParseID(id)
	return numeric
}

// NudgeIfDue is for M8's herdr-side backstop (agents without hooks: Codex, a failed hook, a
// session crowsnest did not start). The caller has seen the agent idle with an empty input box
// long enough, with job.LastStopAt as the Stop hook's mark at the time it looked. Under the lock
// this checks that no Stop hook has run since (one that did handled the stop, R2-C10), applies
// the same disposition rule and budget as the Stop hook, and claims the nudge.
//
// The budget is spent when the nudge is claimed, before anything is typed (R3-C06): a crash
// between typing and recording must not hand out the same nudge again, or crash after crash could
// nudge without end. A send that provably typed nothing (a dialog or a draft appeared) is
// refunded; a stale nudge claim found after a crash stays counted. It reports whether it nudged.
func (s *Service) NudgeIfDue(ctx context.Context, job orch.BackstopJob) (bool, error) {
	if s.opts.Herdr == nil {
		return false, nil
	}
	if s.heldWhilePaused(ctx, "backstop:"+job.ID, "a backstop nudge for "+job.ID) {
		return false, nil
	}
	var decision Decision
	var cl claim
	var spent budgetSpent
	graceStopped := false
	_, err := s.mutate(ctx, job.ID, func(r *store.JobRecord, c *change) error {
		if r.PaneID == "" || !r.LastStopAt.Equal(job.LastStopAt) {
			return errSkip
		}
		if held, _ := s.limitHeld(ctx, r.Engine); held {
			return errSkip // the fleet's usage limit holds every agent of this engine (6.17)
		}
		r.Turns++ // an agent without hooks ended a turn: what bounds it when spend is not measured (6.16)
		if s.budgetStopLocked(r, c) {
			// The step the human let it finish is over (R6-C06): the same once-per-stop grace
			// stop the Stop hook applies, before any nudge. Marking the stop handled keeps the
			// backstop from coming back to it.
			r.LastStopAt = s.opts.Now()
			graceStopped = true
			return nil
		}
		view := s.toJob(*r, c.questions.Open)
		decision = Decide(&view, c.questions.Open, StopInput{}, s.historyLocked(*r, c), s.opts.Now())
		switch {
		case decision.Escalate:
			s.applyDecisionLocked(r, c, decision, HookInput{})
			return nil
		case decision.Allow:
			return errSkip
		}
		if err := s.claimLocked(r, c, opNudge, nil, &cl); err != nil {
			return err
		}
		spent = budgetSpent{streak: r.NudgeStreak, nudges: r.Nudges, lastNudgeAt: r.LastNudgeAt}
		s.applyDecisionLocked(r, c, decision, HookInput{})
		spent.at = r.LastNudgeAt
		return nil
	})
	switch {
	case errors.Is(err, errSkip), errors.Is(err, errBusy), errors.Is(err, errClaimLost):
		return false, nil
	case err != nil:
		return false, err
	case decision.Allow, graceStopped:
		return false, nil
	}
	detail, err := s.Get(ctx, job.ID)
	if err == nil {
		err = s.holds(ctx, cl)
	}
	if err != nil {
		s.finishQuietly(ctx, cl, spent.refund)
		if errors.Is(err, errClaimLost) {
			return false, nil
		}
		return false, err
	}
	if why := s.continuationRefusal(ctx, job.ID); why != "" {
		s.finishQuietly(ctx, cl, spent.refund) // R7-C04: no nudge into a held job
		s.noteHeldContinuation(ctx, job.ID, "the backstop's nudge", why)
		return false, nil
	}
	var result orch.PromptResult
	var sendErr error
	if err := s.effect(ctx, cl, detail.PaneID, func(ctx context.Context) {
		result, sendErr = orch.Prompt(ctx, s.opts.Herdr, detail.PaneID, orch.PromptRequest{Text: "[crowsnest nudge] " + decision.Reason, ExpectAgent: detail.AgentName})
	}); err != nil {
		s.finishQuietly(ctx, cl, spent.refund)
		if errors.Is(err, errClaimLost) {
			return false, nil // cancelled or finished meanwhile: nothing to nudge
		}
		return false, err
	}
	outcome := typedOutcome(result, sendErr)
	if outcome == typedNo {
		s.finishQuietly(ctx, cl, spent.refund) // nothing typed: the budget is given back
		return false, nil
	}
	if _, err := s.finish(ctx, cl, func(_ *store.JobRecord, c *change) {
		if outcome == typedMaybe {
			c.event(EventNudge, "crowsnest lost track of that nudge's send; counted as given", nil)
		}
	}); err != nil && !errors.Is(err, errClaimLost) {
		return true, err
	}
	return true, nil
}

// budgetSpent is what a nudge took from the budget when it was claimed, so a send that provably
// typed nothing can give it back.
type budgetSpent struct {
	streak, nudges int
	lastNudgeAt    time.Time // before the nudge
	at             time.Time // the nudge's own mark
}

// refund gives the nudge back, unless something else has nudged since (then it stays spent).
func (b budgetSpent) refund(r *store.JobRecord, c *change) {
	if r.Nudges != b.nudges+1 || r.LastNudgeAt.Unix() != b.at.Unix() {
		return
	}
	r.Nudges, r.NudgeStreak, r.LastNudgeAt = b.nudges, b.streak, b.lastNudgeAt
	c.event(EventNudge, "That nudge could not be typed (a dialog or a draft); it is not counted", nil)
}

// ---- Questions -----------------------------------------------------------------------------

// QuestionChanged is called by the questions service (OnAsked / OnSettled) for a question asked
// under a job: it is journalled, and needs_you is re-derived (an answer returns a needs_you job
// to running).
func (s *Service) QuestionChanged(ctx context.Context, jobID, questionID, title, what string, wait bool) {
	if _, err := ParseID(jobID); err != nil {
		return
	}
	summary := ""
	switch what {
	case "asked":
		summary = "Asked " + questionID + ": " + oneLine(title, 160)
		if wait {
			summary += " (blocking)"
		}
	default:
		summary = questionID + " " + what
	}
	_, err := s.mutate(ctx, jobID, func(r *store.JobRecord, c *change) error {
		if what == "asked" && !State(r.State).Terminal() {
			s.markProgressLocked(r)
		}
		c.event(EventQuestion, summary, map[string]any{"question": questionID, "change": what})
		return nil
	})
	if err != nil && !errors.Is(err, ErrNotFound) {
		s.opts.Logger.Warn("recording a job's question", "job", jobID, "err", err)
	}
}

// RestartAgent is "restart with new instructions" (DESIGN.md 21.3): the job's agent exits (Esc,
// /exit, then Ctrl+C) and is started again in its pane on the same conversation (--resume when
// its transcript exists), with its start-up files, the prompt file and its instruction layers
// included, written afresh. It is a manual restart, so the hourly budget is cleared. A standing
// agent's job is refused: restart the orchestrator or the lead itself.
func (s *Service) RestartAgent(ctx context.Context, id string) (Job, error) {
	detail, err := s.Get(ctx, id)
	if err != nil {
		return Job{}, err
	}
	switch {
	case detail.State.Terminal():
		return Job{}, invalid("job %s is already %s", id, detail.State)
	case detail.PaneID == "" || s.opts.Herdr == nil:
		return Job{}, ErrNoAgent
	case IsStanding(detail.AgentName):
		return Job{}, invalid("job %s is held by %s; restart that agent itself", id, detail.AgentName)
	case engines.RescueRefusal(detail.Engine, engines.RescueRestart) != "":
		return Job{}, invalid("%s", engines.RescueRefusal(detail.Engine, engines.RescueRestart))
	}
	if err := s.stopAgent(ctx, detail.PaneID, detail.AgentName); err != nil {
		if errors.Is(err, orch.ErrStillRunning) {
			// The card says so until the agent has left (the tick then restarts it) or is back at
			// its input box (hasDialog).
			_, _ = s.mutate(context.WithoutCancel(ctx), id, func(r *store.JobRecord, c *change) error {
				markDialogLocked(r, c, "crowsnest asked the agent to exit so it could restart it, and it did not. Open its terminal and answer what it is waiting at; crowsnest restarts it once it has exited.")
				return nil
			})
		}
		return Job{}, err
	}
	_ = s.Journal(ctx, id, EventRestart, "Restarting the agent with the instructions as they are now", nil)
	record, err := s.opts.Store.GetJob(ctx, mustParse(id))
	if err != nil {
		return Job{}, err
	}
	s.restart(ctx, record, true)
	refreshed, err := s.Get(ctx, id)
	return refreshed.Job, err
}

// stopAgent ends the agent in paneID and waits for its shell, as the orchestrator's Restart does.
func (s *Service) stopAgent(ctx context.Context, paneID, agentName string) error {
	callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
	agent, err := s.opts.Herdr.AgentGet(callCtx, paneID)
	cancel()
	if err == nil && agent.Name != agentName {
		return invalid("the pane now holds %q, not this job's agent; nothing was stopped", agent.Name)
	}
	err = orch.EndAgent(ctx, orch.Ending{
		Client: s.opts.Herdr, PaneID: paneID, Blocked: err == nil && agent.AgentStatus == herdr.StatusBlocked,
		AtShell: func(ctx context.Context) bool { return s.atShell(ctx, paneID) },
		Wait:    s.opts.Launch.shellWait(), Logger: s.opts.Logger, Now: s.opts.Now,
	})
	if err != nil {
		return fmt.Errorf("%w: %w", invalid("the agent did not exit; something in its terminal is waiting for an answer. Open its terminal"), err)
	}
	return nil
}
