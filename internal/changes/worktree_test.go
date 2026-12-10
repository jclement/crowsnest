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

// A note written "since the job started" is saved against that comparison, and is not called
// outdated by the branch's own view.
func TestCommentSinceTheJobStarted(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	git(t, f.main, "update-ref", "refs/remotes/origin/main", "HEAD")
	git(t, f.main, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	write(t, f.wt, "app.go", "package app\n\nfunc A() { println(2) }\n") // the job edits what the branch changed
	f.res.job = Target{Subject: "j_1", Kind: KindJob, JobID: "j_1", Label: "j_1", Root: f.wt, Since: time.Now().Add(time.Hour)}

	ask := Ask{Kind: KindJob, Ref: "j_1", Base: BaseSession}
	since, err := f.svc.Summary(ctx, ask, ScopeAll, false)
	if err != nil {
		t.Fatal(err)
	}
	file, ok := fileOf(since, "app.go")
	if !ok {
		t.Fatalf("files: %v", since.Files)
	}
	for _, side := range []string{SideOld, SideNew} {
		if _, err := f.svc.AddComment(ctx, ask, CommentAsk{Path: "app.go", Scope: ScopeAll, Side: side, LineStart: 3, LineEnd: 3, Body: "why", Hash: file.Hash}); err != nil {
			t.Fatalf("%s side: %v", side, err)
		}
	}
	list, err := f.svc.Comments(ctx, job1)
	if err != nil {
		t.Fatal(err)
	}
	if list.Outdated != 0 || list.Drafts != 2 {
		t.Fatalf("outdated %d, drafts %d", list.Outdated, list.Drafts)
	}
}
