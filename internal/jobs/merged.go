// Work already merged is noticed (j_66 item 2). A job's branch merged into its base by hand (a
// `git merge` in the main checkout, a fast-forward, a pull request merged elsewhere and pulled)
// left the job asking for what no longer mattered: "Review objects", "Check failed", or "Ready to
// land" beside Land's own "nothing to merge (discard it)" (j_47, j_49, j_50 and j_51 in real use).
//
// Now the supervisor looks, at most every mergedScanEvery, at each job whose branch is still
// undecided: finished (done, failed, cancelled) and not landed, or waiting on the human because
// its review objects or its check failed. When its tip is new work that is already an ancestor
// of its base (landing.MergedByHand), the job is settled as merged:
//
//   - its review or check hold no longer asks anything of anyone (the work is in the base); a
//     job waiting on the human becomes done, a failed or cancelled one keeps its state;
//   - it is recorded landed "merged", with a sentence saying it was merged outside crowsnest and
//     at which commit, on the timeline as crowsnest's finding;
//   - the usual teardown follows, and loses nothing: the branch is deleted with `git branch -d`
//     (git refuses a branch it does not see merged) and herdr never removes a dirty worktree, so a
//     tree with uncommitted or untracked files stays, the job says why, and "Tear down again"
//     retries once it is clean.
//
// A squash or rebase merge rewrites the commits and is not recognised: such a job still waits on
// the human, who discards it.

package jobs

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/store"
)

// mergedScanEvery bounds how often the supervisor runs git for undecided branches.
const mergedScanEvery = 2 * time.Minute

// mergedCandidate reports whether r is a job whose branch is still undecided and not being worked
// on: the only jobs that may be settled as merged by hand.
func mergedCandidate(r store.JobRecord) bool {
	if r.WorktreeBranch == "" || r.WorkDir == "" || r.LandState != "" || !r.TornDownAt.IsZero() || r.ReviewOf != 0 || r.BaseCommit == "" {
		return false
	}
	if branchBusy(r) != "" {
		return false // a fix job, a land or a check owns the branch right now
	}
	switch State(r.State) {
	case StateDone, StateFailed, StateCancelled:
		return true
	case StateNeedsYou:
		return hasHold(r, HoldReview) || hasHold(r, HoldCheck)
	}
	return false
}

// scanMerged is the supervisor's pass (Tick): every mergedScanEvery, each candidate is checked.
func (s *Service) scanMerged(ctx context.Context) {
	now := s.opts.Now()
	s.watchMu.Lock()
	due := now.Sub(s.mergedScanAt) >= mergedScanEvery
	if due {
		s.mergedScanAt = now
	}
	s.watchMu.Unlock()
	if !due {
		return
	}
	check := func(r store.JobRecord) {
		if r.AcceptState == AcceptNoChanges && State(r.State) == StateDone && branchBusy(r) == "" {
			// The queue reads no state from git: a no-changes job that gained commits becomes a
			// land item again here (j_114 review, finding 1).
			s.refreshNoChanges(ctx, s.toJob(r, 0))
		}
		if mergedCandidate(r) {
			if _, settled, seen := s.settleIfMerged(ctx, FormatID(r.ID), "crowsnest"); settled || seen {
				return
			}
		}
		// Not merged: a branch that moved past its check is checked again (j_147), so the
		// evidence is fresh before anyone asks to land it.
		s.scanMoved(ctx, r)
	}
	if err := s.eachLive(ctx, []State{StateNeedsYou}, check); err != nil && ctx.Err() == nil {
		s.opts.Logger.Warn("supervisor: listing jobs for merged branches", "err", err)
	}
	if finished, err := s.opts.Store.ListUnlandedWorktrees(ctx, listLimit); err == nil {
		for _, r := range finished {
			check(r)
		}
	}
}

// settleIfMerged settles job id as merged when its branch already is in its base, and reports
// whether it did and whether the branch was seen merged (merged but not settled: a land or
// another settle holds it this moment, or it moved while crowsnest looked). by names who looked
// ("crowsnest", or a lead closing the job). The teardown runs after the record is saved; its
// outcome is on the timeline.
func (s *Service) settleIfMerged(ctx context.Context, id, by string) (Job, bool, bool) {
	record, err := s.opts.Store.GetJob(ctx, mustParse(id))
	if err != nil || !mergedCandidate(record) {
		return Job{}, false, false
	}
	if _, err := os.Stat(record.WorkDir); err != nil {
		return Job{}, false, false // its worktree is gone by hand: nothing for git to read
	}
	merged, head := landing.MergedByHand(ctx, record.WorkDir, record.BaseBranch, record.BaseCommit)
	if !merged {
		return Job{}, false, false
	}
	if !s.startLanding(id) {
		return Job{}, false, true // the human is landing it this moment
	}
	defer s.endLanding(id)
	detail := fmt.Sprintf("Already in %s: merged outside crowsnest (at %s); nothing was left to review, check or land", record.BaseBranch, shortHash(head))
	wasLive, landQuestion := false, int64(0)
	job, err := s.mutate(ctx, id, func(r *store.JobRecord, c *change) error {
		if !mergedCandidate(*r) {
			return errSkip
		}
		if now, err := landing.Head(ctx, r.WorkDir); err != nil || now != head {
			return errSkip // the branch moved while crowsnest looked: judge it again next pass
		}
		if !State(r.State).Terminal() {
			wasLive = true
			r.State, r.Cause, r.CauseDetail = string(StateDone), "", ""
		}
		r.LandState, r.LandDetail, r.LandedAt = LandedMerged, oneLine(detail, 500), s.opts.Now()
		if r.LandRequest != "" && r.LandApprovedAt.IsZero() {
			landQuestion = r.LandQuestionID
		}
		clearLandRequest(r) // a request still waiting is moot
		r.LandRefused = ""
		c.event(EventLand, "Merged (found by "+by+"): "+detail, map[string]any{"state": LandedMerged, "head": head, "by_hand": true})
		return nil
	})
	if err != nil {
		return Job{}, false, true
	}
	if wasLive {
		s.cancelQuestions(ctx, job.ID, "the job's branch was already merged")
		s.afterSettled(ctx, job)
	}
	if landQuestion != 0 && s.opts.CancelQuestion != nil {
		// A land question still open asks about work already in the base (j_147: a fast-forward
		// by hand); its asker may be a lead, so it is withdrawn by id, and the asker told.
		s.opts.CancelQuestion(ctx, questions.FormatID(landQuestion), "the job's branch was already merged into "+record.BaseBranch+" outside crowsnest")
	}
	s.teardown(ctx, job, true, false)
	return s.jobNow(ctx, id, job), true, true
}
