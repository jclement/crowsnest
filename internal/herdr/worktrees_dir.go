// herdr's worktrees folder: where worktree.create puts a checkout when given no path
// (`[worktrees] directory` in herdr's config.toml, ~/.herdr/worktrees by default). crowsnest
// removes a job's worktree only inside it (j_125 plan, section 6, proof 4).

package herdr

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// DefaultWorktreesDir is herdr's own default, before ~ is expanded.
const DefaultWorktreesDir = "~/.herdr/worktrees"

// WorktreesDir is herdr's worktrees folder as its config.toml sets it (under XDG_CONFIG_HOME, else
// ~/.config/herdr), with ~ expanded. A config that cannot be read or parsed gives the default.
func WorktreesDir() string {
	home, _ := os.UserHomeDir()
	configDir := os.Getenv("XDG_CONFIG_HOME")
	if configDir == "" {
		configDir = filepath.Join(home, ".config")
	}
	dir := DefaultWorktreesDir
	if raw, err := os.ReadFile(filepath.Join(configDir, "herdr", "config.toml")); err == nil { //nolint:gosec // herdr's own config file
		var config struct {
			Worktrees struct {
				Directory string `toml:"directory"`
			} `toml:"worktrees"`
		}
		if toml.Unmarshal(raw, &config) == nil && strings.TrimSpace(config.Worktrees.Directory) != "" {
			dir = strings.TrimSpace(config.Worktrees.Directory)
		}
	}
	return expandHome(dir, home)
}

func expandHome(dir, home string) string {
	if dir == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return dir
}
