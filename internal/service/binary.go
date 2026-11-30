// The path the service starts. It must still be crowsnest after an upgrade, so it is never a
// package manager's versioned directory.

package service

import (
	"fmt"
	"path/filepath"
	"strings"
)

// BinaryLookup is how StableBinary sees the file system; its fields are os.Executable's answer,
// exec.LookPath and filepath.EvalSymlinks outside tests.
type BinaryLookup struct {
	Executable   string
	LookPath     func(name string) (string, error)
	EvalSymlinks func(path string) (string, error)
}

// versionedDirs mark directories a package manager replaces at an upgrade.
var versionedDirs = []string{"/Caskroom/", "/Cellar/", "/mise/installs/"}

// StableBinary is the path to start the running binary by. os.Executable may have followed the
// links (always on Linux), so it looks for one that leads to the same file: Homebrew's bin
// directory, then PATH, then the path crowsnest was started by.
func StableBinary(lookup BinaryLookup) (string, error) {
	resolved, err := lookup.EvalSymlinks(lookup.Executable)
	if err != nil {
		return "", fmt.Errorf("finding the running binary %s (was it replaced by an upgrade? run the new one): %w", lookup.Executable, err)
	}
	if strings.Contains(resolved, "/go-build") {
		return "", fmt.Errorf("%s is a temporary build (`go run`); build or install crowsnest first", resolved)
	}
	var candidates []string
	for _, dir := range []string{"/Caskroom/", "/Cellar/"} {
		if prefix, _, found := strings.Cut(resolved, dir); found {
			candidates = append(candidates, prefix+"/bin/crowsnest")
		}
	}
	if path, err := lookup.LookPath("crowsnest"); err == nil {
		candidates = append(candidates, path)
	}
	candidates = append(candidates, lookup.Executable)
	for _, candidate := range candidates {
		if !filepath.IsAbs(candidate) || versioned(candidate) {
			continue
		}
		if target, err := lookup.EvalSymlinks(candidate); err == nil && target == resolved {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s is in a directory an upgrade replaces, and no link on PATH leads to it; run `brew link crowsnest` (or put a link to it on PATH) and try again", resolved)
}

func versioned(path string) bool {
	for _, dir := range versionedDirs {
		if strings.Contains(path, dir) {
			return true
		}
	}
	return false
}
