// Leads manage their jobs (j_66 item 1). Jeff, 2026-12-03: "i feel like a lot of stuff is getting
// stuck … allow leads to manage jobs". A job held for the human because its review objected, its
// reviewer was cancelled or its check failed waited for him even when the project's lead could
// have dealt with it. Now a standing agent may act on a job, through `job_manage` (MCP) and
// `crowsnest job manage` (the socket's POST /jobs/{id}/manage):
//
//   - cancel: stop a live job. Its pane, worktree and branch are kept, as for the human's Cancel.
//   - close: settle a held job (needs_you because its review objects or could not run, or its
//     check failed). A branch already in its base is recorded merged and torn down (merged.go,
//     nothing lost); anything else is cancelled with its worktree and branch kept, so the human
//     still lands or discards the unmerged work.
//   - retry_review: run the review again, now (a reviewer that failed, was cancelled, or is stuck;
//     a review that objected), optionally with another engine (claude, codex, agy). A stuck
//     reviewer of the round is cancelled first.
//   - recheck: run crowsnest's check again, as the human's "Run the check again".
//
// Who may: decided on the caller's token, never a parameter. A project's lead manages its own
// project's jobs; the orchestrator, the front door that escalations reach, manages any job; a job's
// own agent manages none (it has done, fail and its children's results, as before), and a caller
// with no token manages none. Landing stays the human's: none of these merges, pushes or deletes
// unmerged work, and none marks a job done over an objecting review or a failing check (close
// cancels; retry_review and recheck only start crowsnest's own gates again). Every action needs a
// reason, and is on the job's timeline with who did it and why (EventManage).

package jobs

import (
	"context"
	"fmt"
	"strings"

	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/store"
)

// Manage actions.
const (
	ManageCancel      = "cancel"
	ManageClose       = "close"
	ManageRetryReview = "retry_review"
	ManageRecheck     = "recheck"
)

// LiftAgent names a standing agent lifting a hold on the timeline (the lead or the orchestrator
// acting through Manage); the hold table's lifters stay human and crowsnest.
const LiftAgent Lifter = "lead"

// ManageInput is POST /jobs/{id}/manage.
type ManageInput struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
	// Engine is retry_review's reviewer engine: claude, codex or agy ("" keeps the job's own).
	Engine string `json:"engine,omitempty"`
}

// ManageResult says what was done.
type ManageResult struct {
	Job Job    `json:"job"`
	Did string `json:"did"`
}

// ValidManageAction reports whether action is one Manage knows.
func ValidManageAction(action string) bool {
	switch action {
	case ManageCancel, ManageClose, ManageRetryReview, ManageRecheck:
		return true
	}
	return false
}

// Manage runs a standing agent's action on job id (see the file comment).
func (s *Service) Manage(ctx context.Context, id string, caller questions.Caller, input ManageInput) (ManageResult, error) {
	action := strings.TrimSpace(input.Action)
	reason := oneLine(strings.TrimSpace(input.Reason), 500)
	engine := strings.TrimSpace(input.Engine)
	if !ValidManageAction(action) {
		return ManageResult{}, invalid("unknown action %q: give cancel, close, retry_review or recheck", action)
	}
	if reason == "" {
		return ManageResult{}, invalid("a reason is required: it goes on the job's timeline for the human")
	}
	if engine != "" && action != ManageRetryReview {
		return ManageResult{}, invalid("engine applies only to retry_review")
	}
	detail, err := s.Get(ctx, id)
	if err != nil {
		return ManageResult{}, err
	}
	by, err := s.mayManage(caller, detail.Job)
	if err != nil {
		return ManageResult{}, err
	}
	act := actor{by: by, reason: reason}
	switch action {
	case ManageCancel:
		job, err := s.cancelAs(ctx, id, act)
		if err != nil {
			return ManageResult{}, err
		}
		return ManageResult{Job: job, Did: "Cancelled. Its agent's pane, worktree and branch are kept; only the human discards unmerged work."}, nil
	case ManageClose:
		return s.closeAs(ctx, detail.Job, act)
	case ManageRetryReview:
		return s.retryReviewAs(ctx, detail.Job, engine, act)
	default:
		job, err := s.recheckAs(ctx, id, act)
		if err != nil {
			return ManageResult{}, err
		}
		return ManageResult{Job: job, Did: "crowsnest is running the check again; its result moves the job on."}, nil
	}
}

// actor is who acts on a job and why: the human ("you", no reason) or a standing agent.
type actor struct {
	by     string
	reason string
}

func (a actor) human() bool { return a.by == "" || a.by == "you" }

// words is "you" or "lead-x (why: …)" for a timeline summary.
func (a actor) words() string {
	if a.human() {
		return "you"
	}
	return a.by + " (why: " + a.reason + ")"
}

func (a actor) lifter() Lifter {
	if a.human() {
		return LiftHuman
	}
	return LiftAgent
}

func (a actor) detail(extra map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range extra {
		out[k] = v
	}
	if !a.human() {
		out["by"], out["reason"] = a.by, a.reason
	}
	return out
}

// mayManage says whether caller may manage job, and names it for the timeline. Only a standing
// agent may: the orchestrator any job, a lead its own project's.
func (s *Service) mayManage(caller questions.Caller, job Job) (string, error) {
	if caller.PaneID == "" {
		return "", invalid("only a project's lead or the orchestrator may manage jobs (no valid CROWSNEST_TOKEN came with this request); the human uses the web app")
	}
	agent, ok := s.standingOf(caller.PaneID)
	switch {
	case !ok && caller.JobID != "":
		return "", invalid("you hold job %s: a job's agent does not manage other jobs; tell your lead or ask the human", caller.JobID)
	case !ok:
		return "", invalid("only a project's lead or the orchestrator may manage jobs")
	case agent.ProjectID != 0 && agent.ProjectID != job.ProjectID:
		return "", invalid("job %s is not in your project; a lead manages only its own project's jobs", job.ID)
	}
	return agent.Name, nil
}

// cancelAs is Cancel on someone's behalf (the human's Cancel is cancelAs "you").
func (s *Service) cancelAs(ctx context.Context, id string, act actor) (Job, error) {
	job, err := s.mutate(ctx, id, func(r *store.JobRecord, c *change) error {
		if State(r.State).Terminal() {
			return invalid("job %s is already %s", id, r.State)
		}
		r.State, r.Stuck, r.Cause, r.CauseDetail, r.RetryAt = string(StateCancelled), false, "", "", zeroTime
		kind := EventState
		if !act.human() {
			kind = EventManage
		}
		summary := "Cancelled by you (Esc sent to the agent)"
		if !act.human() {
			summary = "Cancelled by " + act.words() + " (Esc sent to the agent)"
		}
		c.event(kind, summary, act.detail(map[string]any{"action": ManageCancel}))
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

// closeAs settles a held job: merged branches are recorded and torn down; anything else is
// cancelled with its worktree and branch kept for the human.
func (s *Service) closeAs(ctx context.Context, job Job, act actor) (ManageResult, error) {
	if job.ReviewOf != "" {
		return ManageResult{}, invalid("job %s is a reviewer; use cancel, or retry_review on %s", job.ID, job.ReviewOf)
	}
	held := job.State == StateNeedsYou && (job.Cause == CauseReview || job.Cause == CauseCheck)
	finished := job.State.Terminal() && job.WorktreeBranch != "" && job.LandState == "" && job.TornDownAt == nil
	if !held && !finished {
		return ManageResult{}, invalid("job %s is %s: close settles a job held for its review or check, or a finished one with its branch undecided; use cancel to stop a live job", job.ID, describeState(job))
	}
	if settled, ok := s.settleIfMerged(ctx, job.ID, act.by); ok {
		_ = s.Journal(ctx, job.ID, EventManage, "Closed by "+act.words()+": its branch was already merged", act.detail(map[string]any{"action": ManageClose}))
		return ManageResult{Job: settled, Did: "Its branch was already in " + job.BaseBranch + ": recorded merged and torn down (anything uncommitted keeps the worktree; the job says so)."}, nil
	}
	if finished {
		return ManageResult{}, invalid("job %s is %s and its branch %s holds work that is not merged: only the human lands or discards it", job.ID, job.State, job.WorktreeBranch)
	}
	cancelled, err := s.cancelAs(ctx, job.ID, actor{by: act.by, reason: "closed: " + act.reason})
	if err != nil {
		return ManageResult{}, err
	}
	return ManageResult{Job: cancelled, Did: "Cancelled. Its branch " + job.WorktreeBranch + " is not merged, so its worktree and branch are kept: the human lands or discards them."}, nil
}

func describeState(job Job) string {
	if job.Cause != CauseNone {
		return string(job.State) + " (" + string(job.Cause) + ")"
	}
	return string(job.State)
}

// retryReviewAs runs job's review again: from needs_you (the review objected or could not run),
// or in review with a reviewer that is stuck (it is cancelled first).
func (s *Service) retryReviewAs(ctx context.Context, job Job, engine string, act actor) (ManageResult, error) {
	switch engine {
	case "", EngineClaude, EngineCodex, EngineAgy:
	default:
		return ManageResult{}, invalid("unknown reviewer engine %q: give claude, codex or agy", engine)
	}
	if job.ReviewOf != "" {
		return ManageResult{}, invalid("job %s is a reviewer; retry the review of %s", job.ID, job.ReviewOf)
	}
	if job.WorktreeBranch == "" || job.WorkDir == "" {
		return ManageResult{}, invalid("job %s did not run in a worktree, so it has no review", job.ID)
	}
	var restart bool
	updated, err := s.mutate(ctx, job.ID, func(r *store.JobRecord, c *change) error {
		use := engine
		if use == "" {
			use = s.reviewEngine(*r)
		}
		if use == "" {
			return invalid("job %s has no reviewer configured; give an engine (claude, codex or agy)", job.ID)
		}
		switch {
		case State(r.State) == StateNeedsYou && hasHold(*r, HoldReview):
			liftHoldLocked(r, c, HoldReview, act.lifter(), nil)
			s.placeHoldLocked(r, c, HoldReviewing, "a review round runs again ("+act.by+" asked)", "")
		case State(r.State) == StateInReview && hasHold(*r, HoldReviewing) && r.AcceptState != AcceptChecking:
			restart = true
		default:
			return invalid("job %s is %s: retry_review applies to a job held after its review, or one whose review is running", job.ID, r.State)
		}
		if r.ReviewRound == 0 {
			r.ReviewRound = 1
		}
		r.Reviewer, r.ReviewVerdict = use, ""
		s.markProgressLocked(r) // the reconciler's grace counts from here
		c.event(EventManage, fmt.Sprintf("Review retried by %s with %s (round %d)", act.words(), use, r.ReviewRound),
			act.detail(map[string]any{"action": ManageRetryReview, "engine": use}))
		return nil
	})
	if err != nil {
		return ManageResult{}, err
	}
	if restart {
		s.cancelRoundReviewers(ctx, updated.ID, updated.ReviewRound)
	}
	s.startReview(ctx, updated, updated.Reviewer)
	return ManageResult{Job: s.jobNow(ctx, job.ID, updated), Did: "A new reviewer (" + updated.Reviewer + ") is reviewing it; its verdict moves the job on as usual."}, nil
}

// cancelRoundReviewers cancels the live reviewers of a round without applying their outcome: a
// new reviewer for the same round replaces them (reconcileReview follows the newest of a round).
func (s *Service) cancelRoundReviewers(ctx context.Context, id string, round int) {
	reviewers, err := s.opts.Store.ListReviewJobs(ctx, mustParse(id))
	if err != nil {
		return
	}
	for _, record := range reviewers {
		if State(record.State).Terminal() || record.ReviewRound != round {
			continue
		}
		reviewer, err := s.mutate(ctx, FormatID(record.ID), func(r *store.JobRecord, c *change) error {
			if State(r.State).Terminal() {
				return errSkip
			}
			r.State, r.Stuck, r.Cause, r.CauseDetail = string(StateCancelled), false, "", ""
			c.event(EventState, "Cancelled: the review of "+id+" was retried with a new reviewer", nil)
			return nil
		})
		if err != nil {
			continue
		}
		if !s.cancelEffect(reviewer.ID) {
			s.interrupt(ctx, reviewer.PaneID)
		}
		if record.PaneID != "" {
			_ = s.stopAgent(ctx, record.PaneID, record.AgentName)
		}
	}
}
