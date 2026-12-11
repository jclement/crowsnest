package sandbox

// Claude's folder trust, carried from the host into a VM (DESIGN.md 25.3).
//
// Claude asks whether to trust a folder the first time it starts there. On the host, a job's
// worktree inherits its checkout's trust, which the user gave. In a VM, sbx pre-trusts only the
// workspace root, so every job's clone would stop at the question. crowsnest never answers a
// trust question for the user: instead, when the user's own host Claude config already trusts the
// project's repository, crowsnest records the same trust for that job's clone in the VM's Claude
// config before the agent starts (`crowsnest sandbox-trust`, inside the VM, with
// internal/agenttrust's careful write). A repository the user never trusted on the host gets the
// question in the VM too, for the human to answer.

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// HostTrusts reports whether Claude's config at path trusts dir or a folder above it.
func HostTrusts(path, dir string) bool {
	body, err := os.ReadFile(path) //nolint:gosec // the user's own Claude config, read only
	if err != nil {
		return false
	}
	var config struct {
		Projects map[string]struct {
			Trusted bool `json:"hasTrustDialogAccepted"`
		} `json:"projects"`
	}
	if json.Unmarshal(body, &config) != nil {
		return false
	}
	candidates := []string{filepath.Clean(dir)}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		candidates = append(candidates, resolved)
	}
	for _, candidate := range candidates {
		for at := candidate; ; at = filepath.Dir(at) {
			if project, ok := config.Projects[at]; ok && project.Trusted {
				return true
			}
			if parent := filepath.Dir(at); parent == at {
				break
			}
		}
	}
	return false
}
