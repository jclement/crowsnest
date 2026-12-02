// A Codex or agy job is not started on a repository whose own agent configuration the human has
// not seen (R9-S5 for Codex's .codex/, DESIGN 20.2 for agy's .agents/).
//
// Codex: a supervised Codex job gets crowsnest's hooks through --dangerously-bypass-hook-trust
// (DESIGN 20.1), and that flag runs a repository's own .codex/hooks.json without Codex's per-hook
// review; a project .codex/config.toml can also name MCP servers, which Codex starts outside its
// sandbox. The agent itself cannot write the workspace's .codex/ (codex-cli 0.167 keeps it
// read-only in workspace-write, like .git: verified with `codex sandbox`, for a missing and an
// existing one), so what remains is what the repository brings: a clone, a pull, a branch.
//
// agy: every agy job starts with its folder trusted for the session (--settings
// trustedWorkspaces), which skips agy's own "Do you trust the contents of this project?"; then
// the repository's .agents/ hooks run and its MCP servers start with no question (seen live,
// agenttrust/agyconfig.go). agy has no sandbox, so the agent could also write an .agents/ itself;
// the gate is checked at every start (a restart included), so such a file stops the next one.
//
// So the job's working directory is fingerprinted just before its agent starts, and the
// fingerprint must be one the human acknowledged: by trusting the folder while the project form or
// banner listed the files, or with the project page's "Allow it for Codex jobs" / "Allow it for
// agy jobs" (POST …/codex-config, …/agy-config). A later change to any of the files stops the next
// job with the reason, until the human looks again.

package jobs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/agenttrust"
	"github.com/jclement/crowsnest/internal/store"
)

// codexSeenPrefix keys the kv records of the .codex/ fingerprints the human has seen; a restore
// drops them (store.ScrubRestored). agySeenPrefix is the same for .agents/.
const (
	codexSeenPrefix = store.CodexConfigSeenPrefix
	agySeenPrefix   = store.AgyConfigSeenPrefix
)

// CodexConfigState is a folder's .codex/ (or, for agy, its .agents/ configuration) and whether the
// human has seen it as it is now.
type CodexConfigState struct {
	agenttrust.CodexConfig
	// Seen is true when there is no configuration or its fingerprint was acknowledged.
	Seen bool `json:"seen"`
	// Error is why the configuration could not be fingerprinted ("" when it could).
	Error string `json:"error,omitempty"`
}

// AgyConfigState is a folder's agy configuration and whether the human has seen it.
type AgyConfigState = CodexConfigState

// repoConfig is one engine's project configuration: how to fingerprint it, where the human's
// acknowledgements are kept, and how it is named to them.
type repoConfig struct {
	of     func(dir string) (agenttrust.CodexConfig, error)
	prefix string
	folder string // ".codex/", ".agents/"
	engine string // "Codex", "agy"
}

var (
	codexRepoConfig = repoConfig{of: agenttrust.CodexConfigOf, prefix: codexSeenPrefix, folder: ".codex/", engine: "Codex"}
	agyRepoConfig   = repoConfig{of: agenttrust.AgyConfigOf, prefix: agySeenPrefix, folder: ".agents/", engine: "agy"}
)

// CodexConfig reports dir's .codex/ and whether the human has seen it.
func (s *Service) CodexConfig(ctx context.Context, dir string) CodexConfigState {
	return s.repoConfigState(ctx, codexRepoConfig, dir)
}

// AgyConfig reports the agy configuration a session in dir loads and whether the human has seen it.
func (s *Service) AgyConfig(ctx context.Context, dir string) AgyConfigState {
	return s.repoConfigState(ctx, agyRepoConfig, dir)
}

// SeeCodexConfig records that the human has seen dir's .codex/ as fingerprint (what their page
// showed them). A fingerprint that no longer matches the folder is refused: the files changed
// after the page was drawn, and the human has not seen the new ones.
func (s *Service) SeeCodexConfig(ctx context.Context, dir, fingerprint string) (CodexConfigState, error) {
	return s.seeRepoConfig(ctx, codexRepoConfig, dir, fingerprint)
}

// SeeAgyConfig is SeeCodexConfig for the agy configuration.
func (s *Service) SeeAgyConfig(ctx context.Context, dir, fingerprint string) (AgyConfigState, error) {
	return s.seeRepoConfig(ctx, agyRepoConfig, dir, fingerprint)
}

func (s *Service) repoConfigState(ctx context.Context, kind repoConfig, dir string) CodexConfigState {
	config, err := kind.of(dir)
	if err != nil {
		return CodexConfigState{CodexConfig: config, Error: err.Error()}
	}
	if config.Fingerprint == "" {
		return CodexConfigState{CodexConfig: config, Seen: true}
	}
	value, _ := s.opts.Store.GetKV(ctx, kind.prefix+config.Fingerprint)
	return CodexConfigState{CodexConfig: config, Seen: value != ""}
}

func (s *Service) seeRepoConfig(ctx context.Context, kind repoConfig, dir, fingerprint string) (CodexConfigState, error) {
	state := s.repoConfigState(ctx, kind, dir)
	switch {
	case state.Error != "":
		return state, &ValidationError{Message: "The folder's " + kind.folder + " cannot be read safely, so it cannot be allowed: " + state.Error}
	case state.Fingerprint == "":
		return state, nil
	case fingerprint != state.Fingerprint:
		return state, &ValidationError{Message: "The folder's " + kind.folder + " changed since this page showed it. Look at it again, then allow it."}
	}
	if err := s.opts.Store.SetKV(ctx, kind.prefix+state.Fingerprint, dir+" "+s.opts.Now().UTC().Format(time.RFC3339)); err != nil {
		return state, fmt.Errorf("recording the %s as seen: %w", kind.folder, err)
	}
	state.Seen = true
	return state, nil
}

// codexConfigGate refuses to start a supervised Codex job in a working directory whose .codex/
// the human has not seen, and any agy job in one whose .agents/ configuration the human has not
// seen. The error is the job's needs-you reason.
func (s *Service) codexConfigGate(ctx context.Context, job Job) error {
	if job.WorkDir == "" {
		return nil
	}
	switch {
	case job.Engine == EngineCodex && s.codexSupervised():
		state := s.CodexConfig(ctx, job.WorkDir)
		switch {
		case state.Error != "":
			return fmt.Errorf("not started: this folder's .codex/ cannot be checked (%s), and Codex would run it outside its sandbox", state.Error)
		case !state.Seen:
			return fmt.Errorf("not started: this folder carries its own Codex configuration (%s), which a Codex job runs outside its sandbox with no review, and it is not what you allowed. Look at it on the project's page and allow it for Codex jobs, then give the job again", strings.Join(state.Files, ", "))
		}
	case job.Engine == EngineAgy:
		state := s.AgyConfig(ctx, job.WorkDir)
		switch {
		case state.Error != "":
			return fmt.Errorf("not started: this folder's .agents/ cannot be checked (%s), and agy would run it with no review", state.Error)
		case !state.Seen:
			return fmt.Errorf("not started: this folder carries its own agy configuration (%s), which an agy job runs with no review, and it is not what you allowed. Look at it on the project's page and allow it for agy jobs, then give the job again", strings.Join(state.Files, ", "))
		}
	}
	return nil
}
