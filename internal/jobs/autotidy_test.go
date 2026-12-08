// Automatic tidying (j_125 plan, step 11): an empty done job's worktree goes when it settles; one
// with anything in it stays; the nightly run closes week-old Spaces and never removes a worktree.

package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/store"
)

func TestAnEmptyDoneJobsWorktreeGoesWhenItSettles(t *testing.T) {
	r := proofRig(t) // the delay is -1: at once
	repo := landRepo(t)
	job := emptyDoneJob(t, r, repo)
	got := r.get(job.ID)
	if exists(job.WorkDir) || branchExists(t, repo, job.WorktreeBranch) || got.LandState != LandedDiscarded || got.TornDownAt == nil {
		t.Fatalf("the empty job's worktree is still there: land %q torn down %v", got.LandState, got.TornDownAt)
	}
	if !hasEvent(got, EventLand, "crowsnest (it changed nothing)") {
		t.Fatal("not on the timeline")
	}
}

func TestAnEmptyDoneJobWithAFileIsKept(t *testing.T) {
	ctx := context.Background()
	r := slowTidyRig(t)
	repo := landRepo(t)
	job := emptyDoneJob(t, r, repo)
	writeIn(t, job.WorkDir, "scratch.txt", "left behind\n")
	r.svc.removeEmpty(ctx, job.ID)
	if !exists(job.WorkDir) || !branchExists(t, repo, job.WorktreeBranch) || r.get(job.ID).LandState != "" {
		t.Fatal("a worktree holding a file was removed")
	}
}

func TestTheNightlyRunClosesWeekOldSpacesAndKeepsTheirWork(t *testing.T) {
	ctx := context.Background()
	r := slowTidyRig(t)
	repo := landRepo(t)
	old := landedJob(t, r, repo)
	recent := landedJob(t, r, repo)
	r.edit(old.ID, func(rec *store.JobRecord) { rec.SettledAt = time.Now().Add(-8 * 24 * time.Hour) })
	oldSpace, recentSpace := r.record(old.ID).WorkspaceID, r.record(recent.ID).WorkspaceID
	if closed := r.svc.CloseStaleSpaces(ctx, StaleSpaceAge); closed != 1 {
		t.Fatalf("closed %d, want 1", closed)
	}
	closed := r.fake.Closed()
	if len(closed) != 1 || closed[0] != oldSpace || closed[0] == recentSpace {
		t.Fatalf("closed %v", closed)
	}
	if !exists(old.WorkDir) || !branchExists(t, repo, old.WorktreeBranch) || len(r.fake.Removed()) != 0 {
		t.Fatal("the nightly run removed a worktree")
	}
	if again := r.svc.CloseStaleSpaces(ctx, StaleSpaceAge); again != 0 {
		t.Fatalf("closed %d on a second run", again)
	}
}
