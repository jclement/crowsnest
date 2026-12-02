package agenttrust

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// agy's configuration: every .agents/ from the folder up to the repository root (seen live: a
// subfolder's and the root's hooks both run), plugins included, and what a plugins.json names
// elsewhere; the fingerprint follows any change; a link is refused.
func TestAgyConfigFingerprint(t *testing.T) {
	repo := t.TempDir()
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	sub := filepath.Join(repo, "app")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if config, err := AgyConfigOf(sub); err != nil || config.Fingerprint != "" || len(config.Files) != 0 {
		t.Fatalf("no .agents: %+v %v", config, err)
	}

	write(t, filepath.Join(repo, ".agents", "hooks.json"), `{}`)
	write(t, filepath.Join(sub, ".agents", "plugins", "p", "mcp_config.json"), `{"mcpServers": {}}`)
	first, err := AgyConfigOf(sub)
	if err != nil || first.Fingerprint == "" {
		t.Fatalf("%+v %v", first, err)
	}
	if got := strings.Join(first.Files, ","); got != "../.agents/hooks.json,.agents/plugins/p/mcp_config.json" {
		t.Errorf("files = %s", got)
	}

	// A plugins.json naming a folder elsewhere in the repository and one outside it, and an
	// inherited manifest that names another.
	outside := t.TempDir()
	write(t, filepath.Join(repo, "tools", "plugins", "q", "hooks.json"), `{}`)
	write(t, filepath.Join(outside, "shared", "r", "hooks.json"), `{}`)
	write(t, filepath.Join(outside, "base.json"), `{"entries": [{"path": "`+filepath.Join(outside, "shared")+`"}]}`)
	write(t, filepath.Join(repo, ".agents", "plugins.json"), `{"entries": [{"path": "tools/plugins"}], "inherits": [{"path": "`+filepath.Join(outside, "base.json")+`"}]}`)
	second, err := AgyConfigOf(sub)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"../.agents/plugins.json", "../tools/plugins/q/hooks.json", filepath.ToSlash(filepath.Join(outside, "base.json")), filepath.ToSlash(filepath.Join(outside, "shared", "r", "hooks.json"))} {
		if !contains(second.Files, want) {
			t.Errorf("%s not fingerprinted: %v", want, second.Files)
		}
	}
	write(t, filepath.Join(outside, "shared", "r", "hooks.json"), `{"changed": true}`)
	third, _ := AgyConfigOf(sub)
	if first.Fingerprint == second.Fingerprint || second.Fingerprint == third.Fingerprint {
		t.Error("the fingerprint did not follow the content")
	}

	// Nothing above the repository root counts.
	write(t, filepath.Join(filepath.Dir(repo), ".agents", "hooks.json"), `{}`)
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(filepath.Dir(repo), ".agents")) })
	if above, _ := AgyConfigOf(sub); len(above.Files) != len(third.Files) {
		t.Errorf("a folder above the repository was read: %v", above.Files)
	}

	write(t, filepath.Join(repo, ".agents", "plugins.json"), `not json`)
	if _, err := AgyConfigOf(sub); err == nil {
		t.Error("an unreadable plugins.json was vouched for")
	}
	write(t, filepath.Join(repo, ".agents", "plugins.json"), `{}`)
	if err := os.Symlink("/etc/hosts", filepath.Join(repo, ".agents", "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := AgyConfigOf(sub); err == nil {
		t.Error("a link inside .agents was vouched for")
	}
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
