// Tests for update from main (update.go, j_260): a clean merge, the refusals (dirty, mid-turn, in
// review, a land waiting, not allowed), a conflict that is aborted and named, and what happens to
// the check and review that came before.

package jobs

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/store"
)

// idle ends the turn of the agent in pane.
func idle(t *testing.T, r *rig, pane string) {
	t.Helper()
	if err := r.fake.SetStatus(pane, herdr.StatusIdle); err != nil {
		t.Fatal(err)
	}
}

// updateJob is a finished, checked job with one commit, and main one commit ahead of it.
func updateJob(t *testing.T, r *rig, repo, mainFile, mainBody string) Detail {
	t.Helper()
	job := landedJob(t, r, repo)
	commitIn(t, repo, mainFile, mainBody)
	idle(t, r, job.PaneID) // its turn is over
	return job
}

func TestUpdateFromMainClean(t *testing.T) {
	l := newFreshRig(t, "true", LandingOptions{MergeMode: "merge"})
	ctx := context.Background()
	repo := landRepo(t)
	job := updateJob(t, l.rig, repo, "other.go", "package other\n")
	before := gitIn(t, job.WorkDir, "rev-parse", "HEAD")
	mainHead := gitIn(t, repo, "rev-parse", "HEAD")
	if job.AcceptState != AcceptAccepted || l.checkedAt(job.ID) != before {
		t.Fatalf("setup: %s (%s)", job.AcceptState, job.AcceptDetail)
	}
	l.edit(job.ID, func(r *store.JobRecord) { r.ReviewVerdict, r.ReviewCommit = VerdictApprove, before })

	result, err := l.svc.UpdateFromMain(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	head := gitIn(t, job.WorkDir, "rev-parse", "HEAD")
	if head == before || gitIn(t, job.WorkDir, "rev-list", "--count", "HEAD..main") != "0" {
		t.Fatalf("not merged: %s", head)
	}
	if gitIn(t, repo, "rev-parse", "HEAD") != mainHead || gitIn(t, repo, "status", "--porcelain") != "" {
		t.Fatal("the main checkout was touched")
	}
	// The old pass does not count for the new commit: the check ran again, at it.
	if got := l.checkedAt(job.ID); got != head {
		t.Fatalf("checked at %s, head %s (%s)", got, head, result.Did)
	}
	d := l.get(job.ID)
	if d.AcceptState != AcceptAccepted || d.State != StateDone {
		t.Fatalf("after: %s %s", d.State, d.AcceptState)
	}
	for kind, want := range map[string]string{EventAccept: "Stale: main was merged in", EventReview: "the merge of main came after it and was not reviewed",
		EventLand: "Merged main into the branch by you"} {
		if !hasEvent(d, kind, want) {
			t.Errorf("timeline lacks %q: %+v", want, d.Timeline)
		}
	}
	if !strings.Contains(result.Did, "running it again") || !strings.Contains(result.Did, "not reviewed") || !strings.Contains(result.Did, "Nothing was pushed") {
		t.Errorf("did: %s", result.Did)
	}
	view, err := l.svc.ReviewOf(ctx, job.ID)
	if err != nil || view.ReviewedCommit != before || view.Produced.Behind != 0 {
		t.Fatalf("view %+v %v", view, err)
	}
	// Again: nothing to do, nothing committed.
	again, err := l.svc.UpdateFromMain(ctx, job.ID)
	if err != nil || !strings.Contains(again.Did, "Already up to date") || gitIn(t, job.WorkDir, "rev-parse", "HEAD") != head {
		t.Fatalf("again: %+v %v", again, err)
	}
}

// With no check to start by itself, the pass goes stale and Land refuses it.
func TestUpdateFromMainLeavesEvidenceStale(t *testing.T) {
	l := newFreshRig(t, "true", LandingOptions{MergeMode: "merge"})
	ctx := context.Background()
	job := updateJob(t, l.rig, landRepo(t), "other.go", "package other\n")
	l.edit(job.ID, func(r *store.JobRecord) { r.ChangesState = ChangesMade }) // no automatic re-check
	result, err := l.svc.UpdateFromMain(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	d := l.get(job.ID)
	if d.AcceptState != AcceptStale || !strings.Contains(result.Did, "recheck") {
		t.Fatalf("%s %s: %s", d.AcceptState, d.AcceptDetail, result.Did)
	}
	if code, _ := l.svc.LandEvidence(ctx, d.Job, nil); code != AcceptStale {
		t.Fatalf("land evidence %q", code)
	}
}

func TestUpdateFromMainRefusals(t *testing.T) {
	l := newFreshRig(t, "true", LandingOptions{MergeMode: "merge"})
	ctx := context.Background()
	repo := landRepo(t)
	job := updateJob(t, l.rig, repo, "other.go", "package other\n")
	head := gitIn(t, job.WorkDir, "rev-parse", "HEAD")
	refused := func(name, want string) {
		t.Helper()
		_, err := l.svc.UpdateFromMain(ctx, job.ID)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", name, err, want)
		}
		if got := gitIn(t, job.WorkDir, "rev-parse", "HEAD"); got != head {
			t.Fatalf("%s: HEAD moved to %s", name, got)
		}
		r, err := l.db.GetJob(ctx, mustParse(job.ID))
		if err != nil || r.BranchOp != "" && r.BranchOp != branchLand {
			t.Fatalf("%s: the branch stayed reserved: %q %v", name, r.BranchOp, err)
		}
	}

	writeIn(t, job.WorkDir, "scratch.txt", "untracked\n")
	refused("untracked", "scratch.txt")
	if err := os.Remove(job.WorkDir + "/scratch.txt"); err != nil {
		t.Fatal(err)
	}
	writeIn(t, job.WorkDir, "widget.go", "package widget // edited\n")
	refused("modified", "uncommitted changes")
	gitIn(t, job.WorkDir, "checkout", "-q", "widget.go")

	// The agent is mid-turn (a message after done started one).
	if err := l.fake.SetStatus(job.PaneID, herdr.StatusWorking); err != nil {
		t.Fatal(err)
	}
	refused("working", "mid-turn")
	if err := l.fake.SetStatus(job.PaneID, herdr.StatusBlocked); err != nil {
		t.Fatal(err)
	}
	refused("blocked", "mid-turn")
	if err := l.fake.SetStatus(job.PaneID, herdr.StatusIdle); err != nil {
		t.Fatal(err)
	}

	set := func(change func(*store.JobRecord)) { l.edit(job.ID, change) }
	set(func(r *store.JobRecord) { r.State = string(StateInReview) })
	refused("in review", "in review")
	set(func(r *store.JobRecord) { r.State, r.LandRequest = string(StateDone), LandMerge })
	refused("land waiting", "land request")
	set(func(r *store.JobRecord) { r.LandRequest, r.AcceptState = "", AcceptChecking })
	refused("checking", "running the check")
	set(func(r *store.JobRecord) { r.AcceptState = AcceptAccepted })

	if _, err := l.svc.UpdateFromMain(ctx, job.ID); err != nil {
		t.Fatalf("once settled: %v", err)
	}
}

func TestUpdateFromMainConflict(t *testing.T) {
	l := newFreshRig(t, "true", LandingOptions{MergeMode: "merge"})
	ctx := context.Background()
	repo := landRepo(t)
	job := updateJob(t, l.rig, repo, "widget.go", "package other\n")
	before := gitIn(t, job.WorkDir, "rev-parse", "HEAD")
	_, err := l.svc.UpdateFromMain(ctx, job.ID)
	if err == nil || !strings.Contains(err.Error(), "conflicts in widget.go") || !IsValidation(err) {
		t.Fatalf("err = %v", err)
	}
	if gitIn(t, job.WorkDir, "rev-parse", "HEAD") != before || gitIn(t, job.WorkDir, "status", "--porcelain") != "" {
		t.Fatalf("not aborted: %s", gitIn(t, job.WorkDir, "status"))
	}
	if _, err := os.Stat(gitIn(t, job.WorkDir, "rev-parse", "--path-format=absolute", "--git-path", "MERGE_HEAD")); !os.IsNotExist(err) {
		t.Fatalf("MERGE_HEAD left: %v", err)
	}
	d := l.get(job.ID)
	if d.AcceptState != AcceptAccepted || !hasEvent(d, EventLand, "not done") {
		t.Fatalf("%s %+v", d.AcceptState, d.Timeline)
	}
}

// A branch with no commits of its own fast-forwards, and is not then read as merged by hand.
func TestUpdateFromMainNoCommitsIsNotMerged(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job := m.create(CreateInput{Brief: "Add a widget", Dir: m.repo})
	commitIn(t, m.repo, "other.go", "package other\n")
	idle(t, m.rig, job.PaneID)
	result, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageUpdate, Reason: "behind main"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := m.db.GetJob(ctx, mustParse(job.ID))
	main := gitIn(t, m.repo, "rev-parse", "HEAD")
	if err != nil || r.BaseCommit != main || gitIn(t, job.WorkDir, "rev-parse", "HEAD") != main {
		t.Fatalf("base commit %s, main %s: %v (%s)", r.BaseCommit, main, err, result.Did)
	}
	d := m.get(job.ID)
	if !hasEvent(d, EventManage, "Merged main into the branch by lead-alpha (why: behind main)") || d.LandState != "" {
		t.Fatalf("%s %+v", d.LandState, d.Timeline)
	}
	if _, err := m.svc.Manage(ctx, job.ID, m.beta, ManageInput{Action: ManageUpdate, Reason: "x"}); err == nil {
		t.Fatal("another project's lead updated it")
	}
}
