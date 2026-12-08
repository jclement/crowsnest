package herdr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorktreesDir(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", config)
	if got := WorktreesDir(); got != filepath.Join(home, ".herdr", "worktrees") {
		t.Fatalf("no config: %s", got)
	}
	if err := os.MkdirAll(filepath.Join(config, "herdr"), 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(config, "herdr", "config.toml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("[worktrees]\ndirectory = \"~/trees\"\n")
	if got := WorktreesDir(); got != filepath.Join(home, "trees") {
		t.Fatalf("configured: %s", got)
	}
	write("[worktrees\nnot toml")
	if got := WorktreesDir(); got != filepath.Join(home, ".herdr", "worktrees") {
		t.Fatalf("unparsable config: %s", got)
	}
}
