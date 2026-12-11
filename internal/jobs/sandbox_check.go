// A sandboxed job's acceptance check (DESIGN.md 25.5): in the project's VM, never on the Mac.
//
// The worker's own code never runs on the host, so its check cannot either. The check runs in the
// same VM as the project's workers, where tools and caches installed once stay, on a fresh copy of
// the pinned commit, so it checks what is committed. The VM is shared: one job's tests can leave
// things behind (a cache, a running process) that a later check sees, as on the host today. The
// sandbox protects the host; it does not isolate checks from each other.
//
// In order: crowsnest makes its isolated copy of the commit in its own host-only checks folder
// (host git on host files, landing.IsolatedCheckout) and verifies it there; copies its files,
// without .git, into a new folder under the VM's work mount through the project's os.Root (no
// link the VM planted is followed, and no git ever runs in a folder the VM can write); checks
// inside the VM that the VM sees exactly those files (sandbox.Manifest computed by the Linux
// crowsnest, retried for a few seconds: spike S5 once saw a stale listing); runs the project's
// prepare command and the check through `sbx exec`, under the host's heavy gate; verifies the copy
// again on the host, reading its files through the root and asking git in the repository
// (landing.VerifyCopy); then ends any process still running in the copy and removes it through the
// root.

package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/sandbox"
)

// CheckModeSandbox is a check run in the project's VM (DESIGN.md 25.5).
const CheckModeSandbox = "sandbox"

// execSandboxCheck runs prepare (if any) and the check in the project's VM, on a new copy of
// commit. Any step that cannot be done is the run's result (an error saying what happened); it
// never falls back to the host.
func (s *Service) execSandboxCheck(ctx context.Context, id string, checkID int64, projectID int64, dir, commit, prepare, command string) checkResult {
	fail := func(note string) checkResult { return checkResult{status: CheckError, exit: -1, note: note} }
	cfg := s.opts.Sandbox
	if cfg == nil {
		return fail("this job is sandboxed and sandboxes are not available on this server, so nothing was checked (it is never checked on the host instead)")
	}
	if err := s.sandboxUsable(ctx); err != nil {
		return fail(err.Error())
	}
	common, err := landing.CommonDir(ctx, dir)
	if err != nil {
		return fail("the repository's objects could not be found, so nothing was checked: " + err.Error())
	}
	// The check never remakes the VM: other jobs' agents may be in it (ensureProjectVM).
	if err := s.ensureProjectVM(ctx, id, projectID, filepath.Join(common, "objects"), false); err != nil {
		return fail("the project's VM is not usable, so nothing was checked: " + oneLine(err.Error(), 300))
	}
	bin, err := s.sandboxBinary()
	if err != nil {
		return fail(err.Error())
	}
	// 1. The copy, made and verified with host git in crowsnest's own checks folder (host-only).
	workspace, err := s.newCheckWorkspace(ctx, id, checkID)
	if err != nil {
		return fail("the check copy could not be given a directory, so nothing was checked: " + err.Error())
	}
	staged, err := landing.IsolatedCheckout(ctx, dir, commit, s.checksDir(), workspace)
	if err != nil {
		s.clearCheckWorkspace(ctx, checkID)
		return fail("the copy of the commit could not be made, so nothing was checked: " + err.Error())
	}
	removeStaged := func() {
		staged.Remove(ctx)
		s.clearCheckWorkspace(ctx, checkID)
	}
	tree, why := verifiedTree(ctx, staged.Dir, commit, "after the checkout")
	if why != "" {
		removeStaged()
		return fail(why)
	}
	want, err := sandbox.Manifest(staged.Dir)
	if err != nil {
		removeStaged()
		return fail("the copy could not be read: " + err.Error())
	}
	// 2. Copied into the VM's folder through the project's root, without its .git: no link the VM
	// planted is followed, and no git runs in a folder the VM can write.
	root, err := s.projectRoot(projectID)
	if err != nil {
		removeStaged()
		return fail(err.Error())
	}
	defer func() { _ = root.Close() }()
	paths := s.sandboxPaths(projectID, 0)
	rel := paths.rel()
	raw := make([]byte, 6)
	_, _ = rand.Read(raw)
	name := fmt.Sprintf("%s-%d-%s", id, checkID, hex.EncodeToString(raw))
	inVM := path.Join(rel.checks, name)
	copyDir := filepath.Join(paths.checks, name)
	if err := root.MkdirAll(rel.checks, 0o700); err != nil {
		removeStaged()
		return fail("the VM's checks folder could not be made: " + err.Error())
	}
	err = copyIntoRoot(staged.Dir, root, inVM)
	removeStaged() // the host-only copy has done its work
	vm := cfg.Names.Project(projectID)
	defer func() {
		s.killCheckProcesses(context.WithoutCancel(ctx), vm, copyDir)
		_ = root.RemoveAll(inVM)
	}()
	if err != nil {
		return fail("the copy could not be put in the project's VM folder: " + err.Error())
	}
	copyRoot, err := root.OpenRoot(inVM)
	if err != nil {
		return fail("the copy in the VM's folder could not be opened: " + err.Error())
	}
	defer func() { _ = copyRoot.Close() }()
	// 3. The VM sees exactly what was written (spike S5 once saw a stale listing).
	if why := s.waitCopyVisible(ctx, vm, bin, copyDir, want); why != "" {
		return fail(why)
	}
	_ = s.Journal(ctx, id, EventAccept, "Checking "+shortHash(commit)+" in the project's VM ("+vm+"), on a fresh copy of the commit", nil)
	verify := func(when string) string {
		if _, err := landing.VerifyCopy(ctx, dir, copyRoot, commit); err != nil {
			return fmt.Sprintf("the copy is not exactly %s %s: %s", shortHash(commit), when, oneLine(err.Error(), 300))
		}
		return ""
	}
	if prepare != "" {
		prepared := s.execCheckArgv(ctx, copyDir, s.sandboxCheckArgv(vm, copyDir, prepare))
		if prepared.status != CheckPassed {
			prepared.status = CheckError
			prepared.note = strings.TrimSpace(fmt.Sprintf("the prepare command `%s` did not succeed in the project's VM (exit %d), so the check was not run. %s", oneLine(prepare, 120), prepared.exit, prepared.note))
			return prepared
		}
		if why := verify("after the prepare command `" + oneLine(prepare, 80) + "`"); why != "" {
			prepared.status, prepared.note = CheckError, why+"; the check was not run"
			return prepared
		}
	}
	result := s.execCheckArgv(ctx, copyDir, s.sandboxCheckArgv(vm, copyDir, command))
	result.tree = tree
	if why := verify("after the check"); why != "" && result.status != CheckError {
		result.status, result.note = CheckError, why+"; this run is not evidence for the commit"
	}
	return result
}

// copyVisibleWait bounds how long the VM may take to see a new copy exactly.
var copyVisibleWait = 10 * time.Second

// waitCopyVisible checks that the VM sees the copy at dir exactly as the host wrote it: its
// manifest (sandbox.Manifest, computed inside by the Linux crowsnest) equals want. "" when it does.
func (s *Service) waitCopyVisible(ctx context.Context, vm, bin, dir, want string) string {
	deadline := time.Now().Add(copyVisibleWait)
	for {
		callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
		out, err := s.opts.Sandbox.Run(callCtx, sandbox.ExecArgs(vm, "", false, bin, "sandbox-manifest", dir)...)
		cancel()
		if err == nil && strings.TrimSpace(out.Stdout) == want {
			return ""
		}
		if time.Now().After(deadline) {
			return fmt.Sprintf("the project's VM does not see the copy of the commit exactly as the host wrote it (after %s), so nothing was checked", copyVisibleWait)
		}
		select {
		case <-ctx.Done():
			return "the check was stopped before the copy was seen in the VM"
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// killCheckProcesses ends every process in the VM whose working directory is in the check's copy:
// a check that timed out or was cancelled leaves its processes running inside (only the host's
// `sbx exec` is killed, spike S1), as can a check that started something in the background.
func (s *Service) killCheckProcesses(ctx context.Context, vm, copyDir string) {
	ctx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	defer cancel()
	script := `for p in /proc/[0-9]*; do d=$(readlink "$p/cwd" 2>/dev/null) || continue; case "$d" in "$1"|"$1"/*) kill -9 "${p#/proc/}" 2>/dev/null;; esac; done; true`
	_, _ = s.opts.Sandbox.Run(ctx, sandbox.ExecArgs(vm, "", false, "sh", "-c", script, "sh", copyDir)...)
}

// sandboxCheckArgv is `sbx exec -w dir name sh -c command`.
func (s *Service) sandboxCheckArgv(name, dir, command string) []string {
	return append([]string{s.sbxPath()}, sandbox.ExecArgs(name, dir, false, "sh", "-c", command)...)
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
