package jobs

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMergedByHandSettlesAFinishedJob is j_66 item 2: a done job whose branch was merged into
// main by hand is recorded merged and torn down by the supervisor, with the branch deleted only
// because git sees it merged; a job not merged is left alone.
func TestMergedByHandSettlesAFinishedJob(t *testing.T) {
	r := newLandRig(t, LandingOptions{MergeMode: "merge"}, nil)
	ctx := context.Background()
	repo := landRepo(t)
	job := landedJob(t, r, repo)
	other := landedJob(t, r, repo)
	// Its own work: two identical commits in the same second share a hash, and would be merged too.
	writeIn(t, other.WorkDir, "other.go", "package other\n")
	gitIn(t, other.WorkDir, "add", ".")
	gitIn(t, other.WorkDir, "commit", "-q", "-m", "other")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "merged by hand", job.WorktreeBranch)

	r.svc.scanMerged(ctx)
	d := r.get(job.ID)
	if d.LandState != LandedMerged || d.TornDownAt == nil || !strings.Contains(d.LandDetail, "merged outside crowsnest") {
		t.Fatalf("merged job: land %q %q torn down %v", d.LandState, d.LandDetail, d.TornDownAt)
	}
	if !hasEvent(d, EventLand, "Merged (found by crowsnest)") {
		t.Fatalf("timeline %+v", d.Timeline)
	}
	if branches := gitIn(t, repo, "branch", "--list", job.WorktreeBranch); branches != "" {
		t.Fatalf("branch still there: %q", branches)
	}
	if o := r.get(other.ID); o.LandState != "" || o.TornDownAt != nil {
		t.Fatalf("an unmerged job was settled: %q", o.LandState)
	}
	// The scan is rate limited: a second merge is seen only once mergedScanEvery has passed.
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "merged by hand", other.WorktreeBranch)
	r.svc.scanMerged(ctx)
	if o := r.get(other.ID); o.LandState != "" {
		t.Fatal("scanned again before mergedScanEvery")
	}
	r.clock.Advance(mergedScanEvery + time.Second)
	r.svc.scanMerged(ctx)
	if o := r.get(other.ID); o.LandState != LandedMerged {
		t.Fatalf("second job after the interval: %q", o.LandState)
	}
}

// TestMergedByHandSettlesAJobHeldForReview: the real cases (j_47, j_49 to j_51): a job waiting on
// the human because its review objects stops asking once its branch is in main; it is done.
func TestMergedByHandSettlesAJobHeldForReview(t *testing.T) {
	r := newLandRig(t, LandingOptions{ReviewDefault: ReviewDefaultSame}, nil)
	ctx := context.Background()
	repo := landRepo(t)
	job := r.create(CreateInput{Brief: "Add a widget", Dir: repo})
	writeIn(t, job.WorkDir, "widget.go", "package widget\n")
	gitIn(t, job.WorkDir, "add", ".")
	gitIn(t, job.WorkDir, "commit", "-q", "-m", "widget")
	if _, err := r.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	r.svc.reviewNeedsHuman(ctx, job.ID, "The reviewer still objects after 2 rounds", "- widget.go:1 nit")
	if d := r.get(job.ID); d.State != StateNeedsYou || d.Cause != CauseReview {
		t.Fatalf("setup: %s %s", d.State, d.Cause)
	}
	gitIn(t, repo, "merge", "-q", "--ff-only", job.WorktreeBranch)
	r.svc.scanMerged(ctx)
	d := r.get(job.ID)
	if d.State != StateDone || d.LandState != LandedMerged || len(d.Holds) != 0 || d.TornDownAt == nil {
		t.Fatalf("after the scan: %s land %q holds %+v torn %v", d.State, d.LandState, d.Holds, d.TornDownAt)
	}
}

// TestMergedByHandKeepsADirtyWorktree: settling never loses work. A worktree with an untracked
// file is not removed; the job says merged and why its teardown stopped.
func TestMergedByHandKeepsADirtyWorktree(t *testing.T) {
	r := newLandRig(t, LandingOptions{MergeMode: "merge"}, nil)
	ctx := context.Background()
	repo := landRepo(t)
	job := landedJob(t, r, repo)
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "merged by hand", job.WorktreeBranch)
	writeIn(t, job.WorkDir, "notes.txt", "not committed\n")
	r.svc.scanMerged(ctx)
	d := r.get(job.ID)
	if d.LandState != LandedMerged || d.TornDownAt != nil {
		t.Fatalf("land %q torn down %v", d.LandState, d.TornDownAt)
	}
	if _, err := os.Stat(job.WorkDir + "/notes.txt"); err != nil {
		t.Fatalf("the uncommitted file is gone: %v", err)
	}
}

// TestNoCommitsIsNotMerged: a job that made no commits has a tip that is "in main" too; it must
// not be settled as merged.
func TestNoCommitsIsNotMerged(t *testing.T) {
	r := newLandRig(t, LandingOptions{MergeMode: "merge"}, nil)
	ctx := context.Background()
	repo := landRepo(t)
	job := r.create(CreateInput{Brief: "Look at it", Dir: repo})
	if _, err := r.svc.Done(ctx, job.ID, DoneInput{ResultMD: "nothing to do", Verified: []string{}, NotVerified: []string{}, NoCommitsReason: "nothing needed"}); err != nil {
		t.Fatal(err)
	}
	r.svc.scanMerged(ctx)
	if d := r.get(job.ID); d.LandState != "" {
		t.Fatalf("a job with no commits was settled as %q", d.LandState)
	}
}
