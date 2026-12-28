// Stopping a project's jobs for Close project (DESIGN.md 21.1.1). Each is cancelled as by the
// human's Cancel and its agent ended; worktrees and branches stay (removing one is Tidy's).

package jobs

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/store"
)

// closeLimit bounds how many agents are ended at once: each may take half a minute to exit.
const closeLimit = 6

// ProjectLive lists project's jobs that are not over, newest first, their reviewers and fix jobs
// included.
func (s *Service) ProjectLive(ctx context.Context, project int64) ([]Job, error) {
	records, err := s.opts.Store.ListProjectLive(ctx, project)
	if err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(records))
	for _, record := range records {
		jobs = append(jobs, s.toJob(record, 0))
	}
	return jobs, nil
}

// ProjectWorktrees lists project's jobs, over or not, whose worktree may still be on disk.
func (s *Service) ProjectWorktrees(ctx context.Context, project int64) ([]Job, error) {
	records, err := s.opts.Store.ListProjectWorktrees(ctx, project)
	if err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(records))
	for _, record := range records {
		jobs = append(jobs, s.toJob(record, 0))
	}
	return jobs, nil
}

// ProjectChecks lists project's jobs whose acceptance check this process is running: it is a
// process of its own, in no Space, so closing the project would not end it.
func (s *Service) ProjectChecks(ctx context.Context, project int64) ([]Job, error) {
	s.checksMu.Lock()
	ids := slices.Sorted(maps.Keys(s.checks))
	s.checksMu.Unlock()
	jobs := []Job{}
	for _, id := range ids {
		detail, err := s.Get(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if detail.ProjectID == project {
			jobs = append(jobs, detail.Job)
		}
	}
	return jobs, nil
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
	job, err := s.cancelAs(ctx, id, actor{by: "you", closing: true})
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
	stopped.AgentErr = s.endOwnAgent(ctx, job)
	return stopped
}

// endOwnAgent ends job's agent, typing nothing unless herdr says the pane holds that very agent.
func (s *Service) endOwnAgent(ctx context.Context, job Job) error {
	callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
	agent, err := s.opts.Herdr.AgentGet(callCtx, job.PaneID)
	cancel()
	switch {
	case herdr.IsNotFound(err):
		return nil // it left already
	case err != nil:
		return fmt.Errorf("herdr did not say what pane %s holds: %w", job.PaneID, err)
	case agent.Name != job.AgentName:
		return nil // the pane is another agent's now
	}
	return s.endAgent(ctx, job.PaneID, agent.AgentStatus == herdr.StatusBlocked)
}

// PaneGone reports whether herdr says a pane no longer exists.
func (s *Service) PaneGone(ctx context.Context, paneID string) bool {
	return s.opts.Herdr == nil || paneID == "" || s.paneGone(ctx, paneID)
}
