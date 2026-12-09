// A finished job's agent tab (Jeff, 2026-12-08: finished jobs' agents piled up in the project's
// Space and read as more leads). A job that is over and has no worktree of its own, or only
// reviewed another, has its agent stopped and its tab closed. Its conversation stays on the
// job's page. A job with its own worktree is left to Land, Tidy and Close space.

package jobs

import (
	"context"
	"slices"
	"time"

	"github.com/jclement/crowsnest/internal/herdr"
)

// closeTabLater closes job's agent tab after SpaceCloseDelay.
func (s *Service) closeTabLater(ctx context.Context, job Job) {
	if s.opts.Herdr == nil || !ownsOnlyATab(job) {
		return
	}
	delay := s.opts.SpaceCloseDelay
	if delay == 0 {
		delay = DefaultSpaceCloseDelay
	}
	if delay < 0 {
		s.closeTab(ctx, job.ID)
		return
	}
	ctx = context.WithoutCancel(ctx)
	time.AfterFunc(delay, func() { s.closeTab(ctx, job.ID) })
}

// ownsOnlyATab reports whether job is over and all it leaves in herdr is its agent's tab. A job
// a standing agent holds (job_adopt) has that agent's name, never the job's own.
func ownsOnlyATab(job Job) bool {
	return job.State.Terminal() && job.PaneID != "" && job.AgentName == AgentName(job.ID) &&
		(job.WorktreeBranch == "" || job.ReviewOf != "")
}

// closeTab closes job id's tab when the pane still holds the job's agent, that agent is neither
// working nor at a dialog, no question is open, and the tab holds nothing else and is not its
// Space's last.
func (s *Service) closeTab(ctx context.Context, id string) bool {
	detail, err := s.Get(ctx, id)
	if err != nil || !ownsOnlyATab(detail.Job) || detail.OpenQuestions > 0 {
		return false
	}
	job := detail.Job
	callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
	defer cancel()
	agent, err := s.opts.Herdr.AgentGet(callCtx, job.PaneID)
	if err != nil || agent.Name != job.AgentName || agent.AgentStatus == herdr.StatusWorking || agent.AgentStatus == herdr.StatusBlocked {
		return false
	}
	tabs, err := s.opts.Herdr.TabList(callCtx, agent.WorkspaceID)
	if err != nil || len(tabs) < 2 {
		return false
	}
	panes, err := s.opts.Herdr.PaneList(callCtx, agent.WorkspaceID)
	if err != nil || slices.ContainsFunc(panes, func(p herdr.Pane) bool { return p.TabID == agent.TabID && p.ID != job.PaneID }) {
		return false
	}
	if err := s.stopAgent(ctx, job.PaneID, job.AgentName); err != nil {
		return false
	}
	closeCtx, cancelClose := context.WithTimeout(ctx, herdrCallTimeout)
	defer cancelClose()
	if err := s.opts.Herdr.TabClose(closeCtx, agent.TabID); err != nil {
		_ = s.Journal(ctx, id, EventLand, "Its tab was not closed: "+oneLine(err.Error(), 200), nil)
		return false
	}
	_ = s.Journal(ctx, id, EventLand, "Closed its agent's tab; the conversation stays on this page", nil)
	return true
}

// CloseFinishedTabs closes the tabs finished jobs left open and returns how many it closed.
func (s *Service) CloseFinishedTabs(ctx context.Context) int {
	if s.opts.Herdr == nil {
		return 0
	}
	records, err := s.opts.Store.ListJobs(ctx, []string{string(StateDone), string(StateFailed), string(StateCancelled)}, listLimit)
	if err != nil {
		s.opts.Logger.Warn("closing finished jobs' tabs: listing jobs", "err", err)
		return 0
	}
	closed := 0
	for _, record := range records {
		if job := s.toJob(record, 0); ownsOnlyATab(job) && s.closeTab(ctx, job.ID) {
			closed++
		}
	}
	return closed
}
