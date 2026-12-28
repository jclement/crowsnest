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
//   - update_from_main: merge the job's base branch into its branch, in its worktree (update.go).
//
// Who may: decided on the caller's token, never a parameter. A project's lead manages its own
// project's jobs; the orchestrator, the front door that escalations reach, manages any job; a job's
// own agent manages none (it has done, fail and its children's results, as before), and a caller
// with no token manages none. Landing stays the human's: none of these merges, pushes or deletes
// unmerged work, and none marks a job done over an objecting review or a failing check (close
// cancels; retry_review and recheck only start crowsnest's own gates again; update_from_main
// commits a merge on the job's own branch only). Every action needs a
// reason, and is on the job's timeline with who did it and why (EventManage).

package jobs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/store"
)

// Manage actions.
const (
	ManageCancel      = "cancel"
	ManageClose       = "close"
	ManageRetryReview = "retry_review"
	ManageRecheck     = "recheck"
	ManageUpdate      = "update_from_main"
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
	case ManageCancel, ManageClose, ManageRetryReview, ManageRecheck, ManageUpdate:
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
		return ManageResult{}, invalid("unknown action %q: give cancel, close, retry_review, recheck or update_from_main", action)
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
	owner := detail.Job
	if detail.ReviewOf != "" {
		// A reviewer belongs to the job it reviews: its project decides who may act on it.
		if parent, err := s.Get(ctx, detail.ReviewOf); err == nil {
			owner.ProjectID = parent.ProjectID
		}
	}
	by, err := s.mayManage(caller, owner)
	if err != nil {
		return ManageResult{}, err
	}
	act := actor{by: by, reason: reason}
	switch action {
	case ManageCancel:
		if detail.ReviewOf != "" {
			// A lead or the orchestrator stops a reviewer only when it is stuck: cancelling a live
			// reviewer would discard an unfinished review (review j_69, round 2). The human's Cancel
			// is not restricted.
			if why := s.reviewerNotStuck(ctx, mustParse(id)); why != "" {
				return ManageResult{}, invalid("%s; a lead cancels a reviewer only when it is stuck", why)
			}
		}
		job, err := s.cancelAs(ctx, id, act)
		if err != nil {
			return ManageResult{}, err
		}
		return ManageResult{Job: job, Did: "Cancelled. Its agent's pane, worktree and branch are kept; only the human discards unmerged work."}, nil
	case ManageClose:
		return s.closeAs(ctx, detail.Job, act)
	case ManageRetryReview:
		return s.retryReviewAs(ctx, detail.Job, engine, act)
	case ManageUpdate:
		return s.updateAs(ctx, id, act)
	default:
		job, err := s.recheckAs(ctx, id, act)
		if err != nil {
			return ManageResult{}, err
		}
		return ManageResult{Job: job, Did: "crowsnest is running the check again; its result moves the job on."}, nil
	}
}

// cancelledByPrefix starts a reviewer's cause detail when someone cancelled it on purpose.
const cancelledByPrefix = "cancelled by "

// actor is who acts on a job and why: the human ("you", no reason) or a standing agent.
type actor struct {
	by     string
	reason string
	// closing: the project is being closed. The close ends the agent and the Space itself, so the
	// cancel sends no Esc (the pane may be another agent's) and schedules no clean-up.
	closing bool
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
		if r.ReviewOf != 0 {
			// A reviewer stopped on purpose is not replaced by crowsnest (review.go).
			r.CauseDetail = cancelledByPrefix + firstNonEmptyDir(act.by, "you")
		}
		kind := EventState
		if !act.human() {
			kind = EventManage
		}
		summary := "Cancelled by you (Esc sent to the agent)"
		if act.closing {
			summary = "Cancelled by you: its project was closed"
		}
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
	if !s.cancelEffect(job.ID, !act.closing) && !act.closing {
		s.interrupt(ctx, job.PaneID)
	}
	if act.closing {
		s.settled(ctx, job)
	} else {
		s.afterSettled(ctx, job)
	}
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
	settled, ok, merged := s.settleIfMerged(ctx, job.ID, act.by)
	if merged && !ok {
		return ManageResult{}, invalid("job %s's branch is already merged and crowsnest is settling or landing it right now; look again in a moment", job.ID)
	}
	if ok {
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
	// The swap (hold lifted, old reviewers out, new one in) is one owner's: while it runs the
	// reconciler and a reviewer's late settle leave the job alone, so no second reviewer starts
	// for the round (review j_69 finding 2).
	release, ok := s.takeInflight(job.ID)
	if !ok {
		return ManageResult{}, invalid("job %s is busy (a launch, restart or another retry); try again in a moment", job.ID)
	}
	defer release()
	if job.State == StateInReview {
		// Replacing a running review is for a stuck reviewer only (review j_69, round 2): a lead
		// must not discard an unfinished review it dislikes and draw another.
		for _, reviewerID := range s.liveRoundReviewers(ctx, job.ID, job.ReviewRound) {
			if why := s.reviewerNotStuck(ctx, reviewerID); why != "" {
				return ManageResult{}, invalid("%s; retry_review replaces a review only when its reviewer is stuck", why)
			}
		}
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
		case State(r.State) == StateNeedsYou && hasHold(*r, HoldReview) && r.ReviewVerdict != VerdictError:
			// A review that objected is the human's to overrule (LifterOf(HoldReview)): retrying until
			// some reviewer approves would wave it through (review j_69 finding 1). close (cancel, the
			// branch kept) or a message to the builder are the lead's ways out.
			return invalid("job %s's reviewer objected; only the human overrules a review. Close it (its branch is kept for them), or ask the human", job.ID)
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
	var stale []int64
	if restart {
		stale = s.liveRoundReviewers(ctx, updated.ID, updated.ReviewRound)
	}
	// The new reviewer first, then the old ones out: at every moment the round's newest reviewer
	// is the one that counts.
	s.startReview(ctx, updated, updated.Reviewer)
	s.cancelReviewers(ctx, updated.ID, stale)
	return ManageResult{Job: s.jobNow(ctx, job.ID, updated), Did: "A new reviewer (" + updated.Reviewer + ") is reviewing it; its verdict moves the job on as usual."}, nil
}

// reviewerStuckAfter is how long a reviewer may go with no activity and no progress before a lead
// may replace or cancel it: the reconciler's own grace (reviewAskGrace).
const reviewerStuckAfter = reviewAskGrace

// reviewerNotStuck says why reviewer id is not stuck ("" when it is: flagged stuck by the
// supervisor, or no tool call, heartbeat or progress for reviewerStuckAfter).
func (s *Service) reviewerNotStuck(ctx context.Context, id int64) string {
	r, err := s.opts.Store.GetJob(ctx, id)
	if err != nil {
		return fmt.Sprintf("reviewer %s could not be read", FormatID(id))
	}
	if State(r.State).Terminal() || r.Stuck {
		return ""
	}
	last := r.CreatedAt
	for _, at := range []time.Time{r.StartedAt, r.LastActivityAt, r.LastProgressAt} {
		if at.After(last) {
			last = at
		}
	}
	if quiet := s.opts.Now().Sub(last); quiet < reviewerStuckAfter {
		return fmt.Sprintf("reviewer %s is working (last active %s ago)", FormatID(id), quiet.Round(time.Second))
	}
	return ""
}

// liveRoundReviewers are the ids of a round's reviewers still running.
func (s *Service) liveRoundReviewers(ctx context.Context, id string, round int) []int64 {
	reviewers, err := s.opts.Store.ListReviewJobs(ctx, mustParse(id))
	if err != nil {
		return nil
	}
	var out []int64
	for _, record := range reviewers {
		if !State(record.State).Terminal() && record.ReviewRound == round {
			out = append(out, record.ID)
		}
	}
	return out
}

// takeInflight marks job id busy for the caller, as a launch does, and returns its release.
func (s *Service) takeInflight(id string) (func(), bool) {
	s.busyMu.Lock()
	defer s.busyMu.Unlock()
	if s.busy == nil {
		s.busy = map[string]bool{}
	}
	if s.busy[id] {
		return nil, false
	}
	s.busy[id] = true
	return func() {
		s.busyMu.Lock()
		delete(s.busy, id)
		s.busyMu.Unlock()
	}, true
}

// cancelReviewers cancels the given reviewers of job id without applying their outcome: a new
// reviewer for the same round has replaced them (reconcileReview follows the newest of a round).
func (s *Service) cancelReviewers(ctx context.Context, id string, ids []int64) {
	for _, reviewerID := range ids {
		record, err := s.opts.Store.GetJob(ctx, reviewerID)
		if err != nil {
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
		if !s.cancelEffect(reviewer.ID, true) {
			s.interrupt(ctx, reviewer.PaneID)
		}
		if record.PaneID != "" {
			_ = s.stopAgent(ctx, record.PaneID, record.AgentName)
		}
	}
}
