package changes

import (
	"context"
	"testing"
	"time"
)

// A job in a worktree it did not create (a pull request's) shows the branch's changes, not only
// what changed since the job started, and offers that narrower view.
func TestJobInAnExistingWorktree(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	git(t, f.main, "update-ref", "refs/remotes/origin/main", "HEAD")
	git(t, f.main, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	f.res.job = Target{Subject: "j_1", Kind: KindJob, JobID: "j_1", Label: "j_1", Root: f.wt, Since: time.Now().Add(time.Hour)}

	branch, err := f.svc.Summary(ctx, job1, ScopeAll, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fileOf(branch, "app.go"); !ok || branch.BaseLabel != "where it left origin/main" || len(branch.BaseChoices) != 2 {
		t.Fatalf("branch view: %q %d choices, files %v", branch.BaseLabel, len(branch.BaseChoices), branch.Files)
	}

	since, err := f.svc.Summary(ctx, Ask{Kind: KindJob, Ref: "j_1", Base: BaseSession}, ScopeAll, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fileOf(since, "app.go"); ok || since.BaseLabel != "HEAD when the job started" {
		t.Fatalf("since the job started: %q, files %v", since.BaseLabel, since.Files)
	}
	if _, ok := fileOf(since, "b.go"); !ok {
		t.Fatal("the uncommitted file is part of both views")
	}
}
