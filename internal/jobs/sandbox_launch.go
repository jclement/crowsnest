// Starting a sandboxed job's agent (DESIGN.md 25.3).
//
// A sandbox here protects the host. It does not wall a project's jobs off from each other: every
// sandboxed worker of a project, and its checks, run in one long-lived VM, so tools installed once
// and package caches stay. What protects the host is what the VM is given: its own folders (not
// the user's home), the main repository's objects read-only, no SSH agent, no Docker, protected
// hosts denied, crowsnest's guard as its PreToolUse hook, and no host git ever run on files the
// worker wrote.
//
// A sandboxed job gets the same herdr worktree and tab as any isolated job: the worktree, on the
// job branch, is the host's view of its work (live diff, review, accept and land read it), and the
// worker never sees it. The worker works in its own `--shared` clone (landing.MakeClone) inside
// the project's VM, and its commits come back by bundle (sandbox_sync.go).
//
// The project's VM is <prefix>p-<project>, and its mounts are fixed when it is made, so they are
// per-project parents (sandboxPaths):
//
//	<state>/sandboxes/p-<id>/work         read-write, the VM's workspace: each job's clone, the
//	                                      folder its bundle goes to, its socket; check copies
//	<state>/sandboxes/p-<id>/files        read-only: each job's prompt, settings, MCP config,
//	                                      token, guard rules and brief
//	<state>/sandboxes/p-<id>/transcripts  at ~/.claude/projects inside: transcripts reach the host
//	the main repository's objects          read-only (the clones read them through alternates)
//	<state>/sandbox-bin                   read-only: the Linux crowsnest for hooks, MCP and guard
//
// Spike j_269: folders, files and sockets made on the host after the VM is running are seen
// inside at once (40 new folders and 15 rewrites, no stale read), and crowsnest still checks a
// job's files are visible before it starts the agent.
//
// The start: the clone, the job's own socket, the VM (made once, remade if it is gone or broken),
// the job's files, a visibility check, any claude left from the job's last start ended (closing a
// pane leaves one, spike S1; only this job's session is matched), then `sbx exec -it -w <clone>
// <vm> claude <args>` typed into the pane. The job is ready when its SessionStart hook arrives on
// its socket; from then on every hook is reported to herdr (pane.report_agent), and the pane is
// marked so text reaches it by pane.send_input (orch/sandboxpanes.go).
//
// A VM that cannot be made (sbx missing, signed out, the daemon down) fails the start with a
// sentence; a sandboxed job never falls back to running on the host.

package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jclement/crowsnest/internal/agentcfg"
	"github.com/jclement/crowsnest/internal/agenttrust"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/sandbox"
	"github.com/jclement/crowsnest/internal/store"
	"github.com/jclement/crowsnest/internal/transcript"
)

// sandboxSource is the reporter name crowsnest uses with herdr's pane.report_agent.
const sandboxSource = "crowsnest"

// Defaults for a project that sets no caps: a third of the cores (the heavy rule) and 8 GB.
const defaultSandboxMemory = "8g"

func defaultSandboxCPUs() int { return max(1, runtime.NumCPU()/3) }

// Timeouts: making a VM can pull an image the first time (20-40 s, pg_24), so it has its own,
// longer bound; the agent's start inside is bounded like any start.
var (
	sandboxCreateTimeout = 10 * time.Minute
	sandboxReadyTimeout  = 2 * time.Minute
	sandboxCallTimeout   = 30 * time.Second
	sandboxVisibleWait   = 10 * time.Second
)

// guestProjects is where Claude keeps transcripts inside the VM (the agent user's home).
const guestProjects = "/home/agent/.claude/projects"

// sandboxPaths are a project VM's host folders and, for one job, its own folders in them.
type sandboxPaths struct {
	root        string // <state>/sandboxes/p-<id>
	work        string // read-write workspace
	files       string // read-only parent of the jobs' files
	transcripts string // mounted at guestProjects
	checks      string // check copies (inside work)
	marker      string // names the repository whose objects the VM was given

	clone, out, sockDir, socket string // the job's, inside work
	jobFiles                    string // the job's files, inside files
	// hostTranscripts is the host's Claude project folder for the clone's path, a link to the
	// job's folder under transcripts: every reader of transcripts (spend, receipts, spinning,
	// resume) finds it where it always looks (spike S6).
	hostTranscripts, vmTranscripts string
}

func (s *Service) sandboxPaths(projectID, jobNumber int64) sandboxPaths {
	root := filepath.Join(s.opts.Launch.StateDir, "sandboxes", "p-"+strconv.FormatInt(projectID, 10))
	p := sandboxPaths{root: root, work: filepath.Join(root, "work"), files: filepath.Join(root, "files"),
		transcripts: filepath.Join(root, "transcripts"), marker: filepath.Join(root, "repository")}
	p.checks = filepath.Join(p.work, "checks")
	if jobNumber == 0 {
		return p
	}
	job := filepath.Join(p.work, "j-"+strconv.FormatInt(jobNumber, 10))
	p.clone, p.out, p.sockDir = filepath.Join(job, "clone"), filepath.Join(job, "out"), filepath.Join(job, "sock")
	p.socket = filepath.Join(p.sockDir, "agent.sock")
	p.jobFiles = filepath.Join(p.files, FormatID(jobNumber))
	folder := transcript.ProjectDirName(p.clone)
	configDir := s.opts.Launch.ClaudeConfigDir
	if configDir == "" {
		configDir, _ = transcript.ConfigDir(os.Getenv)
	}
	p.hostTranscripts = filepath.Join(configDir, "projects", folder)
	p.vmTranscripts = filepath.Join(p.transcripts, folder)
	return p
}

// sandboxRel are a job's folders relative to its project's sandbox folder (for os.Root).
type sandboxRel struct{ job, clone, out, sock, files, checks, transcripts string }

func (p sandboxPaths) rel() sandboxRel {
	relTo := func(abs string) string {
		if abs == "" {
			return ""
		}
		r, err := filepath.Rel(p.root, abs)
		if err != nil {
			return ""
		}
		return filepath.ToSlash(r)
	}
	return sandboxRel{job: relTo(filepath.Dir(p.clone)), clone: relTo(p.clone), out: relTo(p.out), sock: relTo(p.sockDir),
		files: relTo(p.jobFiles), checks: relTo(p.checks), transcripts: relTo(p.vmTranscripts)}
}

// jobSandboxPaths is sandboxPaths for a job record.
func (s *Service) jobSandboxPaths(r store.JobRecord) sandboxPaths {
	return s.sandboxPaths(r.ProjectID, r.ID)
}

// sandboxSettings are a project's sandbox settings with crowsnest's defaults filled in.
type sandboxSettings struct {
	cpus    int
	memory  string
	hosts   []string
	prepare string
}

func (s *Service) sandboxSettingsFor(ctx context.Context, projectID int64) sandboxSettings {
	out := sandboxSettings{cpus: defaultSandboxCPUs(), memory: defaultSandboxMemory}
	project, err := s.opts.Store.GetProjectSandbox(ctx, projectID)
	if err != nil {
		return out
	}
	if project.CPUs > 0 {
		out.cpus = project.CPUs
	}
	if strings.TrimSpace(project.Memory) != "" {
		out.memory = strings.TrimSpace(project.Memory)
	}
	out.hosts = SandboxHostList(project.Hosts)
	out.prepare = strings.TrimSpace(project.Prepare)
	return out
}

// SandboxHostList splits a project's pre-approved hosts (one per line, or separated by commas or
// spaces) into clean host names, dropping anything that is not one.
func SandboxHostList(text string) []string {
	var hosts []string
	seen := map[string]bool{}
	for _, field := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == ',' || r == ' ' || r == '\t' }) {
		host := strings.ToLower(strings.TrimSpace(field))
		if host == "" || seen[host] || !SandboxHostPattern(host) {
			continue
		}
		seen[host] = true
		hosts = append(hosts, host)
	}
	return hosts
}

// startInSandbox is startInPane for a sandboxed job (see the file comment).
func (s *Service) startInSandbox(ctx context.Context, cl claim, job Job, resume bool) error {
	cfg := s.opts.Sandbox
	if cfg == nil {
		return errors.New("this job runs in a sandbox, and sandboxes are not available on this server; it was not started on the host instead")
	}
	if job.Engine != EngineClaude {
		return fmt.Errorf("only Claude workers run in a sandbox (this job is %s)", job.Engine)
	}
	if err := s.sandboxUsable(ctx); err != nil {
		return err
	}
	record, err := s.opts.Store.GetJob(ctx, mustParse(job.ID))
	if err != nil {
		return err
	}
	if record.ProjectID == 0 {
		return errors.New("a sandboxed job needs a project (the VM is the project's)")
	}
	name := cfg.Names.Project(record.ProjectID)
	if record.SandboxName != name {
		if err := s.update(ctx, cl, func(r *store.JobRecord, _ *change) { r.SandboxName = name }); err != nil {
			return err
		}
		record.SandboxName = name
	}
	paths := s.jobSandboxPaths(record)
	objects, err := s.prepareJobFolders(ctx, record, paths)
	if err != nil {
		return err
	}
	if err := s.ensureProjectVM(ctx, FormatID(record.ID), record.ProjectID, objects, true); err != nil {
		return err
	}
	bin, err := s.sandboxBinary()
	if err != nil {
		return err
	}
	job.SandboxName = name
	files, err := s.writeJobFilesFor(ctx, job, agentEndpoint{executable: bin, socket: paths.socket, sandboxed: true, dir: paths.jobFiles})
	if err != nil {
		return err
	}
	if err := s.waitVisible(ctx, name, paths.clone, files.settings); err != nil {
		return err
	}
	s.carryTrust(ctx, job.ID, name, bin, record.Dir, paths.clone)
	if err := s.holds(ctx, cl); err != nil {
		return err
	}
	// A claude left from this job's last start (a closed pane, a restart) is ended first (spike
	// S1). Only this job's session is matched: the VM holds the project's other jobs too.
	s.killSandboxAgent(ctx, name, job.SessionID)
	ready := s.sandboxWaiter(job.ID)
	defer s.dropSandboxWaiter(job.ID, ready)
	orch.MarkSandboxPane(s.opts.Herdr, job.PaneID, true)
	orch.ClearExitStuck(s.opts.Herdr, job.PaneID)
	line := s.sandboxLaunchLine(name, paths.clone, s.sandboxAgentArgs(job, files, resume))
	var typeErr error
	if claimErr := s.effect(ctx, cl, job.PaneID, func(ctx context.Context) {
		callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
		defer cancel()
		typeErr = s.opts.Herdr.PaneRun(callCtx, job.PaneID, line)
	}); claimErr != nil {
		return claimErr
	}
	if typeErr != nil {
		return fmt.Errorf("typing the sandbox launch into pane %s: %w", job.PaneID, typeErr)
	}
	switch s.waitSandboxReady(ctx, job.PaneID, ready) {
	case readyDialog:
		// A start-up prompt (folder trust the host never gave, a login): the human answers it in the
		// terminal, and the tick sends the brief once the agent's SessionStart has been seen.
		s.finishQuietly(ctx, cl, func(r *store.JobRecord, c *change) {
			markDialogLocked(r, c, "The sandboxed agent stopped at a start-up prompt (folder trust or login). Open its terminal and answer it; crowsnest sends the brief after that.")
		})
		return nil
	case readyTimeout:
		return fmt.Errorf("the agent in the project's VM %s did not start within %s (no SessionStart hook arrived on its socket); look at its terminal", name, sandboxReadyTimeout)
	case readyCancelled:
		return ctx.Err()
	}
	s.reportSandboxAgent(ctx, job.PaneID, job.SessionID, "idle")
	if _, err := s.opts.Herdr.AgentRename(ctx, job.PaneID, AgentName(job.ID)); err != nil {
		return fmt.Errorf("naming the sandboxed agent in pane %s: %w", job.PaneID, err)
	}
	return s.afterAgentStarted(ctx, cl, job, resume)
}

type readyOutcome int

const (
	readyStarted readyOutcome = iota
	readyDialog
	readyTimeout
	readyCancelled
)

// waitSandboxReady waits for the job's SessionStart, looking at the pane every few seconds for a
// start-up prompt, which no hook reports.
func (s *Service) waitSandboxReady(ctx context.Context, paneID string, ready chan struct{}) readyOutcome {
	deadline := time.After(sandboxReadyTimeout)
	look := time.NewTicker(3 * time.Second)
	defer look.Stop()
	for {
		select {
		case <-ready:
			return readyStarted
		case <-deadline:
			return readyTimeout
		case <-ctx.Done():
			return readyCancelled
		case <-look.C:
			if dialog, ok := s.readDialog(ctx, paneID); ok && dialog.Present {
				select {
				case <-ready: // it started as the screen was read
					return readyStarted
				default:
				}
				return readyDialog
			}
		}
	}
}

// carryTrust records, inside the VM, Claude's trust for the job's clone when the user's host
// Claude config already trusts the project's repository (sandbox/trust.go). Otherwise nothing is
// done, and Claude asks the human in the terminal.
func (s *Service) carryTrust(ctx context.Context, jobID, name, bin, repo, clone string) {
	config := s.opts.Sandbox.HostClaudeConfig
	if config == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		config = agenttrust.DefaultPaths(home, os.Getenv).ClaudeConfig
	}
	if !sandbox.HostTrusts(config, repo) {
		return
	}
	callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	defer cancel()
	if _, err := s.opts.Sandbox.Run(callCtx, sandbox.ExecArgs(name, "", false, bin, "sandbox-trust", clone)...); err != nil {
		_ = s.Journal(ctx, jobID, EventLaunch, "Could not carry your trust of the repository into the sandbox; Claude will ask in the terminal: "+oneLine(err.Error(), 160), nil)
	}
}

// sandboxUsable is the read-only detection, as a start's refusal.
func (s *Service) sandboxUsable(ctx context.Context) error {
	if s.opts.Sandbox.Prober == nil {
		return nil
	}
	status := s.opts.Sandbox.Prober.Probe(ctx)
	if status.Ready() {
		return nil
	}
	fix := ""
	if status.Fix != "" {
		fix = " Fix: `" + status.Fix + "`."
	}
	return fmt.Errorf("the job's sandbox cannot be used: %s%s It was not started on the host instead", status.Detail, fix)
}

// prepareJobFolders makes the job's clone (once), its folders, its socket and the link that
// files its transcripts where the host looks. It returns the repository's objects directory.
func (s *Service) prepareJobFolders(ctx context.Context, record store.JobRecord, paths sandboxPaths) (string, error) {
	cfg := s.opts.Sandbox
	if record.WorktreeBranch == "" || record.BaseCommit == "" || record.WorkDir == "" {
		return "", errors.New("a sandboxed job needs a git worktree with a base commit, and this one has none (is the directory a git repository?)")
	}
	common, err := landing.CommonDir(ctx, record.WorkDir)
	if err != nil {
		return "", fmt.Errorf("finding the repository's objects: %w", err)
	}
	objects := filepath.Join(common, "objects")
	// Through the project's root only: the VM can replace anything under work/ with a link.
	root, err := s.projectRoot(record.ProjectID)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	rel := paths.rel()
	for _, dir := range []string{"work", "files", "transcripts", stagingDir, rel.checks} {
		if err := root.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("making %s in the project's sandbox folder: %w", dir, err)
		}
	}
	if _, err := root.Lstat(rel.clone); errors.Is(err, os.ErrNotExist) {
		// Built in host-only staging, where the VM cannot reach the clone while host git writes
		// it, then moved in.
		staged := path.Join(stagingDir, filepath.Base(filepath.Dir(paths.clone))+"-clone")
		_ = root.RemoveAll(staged)
		if _, err := landing.MakeClone(ctx, record.WorkDir, filepath.Join(paths.root, staged), record.WorktreeBranch, record.BaseCommit); err != nil {
			_ = root.RemoveAll(staged)
			return "", fmt.Errorf("making the job's clone: %w", err)
		}
		if err := root.MkdirAll(rel.job, 0o700); err != nil {
			_ = root.RemoveAll(staged)
			return "", err
		}
		if err := root.Rename(staged, rel.clone); err != nil {
			_ = root.RemoveAll(staged)
			return "", fmt.Errorf("moving the job's clone into the project's VM folder: %w", err)
		}
		_ = s.Journal(ctx, FormatID(record.ID), EventLaunch, "Made the job's own clone of the repository at "+shortHash(record.BaseCommit), nil)
	}
	for _, dir := range []string{rel.out, rel.sock, rel.files, rel.transcripts} {
		if err := root.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("making %s: %w", dir, err)
		}
	}
	if err := linkTranscripts(paths.hostTranscripts, paths.vmTranscripts); err != nil {
		_ = s.Journal(ctx, FormatID(record.ID), EventLaunch, "The job's transcripts will not be found on the host (spend and resume): "+oneLine(err.Error(), 160), nil)
	}
	if len(paths.socket) > 103 {
		return "", fmt.Errorf("the job's socket path %s is longer than unix sockets allow; use a shorter XDG_STATE_HOME", paths.socket)
	}
	if cfg.Sockets == nil {
		return "", errors.New("no per-job agent sockets on this server")
	}
	if err := cfg.Sockets.Open(ctx, FormatID(record.ID), paths.socket); err != nil {
		return "", fmt.Errorf("opening the job's agent socket: %w", err)
	}
	return objects, nil
}

// linkTranscripts makes link (in the host's Claude projects folder) a symbolic link to target. A
// link already pointing there is fine; anything else at link is left alone.
func linkTranscripts(link, target string) error {
	if current, err := os.Readlink(link); err == nil {
		if current == target {
			return nil
		}
		return fmt.Errorf("%s already links elsewhere", link)
	}
	if _, err := os.Lstat(link); err == nil {
		return fmt.Errorf("%s already exists", link)
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		return err
	}
	return os.Symlink(target, link)
}

// vmLocks serialise making each project's VM.
var vmLocks sync.Map

// ensureProjectVM makes project projectID's VM when it is not there. A VM that is there but does
// not answer (it may be starting: the answer is waited for, and asked again) is remade only when
// mayRemake and no other live sandboxed job of the project uses it: removing it would end their
// agents and lose what they installed. Otherwise the caller fails with a sentence. objects is the
// repository whose objects it mounts; a VM made for another repository is refused (mounts cannot
// change after creation).
func (s *Service) ensureProjectVM(ctx context.Context, jobID string, projectID int64, objects string, mayRemake bool) error {
	cfg := s.opts.Sandbox
	name := cfg.Names.Project(projectID)
	lockValue, _ := vmLocks.LoadOrStore(name, &sync.Mutex{})
	lock := lockValue.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	paths := s.sandboxPaths(projectID, 0)
	if recorded, err := os.ReadFile(paths.marker); err == nil && strings.TrimSpace(string(recorded)) != objects { //nolint:gosec // crowsnest's own state file
		return fmt.Errorf("the project's VM %s was made for the repository at %s, not this job's (%s); a project's sandboxed jobs share one repository", name, strings.TrimSpace(string(recorded)), objects)
	}
	exists, err := s.sandboxExists(ctx, name)
	if err != nil {
		return err
	}
	if exists {
		var answerErr error
		for attempt := 0; attempt < vmAnswerTries; attempt++ {
			callCtx, cancel := context.WithTimeout(ctx, vmAnswerTimeout)
			_, answerErr = cfg.Run(callCtx, sandbox.ExecArgs(name, "", false, "true")...)
			cancel()
			if answerErr == nil {
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		others := s.otherLiveSandboxJobs(ctx, projectID, jobID)
		if !mayRemake || others > 0 {
			return fmt.Errorf("the project's VM %s does not answer (%s), and crowsnest does not remake it while %d other sandboxed job(s) of the project use it; look at it with `sbx ls`, or remove it with `sbx rm %s` once they are done",
				name, oneLine(answerErr.Error(), 160), others, name)
		}
		_ = s.Journal(ctx, jobID, EventLaunch, "The project's VM "+name+" did not answer ("+oneLine(answerErr.Error(), 160)+") and no other job uses it; making it again", nil)
		s.removeSandbox(ctx, name)
	}
	settings := s.sandboxSettingsFor(ctx, projectID)
	binDir := filepath.Dir(s.sandboxBinaryPath())
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		return err
	}
	args, err := sandbox.CreateArgs(sandbox.CreateSpec{Name: name, Agent: "claude", Workspace: paths.work, CPUs: settings.cpus, Memory: settings.memory,
		Deny: cfg.ProtectedHosts,
		Mounts: []sandbox.Mount{{Host: objects, ReadOnly: true}, {Host: paths.files, ReadOnly: true}, {Host: binDir, ReadOnly: true},
			{Host: paths.transcripts, Guest: guestProjects}}})
	if err != nil {
		return err
	}
	_ = s.Journal(ctx, jobID, EventLaunch, "Making the project's VM "+name+" (the first one pulls an image, which can take a minute)", nil)
	createCtx, cancel := context.WithTimeout(ctx, sandboxCreateTimeout)
	_, err = cfg.Run(createCtx, args...)
	cancel()
	if err != nil {
		// A create that timed out may still have made it: look before saying it failed, so a retry
		// never makes it twice.
		if again, lsErr := s.sandboxExists(ctx, name); lsErr != nil || !again {
			return fmt.Errorf("creating the project's VM %s: %w", name, err)
		}
	}
	if err := os.WriteFile(paths.marker, []byte(objects+"\n"), 0o600); err != nil {
		return err
	}
	_ = s.Journal(ctx, jobID, EventLaunch, fmt.Sprintf("Made the project's VM %s (%d CPUs, %s; protected hosts denied; no SSH agent)", name, settings.cpus, settings.memory),
		map[string]any{"sandbox": name})
	state := "Applied"
	if !s.allowProjectHosts(ctx, jobID, name, settings.hosts) {
		state = "Network"
	}
	defer func() { s.recordSetup(ctx, name, settings, state) }()
	if settings.prepare != "" {
		// The project's toolchain, installed once: the VM stays, and so does what it installs.
		prepareCtx, cancel := context.WithTimeout(ctx, sandboxCreateTimeout)
		out, err := cfg.Run(prepareCtx, sandbox.ExecArgs(name, paths.work, false, "sh", "-c", settings.prepare)...)
		cancel()
		if err != nil {
			state = "Failed"
			_ = s.Journal(ctx, jobID, EventLaunch, "The project's prepare script failed in its new VM (the job starts anyway): "+oneLine(err.Error()+" "+out.Stdout, 300), nil)
		} else {
			_ = s.Journal(ctx, jobID, EventLaunch, "Ran the project's prepare script in its new VM", nil)
		}
	}
	return nil
}

// How long, and how often, a VM that is there is given to answer: a stopped one starts on the
// first exec (about a second, pg_24), a busy one can be slow.
var (
	vmAnswerTimeout = 90 * time.Second
	vmAnswerTries   = 2
)

// otherLiveSandboxJobs counts the live sandboxed jobs of project projectID other than jobID.
func (s *Service) otherLiveSandboxJobs(ctx context.Context, projectID int64, jobID string) int {
	live, err := s.liveSandboxJobs(ctx)
	if err != nil {
		return 1 // when unsure, someone may be using it
	}
	n := 0
	for _, r := range live[projectID] {
		if FormatID(r.ID) != jobID {
			n++
		}
	}
	return n
}

// allowProjectHosts gives the VM an allow rule for each of the project's pre-approved hosts,
// scoped to that VM only.
func (s *Service) allowProjectHosts(ctx context.Context, jobID, name string, hosts []string) bool {
	ok := true
	for _, host := range hosts {
		if s.protectedHost(host) {
			continue
		}
		callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
		if _, err := s.opts.Sandbox.Run(callCtx, sandbox.AllowArgs(name, host)...); err != nil {
			ok = false
			if jobID == "" {
				cancel()
				continue
			}
			_ = s.Journal(ctx, jobID, EventLaunch, "The project's pre-approved host "+host+" could not be allowed: "+oneLine(err.Error(), 160), nil)
		}
		cancel()
	}
	return ok
}

// waitVisible checks, from inside the VM, that the job's clone and files are there before its
// agent is started (host writes are seen at once in the spike, but a start must not rely on it).
func (s *Service) waitVisible(ctx context.Context, name, clone, settings string) error {
	deadline := time.Now().Add(sandboxVisibleWait)
	for {
		callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
		_, err := s.opts.Sandbox.Run(callCtx, sandbox.ExecArgs(name, "", false, "test", "-f", settings, "-a", "-d", filepath.Join(clone, ".git"))...)
		cancel()
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the job's files are not visible inside the project's VM %s after %s: %w", name, sandboxVisibleWait, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// sandboxExists asks sbx whether name exists. It may start sbx's daemon: it runs only when a
// sandboxed job needs its VM.
func (s *Service) sandboxExists(ctx context.Context, name string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	defer cancel()
	out, err := s.opts.Sandbox.Run(ctx, sandbox.ListArgs()...)
	if err != nil {
		return false, fmt.Errorf("listing sandboxes: %w", err)
	}
	list, err := sandbox.ParseList(out.Stdout)
	if err != nil {
		return false, err
	}
	for _, sb := range list {
		if sb.Name == name {
			return true, nil
		}
	}
	return false, nil
}

// sessionIDShape is what a Claude session id looks like (a UUID): it goes into a pkill pattern.
var sessionIDShape = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)

// killSandboxAgent ends the claude of session sessionID in VM name, and nothing else. Nothing
// running is not an error.
func (s *Service) killSandboxAgent(ctx context.Context, name, sessionID string) {
	if !sessionIDShape.MatchString(sessionID) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	defer cancel()
	pattern := "^claude .*(--session-id|--resume) " + sessionID
	if _, err := s.opts.Sandbox.Run(ctx, sandbox.ExecArgs(name, "", false, "pkill", "-TERM", "-f", pattern)...); err == nil {
		time.Sleep(2 * time.Second) // it went within about 2 s in spike S1
	}
}

// sandboxAgentArgs is the claude argv for the VM: today's (agentArgs) plus an explicit model,
// since Claude inside a sandbox defaults to another model than the host's (spike S3).
func (s *Service) sandboxAgentArgs(job Job, files jobFiles, resume bool) []string {
	args := s.agentArgs(job, files, resume)
	if job.Model == "" {
		if model := hostClaudeModel(s.opts.Launch.ClaudeConfigDir); model != "" {
			args = append(args, "--model", model)
		}
	}
	return args
}

// hostClaudeModel is the model the host's Claude settings choose ("" for none).
func hostClaudeModel(configDir string) string {
	if configDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		configDir = filepath.Join(home, ".claude")
	}
	body, err := os.ReadFile(filepath.Join(configDir, "settings.json")) //nolint:gosec // the user's own Claude settings
	if err != nil {
		return ""
	}
	var settings struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &settings) != nil || !modelPattern.MatchString(settings.Model) {
		return ""
	}
	return settings.Model
}

// sandboxLaunchLine is the shell line typed into the pane. No `exec`: when claude exits the pane
// is back at its shell, so a restart can type the next start into the same pane.
func (s *Service) sandboxLaunchLine(name, workdir string, claudeArgs []string) string {
	words := append(sandbox.UnsetPrefix(), s.sbxPath())
	words = append(words, sandbox.ExecArgs(name, workdir, true, "claude")...)
	words = append(words, claudeArgs...)
	quoted := make([]string, len(words))
	for i, word := range words {
		quoted[i] = shellQuote(word)
	}
	return strings.Join(quoted, " ")
}

func (s *Service) sbxPath() string {
	if s.opts.Sandbox.SbxPath != "" {
		return s.opts.Sandbox.SbxPath
	}
	return sandbox.Binary
}

// shellQuote quotes a word for a POSIX shell, leaving plain words as they are.
func shellQuote(word string) string {
	safe := word != ""
	for _, r := range word {
		plain := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:@%+,", r)
		if !plain {
			safe = false
			break
		}
	}
	if safe {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// ---- The Linux crowsnest -------------------------------------------------------------------

// sandboxBinaryPath is where the Linux crowsnest is kept for mounting: alone in its folder, so
// the mount shows nothing else.
func (s *Service) sandboxBinaryPath() string {
	return filepath.Join(s.opts.Launch.StateDir, "sandbox-bin", "crowsnest")
}

var sandboxBinaryMu sync.Mutex

// sandboxBinary copies the configured Linux crowsnest to sandboxBinaryPath when it differs, and
// returns that path.
func (s *Service) sandboxBinary() (string, error) {
	cfg := s.opts.Sandbox
	source := ""
	if cfg.LinuxBinary != nil {
		source = cfg.LinuxBinary()
	}
	if source == "" {
		return "", errors.New("there is no Linux crowsnest binary for hooks inside the sandbox (mise run build:linux, or CROWSNEST_SANDBOX_BINARY)")
	}
	target := s.sandboxBinaryPath()
	sandboxBinaryMu.Lock()
	defer sandboxBinaryMu.Unlock()
	want, err := fileHash(source)
	if err != nil {
		return "", fmt.Errorf("reading the Linux crowsnest %s: %w", source, err)
	}
	if have, err := fileHash(target); err == nil && have == want {
		return target, nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return "", err
	}
	in, err := os.Open(source) //nolint:gosec // the configured binary
	if err != nil {
		return "", err
	}
	defer func() { _ = in.Close() }()
	tmp := target + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755) //nolint:gosec // an executable the VM runs
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	return target, os.Rename(tmp, target)
}

func fileHash(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // crowsnest's own binary
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ---- Ready, and herdr's view ---------------------------------------------------------------

// sandboxWaiter registers a channel closed when job id's SessionStart hook arrives.
func (s *Service) sandboxWaiter(id string) chan struct{} {
	s.sandboxMu.Lock()
	defer s.sandboxMu.Unlock()
	if s.sandboxReady == nil {
		s.sandboxReady = map[string]chan struct{}{}
	}
	ready := make(chan struct{})
	s.sandboxReady[id] = ready
	return ready
}

func (s *Service) dropSandboxWaiter(id string, ready chan struct{}) {
	s.sandboxMu.Lock()
	defer s.sandboxMu.Unlock()
	if s.sandboxReady[id] == ready {
		delete(s.sandboxReady, id)
	}
}

// sandboxStates maps a hook to the state crowsnest reports to herdr ("" reports nothing).
var sandboxStates = map[string]string{
	HookSessionStart: "idle", agentcfg.UserPromptSubmitHook: "working", HookPostToolUse: "working",
	HookPermissionDenied: "working", HookStop: "idle", HookStopFailure: "idle",
}

// sandboxHookSeen runs after every hook of a sandboxed job: SessionStart wakes its start, the
// state goes to herdr (which sees nothing by itself under `sbx exec`, spike S1), and Stop brings
// its commits back.
func (s *Service) sandboxHookSeen(ctx context.Context, id, event string, input HookInput) {
	numeric, err := ParseID(id)
	if err != nil {
		return
	}
	r, err := s.opts.Store.GetJob(ctx, numeric)
	if err != nil || !r.Sandbox || r.PaneID == "" {
		return
	}
	if event == HookSessionStart {
		s.sandboxMu.Lock()
		if ready, ok := s.sandboxReady[id]; ok {
			close(ready)
			delete(s.sandboxReady, id)
		}
		s.sandboxMu.Unlock()
	}
	if event == HookSessionEnd {
		callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
		_ = s.opts.Herdr.PaneReleaseAgent(callCtx, r.PaneID, sandboxSource, "claude")
		cancel()
		return
	}
	if event == HookSessionStart {
		// Reported and named here too: a start held at a prompt the human answered later has no
		// launch waiting to do it, and the tick types its brief to the pane by this name.
		s.reportSandboxAgent(ctx, r.PaneID, r.ClaudeSessionID, "idle")
		callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
		_, _ = s.opts.Herdr.AgentRename(callCtx, r.PaneID, firstNonEmptyDir(r.AgentName, AgentName(id)))
		cancel()
		return
	}
	state := sandboxStates[event]
	if event == HookNotification && strings.Contains(strings.ToLower(input.NotificationType), "permission") {
		state = "blocked"
	}
	if state != "" {
		s.reportSandboxAgent(ctx, r.PaneID, r.ClaudeSessionID, state)
	}
	if event == HookStop {
		s.goBackground(ctx, id, func(ctx context.Context) { _ = s.syncSandbox(ctx, id, "stop") })
	}
}

// reportSandboxAgent tells herdr the sandboxed agent in paneID is in state. Reports are ordered by
// time, so a late one cannot overwrite a newer state.
func (s *Service) reportSandboxAgent(ctx context.Context, paneID, sessionID, state string) {
	if s.opts.Herdr == nil || paneID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
	defer cancel()
	report := herdr.AgentReport{PaneID: paneID, Source: sandboxSource, Agent: "claude", State: state, Seq: time.Now().UnixNano(), AgentSessionID: sessionID}
	if err := s.opts.Herdr.PaneReportAgent(ctx, report); err != nil {
		s.opts.Logger.Warn("reporting a sandboxed agent's state to herdr", "pane", paneID, "state", state, "err", err)
	}
}

// observeSandboxAgent is observeAgent for a sandboxed pane. herdr knows its agent only from
// crowsnest's reports, so a pane with no report yet (claude still starting, or at a start-up
// prompt) is not "gone": the agent is alive while `sbx exec` holds the pane's foreground, and
// ready once a report says idle or working.
func (s *Service) observeSandboxAgent(ctx context.Context, paneID string) (herdr.Agent, liveness) {
	shell, err := s.foregroundIsShell(ctx, paneID)
	switch {
	case herdr.IsNotFound(err):
		return herdr.Agent{}, livenessGone
	case err != nil:
		return herdr.Agent{}, livenessUnknown
	case shell:
		return herdr.Agent{}, livenessGone
	}
	agent, err := s.agentGet(ctx, paneID)
	if err != nil || agent.Agent == "" {
		return herdr.Agent{PaneID: paneID, AgentStatus: herdr.StatusUnknown}, livenessAlive
	}
	switch agent.AgentStatus {
	case herdr.StatusIdle, herdr.StatusDone, herdr.StatusWorking:
		agent.InteractiveReady = true
	default:
		agent.InteractiveReady = false
	}
	return agent, livenessAlive
}
