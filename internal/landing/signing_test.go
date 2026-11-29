package landing

import (
	"context"
	"strings"
	"testing"
)

// A user whose commits are signed, when the signer refuses: Land must say that, in words, with the
// way out, and leave the main checkout as it was. It must not read as a conflict, though git
// leaves a merge in progress, as a conflict does.
func TestMergeSaysWhenSigningWasRefused(t *testing.T) {
	for name, config := range map[string][][2]string{
		"gpg":     {{"gpg.program", "false"}},
		"ssh key": {{"gpg.format", "ssh"}, {"user.signingkey", "/nonexistent/key.pub"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRepo(t)
			write(t, r.worktree, "feature.go", "package main\n")
			run(t, r.worktree, "git", "add", ".")
			run(t, r.worktree, "git", "commit", "-q", "-m", "feature")
			for _, setting := range append(config, [2]string{"commit.gpgsign", "true"}) {
				run(t, r.main, "git", "config", setting[0], setting[1])
			}
			ctx := context.Background()
			before, err := Head(ctx, r.main)
			if err != nil {
				t.Fatal(err)
			}

			_, err = Merge(ctx, MergeInput{MainDir: r.main, WorkDir: r.worktree, Branch: r.branch, Base: "main", Mode: ModeMerge})
			if !IsRefusal(err) {
				t.Fatalf("got %v, want a refusal", err)
			}
			t.Logf("the refusal: %v", err)
			for _, want := range []string{"git could not sign the commit", "main is unchanged", "Land again"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal does not say %q: %v", want, err)
				}
			}
			if strings.Contains(err.Error(), "conflict") {
				t.Errorf("a refused signature reads as a conflict: %v", err)
			}
			if after, _ := Head(ctx, r.main); after != before {
				t.Errorf("main moved from %s to %s", before, after)
			}
			if _, err := git(ctx, r.main, "rev-parse", "--verify", "--quiet", "MERGE_HEAD"); err == nil {
				t.Error("the merge is still in progress")
			}
			if changed, err := trackedOrUntracked(ctx, r.main); err != nil || len(changed) > 0 {
				t.Errorf("the checkout is not clean: %v %v", changed, err)
			}
		})
	}
}
