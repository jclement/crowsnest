// A sandboxed job's acceptance check (DESIGN.md 25.5): in the project's VM, never on the Mac.
//
// The worker's own code never runs on the host, so its check cannot either. The check runs in the
// same VM as the project's workers, where tools and caches installed once stay, on a fresh copy of
// the pinned commit, so it checks what is committed. The VM is shared: one job's tests can leave
// things behind (a cache, a running process) that a later check sees, as on the host today. The
// sandbox protects the host; it does not isolate checks from each other.
//
// In order: crowsnest makes its isolated copy of the commit in a new folder under the VM's work
// mount (host git on host files, landing.IsolatedCheckout), verifies it on the host, then checks
// inside the VM that the VM sees exactly those files (names and sha256, retried for a few
// seconds: spike S5 once saw a stale listing). The project's prepare command and the check run
// through `sbx exec`, under the host's heavy gate. Afterwards the copy is verified again on the
// host by reading files and asking git in the repository, never in the copy (landing.VerifyCopy),
// and it is removed with git asked in the same repository, never the one its marker names (the VM
// can write the marker).

package jobs

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	repo, err := landing.Root(ctx, dir)
	if err != nil || repo == "" {
		return fail("the job's worktree could not be read, so nothing was checked")
	}
	common, err := landing.CommonDir(ctx, dir)
	if err != nil {
		return fail("the repository's objects could not be found, so nothing was checked: " + err.Error())
	}
	paths := s.sandboxPaths(projectID, 0)
	if err := os.MkdirAll(paths.checks, 0o700); err != nil {
		return fail("the check copy could not be given a folder: " + err.Error())
	}
	if err := s.ensureProjectVM(ctx, id, projectID, filepath.Join(common, "objects")); err != nil {
		return fail("the project's VM could not be made, so nothing was checked: " + oneLine(err.Error(), 300))
	}
	raw := make([]byte, 6)
	_, _ = rand.Read(raw)
	parent := filepath.Join(paths.checks, fmt.Sprintf("%s-%d-%s", id, checkID, hex.EncodeToString(raw)))
	copied, err := landing.IsolatedCheckout(ctx, dir, commit, paths.checks, parent)
	if err != nil {
		return fail("the copy of the commit could not be made, so nothing was checked: " + err.Error())
	}
	defer func() { _ = landing.RemoveIsolatedDirIn(context.WithoutCancel(ctx), repo, paths.checks, parent) }()
	tree, why := verifiedTree(ctx, copied.Dir, commit, "after the checkout")
	if why != "" {
		return fail(why)
	}
	name := cfg.Names.Project(projectID)
	if why := s.waitCopyVisible(ctx, name, copied.Dir); why != "" {
		return fail(why)
	}
	_ = s.Journal(ctx, id, EventAccept, "Checking "+shortHash(commit)+" in the project's VM ("+name+"), on a fresh copy of the commit", nil)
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
			prepared.note = strings.TrimSpace(fmt.Sprintf("the prepare command `%s` did not succeed in the project's VM (exit %d), so the check was not run. %s", oneLine(prepare, 120), prepared.exit, prepared.note))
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

// copyVisibleWait bounds how long the VM may take to see a new copy exactly.
var copyVisibleWait = 10 * time.Second

// waitCopyVisible checks that the VM sees exactly the files of the copy at dir (names and sha256
// of every regular file but the copy's .git), as the host wrote them. "" when it does.
func (s *Service) waitCopyVisible(ctx context.Context, name, dir string) string {
	want, err := fileManifest(dir)
	if err != nil {
		return "the copy could not be read on the host: " + err.Error()
	}
	script := `find . -type f ! -path ./.git -print0 | xargs -0 -r sha256sum`
	deadline := time.Now().Add(copyVisibleWait)
	got := ""
	for {
		callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
		out, err := s.opts.Sandbox.Run(callCtx, sandbox.ExecArgs(name, dir, false, "sh", "-c", script)...)
		cancel()
		if err == nil {
			got = normaliseManifest(out.Stdout)
			if got == want {
				return ""
			}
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

// fileManifest is "sha256  path" for every regular file under dir but its top-level .git, sorted:
// what `sha256sum` prints inside the VM for the same files.
func fileManifest(dir string) (string, error) {
	var lines []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if rel == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		f, err := os.Open(path) //nolint:gosec // crowsnest's own copy of the commit
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		_ = f.Close()
		if err != nil {
			return err
		}
		lines = append(lines, hex.EncodeToString(h.Sum(nil))+"  ./"+filepath.ToSlash(rel))
		return nil
	})
	slices.Sort(lines)
	return strings.Join(lines, "\n"), err
}

func normaliseManifest(out string) string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimRight(line, "\r"); strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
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
