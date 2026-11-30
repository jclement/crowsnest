// How this crowsnest was installed, which decides how it is updated. The CLI's refusals, /health
// (so the app's update card) and `crowsnest doctor` all read it from here, so they never disagree.

package update

import (
	"os"
	"path/filepath"
	"strings"
)

// Method is how an installation is updated.
type Method string

// The update methods, as /health's update_method names them.
const (
	MethodSelf      Method = "self"      // crowsnest replaces its own binary
	MethodHomebrew  Method = "homebrew"  // brew owns the binary
	MethodContainer Method = "container" // a new image is pulled
	MethodDev       Method = "dev"       // a development build: rebuilt from source
)

// The commands that update each kind of installation.
const (
	SelfCommand = "crowsnest update"
	// HomebrewCommand says `brew update` first because brew refreshes its taps by itself at most
	// once a day (HOMEBREW_AUTO_UPDATE_SECS), so on release day a bare `brew upgrade` can answer
	// "already installed". --cask because the tap ships a cask (.goreleaser.yml).
	HomebrewCommand = "brew update && brew upgrade --cask crowsnest"
	// homebrewFormulaCommand is for a binary under Cellar: somebody's own formula.
	homebrewFormulaCommand = "brew update && brew upgrade --formula crowsnest"
	ContainerCommand       = "docker compose pull && docker compose up -d"
	DevCommand             = "git pull && mise run build"
)

// Install is how this crowsnest is updated: the method, and the command a person would run.
type Install struct {
	Method  Method
	Command string
}

// DetectInstall reports how the running binary, whose version is currentVersion, is updated.
func DetectInstall(currentVersion string) Install {
	path, err := os.Executable()
	if err == nil {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
	}
	return installFor(currentVersion, InContainer(), path)
}

// installFor is DetectInstall's decision. path is the binary with its symlinks resolved. A
// development build comes first, as in Unsupported: it has no release to compare with.
func installFor(currentVersion string, inContainer bool, path string) Install {
	if _, ok := parseVersion(currentVersion); !ok {
		return Install{MethodDev, DevCommand}
	}
	switch {
	case inContainer:
		return Install{MethodContainer, ContainerCommand}
	case strings.Contains(path, "/Caskroom/"):
		return Install{MethodHomebrew, HomebrewCommand}
	case strings.Contains(path, "/Cellar/"):
		return Install{MethodHomebrew, homebrewFormulaCommand}
	}
	return Install{MethodSelf, SelfCommand}
}
