// Bringing a sandboxed job's commits back (DESIGN.md 25.4).
//
// On every Stop hook, and before crowsnest plans or runs its acceptance, the worker's branch is
// bundled inside its sandbox (`sbx exec … git bundle create`) into the job's out/ folder, and the
// host takes it from that file only (landing.SyncBundle: a bundle carrying any ref but the job's
// own branch is refused before anything is fetched). The host never runs git in the worker's
// clone. Work the worker has not committed stays in the sandbox until it commits: the prompt
// layer tells it to commit early.

package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/sandbox"
	"github.com/jclement/crowsnest/internal/store"
)

// syncSandbox brings job id's commits back from its sandbox into its host worktree. why names
// the occasion on the timeline. It is serialised per job and reports, not returns, what it did;
// the error is for a caller that must not go on without the commits (acceptance).
func (s *Service) syncSandbox(ctx context.Context, id, why string) error {
	if s.opts.Sandbox == nil {
		return nil
	}
	numeric, err := ParseID(id)
	if err != nil {
		return err
	}
	lock := s.sandboxSyncLock(id)
	lock.Lock()
	defer lock.Unlock()
	r, err := s.opts.Store.GetJob(ctx, numeric)
	if err != nil {
		return err
	}
	if !r.Sandbox || r.SandboxName == "" || r.WorkDir == "" || r.WorktreeBranch == "" || r.BaseCommit == "" {
		return nil
	}
	paths := s.jobSandboxPaths(r)
	run := func(argv ...string) (string, error) {
		callCtx, cancel := context.WithTimeout(ctx, sandboxCreateTimeout)
		defer cancel()
		out, err := s.opts.Sandbox.Run(callCtx, sandbox.ExecArgs(r.SandboxName, paths.clone, false, argv...)...)
		return strings.TrimSpace(out.Stdout), err
	}
	head, err := run("git", "rev-parse", "--verify", "--quiet", "refs/heads/"+r.WorktreeBranch+"^{commit}")
	if err != nil {
		return fmt.Errorf("reading the worker's branch %s in its sandbox: %w", r.WorktreeBranch, err)
	}
	if !commitID.MatchString(head) {
		return fmt.Errorf("reading the worker's branch %s in its sandbox: %q is not a commit", r.WorktreeBranch, oneLine(head, 80))
	}
	current, err := landing.Head(ctx, r.WorkDir)
	if err != nil {
		return fmt.Errorf("reading the job's worktree: %w", err)
	}
	if head == current {
		return nil
	}
	if head == r.BaseCommit {
		_ = s.Journal(ctx, id, EventAccept, "The worker's branch is back at the base commit; the host's copy keeps its last commits (nothing to bring back)", nil)
		return nil
	}
	root, err := s.projectRoot(r.ProjectID)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	rel := paths.rel()
	inVM := path.Join(rel.out, "sync.bundle")
	if err := root.Remove(inVM); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("clearing the last bundle: %w", err)
	}
	bundle := filepath.Join(paths.out, "sync.bundle")
	if _, err := run("git", "bundle", "create", "--quiet", bundle, "^"+r.BaseCommit, "refs/heads/"+r.WorktreeBranch); err != nil {
		return fmt.Errorf("bundling the worker's commits in its sandbox: %w", err)
	}
	// The bundle is read once, through the root, into a host-only file: the VM cannot swap it
	// between the checks and the fetch, nor point it elsewhere with a link.
	staged := filepath.Join(paths.root, stagingDir, fmt.Sprintf("j-%d.bundle", r.ID))
	if err := stageBundle(root, inVM, staged); err != nil {
		return fmt.Errorf("reading the worker's bundle: %w", err)
	}
	defer func() { _ = os.Remove(staged) }()
	synced, err := landing.SyncBundle(ctx, r.WorkDir, staged, r.WorktreeBranch)
	if err != nil {
		summary := "Could not bring the worker's commits back from its sandbox: " + oneLine(err.Error(), 200)
		if errors.Is(err, landing.ErrForeignRef) {
			summary = "Refused the worker's bundle: " + oneLine(err.Error(), 200)
		}
		_ = s.Journal(ctx, id, EventAccept, summary, map[string]any{"sandbox": r.SandboxName})
		return err
	}
	if synced.Changed {
		summary := fmt.Sprintf("Brought the worker's commits back from its sandbox (%s, %s)", shortHash(synced.Head), why)
		if synced.Forced {
			summary = fmt.Sprintf("Brought the worker's rewritten branch back from its sandbox (%s, replacing %s: it amended or rebased its own commits; %s)",
				shortHash(synced.Head), shortHash(synced.Previous), why)
		}
		_ = s.Journal(ctx, id, EventAccept, summary, map[string]any{"head": synced.Head, "forced": synced.Forced})
	}
	return nil
}

// maxBundleBytes bounds the bundle crowsnest reads from a VM.
const maxBundleBytes = 2 << 30

// stageBundle copies the regular file name (in root) to the host-only path staged.
func stageBundle(root *os.Root, name, staged string) error {
	in, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", name)
	}
	if err := os.MkdirAll(filepath.Dir(staged), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(staged, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) //nolint:gosec // crowsnest's own staging folder
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, maxBundleBytes+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n > maxBundleBytes {
		err = fmt.Errorf("the bundle is larger than %d bytes", int64(maxBundleBytes))
	}
	return err
}

var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

func (s *Service) sandboxSyncLock(id string) *sync.Mutex {
	s.sandboxMu.Lock()
	defer s.sandboxMu.Unlock()
	if s.sandboxSyncs == nil {
		s.sandboxSyncs = map[string]*sync.Mutex{}
	}
	lock, ok := s.sandboxSyncs[id]
	if !ok {
		lock = &sync.Mutex{}
		s.sandboxSyncs[id] = lock
	}
	return lock
}

// ---- Hosts ---------------------------------------------------------------------------------

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
var allDigits = regexp.MustCompile(`^[0-9.]+$`)

// SandboxHostPattern reports whether host may be pre-approved or allowed from a card: a DNS name
// with a dot, no wildcard, not an IP address, not localhost. Wildcards, raw IPs and private ranges
// always ask (DESIGN.md 25.7).
func SandboxHostPattern(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	return hostName.MatchString(host) && !allDigits.MatchString(host) && host != "localhost" &&
		!strings.HasSuffix(host, ".localhost") && !strings.HasSuffix(host, ".internal") && !strings.HasSuffix(host, ".local")
}

// protectedHost reports whether host is, or is inside, a protected host's name. Such a host is
// never allowed, never pre-approved and never offered as a card.
func (s *Service) protectedHost(host string) bool {
	host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), ".")
	if s.opts.Sandbox == nil {
		return false
	}
	for _, protected := range s.opts.Sandbox.ProtectedHosts {
		protected = strings.Trim(strings.ToLower(strings.TrimSpace(protected)), ".")
		if protected == "" {
			continue
		}
		if host == protected || strings.HasSuffix(host, "."+protected) || strings.HasPrefix(host, protected+".") {
			return true
		}
	}
	return false
}

// sandboxDoneGate brings a sandboxed job's commits back before its done is weighed, and refuses
// the done while the worker's clone has uncommitted changes (the host's worktree never has any:
// only commits come back). The status is read inside the sandbox, never by host git in the clone.
func (s *Service) sandboxDoneGate(ctx context.Context, r store.JobRecord) error {
	id := FormatID(r.ID)
	if r.SandboxName == "" {
		return nil
	}
	if s.opts.Sandbox == nil {
		return invalid("this job runs in a sandbox, and sandboxes are not available on this server now (sbx is not installed, or not on crowsnest's PATH), so crowsnest cannot read your clone to accept this done")
	}
	paths := s.jobSandboxPaths(r)
	callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	out, err := s.opts.Sandbox.Run(callCtx, sandbox.ExecArgs(r.SandboxName, paths.clone, false, "git", "status", "--porcelain", "--untracked-files=normal")...)
	cancel()
	if err != nil {
		return invalid("crowsnest could not read your clone inside the sandbox to accept this done (%s); call done again", oneLine(err.Error(), 200))
	}
	if dirty := strings.Split(strings.TrimSpace(out.Stdout), "\n"); strings.TrimSpace(out.Stdout) != "" {
		return invalid("your clone has uncommitted changes, so this is not finished: %s. Commit what belongs to the job (or remove what does not), then call done again",
			strings.Join(capList(dirty, 8), "; "))
	}
	if err := s.syncSandbox(ctx, id, "done"); err != nil {
		return invalid("crowsnest could not bring your commits back from the sandbox (%s); call done again", oneLine(err.Error(), 200))
	}
	return nil
}
