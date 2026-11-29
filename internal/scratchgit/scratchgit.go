// Package scratchgit makes the throwaway git repositories of the tests, the test rigs and the
// demo. It is the only place in the Go code that runs "git init" (scratchgit_test.go checks), so
// that none of them ever signs a commit: the machine's own configuration may sign every commit,
// and a rig's scrubbed environment cannot reach the signing agent. The setting is the
// repository's own, not a -c flag or an environment variable, so that it also covers the agents
// that commit inside one and the worktrees made from it. The browser rigs' twin is
// web/e2e/support/git.ts.
package scratchgit

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// settings are written to every repository's local configuration right after init.
var settings = [][2]string{
	{"commit.gpgsign", "false"},
	{"tag.gpgsign", "false"},
	{"user.name", "Crowsnest Scratch"},
	{"user.email", "scratch@example.invalid"},
}

// Init makes an empty repository on main in dir, which must exist.
func Init(dir string) error {
	return create(dir, "init", "-q", "-b", "main")
}

// InitBare makes an empty bare repository at dir: a test's remote.
func InitBare(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("making the scratch remote: %w", err)
	}
	return create(dir, "init", "-q", "--bare")
}

func create(dir string, args ...string) error {
	if err := git(dir, args...); err != nil {
		return err
	}
	for _, setting := range settings {
		if err := git(dir, "config", "--local", setting[0], setting[1]); err != nil {
			return err
		}
	}
	return nil
}

// git runs without the machine's configuration, so its init templates and hooks stay out too.
func git(dir string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:gosec // fixed commands on a scratch directory
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s in %s: %w: %s", args[0], dir, err, strings.TrimSpace(string(out)))
	}
	return nil
}
