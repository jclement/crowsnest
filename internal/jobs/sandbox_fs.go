// Host file operations on a project VM's folders (DESIGN.md 25.3, review j_270).
//
// Everything under <state>/sandboxes/p-<id>/work (and transcripts) can be changed by the VM at
// any moment, including replacing a folder with a link to anywhere on the Mac. So crowsnest never
// follows a path into those folders by name: every listing, write and removal there goes through
// an os.Root opened on the project's folder (<state>/sandboxes/p-<id>, which the VM never sees),
// so no link can lead out of it. What needs host git (a job's clone, a check copy) is built in
// the project's host-only staging folder first and only then moved or copied in.

package jobs

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

// projectRoot opens project projectID's sandbox folder as a root, making it when it is missing.
func (s *Service) projectRoot(projectID int64) (*os.Root, error) {
	dir := s.sandboxPaths(projectID, 0).root
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("making the project's sandbox folder: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("opening the project's sandbox folder: %w", err)
	}
	return root, nil
}

// stagingDir is the project's host-only staging folder (never mounted).
const stagingDir = "staging"

// copyIntoRoot copies the folder src (crowsnest's own, host-only) to name inside root, folders,
// regular files with their executable bit, and symbolic links as links; src's top-level .git is
// left out. Nothing at name may exist yet.
func copyIntoRoot(src string, root *os.Root, name string) error {
	if err := root.Mkdir(name, 0o755); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, at)
		if err != nil || rel == "." {
			return err
		}
		if rel == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := path.Join(name, filepath.ToSlash(rel))
		switch {
		case d.IsDir():
			return root.Mkdir(target, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(at)
			if err != nil {
				return err
			}
			return root.Symlink(link, target)
		case d.Type().IsRegular():
			info, err := d.Info()
			if err != nil {
				return err
			}
			return copyFileInto(at, root, target, info.Mode().Perm()|0o600)
		}
		return nil
	})
}

func copyFileInto(src string, root *os.Root, name string, mode os.FileMode) error {
	in, err := os.Open(src) //nolint:gosec // crowsnest's own host-only copy
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
