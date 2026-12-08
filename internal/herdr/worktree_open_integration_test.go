//go:build integration

// worktree.open against a real herdr (j_125 step 2's first check): a job's worktree whose Space
// was closed is reopened by its branch, grouped under its repository's Space again, and
// worktree.remove still works on it and leaves the branch.

package herdr

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/scratchgit"
)

func TestIntegrationWorktreeOpenByBranch(t *testing.T) {
	session := newTestSession(t)
	client := session.Client
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := scratchgit.Init(repo); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	repo, _ = filepath.EvalSymlinks(repo)

	parent, err := client.WorkspaceCreate(ctx, WorkspaceCreateParams{Label: "repo", Cwd: repo})
	if err != nil {
		t.Fatalf("workspace.create: %v", err)
	}
	branch := "job/7-open-test"
	path := filepath.Join(t.TempDir(), "job-7")
	created, err := client.WorktreeCreate(ctx, WorktreeCreateParams{Cwd: repo, Branch: branch, Path: path, Label: "job 7"})
	if err != nil {
		t.Fatalf("worktree.create: %v", err)
	}
	if err := client.WorkspaceClose(ctx, created.Workspace.ID); err != nil {
		t.Fatalf("workspace.close: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("closing the Space removed the checkout: %v", err)
	}

	opened, err := client.WorktreeOpen(ctx, WorktreeOpenParams{WorkspaceID: parent.Workspace.ID, Branch: branch, Label: "job 7 again"})
	if err != nil {
		t.Fatalf("worktree.open by branch: %v", err)
	}
	t.Logf("worktree.open = %+v", opened)
	tree := opened.Workspace.Worktree
	if tree == nil || !tree.IsLinked || !sameTestDir(tree.CheckoutPath, path) || opened.AlreadyOpen {
		t.Fatalf("reopened on %+v, want the linked checkout %s", tree, path)
	}
	list, err := client.WorkspaceList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var parentKey string
	for _, ws := range list {
		if ws.ID == parent.Workspace.ID && ws.Worktree != nil {
			parentKey = ws.Worktree.RepoKey
		}
	}
	if parentKey == "" || tree.RepoKey != parentKey {
		t.Fatalf("reopened Space's repo_key %q, the repository Space's %q: not grouped", tree.RepoKey, parentKey)
	}

	again, err := client.WorktreeOpen(ctx, WorktreeOpenParams{WorkspaceID: parent.Workspace.ID, Branch: branch})
	if err != nil || !again.AlreadyOpen || again.Workspace.ID != opened.Workspace.ID {
		t.Fatalf("a second open = %+v, %v; want the same Space, already_open", again, err)
	}

	if _, err := client.WorktreeRemove(ctx, WorktreeRemoveParams{WorkspaceID: opened.Workspace.ID}); err != nil {
		t.Fatalf("worktree.remove on the reopened Space: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the checkout is still there after worktree.remove: %v", err)
	}
	if out := gitIn(t, repo, "branch", "--list", branch); !strings.Contains(out, branch) {
		t.Fatalf("worktree.remove deleted the branch: %q", out)
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:gosec // a scratch repository
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

func sameTestDir(a, b string) bool {
	ra, _ := filepath.EvalSymlinks(a)
	rb, _ := filepath.EvalSymlinks(b)
	return ra != "" && ra == rb
}
