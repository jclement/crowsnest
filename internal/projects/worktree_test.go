package projects

import (
	"context"
	"path/filepath"
	"testing"
)

// A herdr worktree lies outside its project's folder; it is still the project's to show.
func TestForWorktree(t *testing.T) {
	_, db, home := newService(t)
	ctx := context.Background()
	worktrees := resolve(mkdir(t, filepath.Join(home, "wt")))
	svc := New(Options{Store: db, Home: home, WorktreesDir: worktrees, Roles: func(string) bool { return true }})
	for name, dir := range map[string]string{"be": "Developer/be", "site": "a/site", "other site": "b/site"} {
		if _, err := svc.Create(ctx, Input{Name: ptr(name), Dir: ptr(mkdir(t, filepath.Join(home, dir)))}); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[string]string{
		filepath.Join(worktrees, "be", "feature-2733"):        "be",
		filepath.Join(worktrees, "be", "feature-2733", "sub"): "be",
		filepath.Join(worktrees, "bee", "x"):                  "",
		filepath.Join(worktrees, "site", "x"):                 "", // two projects share the folder name
		filepath.Join(home, "Developer", "be"):                "", // the project's own folder is ForDir's
		"":                                                    "",
	} {
		project, ok := svc.ForWorktree(ctx, dir)
		if project.Name != want || ok != (want != "") {
			t.Errorf("ForWorktree(%q) = %q %v, want %q", dir, project.Name, ok, want)
		}
	}
}
