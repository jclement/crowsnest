package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManifest(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, dir := range []string{a, b} {
		_ = os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "sub", `odd\name.txt`), []byte("x"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "README"), []byte("hello"), 0o644)
		_ = os.Symlink("README", filepath.Join(dir, "link"))
	}
	_ = os.WriteFile(filepath.Join(b, ".git"), []byte("gitdir: elsewhere"), 0o644) // left out
	ma, err := Manifest(a)
	if err != nil {
		t.Fatal(err)
	}
	if mb, _ := Manifest(b); mb != ma {
		t.Fatal("equal trees gave different digests")
	}
	_ = os.WriteFile(filepath.Join(b, "README"), []byte("hellO"), 0o644)
	if mb, _ := Manifest(b); mb == ma {
		t.Fatal("a changed file kept the digest")
	}
	_ = os.WriteFile(filepath.Join(b, "README"), []byte("hello"), 0o644)
	_ = os.Remove(filepath.Join(b, "link"))
	_ = os.Symlink("sub", filepath.Join(b, "link"))
	if mb, _ := Manifest(b); mb == ma {
		t.Fatal("a retargeted link kept the digest")
	}
}
