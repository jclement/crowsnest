//go:build darwin && arm64 && !guest

package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

//go:embed all:guestbundle
var guestAssets embed.FS

// Only the supported Mac host needs the VM helper. An explicit override wins.
func extractGuest(state string) (string, error) {
	if os.Getenv(envSandboxBinary) != "" {
		return "", nil
	}
	raw, err := guestAssets.ReadFile("guestbundle/guest.gz")
	if err != nil {
		return "", nil
	}
	target := filepath.Join(state, fmt.Sprintf("guest-%x", sha256.Sum256(raw)))
	if _, err := os.Stat(target); err == nil {
		return target, nil
	}
	r, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	f, err := os.CreateTemp(state, ".guest-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = io.Copy(f, io.LimitReader(r, 256<<20))
	if err == nil {
		err = f.Chmod(0700)
	}
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	return target, os.Rename(f.Name(), target)
}
