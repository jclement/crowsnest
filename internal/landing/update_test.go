// What UpdateFromBase refuses before it runs a merge (j_260): the main checkout, a protected
// branch and a worktree that is not on the job's branch. The merge itself is covered through the
// jobs service (internal/jobs/update_test.go).

package landing

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/scratchgit"
)

func TestUpdateFromBaseRefusesWhereItMustNotCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for key, value := range map[string]string{"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GIT_AUTHOR_NAME": "T",
		"GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "T", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(key, value)
	}
	ctx := context.Background()
	main := t.TempDir()
	if err := scratchgit.Init(main); err != nil {
		t.Fatal(err)
	}
	run := func(dir string, args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // test fixture
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run(main, "commit", "-q", "--allow-empty", "-m", "first")
	tree := filepath.Join(t.TempDir(), "job")
	run(main, "worktree", "add", "-q", "-b", "develop", tree)
	run(main, "commit", "-q", "--allow-empty", "-m", "second")
	before, err := Head(ctx, tree)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		in   UpdateInput
		want string
	}{
		"main checkout": {UpdateInput{WorkDir: main, Branch: "main", Base: "develop"}, "main checkout"},
		"protected":     {UpdateInput{WorkDir: tree, Branch: "develop", Base: "main", Protected: []string{"develop"}}, "protected"},
		"other branch":  {UpdateInput{WorkDir: tree, Branch: "job/1", Base: "main"}, "not on the job's branch"},
		"no base":       {UpdateInput{WorkDir: tree, Branch: "develop", Base: "nope"}, "does not exist"},
	} {
		if _, err := UpdateFromBase(ctx, c.in); !IsRefusal(err) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want a refusal saying %q", name, err, c.want)
		}
	}
	if after, err := Head(ctx, tree); err != nil || after != before {
		t.Fatalf("a refused update moved the branch: %s %v", after, err)
	}
}
