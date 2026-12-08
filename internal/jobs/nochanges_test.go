package jobs

import (
	"context"
	"strings"
	"testing"
)

// j_114: a job whose result is not code (research, design, an investigation) is not put
// through code review or the check, and is not a merge request. A job with code changes still is.

// TestNoChangesSkipsCheckAndReview: a builder in a worktree that finishes with no commits (and
// says why) is done at once: no check ran, no reviewer was started, nothing is held, and Land
// offers only to close it. The same rig with a commit still checks and reviews.
func TestNoChangesSkipsCheckAndReview(t *testing.T) {
	ctx := context.Background()
	research := done
	research.NoCommitsReason = "a research job: the result is the report"

	r := newAcceptRig(t, "exit 1", LandingOptions{ReviewDefault: ReviewDefaultSame})
	job := r.create(CreateInput{Brief: "Compare the three queue libraries", Dir: landRepo(t)})
	if _, err := r.svc.Done(ctx, job.ID, research); err != nil {
		t.Fatal(err)
	}
	d := r.get(job.ID)
	if d.State != StateDone || d.AcceptState != AcceptNoChanges || d.ReviewRound != 0 || len(d.Holds) != 0 || d.Evidence != nil {
		t.Fatalf("a no-changes done: state %s accept %s round %d holds %+v evidence %+v", d.State, d.AcceptState, d.ReviewRound, d.Holds, d.Evidence)
	}
	if reviewers, _ := r.db.ListReviewJobs(ctx, mustParse(job.ID)); len(reviewers) != 0 {
		t.Fatalf("a reviewer was started for an empty diff: %+v", reviewers)
	}
	view, err := r.svc.ReviewOf(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Land.Allowed[LandMerge] || view.Land.Allowed[LandPR] || !view.Land.Allowed[LandDiscard] || !strings.Contains(view.Land.Why[LandPR], "changed no code") {
		t.Fatalf("land options for a no-changes job: %+v", view.Land)
	}
	if view.Land.Evidence != "" {
		t.Fatalf("a no-changes job asks for evidence: %s %s", view.Land.Evidence, view.Land.EvidenceWhy)
	}

	// The same job with code: the failing check still runs and still sends it back.
	coded := r.create(CreateInput{Brief: "Add a widget", Dir: landRepo(t)})
	commitIn(t, coded.WorkDir, "widget.go", "package widget\n")
	if _, err := r.svc.Done(ctx, coded.ID, done); err != nil {
		t.Fatal(err)
	}
	if d := r.get(coded.ID); d.State != StateRunning || d.AcceptState != AcceptFailed {
		t.Fatalf("a job with code was not checked: %s %s", d.State, d.AcceptState)
	}
}

// TestNoChangesWithoutAcceptSkipsReview: with acceptance off, the review gate alone still looks
// at the branch: no commits, no review; a commit, a review.
func TestNoChangesWithoutAcceptSkipsReview(t *testing.T) {
	ctx := context.Background()
	r := newLandRig(t, LandingOptions{ReviewDefault: ReviewDefaultSame}, nil)
	research := r.create(CreateInput{Brief: "Investigate the flaky test", Dir: landRepo(t)})
	if _, err := r.svc.Done(ctx, research.ID, done); err != nil {
		t.Fatal(err)
	}
	if d := r.get(research.ID); d.State != StateDone || d.AcceptState != AcceptNoChanges {
		t.Fatalf("no commits, acceptance off: %s %s", d.State, d.AcceptState)
	}
	coded := r.create(CreateInput{Brief: "Add a widget", Dir: landRepo(t)})
	commitIn(t, coded.WorkDir, "widget.go", "package widget\n")
	if _, err := r.svc.Done(ctx, coded.ID, done); err != nil {
		t.Fatal(err)
	}
	if d := r.get(coded.ID); d.State != StateInReview || d.ReviewRound != 1 {
		t.Fatalf("a job with code was not reviewed: %s round %d", d.State, d.ReviewRound)
	}
}

// TestNoChangesCommitsThatCancelOut: commits that add up to nothing are no changes too; work left
// uncommitted is still refused, never closed as "no changes".
func TestNoChangesCommitsThatCancelOut(t *testing.T) {
	ctx := context.Background()
	r := newAcceptRig(t, "true", LandingOptions{ReviewDefault: ReviewDefaultSame})
	job := r.create(CreateInput{Brief: "Try an approach and report", Dir: landRepo(t)})
	commitIn(t, job.WorkDir, "spike.go", "package spike\n")
	gitIn(t, job.WorkDir, "rm", "-q", "spike.go")
	gitIn(t, job.WorkDir, "commit", "-q", "-m", "remove the spike")
	writeIn(t, job.WorkDir, "notes.md", "uncommitted\n")
	if _, err := r.svc.Done(ctx, job.ID, done); err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
		t.Fatalf("uncommitted work was not refused: %v", err)
	}
	gitIn(t, job.WorkDir, "clean", "-fq")
	if _, err := r.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	if d := r.get(job.ID); d.State != StateDone || d.AcceptState != AcceptNoChanges {
		t.Fatalf("commits that cancel out: %s %s", d.State, d.AcceptState)
	}
}

// TestNoChangesThenCommitsIsALandAgain (review finding 1): commits that arrive after a
// no-changes done (the human messaged the agent to carry on) end "no changes": Close refuses
// instead of deleting them, and the job becomes an ordinary land item whose check is stale.
func TestNoChangesThenCommitsIsALandAgain(t *testing.T) {
	ctx := context.Background()
	r := newAcceptRig(t, "true", LandingOptions{ReviewDefault: ReviewDefaultSame})
	research := done
	research.NoCommitsReason = "research"
	job := r.create(CreateInput{Brief: "Compare the libraries", Dir: landRepo(t)})
	if _, err := r.svc.Done(ctx, job.ID, research); err != nil {
		t.Fatal(err)
	}
	shown := gitIn(t, job.WorkDir, "rev-parse", "HEAD")
	commitIn(t, job.WorkDir, "optionb.go", "package optionb\n")

	// Close from the sweep, on a job still recorded as empty: refused, the commit kept.
	if _, err := r.svc.Teardown(ctx, job.ID); err == nil || !strings.Contains(err.Error(), "has changed since it finished with no code changes") {
		t.Fatalf("close over new commits: %v", err)
	}
	// The app's Close is a discard pinned to the head it showed: refused once a commit came.
	if _, err := r.svc.LandWith(ctx, job.ID, LandDiscard, "you", LandFlags{Head: shown}); err == nil || !strings.Contains(err.Error(), "a commit came since") {
		t.Fatalf("a pinned close over new commits: %v", err)
	}
	if out := gitIn(t, job.WorkDir, "log", "--oneline", "-1"); !strings.Contains(out, "optionb.go") {
		t.Fatalf("the commit is gone: %s", out)
	}
	d := r.get(job.ID)
	if d.AcceptState != AcceptStale || d.HeldForYou == nil || d.LandState != "" {
		t.Fatalf("after commits: accept %s held %+v land %q", d.AcceptState, d.HeldForYou, d.LandState)
	}
	view, err := r.svc.ReviewOf(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !view.Land.Allowed[LandPR] || view.Land.Evidence == "" {
		t.Fatalf("the branch with code is not a land with stale evidence: %+v", view.Land)
	}
}

// TestNoChangesRefreshedByTheSupervisor: the queue reads no git, so the supervisor's pass turns a
// no-changes job that gained commits back into a land item.
func TestNoChangesRefreshedByTheSupervisor(t *testing.T) {
	ctx := context.Background()
	r := newAcceptRig(t, "true", LandingOptions{})
	research := done
	research.NoCommitsReason = "research"
	job := r.create(CreateInput{Brief: "Compare the libraries", Dir: landRepo(t)})
	if _, err := r.svc.Done(ctx, job.ID, research); err != nil {
		t.Fatal(err)
	}
	commitIn(t, job.WorkDir, "optionb.go", "package optionb\n")
	r.svc.scanMerged(ctx)
	if rec, _ := r.db.GetJob(ctx, mustParse(job.ID)); rec.AcceptState != AcceptStale {
		t.Fatalf("after the supervisor's pass: %s", rec.AcceptState)
	}
}
