// The six proofs before a worktree is removed (j_125 plan, section 6), and Close space / Reopen:
// a recorded path is never enough.

package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/layout"
	"github.com/jclement/crowsnest/internal/store"
)

func proofRig(t *testing.T) *rig {
	t.Helper()
	return newLandRig(t, LandingOptions{MergeMode: "merge"}, func(o *Options) { o.SpaceCloseDelay = -1 })
}

func (r *rig) mark(id string) (layout.Mark, bool) {
	r.t.Helper()
	mark, ok, err := layout.ReadMark(context.Background(), r.db, mustParse(id))
	if err != nil {
		r.t.Fatal(err)
	}
	return mark, ok
}

func (r *rig) closeSpace(id string) {
	r.t.Helper()
	if err := r.fake.WorkspaceClose(context.Background(), r.record(id).WorkspaceID); err != nil {
		r.t.Fatal(err)
	}
}

// restored drops every layout.* key, as a restore does (backup/restore.go).
func (r *rig) restored() {
	r.t.Helper()
	if _, err := r.db.DeleteKVPrefix(context.Background(), layout.KVPrefix); err != nil {
		r.t.Fatal(err)
	}
}

func branchExists(t *testing.T, repo, branch string) bool {
	t.Helper()
	return gitIn(t, repo, "branch", "--list", branch) != ""
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestTheLaunchMarksTheWorktreeItMade(t *testing.T) {
	r := proofRig(t)
	job := landedJob(t, r, landRepo(t))
	mark, ok := r.mark(job.ID)
	if !ok || !sameDir(mark.Path, job.WorkDir) || mark.Branch != job.WorktreeBranch || mark.Backfilled {
		t.Fatalf("mark %+v %v for %s on %s", mark, ok, job.WorkDir, job.WorktreeBranch)
	}
}

func TestTheRecordsBranchDiffersFromTheMarks(t *testing.T) {
	ctx := context.Background()
	r := proofRig(t)
	repo := landRepo(t)
	job := landedJob(t, r, repo)
	other := landedJob(t, r, repo)
	// The record and the mark disagree on the branch (Land re-reads the record's from git, so the
	// mark is what is made to differ): Discard would delete one of them with -D.
	if err := layout.WriteMark(ctx, r.db, mustParse(job.ID), layout.Mark{Path: job.WorkDir, Branch: other.WorktreeBranch}); err != nil {
		t.Fatal(err)
	}
	result, err := r.svc.Land(ctx, job.ID, LandDiscard, "you")
	if err != nil || result.TornDown || !strings.Contains(result.TeardownError, "is not what crowsnest recorded") {
		t.Fatalf("discard %+v %v", result, err)
	}
	if len(r.fake.Removed()) != 0 || !exists(job.WorkDir) || !exists(other.WorkDir) {
		t.Fatalf("a worktree was removed: %v", r.fake.Removed())
	}
	if !branchExists(t, repo, job.WorktreeBranch) || !branchExists(t, repo, other.WorktreeBranch) {
		t.Fatal("a branch was deleted")
	}
}

func TestARestoredRecordWithNoMarkIsReadOnly(t *testing.T) {
	ctx := context.Background()
	r := proofRig(t)
	repo := landRepo(t)
	job := landedJob(t, r, repo)
	r.closeSpace(job.ID)
	r.restored()
	if _, err := r.svc.AskChanges(ctx, job.ID, "rename it", 1); err == nil || !strings.Contains(err.Error(), "read only") {
		t.Fatalf("a fix job on a restored record: %v", err)
	}
	if why := r.svc.WriteBlocked(ctx, r.get(job.ID).Job); why == "" {
		t.Fatal("a Terminal would be allowed")
	}
	if _, err := r.svc.Reopen(ctx, job.ID); err == nil || !strings.Contains(err.Error(), "by hand") {
		t.Fatalf("reopened by the record: %v", err)
	}
	if len(r.fake.Opened()) != 0 {
		t.Fatalf("worktree.open was asked: %+v", r.fake.Opened())
	}
	view, err := r.svc.ReviewOf(ctx, job.ID)
	if err != nil || view.Produced == nil || view.WriteBlocked == "" || view.Land.Allowed[LandMerge] || view.Land.Allowed[LandDiscard] ||
		!strings.Contains(view.Land.Why[LandDiscard], "made before marks") {
		t.Fatalf("changes are read only, land refused: %+v %+v %v", view.Land, view.WriteBlocked, err)
	}
	if _, err := r.svc.Land(ctx, job.ID, LandDiscard, "you"); err == nil {
		t.Fatal("discard of an unmarked job")
	}
	if !exists(job.WorkDir) || !branchExists(t, repo, job.WorktreeBranch) {
		t.Fatal("the worktree or branch is gone")
	}
}

func TestBackfillMarksOnlyOpenProvenWorktrees(t *testing.T) {
	ctx := context.Background()
	r := proofRig(t)
	repo := landRepo(t)
	open, closed, renamed := landedJob(t, r, repo), landedJob(t, r, repo), landedJob(t, r, repo)
	r.closeSpace(closed.ID)
	gitIn(t, renamed.WorkDir, "branch", "-m", "feature/x")
	r.edit(renamed.ID, func(rec *store.JobRecord) { rec.WorktreeBranch = "feature/x" })
	r.restored() // as before marks existed
	if !r.svc.backfillMarks(ctx) {
		t.Fatal("the backfill did not run")
	}
	if mark, ok := r.mark(open.ID); !ok || !mark.Backfilled || !sameDir(mark.Path, open.WorkDir) || mark.Branch != open.WorktreeBranch {
		t.Fatalf("the open job: %+v %v", mark, ok)
	}
	if _, ok := r.mark(closed.ID); ok {
		t.Fatal("a job whose Space is closed was marked")
	}
	if _, ok := r.mark(renamed.ID); ok {
		t.Fatal("a job whose branch is not job/<id>-… was marked")
	}
	// Once: a job unmarked now stays unmarked, even with its Space open again.
	r.restored()
	if !r.svc.backfillMarks(ctx) {
		t.Fatal("a second call reports not done")
	}
	if _, ok := r.mark(open.ID); ok {
		t.Fatal("the backfill ran twice")
	}
}

func TestAClosedSpaceAndARecordNamingAnothersWorktree(t *testing.T) {
	for _, restored := range []bool{false, true} {
		name := map[bool]string{false: "marked", true: "restored"}[restored]
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			r := proofRig(t)
			repo := landRepo(t)
			job, other := landedJob(t, r, repo), landedJob(t, r, repo)
			r.closeSpace(job.ID)
			r.edit(job.ID, func(rec *store.JobRecord) {
				rec.WorkDir, rec.WorktreeBranch, rec.WorkspaceID = other.WorkDir, other.WorktreeBranch, ""
			})
			if restored {
				r.restored()
			}
			result, err := r.svc.Land(ctx, job.ID, LandDiscard, "you")
			if err == nil && result.TornDown {
				t.Fatalf("torn down: %+v", result)
			}
			if len(r.fake.Removed()) != 0 || !exists(job.WorkDir) || !exists(other.WorkDir) {
				t.Fatalf("a worktree was removed: %v", r.fake.Removed())
			}
			if !branchExists(t, repo, other.WorktreeBranch) || !branchExists(t, repo, r.record(other.ID).WorktreeBranch) {
				t.Fatal("a branch was deleted")
			}
		})
	}
}

func TestAMarkWhoseBranchIsNotTheJobsIsRefused(t *testing.T) {
	ctx := context.Background()
	r := proofRig(t)
	repo := landRepo(t)
	job := landedJob(t, r, repo)
	gitIn(t, job.WorkDir, "branch", "-m", "other-work")
	r.edit(job.ID, func(rec *store.JobRecord) { rec.WorktreeBranch = "other-work" })
	if err := layout.WriteMark(ctx, r.db, mustParse(job.ID), layout.Mark{Path: job.WorkDir, Branch: "other-work"}); err != nil {
		t.Fatal(err)
	}
	result, err := r.svc.Land(ctx, job.ID, LandDiscard, "you")
	if err != nil || result.TornDown || !strings.Contains(result.TeardownError, "is not job/") {
		t.Fatalf("discard %+v %v", result, err)
	}
	if !exists(job.WorkDir) || !branchExists(t, repo, "other-work") {
		t.Fatal("removed")
	}
}

func TestCloseThenLandOrDiscardReopensAndRemoves(t *testing.T) {
	cases := []struct {
		name     string
		action   string
		terminal bool
	}{{"land", LandMerge, false}, {"discard", LandDiscard, false}, {"reopen, terminal, land", LandMerge, true}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			r := proofRig(t)
			repo := landRepo(t)
			job := landedJob(t, r, repo)
			r.closeSpace(job.ID)
			if why := r.svc.WriteBlocked(ctx, r.get(job.ID).Job); !strings.Contains(why, "reopen it first") {
				t.Fatalf("a closed Space: %q", why)
			}
			if c.terminal {
				if _, err := r.svc.Reopen(ctx, job.ID); err != nil {
					t.Fatal(err)
				}
				if why := r.svc.WriteBlocked(ctx, r.get(job.ID).Job); why != "" {
					t.Fatalf("a Terminal on the reopened Space: %s", why)
				}
			}
			result, err := r.svc.Land(ctx, job.ID, c.action, "you")
			if err != nil || !result.TornDown {
				t.Fatalf("%s: %+v %v", c.action, result, err)
			}
			if exists(job.WorkDir) || branchExists(t, repo, job.WorktreeBranch) {
				t.Fatal("the worktree or branch is still there")
			}
			if opened := r.fake.Opened(); len(opened) != 1 || opened[0].Branch != job.WorktreeBranch {
				t.Fatalf("reopened by %+v, want the mark's branch", opened)
			}
		})
	}
}

func TestAReopenedSpaceNeedsTheProofsToWrite(t *testing.T) {
	ctx := context.Background()
	r := proofRig(t)
	repo := landRepo(t)
	job := landedJob(t, r, repo)
	r.closeSpace(job.ID)
	if _, err := r.svc.Reopen(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	// Another job's record comes to name the same branch (proof 5).
	other := landedJob(t, r, repo)
	r.edit(other.ID, func(rec *store.JobRecord) { rec.WorktreeBranch = job.WorktreeBranch })
	if why := r.svc.WriteBlocked(ctx, r.get(job.ID).Job); !strings.Contains(why, "also names") {
		t.Fatalf("write allowed: %q", why)
	}
	if _, err := r.svc.Land(ctx, job.ID, LandMerge, "you"); err == nil || !strings.Contains(err.Error(), "reopened") {
		t.Fatalf("merge on a disputed reopened Space: %v", err)
	}
}

func TestCancelledJobsCloseTheirSpaceAndKeepTheWorktree(t *testing.T) {
	ctx := context.Background()
	r := proofRig(t)
	repo := landRepo(t)
	job := r.create(CreateInput{Brief: "Something", Dir: repo})
	space := r.record(job.ID).WorkspaceID
	if _, err := r.svc.Cancel(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if closed := r.fake.Closed(); len(closed) != 1 || closed[0] != space {
		t.Fatalf("closed %v, want %s", closed, space)
	}
	if !exists(job.WorkDir) || !branchExists(t, repo, job.WorktreeBranch) {
		t.Fatal("closing removed the worktree or branch")
	}
	if !hasEvent(r.get(job.ID), EventLand, "Closed its Space") {
		t.Fatal("not on the timeline")
	}
}

func TestDiscardOfADirtyWorktreeIsNeverForced(t *testing.T) {
	ctx := context.Background()
	r := proofRig(t)
	repo := landRepo(t)
	job := landedJob(t, r, repo)
	writeIn(t, job.WorkDir, "widget.go", "package widget // edited, not committed\n")
	result, err := r.svc.Land(ctx, job.ID, LandDiscard, "you")
	if err == nil || !strings.Contains(err.Error(), "never forces") || result.TornDown {
		t.Fatalf("discard %+v %v", result, err)
	}
	if len(r.fake.Removed()) != 0 || !exists(filepath.Join(job.WorkDir, "widget.go")) {
		t.Fatal("the dirty worktree was removed")
	}
}
