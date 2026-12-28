package landing

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jclement/crowsnest/internal/scratchgit"
)

func TestCheckoutsSayWhatOnlyTheyHold(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	write(t, r.main, "README.md", "changed\n")
	write(t, r.main, "notes/a.txt", "new\n")
	write(t, r.main, "notes/b.txt", "new\n")
	run(t, r.main, "git", "config", "status.showUntrackedFiles", "no")
	r.commitInWorktree("widget.go", "package widget\n", "widget")

	list, more, err := Checkouts(ctx, r.main, 10)
	if err != nil || len(more) != 0 || len(list) != 2 {
		t.Fatalf("%+v, %v more, %v", list, more, err)
	}
	main, tree := list[0], list[1]
	if !main.Main || main.Words() != "1 changed file, 2 untracked files" || !main.NoRemote {
		t.Fatalf("the repository's own checkout: %+v (%s)", main, main.Words())
	}
	if tree.Main || tree.Branch != r.branch || tree.Any() {
		t.Fatalf("a clean worktree with no remote to compare: %+v", tree)
	}

	// With a remote that has only the first commit, the worktree's commit is on no remote.
	remote := filepath.Join(t.TempDir(), "remote.git")
	if err := scratchgit.InitBare(remote); err != nil {
		t.Fatal(err)
	}
	run(t, r.main, "git", "remote", "add", "origin", remote)
	run(t, r.main, "git", "push", "-q", "origin", "HEAD")
	list, _, err = Checkouts(ctx, r.main, 10)
	if err != nil || list[1].Words() != "1 commit not pushed" || list[0].Unpushed != 0 {
		t.Fatalf("with a remote: %+v %v", list, err)
	}
	if list, more, err := Checkouts(ctx, r.main, 1); err != nil || len(list) != 1 || len(more) != 1 {
		t.Fatalf("limited: %+v, %v more, %v", list, more, err)
	}
	if list, _, err := Checkouts(ctx, t.TempDir(), 10); err != nil || len(list) != 0 {
		t.Fatalf("a plain folder: %+v %v", list, err)
	}
	broken := t.TempDir()
	write(t, broken, ".git", "gitdir: /nowhere\n")
	if list := CheckoutsAt(ctx, []string{broken, broken + "/gone"}); len(list) != 1 || !list[0].Unreadable {
		t.Fatalf("a checkout git cannot read, and one that is gone: %+v", list)
	}
	// A project may be a link into a repository.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(r.main, "notes"), link); err != nil {
		t.Fatal(err)
	}
	if list, _, err := Checkouts(ctx, link, 10); err != nil || len(list) != 2 {
		t.Fatalf("through a link: %+v %v", list, err)
	}
}
