// agy's own project configuration, fingerprinted for the gate an agy job passes before it starts
// (DESIGN.md 20.2), as .codex/ is for a Codex job (R9-S5).
//
// A crowsnest agy job starts with its folder trusted for the session (--settings
// trustedWorkspaces), so agy's own "Do you trust the contents of this project?" never comes up,
// and what that question protects runs at once. Seen live with agy 1.5.21 in an interactive
// session (2026-12-02, a scratch repository with marker-file hooks and servers):
//
//   - .agents/hooks.json runs (SessionStart and PreInvocation fired);
//   - a plugin's hooks.json (.agents/plugins/<name>/hooks.json, with its plugin.json) runs;
//   - .agents/mcp_config.json and a plugin's mcp_config.json have their server processes started,
//     although an interactive agent is given no tools from them;
//   - started in a subfolder, the subfolder's .agents/ and the repository root's both run;
//   - .agents/rules/*.md was not read as a rule (the rules agy reads are AGENTS.md and GEMINI.md,
//     which crowsnest lists as instructions, as it does for every engine).
//
// agy's documentation adds that .agents/plugins.json (and skills.json) can name further folders
// ("entries", resolved from the repository root, the home folder or absolutely) and further
// config files ("inherits"). So the fingerprint covers every file of every .agents/ from the
// folder up to its repository root, and, for each plugins.json, the folders and files it names,
// followed to a bounded depth. Anything that cannot be read safely is an error, as for .codex/.

package agenttrust

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// AgyConfig is the agy configuration a session in a folder loads: the files and their
// fingerprint, the same shape as CodexConfig.
type AgyConfig = CodexConfig

const (
	// agyMaxFiles bounds the files fingerprinted for agy: higher than .codex/'s, because an
	// .agents/ commonly carries skills (a SKILL.md and its scripts each). Past it the job is
	// refused with the reason.
	agyMaxFiles = 256
	// agyMaxManifestDepth bounds how far plugins.json "inherits" chains are followed.
	agyMaxManifestDepth = 4
)

// AgyConfigOf fingerprints the agy configuration a session started in dir would load. No
// .agents/ anywhere gives a zero AgyConfig and no error.
func AgyConfigOf(dir string) (AgyConfig, error) {
	walk := agyWalk{dir: dir, root: repositoryRoot(dir), walked: map[string]bool{}, manifests: map[string]bool{}}
	for _, folder := range foldersUp(dir, walk.root) {
		if err := walk.tree(filepath.Join(folder, ".agents")); err != nil {
			return AgyConfig{Files: walk.files}, err
		}
		if err := walk.manifest(filepath.Join(folder, ".agents", "plugins.json"), folder, 0); err != nil {
			return AgyConfig{Files: walk.files}, err
		}
	}
	if len(walk.files) == 0 {
		return AgyConfig{}, nil
	}
	sort.Strings(walk.files)
	return fingerprintFiles(dir, compactSorted(walk.files))
}

// agyWalk collects the files of an agy configuration.
type agyWalk struct {
	dir, root string
	files     []string
	walked    map[string]bool // folders already listed
	manifests map[string]bool // plugins.json files already followed
}

// tree lists the files under folder once.
func (w *agyWalk) tree(folder string) error {
	if w.walked[folder] || w.inside(folder) {
		return nil
	}
	w.walked[folder] = true
	var err error
	w.files, err = configFiles(folder, w.files, agyMaxFiles, w.name)
	return err
}

// inside reports whether folder lies in one already listed.
func (w *agyWalk) inside(folder string) bool {
	for walked := range w.walked {
		if rel, err := filepath.Rel(walked, folder); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return true
		}
	}
	return false
}

// agyManifest is the part of a plugins.json crowsnest follows.
type agyManifest struct {
	Entries  []struct{ Path string } `json:"entries"`
	Inherits []struct{ Path string } `json:"inherits"`
}

// manifest follows a plugins.json: each entry's folder is listed, each inherited file is listed
// and followed in turn. declaredIn is the folder holding the .agents/ that names it.
func (w *agyWalk) manifest(path, declaredIn string, depth int) error {
	if w.manifests[path] {
		return nil
	}
	data, err := readSmall(path, codexMaxFileSize)
	if os.IsNotExist(err) {
		return nil // nothing there, nothing loaded
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", w.name(path), err)
	}
	if depth > agyMaxManifestDepth {
		return fmt.Errorf("%s inherits more than %d files deep", w.name(path), agyMaxManifestDepth)
	}
	w.manifests[path] = true
	if depth > 0 {
		w.files = append(w.files, w.name(path))
	}
	var parsed agyManifest
	if err := json.Unmarshal(data, &parsed); err != nil {
		return fmt.Errorf("%s is not JSON crowsnest can read: %w", w.name(path), err)
	}
	for _, entry := range parsed.Entries {
		if err := w.tree(w.resolve(entry.Path, declaredIn)); err != nil {
			return err
		}
	}
	for _, inherit := range parsed.Inherits {
		target := w.resolve(inherit.Path, declaredIn)
		if err := w.manifest(target, filepath.Dir(filepath.Dir(target)), depth+1); err != nil {
			return err
		}
	}
	return nil
}

// resolve finds a manifest path as agy does: absolute, home-relative ("~/"), or relative to the
// folder whose .agents/ declares it, falling back to the repository root when nothing is there.
func (w *agyWalk) resolve(path, declaredIn string) string {
	switch {
	case filepath.IsAbs(path):
		return filepath.Clean(path)
	case strings.HasPrefix(path, "~/"):
		home, _ := os.UserHomeDir()
		return filepath.Join(home, path[2:])
	}
	if near := filepath.Join(declaredIn, path); exists(near) {
		return near
	}
	return filepath.Join(w.root, path)
}

// name shows a file relative to the job's folder when it is in the repository, else absolutely.
func (w *agyWalk) name(path string) string {
	if rel, err := filepath.Rel(w.root, path); err != nil || strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(path)
	}
	return relativeTo(w.dir)(path)
}

// repositoryRoot is the nearest folder at or above dir holding a .git (a directory, or a linked
// worktree's file), or dir itself when there is none.
func repositoryRoot(dir string) string {
	for folder := filepath.Clean(dir); ; folder = filepath.Dir(folder) {
		if exists(filepath.Join(folder, ".git")) {
			return folder
		}
		if filepath.Dir(folder) == folder {
			return filepath.Clean(dir)
		}
	}
}

// foldersUp lists dir and each folder above it up to root.
func foldersUp(dir, root string) []string {
	folders := []string{filepath.Clean(dir)}
	for folder := filepath.Clean(dir); folder != root && filepath.Dir(folder) != folder; {
		folder = filepath.Dir(folder)
		folders = append(folders, folder)
	}
	return folders
}

// compactSorted drops repeated names from a sorted list.
func compactSorted(names []string) []string {
	out := names[:0]
	for i, name := range names {
		if i == 0 || name != names[i-1] {
			out = append(out, name)
		}
	}
	return out
}
