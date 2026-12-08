// Tidy (j_125 plan, step 9): safe items go in one press, items with work say what they would
// lose, and nothing with work is removed without its own confirmation.

package jobs

import (
	"context"
	"strings"
	"testing"
	"time"
)

func emptyDoneJob(t *testing.T, r *rig, repo string) Detail {
	t.Helper()
	job := r.create(CreateInput{Brief: "Look at the widget", Dir: repo})
	in := done
	in.NoCommitsReason = "nothing needed changing"
	if _, err := r.svc.Done(context.Background(), job.ID, in); err != nil {
		t.Fatal(err)
	}
	return r.get(job.ID)
}

func findTidy(items []TidyItem, id string) (TidyItem, bool) {
	for _, item := range items {
		if item.Job.ID == id {
			return item, true
		}
	}
	return TidyItem{}, false
}

func hasAction(item TidyItem, action string) bool {
	for _, a := range item.Actions {
		if a == action {
			return true
		}
	}
	return false
}

// slowTidyRig is proofRig with automatic tidying an hour away, so Tidy sees what it would remove.
func slowTidyRig(t *testing.T) *rig {
	t.Helper()
	return newLandRig(t, LandingOptions{MergeMode: "merge"}, func(o *Options) { o.SpaceCloseDelay = time.Hour })
}

func TestTidySortsSafeFromWorkAndRemovesOnlyTheSafe(t *testing.T) {
	ctx := context.Background()
	r := slowTidyRig(t)
	repo := landRepo(t)
	work := landedJob(t, r, repo)
	empty := emptyDoneJob(t, r, repo)
	view, err := r.svc.Tidy(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := findTidy(view.Work, work.ID)
	if !ok || w.Loss.Commits != 1 || w.LossText != "1 commit not merged or pushed" || !hasAction(w, TidyDiscard) || !hasAction(w, TidyClose) {
		t.Fatalf("the job with a commit: %+v (found %v)", w, ok)
	}
	e, ok := findTidy(view.Safe, empty.ID)
	if !ok || e.Loss.Any() || !hasAction(e, TidyRemove) {
		t.Fatalf("the empty job: %+v (found %v)", e, ok)
	}
	out := r.svc.TidyApply(ctx, TidyRemove, []string{work.ID, empty.ID}, false)
	if out[0].OK || !strings.Contains(out[0].Error, "has work") || !out[1].OK {
		t.Fatalf("remove: %+v", out)
	}
	if !exists(work.WorkDir) || !branchExists(t, repo, work.WorktreeBranch) || exists(empty.WorkDir) {
		t.Fatal("remove took the wrong worktree")
	}
	// Discard with work: refused without the confirmation, and in bulk even with it.
	if out := r.svc.TidyApply(ctx, TidyDiscard, []string{work.ID}, false); out[0].OK {
		t.Fatalf("discard without confirmation: %+v", out)
	}
	if out := r.svc.TidyApply(ctx, TidyDiscard, []string{work.ID, empty.ID}, true); out[0].OK {
		t.Fatalf("a bulk discard took work: %+v", out)
	}
	if out := r.svc.TidyApply(ctx, TidyDiscard, []string{work.ID}, true); !out[0].OK {
		t.Fatalf("confirmed discard: %+v", out)
	}
	if exists(work.WorkDir) || branchExists(t, repo, work.WorktreeBranch) {
		t.Fatal("the confirmed discard left the worktree or branch")
	}
	// Both are now records with nothing on disk: safe to archive, and then gone from Tidy.
	view, _ = r.svc.Tidy(ctx, nil)
	if rec, ok := findTidy(view.Safe, work.ID); !ok || rec.Kind != TidyRecord {
		t.Fatalf("the discarded job's record: %+v %v", rec, ok)
	}
	if out := r.svc.TidyApply(ctx, TidyArchive, []string{work.ID, empty.ID}, false); !out[0].OK || !out[1].OK {
		t.Fatalf("archive: %+v", out)
	}
	view, _ = r.svc.Tidy(ctx, nil)
	if len(view.Safe)+len(view.Work) != 0 {
		t.Fatalf("still listed: %+v", view)
	}
}

func TestTidyNeverDiscardsFilesAndCloseKeepsTheWorktree(t *testing.T) {
	ctx := context.Background()
	r := proofRig(t)
	repo := landRepo(t)
	job := landedJob(t, r, repo)
	writeIn(t, job.WorkDir, "notes.txt", "not committed\n")
	item, ok := r.svc.TidyItemOf(ctx, job.ID)
	if !ok || item.Safe || item.Loss.Untracked != 1 || hasAction(item, TidyDiscard) {
		t.Fatalf("item %+v", item)
	}
	if out := r.svc.TidyApply(ctx, TidyDiscard, []string{job.ID}, true); out[0].OK || !strings.Contains(out[0].Error, "never forces") {
		t.Fatalf("discard of untracked files: %+v", out)
	}
	space := r.record(job.ID).WorkspaceID
	if out := r.svc.TidyApply(ctx, TidyClose, []string{job.ID}, false); !out[0].OK {
		t.Fatalf("close: %+v", out)
	}
	if closed := r.fake.Closed(); len(closed) != 1 || closed[0] != space {
		t.Fatalf("closed %v", closed)
	}
	if !exists(job.WorkDir) || !branchExists(t, repo, job.WorktreeBranch) || len(r.fake.Removed()) != 0 {
		t.Fatal("close removed the worktree or branch")
	}
	if err := r.svc.CloseSpace(ctx, job.ID); err == nil || !strings.Contains(err.Error(), "already closed") {
		t.Fatalf("second close: %v", err)
	}
	if _, ok := r.svc.TidyItemOf(ctx, "j_999"); ok {
		t.Fatal("an unknown job")
	}
}

func TestTidyFiltersByProjectAndSkipsLiveJobs(t *testing.T) {
	ctx := context.Background()
	r := proofRig(t)
	repo := landRepo(t)
	job := landedJob(t, r, repo)
	live := r.create(CreateInput{Brief: "Still going", Dir: repo})
	other := int64(42)
	view, _ := r.svc.Tidy(ctx, &other)
	if len(view.Safe)+len(view.Work) != 0 {
		t.Fatalf("another project's tidy: %+v", view)
	}
	mine := job.ProjectID
	view, _ = r.svc.Tidy(ctx, &mine)
	if _, ok := findTidy(view.Work, job.ID); !ok {
		t.Fatalf("its own project's tidy: %+v", view)
	}
	if _, ok := findTidy(append(view.Safe, view.Work...), live.ID); ok {
		t.Fatal("a live job is listed")
	}
	if out := r.svc.TidyApply(ctx, TidyArchive, []string{live.ID}, false); out[0].OK {
		t.Fatal("a live job was archived")
	}
}

func TestAProjectWithAWorktreeLeftIsNotDeleted(t *testing.T) {
	ctx := context.Background()
	r := proofRig(t)
	repo := landRepo(t)
	job := landedJob(t, r, repo)
	project := job.ProjectID
	if _, why := r.svc.ProjectDeleteBlocked(ctx, project); !strings.Contains(why, "1 worktree holds work") {
		t.Fatalf("with work: %q", why)
	}
	if out := r.svc.TidyApply(ctx, TidyDiscard, []string{job.ID}, true); !out[0].OK {
		t.Fatalf("discard: %+v", out)
	}
	if holdings, why := r.svc.ProjectDeleteBlocked(ctx, project); why != "" || holdings.Jobs < 1 {
		t.Fatalf("after the discard: %q %+v", why, holdings)
	}
	live := r.create(CreateInput{Brief: "Another", Dir: repo})
	if _, why := r.svc.ProjectDeleteBlocked(ctx, live.ProjectID); !strings.Contains(why, "not finished") {
		t.Fatalf("with a live job: %q", why)
	}
}
