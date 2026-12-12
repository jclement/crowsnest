// Update from main (j_260): merge a job's base branch into its branch, in the job's own worktree,
// for a branch that fell behind. The orchestrator did this by hand, one permission prompt at a
// time. It is the manage action update_from_main and the Review tab's button.
//
// It runs only when nothing else is using the tree: no check, fix job or land on the branch, no
// reviewer or other job in the worktree, the job's agent not mid-turn, nothing uncommitted. A
// conflict is aborted and named. Nothing is pushed and the main checkout is not touched.
//
// The merge is a commit nothing has checked or reviewed, and the record says so:
//
//   - the check: an accepted job (or one marked needs_rebase) turns stale at once, and a finished
//     or review-held job's check is started again at the new commit. Land refuses the old pass
//     anyway (it compares commits).
//   - the review: the verdict stays what it was, about the commit the reviewer saw; the timeline
//     and the Review tab say the branch has moved since. A later check pass starts a new round,
//     as for any new commit (checkFinished).
//   - a land request waiting for the human is pinned to the old commit, so the update is refused
//     until it is answered.

package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/store"
)

// UpdateFromMain is the human's update from the Review tab.
func (s *Service) UpdateFromMain(ctx context.Context, id string) (ManageResult, error) {
	return s.updateAs(ctx, id, actor{by: "you"})
}

// updateRefused is why r cannot be updated at all, whatever its worktree holds ("" when it may
// be). Read under the jobs lock when the branch is reserved.
func updateRefused(r store.JobRecord) string {
	id := FormatID(r.ID)
	switch {
	case r.ReviewOf != 0 || r.FixOf != 0:
		return fmt.Sprintf("job %s works in another job's worktree; update that job", id)
	case r.Sandbox:
		return fmt.Sprintf("job %s is sandboxed: its branch is made in its sandbox, so a merge on the host would be undone by its next commit (%s)", id, sandboxBranchOpsNote)
	case r.WorktreeBranch == "" || r.WorkDir == "":
		return fmt.Sprintf("job %s did not run in a worktree of its own, so it has no branch to update", id)
	case !r.TornDownAt.IsZero():
		return fmt.Sprintf("job %s's worktree is gone", id)
	case r.LandState != "":
		return fmt.Sprintf("job %s was already %s", id, landWord(r.LandState))
	case r.BaseBranch == "":
		return fmt.Sprintf("crowsnest does not know the branch job %s started from", id)
	case r.LandRequest != "" || !r.LandApprovedAt.IsZero():
		return fmt.Sprintf("a land request for job %s is waiting, pinned to the commit it was asked for; update after it is answered", id)
	case State(r.State) == StateQueued:
		return fmt.Sprintf("job %s has not started yet", id)
	case State(r.State) == StateInReview:
		return fmt.Sprintf("job %s is in review: its worktree must stay as the check and the reviewer see it; update after the verdict", id)
	}
	if why := branchBusy(r); why != "" {
		return fmt.Sprintf("job %s: %s", id, why)
	}
	return ""
}

// worktreeInUse is why an agent is using job's worktree now ("" when none is): its own agent
// mid-turn, or another live job working there.
func (s *Service) worktreeInUse(ctx context.Context, job Job) (string, error) {
	if job.PaneID != "" && s.opts.Herdr != nil {
		agent, err := s.agentGet(ctx, job.PaneID)
		switch {
		case herdr.IsNotFound(err):
		case err != nil:
			return "", invalid("herdr could not say whether job %s's agent is mid-turn (%s); try again", job.ID, oneLine(err.Error(), 160))
		case agent.Name == job.AgentName && !agent.AgentStatus.Ready():
			return fmt.Sprintf("job %s's agent is mid-turn (herdr says %s); try again when it has stopped", job.ID, agent.AgentStatus), nil
		}
	}
	other := ""
	err := s.eachLive(ctx, []State{StateQueued, StateRunning, StateNeedsYou, StateBlocked, StateInReview}, func(r store.JobRecord) {
		// A reviewer or a fix job of this one, or a child sharing its directory. A queued one
		// counts: it may start at any moment.
		if other == "" && FormatID(r.ID) != job.ID && sameDir(workDirOf(r), job.WorkDir) {
			other = FormatID(r.ID)
		}
	})
	if err != nil {
		return "", err
	}
	if other != "" {
		return fmt.Sprintf("job %s is working in job %s's worktree; wait for it to finish, or cancel it", other, job.ID), nil
	}
	return "", nil
}

// updateAs merges job id's base into its branch for act.
func (s *Service) updateAs(ctx context.Context, id string, act actor) (ManageResult, error) {
	detail, err := s.Get(ctx, id)
	if err != nil {
		return ManageResult{}, err
	}
	job := s.followBranch(ctx, detail.Job)
	numeric := mustParse(job.ID)
	record, err := s.opts.Store.GetJob(ctx, numeric)
	if err != nil {
		return ManageResult{}, err
	}
	if why := updateRefused(record); why != "" {
		return ManageResult{}, invalid("%s", why)
	}
	if why := s.WriteBlocked(ctx, job); why != "" {
		return ManageResult{}, invalid("job %s: %s", job.ID, why)
	}
	// No launch, restart or retry of this job meanwhile.
	release, ok := s.takeInflight(job.ID)
	if !ok {
		return ManageResult{}, invalid("job %s is busy (a launch, restart or retry); try again in a moment", job.ID)
	}
	defer release()
	// And no check, fix job or land on the branch (R9-C2).
	if _, err := s.mutate(ctx, job.ID, func(r *store.JobRecord, _ *change) error {
		if why := updateRefused(*r); why != "" {
			return invalid("%s", why)
		}
		r.BranchOp, r.BranchOpOwner, r.BranchOpAt = branchUpdate, s.instance, s.opts.Now()
		return nil
	}); err != nil {
		return ManageResult{}, err
	}
	free := func(r *store.JobRecord) {
		if r.BranchOp == branchUpdate && r.BranchOpOwner == s.instance {
			r.BranchOp, r.BranchOpOwner, r.BranchOpAt = "", "", zeroTime
		}
	}
	// On every way out; a no-op once the success below has freed it.
	defer func() {
		_, _ = s.mutate(context.WithoutCancel(ctx), job.ID, func(r *store.JobRecord, _ *change) error {
			if r.BranchOp != branchUpdate {
				return errSkip
			}
			free(r)
			return nil
		})
	}()
	if why, err := s.worktreeInUse(ctx, job); err != nil {
		return ManageResult{}, err
	} else if why != "" {
		return ManageResult{}, invalid("%s", why)
	}
	// A branch whose work is already in its base is merged, not behind: moving it up would hide
	// that (merged.go reads it from the tip).
	if merged, _ := landing.MergedByHand(ctx, job.WorkDir, job.BaseBranch, record.BaseCommit); merged {
		return ManageResult{}, invalid("job %s's branch is already merged into %s; there is nothing to update (close settles it)", job.ID, job.BaseBranch)
	}
	merged, err := landing.UpdateFromBase(ctx, landing.UpdateInput{WorkDir: job.WorkDir, Branch: job.WorktreeBranch, Base: job.BaseBranch,
		Message: fmt.Sprintf("Merge %s into %s (job %s)", job.BaseBranch, job.WorktreeBranch, job.ID), Protected: s.landing().Protected})
	if err != nil {
		var refusal *landing.Refusal
		if !errors.As(err, &refusal) {
			return ManageResult{}, err
		}
		_ = s.Journal(ctx, job.ID, EventLand, "Update from "+job.BaseBranch+" by "+act.words()+" not done: "+oneLine(refusal.Message, 400), act.detail(map[string]any{"action": ManageUpdate}))
		return ManageResult{}, invalid("%s", refusal.Message)
	}
	if merged.Commits == 0 {
		return ManageResult{Job: job, Did: fmt.Sprintf("Already up to date with %s at %s; nothing changed.", job.BaseBranch, shortHash(merged.After))}, nil
	}
	checked, stale, unreviewed := "", false, ""
	if latest, err := s.opts.Store.LatestCheck(ctx, numeric); err == nil {
		checked = latest.Commit
	}
	// The merge is done: record it even if the caller has gone.
	ctx = context.WithoutCancel(ctx)
	updated, err := s.mutate(ctx, job.ID, func(r *store.JobRecord, c *change) error {
		free(r)
		if merged.FastForward {
			// The branch had nothing of its own. Its start moves up with it, so that its tip is
			// not read as work of its own that reached the base ("merged by hand").
			r.BaseCommit = merged.After
		}
		moved := fmt.Sprintf("Merged %s into the branch by %s: %d commit(s), %s → %s", job.BaseBranch, act.words(), merged.Commits,
			shortHash(merged.Before), shortHash(merged.After))
		kind := EventLand
		if !act.human() {
			kind = EventManage
		}
		c.event(kind, moved, act.detail(map[string]any{"action": ManageUpdate, "from": merged.Before, "head": merged.After, "base": merged.Base}))
		// A failed check stays failed unless a fresh one can renew it now.
		if r.AcceptState == AcceptAccepted || r.AcceptState == AcceptStale || r.AcceptState == AcceptNeedsRebase || (r.AcceptState == AcceptFailed && evidenceOnlyCheck(*r)) {
			stale = true
			r.AcceptState = AcceptStale
			r.AcceptDetail = fmt.Sprintf("Stale: %s was merged in; the check ran at %s, the branch is now at %s", job.BaseBranch,
				shortHash(firstNonEmptyDir(checked, merged.Before)), shortHash(merged.After))
			c.event(EventAccept, r.AcceptDetail, nil)
		}
		if r.ReviewVerdict != "" && r.ReviewCommit != "" && r.ReviewCommit != merged.After {
			unreviewed = r.ReviewCommit
			c.event(EventReview, fmt.Sprintf("The review looked at %s; the merge of %s came after it and was not reviewed", shortHash(r.ReviewCommit), job.BaseBranch), nil)
		}
		return nil
	})
	if err != nil {
		return ManageResult{}, fmt.Errorf("%s was merged into job %s's branch (%s), but it could not be recorded: %w", job.BaseBranch, job.ID, shortHash(merged.After), err)
	}
	did := []string{fmt.Sprintf("Merged %d commit(s) from %s into %s (%s → %s). Nothing was pushed.", merged.Commits, job.BaseBranch,
		job.WorktreeBranch, shortHash(merged.Before), shortHash(merged.After))}
	if started, whyNot := s.recheckMoved(ctx, job.ID, "its base was merged in"); started {
		did = append(did, "The old check no longer counts; crowsnest is running it again at the new commit.")
	} else if stale {
		note := "The old check no longer counts; run it again (recheck) before landing."
		if whyNot != "" {
			note = "The old check no longer counts, and crowsnest did not start it again by itself: " + whyNot + "."
		}
		did = append(did, note)
	} else if checked != "" {
		did = append(did, "The last check was of "+shortHash(checked)+", not this commit; it runs again at done, or with recheck.")
	}
	if unreviewed != "" {
		did = append(did, "The review verdict is about "+shortHash(unreviewed)+"; the merge was not reviewed.")
	}
	if !updated.State.Terminal() {
		did = append(did, "Its agent was not told: say so to it if it should re-read files.")
	}
	return ManageResult{Job: s.jobNow(ctx, job.ID, updated), Did: strings.Join(did, " ")}, nil
}
