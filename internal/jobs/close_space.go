// Close space (j_125 plan, step 2): a cancelled or failed job's worktree Space is closed, keeping
// the worktree and the branch; Reopen opens it again by its creation mark (worktree_proof.go).
// herdr's workspace.close never deletes a checkout or a branch.

package jobs

import (
	"context"
	"time"
)

// DefaultSpaceCloseDelay is SpaceCloseDelay's default.
const DefaultSpaceCloseDelay = time.Minute

// closeSpaceLater closes job's Space after the delay, when it still owns a worktree Space then.
func (s *Service) closeSpaceLater(ctx context.Context, job Job) {
	if s.opts.Herdr == nil || job.WorktreeBranch == "" || job.ReviewOf != "" || job.FixOf != "" {
		return
	}
	delay := s.opts.SpaceCloseDelay
	if delay == 0 {
		delay = DefaultSpaceCloseDelay
	}
	if delay < 0 {
		s.closeSpace(ctx, job.ID)
		return
	}
	ctx = context.WithoutCancel(ctx)
	time.AfterFunc(delay, func() { s.closeSpace(ctx, job.ID) })
}

// closeSpace closes the job's Space when it is still cancelled or failed, undecided, with no fix
// job working there, and the Space is open on the job's own worktree. Its reviewers are stopped
// first: they run in that Space.
func (s *Service) closeSpace(ctx context.Context, id string) {
	detail, err := s.Get(ctx, id)
	if err != nil {
		return
	}
	job := detail.Job
	if (job.State != StateCancelled && job.State != StateFailed) || job.LandState != "" || job.TornDownAt != nil || job.FixJob != "" {
		return
	}
	ws := s.workspaceOf(ctx, job)
	if ws == "" || !s.spaceOpen(ctx, ws) || s.worktreeIsTheJobs(ctx, ws, job) != "" {
		return
	}
	s.stopReviewers(ctx, id)
	callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
	err = s.opts.Herdr.WorkspaceClose(callCtx, ws)
	cancel()
	if err != nil {
		_ = s.Journal(ctx, id, EventLand, "Its Space was not closed: "+oneLine(err.Error(), 200), nil)
		return
	}
	_ = s.Journal(ctx, id, EventLand, "Closed its Space; the worktree "+job.WorkDir+" and branch "+job.WorktreeBranch+" are kept (Reopen opens it again)", nil)
}
