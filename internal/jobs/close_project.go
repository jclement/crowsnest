// Stopping a project's jobs for Close project (DESIGN.md 21.1.1). Each is cancelled as by the
// human's Cancel and its agent ended; worktrees and branches stay. Removing a finished worktree is
// Tidy's, with its own checks.

package jobs

import (
	"context"
	"sync"

	"github.com/jclement/crowsnest/internal/store"
)

// closeLimit bounds how many agents are ended at once: each may take half a minute to exit.
const closeLimit = 6

// ProjectLive lists project's jobs that are not over, newest first.
func (s *Service) ProjectLive(ctx context.Context, project int64) ([]Job, error) {
	records, err := s.projectLive(ctx, project)
	if err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(records))
	for _, record := range records {
		jobs = append(jobs, s.toJob(record, 0))
	}
	return jobs, nil
}

func (s *Service) projectLive(ctx context.Context, project int64) ([]store.JobRecord, error) {
	records, err := s.opts.Store.ListProjectLive(ctx, project)
	if err != nil {
		return nil, err
	}
	return records, nil
}

// ProjectWorktrees judges every worktree of project's jobs still on disk, as Tidy does. One whose
// job is not over is never safe and offers nothing.
func (s *Service) ProjectWorktrees(ctx context.Context, project int64) ([]TidyItem, error) {
	view, err := s.Tidy(ctx, &project)
	if err != nil {
		return nil, err
	}
	items := []TidyItem{}
	for _, item := range append(view.Work, view.Safe...) {
		if item.Kind == TidyWorktree {
			items = append(items, item)
		}
	}
	live, err := s.projectLive(ctx, project)
	if err != nil {
		return nil, err
	}
	for _, record := range live {
		if !hasWorktree(record) || record.FixOf != 0 {
			continue
		}
		item := s.tidyWorktree(ctx, record)
		item.Safe, item.Actions = false, []string{}
		items = append(items, item)
	}
	return items, nil
}

// ProjectHoldings counts project's records (jobs, schedules, open questions and approvals).
func (s *Service) ProjectHoldings(ctx context.Context, project int64) (store.ProjectHoldings, error) {
	return s.opts.Store.ProjectHoldingsOf(ctx, project)
}

// JobStopped is what became of one job StopJobs cancelled.
type JobStopped struct {
	ID     string
	PaneID string
	// Err: it was not cancelled. AgentErr: it was, but its agent did not exit.
	Err, AgentErr error
}

// StopJobs cancels each job and ends its own agent. A job that ended meanwhile counts as stopped,
// and a job a standing agent holds is only cancelled: that agent is not the job's to end.
func (s *Service) StopJobs(ctx context.Context, ids []string) []JobStopped {
	out := make([]JobStopped, len(ids))
	slots := make(chan struct{}, closeLimit)
	var wait sync.WaitGroup
	for i, id := range ids {
		wait.Add(1)
		go func() {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			out[i] = s.stopJob(ctx, id)
		}()
	}
	wait.Wait()
	return out
}

func (s *Service) stopJob(ctx context.Context, id string) JobStopped {
	stopped := JobStopped{ID: id}
	job, err := s.Cancel(ctx, id)
	if err != nil {
		detail, getErr := s.Get(ctx, id)
		if getErr != nil || !detail.State.Terminal() {
			stopped.Err = err
			return stopped
		}
		job = detail.Job
	}
	stopped.PaneID = job.PaneID
	if s.opts.Herdr == nil || job.PaneID == "" || job.AgentName != AgentName(job.ID) || s.paneGone(ctx, job.PaneID) {
		return stopped
	}
	stopped.AgentErr = s.stopAgent(ctx, job.PaneID, job.AgentName)
	return stopped
}

// PaneGone reports whether herdr says a pane no longer exists.
func (s *Service) PaneGone(ctx context.Context, paneID string) bool {
	return s.opts.Herdr == nil || paneID == "" || s.paneGone(ctx, paneID)
}
