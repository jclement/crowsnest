package scratchgit

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A machine that signs every commit, with a signer that always refuses, as Jeff's did from a
// rig's environment. Plain commits fail there; in a scratch repository, and in a worktree of it,
// they do not.
func TestScratchRepositoriesNeverSign(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	global := filepath.Join(t.TempDir(), "gitconfig")
	config := "[commit]\n\tgpgsign = true\n[tag]\n\tgpgsign = true\n[gpg]\n\tprogram = false\n"
	if err := os.WriteFile(global, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	run := func(dir string, args ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput() //nolint:gosec // fixed test commands
		return string(out), err
	}

	root := t.TempDir()
	repo, worktree := filepath.Join(root, "repo"), filepath.Join(root, "wt")
	if err := os.Mkdir(repo, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := Init(repo); err != nil {
		t.Fatal(err)
	}
	for _, step := range [][]string{
		{repo, "commit", "-q", "--allow-empty", "-m", "first"},
		{repo, "tag", "-a", "v1", "-m", "v1"},
		{repo, "worktree", "add", "-q", "-b", "job/1", worktree},
		{worktree, "commit", "-q", "--allow-empty", "-m", "an agent's"},
	} {
		if out, err := run(step[0], step[1:]...); err != nil {
			t.Fatalf("git %v: %v %s", step[1:], err, out)
		}
	}
	// The rig is real: without the setting, the same commit is refused.
	if out, err := run(repo, "-c", "commit.gpgsign=true", "commit", "-q", "--allow-empty", "-m", "signed"); err == nil {
		t.Fatalf("a signed commit went through, so this test proves nothing: %s", out)
	}
}

// makesRepo matches a "git init" in Go or TypeScript: the argument on its own (not a commit
// message, which follows "-m"), or the command in a shell string.
var makesRepo = regexp.MustCompile("[\"'`]init[\"'`]|\\bgit (-C \\S+ )?init\\b")

var commitMessage = regexp.MustCompile("[\"'`]-m[\"'`], *[\"'`]init[\"'`]")

// Every repository made in Go code or by the browser rigs goes through the shared helpers.
func TestOnlyTheHelpersMakeRepositories(t *testing.T) {
	root := filepath.Join("..", "..")
	helpers := map[string]bool{
		filepath.Join("internal", "scratchgit", "scratchgit.go"):      true,
		filepath.Join("internal", "scratchgit", "scratchgit_test.go"): true,
		filepath.Join("web", "e2e", "support", "git.ts"):              true,
	}
	found := map[string]bool{}
	for _, top := range []string{"cmd", "internal", filepath.Join("web", "e2e")} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "node_modules" || strings.HasPrefix(entry.Name(), ".scratch-") {
					return filepath.SkipDir
				}
				return nil
			}
			if ext := filepath.Ext(path); ext != ".go" && ext != ".ts" && ext != ".mjs" {
				return nil
			}
			name, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			body, err := os.ReadFile(path) //nolint:gosec // the repository's own sources
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(body), "\n") {
				code := strings.TrimSpace(line)
				if strings.HasPrefix(code, "//") || strings.HasPrefix(code, "*") || !makesRepo.MatchString(commitMessage.ReplaceAllString(code, "")) {
					continue
				}
				found[name] = true
				if !helpers[name] {
					t.Errorf("%s:%d makes a git repository itself; use scratchgit.Init (Go) or initRepo (web/e2e/support/git.ts), so it never signs: %s", name, i+1, code)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// The scan still recognises an init: it sees the helpers' own.
	for _, helper := range []string{filepath.Join("internal", "scratchgit", "scratchgit.go"), filepath.Join("web", "e2e", "support", "git.ts")} {
		if !found[helper] {
			t.Errorf("the scan no longer finds the init in %s", helper)
		}
	}
}
