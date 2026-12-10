package jobs

import (
	"path/filepath"
	"testing"

	"github.com/jclement/crowsnest/internal/store"
)

// A lead may start a job in its own project's herdr worktree folder without asking, but not in
// another repository's worktrees, a sibling folder or a path that only shares a prefix.
func TestLeadMayUseItsProjectsWorktrees(t *testing.T) {
	worktrees := t.TempDir()
	root := "/src/shop"
	s := &Service{}
	s.opts.Launch.WorktreeRoot = worktrees
	who := creator{lead: &StandingAgent{Name: "lead-shop", RootDir: root}}
	resolved, _ := filepath.EvalSymlinks(worktrees)
	cases := []struct {
		dir  string
		wide bool
	}{
		{root, false},
		{filepath.Join(resolved, "shop", "job-1-x"), false},
		{filepath.Join(resolved, "shop"), false},
		{filepath.Join(resolved, "other", "job-1-x"), true},
		{filepath.Join(resolved, "shopper", "job-1"), true},
		{"/src/other", true},
	}
	for _, c := range cases {
		got := s.widerThanAllowed(t.Context(), who, store.JobRecord{Engine: EngineClaude, Dir: c.dir})
		if (len(got) > 0) != c.wide {
			t.Errorf("dir %s: wider=%v, want %v", c.dir, got, c.wide)
		}
	}
}
