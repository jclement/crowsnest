package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrustCarriedFromTheHost(t *testing.T) {
	dir := t.TempDir()
	host := filepath.Join(dir, "host.json")
	_ = os.WriteFile(host, []byte(`{"projects":{"/src/shop":{"hasTrustDialogAccepted":true},"/src/other":{"hasTrustDialogAccepted":false}},"numStartups":3}`), 0o600)
	for path, want := range map[string]bool{"/src/shop": true, "/src/shop/pkg": true, "/src/other": false, "/elsewhere": false} {
		if got := HostTrusts(host, path); got != want {
			t.Errorf("HostTrusts(%s) = %v", path, got)
		}
	}
	if HostTrusts(filepath.Join(dir, "missing.json"), "/src/shop") {
		t.Fatal("a missing config trusts nothing")
	}
}
