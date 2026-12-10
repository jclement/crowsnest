// Starting a sandboxed job's agent (DESIGN.md 25.3).
//
// A sandboxed job gets the same herdr worktree and tab as any isolated job: the worktree, on the
// job branch, is the host's view of its work (live diff, review, accept, land read it), and the
// worker never sees it. The worker works in its own `--shared` clone (landing.MakeClone), in a
// sandbox crowsnest creates for it, and its commits come back by bundle (sandbox_sync.go).
//
// The start, in order:
//
//  1. The clone, once per job, from the worktree at the job's base commit.
//  2. The job's own agent socket, with callers pinned to the job.
//  3. The sandbox, once per job: `sbx create` with the clone as its workspace, main's objects
//     read-only, the job's files read-only, its socket, its transcript folder and the Linux
//     crowsnest mounted; CPU and memory capped; every protected host denied; created with
//     SSH_AUTH_SOCK, DOCKER_HOST and DOCKER_CONTEXT unset (package sandbox). The project's
//     pre-approved hosts are allowed for this sandbox only.
//  4. Any `claude` still running in it is ended (closing a pane leaves one, spike S1).
//  5. The job's files, written for the VM: hooks and MCP run the Linux crowsnest and dial the
//     job's socket.
//  6. `sbx exec -it -w <clone> <sandbox> claude <args>` typed into the pane (with the variables
//     above unset there too), and the job is ready when its SessionStart hook arrives on its
//     socket. From then on every hook is reported to herdr (pane.report_agent), and the pane is
//     marked so text reaches it by pane.send_input (orch/sandboxpanes.go).
//
// A sandbox that cannot be made (sbx missing, signed out, the daemon down) fails the start with a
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
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jclement/crowsnest/internal/agentcfg"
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

// Timeouts: creating a sandbox can pull an image the first time (20-40 s, pg_24), so it has its
// own, longer bound; the agent's start inside is bounded like any start.
var (
	sandboxCreateTimeout = 10 * time.Minute
	sandboxReadyTimeout  = 2 * time.Minute
	sandboxCallTimeout   = 30 * time.Second
)

// sandboxPaths are a sandboxed job's host folders, all under <state>/sandboxes/<name>/.
type sandboxPaths struct {
	root      string
	clone     string // the worker's clone: the sandbox's workspace, at the same path inside
	out       string // where the worker writes its bundle (read-write)
	sockDir   string // holds the job's agent socket (read-write)
	socket    string
	// transcripts is the host's Claude project folder for the clone's path, mounted at the same
	// project folder inside (guestTranscripts): the job's transcripts land where every reader of
	// transcripts already looks (spend, receipts, spinning, resume), and the sandbox sees only its
	// own folder, never another session's (spike S6).
	transcripts, guestTranscripts string
}

func (s *Service) sandboxPaths(name string) sandboxPaths {
	root := filepath.Join(s.opts.Launch.StateDir, "sandboxes", name)
	p := sandboxPaths{root: root, clone: filepath.Join(root, "clone"), out: filepath.Join(root, "out"), sockDir: filepath.Join(root, "sock")}
	p.socket = filepath.Join(p.sockDir, "agent.sock")
	folder := transcript.ProjectDirName(p.clone)
	configDir := s.opts.Launch.ClaudeConfigDir
	if configDir == "" {
		configDir, _ = transcript.ConfigDir(os.Getenv)
	}
	p.transcripts = filepath.Join(configDir, "projects", folder)
	p.guestTranscripts = guestProjects + "/" + folder
	return p
}

// guestProjects is where Claude keeps transcripts inside the sandbox (the agent user's home).
const guestProjects = "/home/agent/.claude/projects"

// sandboxSettings are a project's sandbox settings with crowsnest's defaults filled in.
type sandboxSettings struct {
	cpus    int
	memory  string
	hosts   []string
	prepare string
}

func (s *Service) sandboxSettingsFor(ctx context.Context, projectID int64) sandboxSettings {
	out := sandboxSettings{cpus: defaultSandboxCPUs(), memory: defaultSandboxMemory}
	if projectID == 0 {
		return out
	}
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
	if cfg.Prober != nil {
		if status := cfg.Prober.Probe(ctx); !status.Ready() {
			fix := ""
			if status.Fix != "" {
				fix = " Fix: `" + status.Fix + "`."
			}
			return fmt.Errorf("the job's sandbox cannot be made: %s%s It was not started on the host instead", status.Detail, fix)
		}
	}
	record, err := s.opts.Store.GetJob(ctx, mustParse(job.ID))
	if err != nil {
		return err
	}
	name := cfg.Names.Job(record.ID)
	if record.SandboxName != name {
		if err := s.update(ctx, cl, func(r *store.JobRecord, _ *change) { r.SandboxName = name }); err != nil {
			return err
		}
	}
	paths := s.sandboxPaths(name)
	s.progressNote(ctx, job.ID, "Preparing the job's sandbox "+name)
	if err := s.prepareSandbox(ctx, cl, record, name, paths); err != nil {
		return err
	}
	bin, err := s.sandboxBinary()
	if err != nil {
		return err
	}
	files, err := s.writeJobFilesFor(ctx, job, agentEndpoint{executable: bin, socket: paths.socket, sandboxed: true})
	if err != nil {
		return err
	}
	if err := s.holds(ctx, cl); err != nil {
		return err
	}
	// An agent left running inside (a closed pane, a restart) is ended first (spike S1).
	s.killSandboxAgent(ctx, name)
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
	select {
	case <-ready:
	case <-time.After(sandboxReadyTimeout):
		if screen, err := s.opts.Herdr.PaneRead(ctx, job.PaneID, herdr.ReadOptions{Source: herdr.SourceVisible}); err == nil && strings.Contains(strings.ToLower(screen.Text), "login") {
			s.finishQuietly(ctx, cl, func(r *store.JobRecord, c *change) {
				markDialogLocked(r, c, "The sandboxed agent stopped at a start-up prompt (probably Claude's login). Open its terminal and answer it; crowsnest sends the brief after that.")
			})
			return nil
		}
		return fmt.Errorf("the agent in sandbox %s did not start within %s (no SessionStart hook arrived on its socket); look at its terminal", name, sandboxReadyTimeout)
	case <-ctx.Done():
		return ctx.Err()
	}
	s.reportSandboxAgent(ctx, job.PaneID, job.SessionID, "idle")
	if _, err := s.opts.Herdr.AgentRename(ctx, job.PaneID, AgentName(job.ID)); err != nil {
		return fmt.Errorf("naming the sandboxed agent in pane %s: %w", job.PaneID, err)
	}
	return s.afterAgentStarted(ctx, cl, job, resume)
}

// prepareSandbox makes what the job's sandbox needs and the sandbox itself, each only once.
func (s *Service) prepareSandbox(ctx context.Context, cl claim, record store.JobRecord, name string, paths sandboxPaths) error {
	cfg := s.opts.Sandbox
	if err := os.MkdirAll(paths.root, 0o700); err != nil {
		return fmt.Errorf("making the sandbox folder: %w", err)
	}
	objects := ""
	if _, err := os.Stat(paths.clone); errors.Is(err, os.ErrNotExist) {
		if record.WorktreeBranch == "" || record.BaseCommit == "" || record.WorkDir == "" {
			return errors.New("a sandboxed job needs a git worktree with a base commit, and this one has none (is the directory a git repository?)")
		}
		if objects, err = landing.MakeClone(ctx, record.WorkDir, paths.clone, record.WorktreeBranch, record.BaseCommit); err != nil {
			return fmt.Errorf("making the job's clone: %w", err)
		}
		_ = s.Journal(ctx, FormatID(record.ID), EventLaunch, "Made the sandbox's own clone of the repository at "+shortHash(record.BaseCommit), nil)
	} else {
		common, err := landing.CommonDir(ctx, record.WorkDir)
		if err != nil {
			return fmt.Errorf("finding the repository's objects: %w", err)
		}
		objects = filepath.Join(common, "objects")
	}
	for _, dir := range []string{paths.out, paths.sockDir, paths.transcripts} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("making %s: %w", dir, err)
		}
	}
	if len(paths.socket) > 103 {
		return fmt.Errorf("the job's socket path %s is longer than unix sockets allow; use a shorter XDG_STATE_HOME", paths.socket)
	}
	if cfg.Sockets == nil {
		return errors.New("no per-job agent sockets on this server")
	}
	if err := cfg.Sockets.Open(ctx, FormatID(record.ID), paths.socket); err != nil {
		return fmt.Errorf("opening the job's agent socket: %w", err)
	}
	exists, err := s.sandboxExists(ctx, name)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	settings := s.sandboxSettingsFor(ctx, record.ProjectID)
	binDir := filepath.Dir(s.sandboxBinaryPath())
	jobDir, err := s.jobDir(FormatID(record.ID))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(jobDir, 0o700); err != nil {
		return err
	}
	spec := sandbox.CreateSpec{Name: name, Agent: "claude", Workspace: paths.clone, CPUs: settings.cpus, Memory: settings.memory,
		Deny: cfg.ProtectedHosts, Template: s.sandboxTemplate(ctx, record.ProjectID, settings),
		Mounts: []sandbox.Mount{
			{Host: objects, ReadOnly: true}, {Host: jobDir, ReadOnly: true}, {Host: binDir, ReadOnly: true},
			{Host: paths.out}, {Host: paths.sockDir}, {Host: paths.transcripts, Guest: paths.guestTranscripts},
		}}
	args, err := sandbox.CreateArgs(spec)
	if err != nil {
		return err
	}
	s.progressNote(ctx, FormatID(record.ID), "Creating sandbox "+name+" (the first one pulls an image, which can take a minute)")
	createCtx, cancel := context.WithTimeout(ctx, sandboxCreateTimeout)
	_, err = cfg.Run(createCtx, args...)
	cancel()
	if err != nil {
		// A create that timed out may still have made it: look before saying it failed, so a retry
		// never makes it twice.
		if again, lsErr := s.sandboxExists(ctx, name); lsErr == nil && again {
			err = nil
		} else {
			return fmt.Errorf("creating sandbox %s: %w", name, err)
		}
	}
	_ = s.Journal(ctx, FormatID(record.ID), EventLaunch, fmt.Sprintf("Created sandbox %s (%d CPUs, %s; protected hosts denied; no SSH agent)", name, settings.cpus, settings.memory),
		map[string]any{"sandbox": name})
	for _, host := range settings.hosts {
		if s.protectedHost(host) {
			continue
		}
		callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
		if _, err := cfg.Run(callCtx, sandbox.AllowArgs(name, host)...); err != nil {
			_ = s.Journal(ctx, FormatID(record.ID), EventLaunch, "The project's pre-approved host "+host+" could not be allowed: "+oneLine(err.Error(), 160), nil)
		}
		cancel()
	}
	return nil
}

// sandboxExists asks sbx whether name exists. It may start sbx's daemon: it runs only when a
// sandboxed job needs its sandbox.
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

// killSandboxAgent ends any claude running in sandbox name. Nothing running is not an error.
func (s *Service) killSandboxAgent(ctx context.Context, name string) {
	ctx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	defer cancel()
	if _, err := s.opts.Sandbox.Run(ctx, sandbox.ExecArgs(name, "", false, "pkill", "-TERM", "-f", "^claude( |$)")...); err == nil {
		time.Sleep(2 * time.Second) // it went within about 2 s in spike S1
	}
}

// sandboxAgentArgs is the claude argv for the sandbox: today's (agentArgs) plus an explicit model,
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
	sbx := s.opts.Sandbox.SbxPath
	if sbx == "" {
		sbx = sandbox.Binary
	}
	words := append(sandbox.UnsetPrefix(), sbx)
	words = append(words, sandbox.ExecArgs(name, workdir, true, "claude")...)
	words = append(words, claudeArgs...)
	quoted := make([]string, len(words))
	for i, word := range words {
		quoted[i] = shellQuote(word)
	}
	return strings.Join(quoted, " ")
}

// shellQuote quotes a word for a POSIX shell, leaving plain words as they are.
func shellQuote(word string) string {
	safe := word != ""
	for _, r := range word {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:@%+,", r)) {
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
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755) //nolint:gosec // an executable the sandbox runs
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
	state := sandboxStates[event]
	if event == HookNotification && strings.Contains(strings.ToLower(input.NotificationType), "permission") {
		state = "blocked"
	}
	if event == HookSessionEnd {
		callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
		_ = s.opts.Herdr.PaneReleaseAgent(callCtx, r.PaneID, sandboxSource, "claude")
		cancel()
		return
	}
	if state != "" {
		s.reportSandboxAgent(ctx, r.PaneID, r.ClaudeSessionID, state)
	}
	if event == HookStop {
		s.goBackground(ctx, id, func(ctx context.Context) { s.syncSandbox(ctx, id, "stop") })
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

// progressNote puts a crowsnest line on the job's timeline while it starts.
func (s *Service) progressNote(ctx context.Context, id, text string) {
	_ = s.Journal(ctx, id, EventLaunch, text, nil)
}
