package sandbox

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Manifest is one digest of everything in dir: each regular file's path and content, each
// symbolic link's path and target, in path order, with dir's own top-level .git left out. Links
// are never followed. crowsnest computes it on the host for a check copy it wrote, and inside the
// VM (`crowsnest sandbox-manifest`, the same code in the Linux binary) to see that the VM reads
// the copy exactly as written (DESIGN.md 25.5). One digest, not a listing: a large repository or
// an odd file name cannot make the comparison fail for the wrong reason.
func Manifest(dir string) (string, error) {
	type entry struct{ path, line string }
	var entries []entry
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel = filepath.ToSlash(rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			entries = append(entries, entry{rel, "L " + rel + "\x00" + target + "\n"})
		case d.Type().IsRegular():
			sum, err := fileSum(path)
			if err != nil {
				return err
			}
			entries = append(entries, entry{rel, "F " + rel + "\x00" + sum + "\n"})
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.SortFunc(entries, func(a, b entry) int {
		switch {
		case a.path < b.path:
			return -1
		case a.path > b.path:
			return 1
		}
		return 0
	})
	h := sha256.New()
	for _, e := range entries {
		_, _ = io.WriteString(h, e.line)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // a file of the copy being checked
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
