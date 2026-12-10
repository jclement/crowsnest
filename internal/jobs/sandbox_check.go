// A sandboxed job's acceptance check (DESIGN.md 25.5): in a fresh check sandbox, never on the Mac.
//
// The worker's own code never runs on the host, so its check cannot either. crowsnest makes its
// isolated copy of the pinned commit (host git on host files, landing.IsolatedCheckout), then
// creates a new sandbox with only that copy mounted. Fresh, and created after the copy exists: a
// sandbox that is already running can read a stale directory listing (spike S5), and the worker's
// own sandbox holds ignored files nobody reviewed (node_modules, PATH shims). The project's
// prepare command and then the check run there through `sbx exec`, under the host's heavy gate
// (the CPU cap bounds it too). What ran is verified on the host by reading files and asking git
// in the repository, never in the copy (landing.VerifyCopy), and the sandbox is removed.

package jobs

import (
	"context"
	"fmt"
	"strings"

	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/sandbox"
)

// CheckModeSandbox is a check run in a fresh check sandbox (DESIGN.md 25.5).
const CheckModeSandbox = "sandbox"

// execSandboxCheck makes the isolated copy of commit, a fresh sandbox over it, runs prepare (if
// any) and the check there, and removes both. Any step that cannot be done is the run's result
// (an error saying what happened); it never falls back to the host.
func (s *Service) execSandboxCheck(ctx context.Context, id string, checkID int64, projectID int64, dir, commit, prepare, command string) checkResult {
	cfg := s.opts.Sandbox
	if cfg == nil {
		return checkResult{status: CheckError, exit: -1, note: "this job is sandboxed and sandboxes are not available on this server, so nothing was checked (it is never checked on the host instead)"}
	}
	workspace, err := s.newCheckWorkspace(ctx, id, checkID)
	if err != nil {
		return checkResult{status: CheckError, exit: -1, note: "the check copy could not be given a directory, so nothing was checked: " + err.Error()}
	}
	copied, err := landing.IsolatedCheckout(ctx, dir, commit, s.checksDir(), workspace)
	if err != nil {
		s.clearCheckWorkspace(ctx, checkID)
		return checkResult{status: CheckError, exit: -1, note: "the copy of the commit could not be made, so nothing was checked: " + err.Error()}
	}
	defer func() {
		copied.Remove(ctx)
		s.clearCheckWorkspace(ctx, checkID)
	}()
	tree, why := verifiedTree(ctx, copied.Dir, commit, "after the checkout")
	if why != "" {
		return checkResult{status: CheckError, exit: -1, note: why}
	}
	name := cfg.Names.Check(mustParse(id), checkID)
	settings := s.sandboxSettingsFor(ctx, projectID)
	template := s.sandboxTemplate(ctx, projectID, settings)
	agent := "shell"
	if template != "" {
		agent = "claude" // the project's template is prepared from Claude's image (sandbox_template.go)
	}
	args, err := sandbox.CreateArgs(sandbox.CreateSpec{Name: name, Agent: agent, Workspace: copied.Dir, CPUs: settings.cpus, Memory: settings.memory,
		Deny: cfg.ProtectedHosts, Template: template})
	if err != nil {
		return checkResult{status: CheckError, exit: -1, note: "the check sandbox could not be described: " + err.Error()}
	}
	createCtx, cancel := context.WithTimeout(ctx, sandboxCreateTimeout)
	_, err = cfg.Run(createCtx, args...)
	cancel()
	defer s.removeSandbox(context.WithoutCancel(ctx), name)
	if err != nil {
		return checkResult{status: CheckError, exit: -1, note: "the check sandbox could not be created, so nothing was checked: " + oneLine(err.Error(), 300)}
	}
	for _, host := range settings.hosts {
		if s.protectedHost(host) {
			continue
		}
		callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
		_, _ = cfg.Run(callCtx, sandbox.AllowArgs(name, host)...)
		cancel()
	}
	_ = s.Journal(ctx, id, EventAccept, "Checking "+shortHash(commit)+" in a fresh check sandbox ("+name+")", nil)
	verify := func(when string) string {
		if _, err := landing.VerifyCopy(ctx, dir, copied.Dir, commit); err != nil {
			return fmt.Sprintf("the copy is not exactly %s %s: %s", shortHash(commit), when, oneLine(err.Error(), 300))
		}
		return ""
	}
	if prepare != "" {
		prepared := s.execCheckArgv(ctx, copied.Dir, s.sandboxCheckArgv(name, copied.Dir, prepare))
		if prepared.status != CheckPassed {
			prepared.status = CheckError
			prepared.note = strings.TrimSpace(fmt.Sprintf("the prepare command `%s` did not succeed in the check sandbox (exit %d), so the check was not run. %s", oneLine(prepare, 120), prepared.exit, prepared.note))
			return prepared
		}
		if why := verify("after the prepare command `" + oneLine(prepare, 80) + "`"); why != "" {
			prepared.status, prepared.note = CheckError, why+"; the check was not run"
			return prepared
		}
	}
	result := s.execCheckArgv(ctx, copied.Dir, s.sandboxCheckArgv(name, copied.Dir, command))
	result.tree = tree
	if why := verify("after the check"); why != "" && result.status != CheckError {
		result.status, result.note = CheckError, why+"; this run is not evidence for the commit"
	}
	return result
}

// sandboxCheckArgv is `sbx exec -w dir name sh -c command`.
func (s *Service) sandboxCheckArgv(name, dir, command string) []string {
	sbx := s.opts.Sandbox.SbxPath
	if sbx == "" {
		sbx = sandbox.Binary
	}
	return append([]string{sbx}, sandbox.ExecArgs(name, dir, false, "sh", "-c", command)...)
}

// removeSandbox removes sandbox name, logging (not returning) a failure: the startup sweep takes
// what is left.
func (s *Service) removeSandbox(ctx context.Context, name string) {
	if s.opts.Sandbox == nil || name == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	defer cancel()
	if _, err := s.opts.Sandbox.Run(ctx, sandbox.RemoveArgs(name)...); err != nil {
		s.opts.Logger.Warn("removing a sandbox", "sandbox", name, "err", err)
	}
}
