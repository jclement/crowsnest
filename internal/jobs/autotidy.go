// Automatic tidying (j_125 plan, step 11; q_56). Landed jobs are torn down as before; cancelled and
// failed jobs close their Space when they settle, keeping worktree and branch (close_space.go).
// Here:
//
//   - a done job that changed nothing (no commits, no files: accept state no_changes) has its
//     worktree and Space removed when it settles, a minute later, if Tidy still judges it safe;
//   - the nightly run closes the Spaces of settled jobs left open for more than a week. Closing
//     never removes a worktree, so work is never lost by it.
//
// A done job with work stays open until it is landed or tidied: it waits on the human.

package jobs

import (
	"context"
	"time"
)

// StaleSpaceAge is how long a settled job's Space stays open before the nightly run closes it.
const StaleSpaceAge = 7 * 24 * time.Hour

// removeEmptyLater removes a done no-changes job's worktree after SpaceCloseDelay.
func (s *Service) removeEmptyLater(ctx context.Context, job Job) {
	if s.opts.Herdr == nil || job.WorktreeBranch == "" || job.ReviewOf != "" || job.FixOf != "" {
		return
	}
	delay := s.opts.SpaceCloseDelay
	if delay == 0 {
		delay = DefaultSpaceCloseDelay
	}
	if delay < 0 {
		s.removeEmpty(ctx, job.ID)
		return
	}
	ctx = context.WithoutCancel(ctx)
	time.AfterFunc(delay, func() { s.removeEmpty(ctx, job.ID) })
}

// removeEmpty discards job id's worktree when it is still done with no code changes, undecided,
// and Tidy judges it safe now (clean, nothing ahead, no open question, no fix job). Anything else
// leaves it for the human. The discard goes through Land, so the six proofs decide.
func (s *Service) removeEmpty(ctx context.Context, id string) {
	item, ok := s.TidyItemOf(ctx, id)
	if !ok || item.Kind != TidyWorktree || !item.Safe {
		return
	}
	record, err := s.opts.Store.GetJob(ctx, mustParse(id))
	if err != nil || State(record.State) != StateDone || record.AcceptState != AcceptNoChanges || record.LandState != "" {
		return
	}
	result, err := s.Land(ctx, id, LandDiscard, "crowsnest (it changed nothing)")
	switch {
	case err != nil:
		_ = s.Journal(ctx, id, EventLand, "Its empty worktree was kept: "+oneLine(err.Error(), 200), nil)
	case result.TeardownError != "":
		_ = s.Journal(ctx, id, EventLand, "Its empty worktree was kept: "+oneLine(result.TeardownError, 200), nil)
	}
}

// CloseStaleSpaces closes the Spaces of settled jobs that settled more than age ago and still
// have one open, keeping every worktree and branch. It returns how many it closed.
func (s *Service) CloseStaleSpaces(ctx context.Context, age time.Duration) int {
	if s.opts.Herdr == nil {
		return 0
	}
	records, err := s.opts.Store.ListUnlandedWorktrees(ctx, listLimit)
	if err != nil {
		s.opts.Logger.Warn("closing stale Spaces: listing jobs", "err", err)
		return 0
	}
	cutoff := s.opts.Now().Add(-age)
	closed := 0
	for _, record := range records {
		if record.FixOf != 0 || record.SettledAt.IsZero() || record.SettledAt.After(cutoff) {
			continue
		}
		job := s.toJob(record, 0)
		ws := s.workspaceOf(ctx, job)
		if ws == "" || !s.spaceOpen(ctx, ws) {
			continue
		}
		if err := s.CloseSpace(ctx, job.ID); err == nil {
			closed++
		}
	}
	return closed
}
