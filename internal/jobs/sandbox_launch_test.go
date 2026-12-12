package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/guard"
	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/sandbox"
	"github.com/jclement/crowsnest/internal/store"
)

// fakeSbx plays sbx for the jobs tests. "exec" runs only git, on the host in the -w directory
// (standing in for the VM, which sees the clone at the same path); nothing else is ever run.
type fakeSbx struct {
	t     *testing.T
	mu    sync.Mutex
	calls [][]string
	have  map[string]bool
	fail  map[string]error // first argv word(s) → error
	// daemon is what `sbx daemon status` says.
	daemon bool
	// approvals is what `sbx policy approval ls --json` prints.
	approvals string
	// failTrue makes `sbx exec <vm> true` fail (a VM that does not answer).
	failTrue bool
}

func newFakeSbx(t *testing.T) *fakeSbx {
	return &fakeSbx{t: t, have: map[string]bool{}, fail: map[string]error{}}
}

func (f *fakeSbx) run(ctx context.Context, args ...string) (sandbox.Result, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), args...))
	f.mu.Unlock()
	if err, ok := f.fail[args[0]]; ok {
		return sandbox.Result{Exit: 1}, err
	}
	switch args[0] {
	case "daemon":
		if f.daemon {
			return sandbox.Result{Stdout: `{"status":"running"}`}, nil
		}
		return sandbox.Result{Stdout: `{"status":"stopped"}`}, nil
	case "ls":
		f.mu.Lock()
		defer f.mu.Unlock()
		list := []sandbox.Sandbox{}
		for name := range f.have {
			list = append(list, sandbox.Sandbox{Name: name, Status: "running"})
		}
		body, _ := json.Marshal(list)
		return sandbox.Result{Stdout: string(body)}, nil
	case "create":
		f.mu.Lock()
		f.have[argValue(args, "--name")] = true
		f.mu.Unlock()
		// The workspace must exist when the sandbox is made (a fresh one over the copy, S5).
		for i, arg := range args {
			if (arg == "shell" || arg == "claude") && i+1 < len(args) {
				if _, err := os.Stat(args[i+1]); err != nil {
					return sandbox.Result{Exit: 1}, errors.New("workspace missing at create: " + args[i+1])
				}
				break
			}
		}
		return sandbox.Result{}, nil
	case "policy":
		if len(args) > 2 && args[1] == "approval" && args[2] == "ls" {
			f.mu.Lock()
			defer f.mu.Unlock()
			return sandbox.Result{Stdout: f.approvals}, nil
		}
		return sandbox.Result{}, nil
	case "rm":
		f.mu.Lock()
		delete(f.have, args[len(args)-1])
		f.mu.Unlock()
		return sandbox.Result{}, nil
	case "exec":
		workdir := argValue(args, "-w")
		rest := args[1:]
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
			if rest[0] == "-w" {
				rest = rest[2:]
			} else {
				rest = rest[1:]
			}
		}
		argv := rest[1:] // after the sandbox name
		if len(argv) == 3 && strings.HasSuffix(argv[0], "/crowsnest") && argv[1] == "sandbox-manifest" {
			// The Linux crowsnest's manifest inside the VM: the same code, here on the host.
			digest, err := sandbox.Manifest(argv[2])
			return sandbox.Result{Stdout: digest + "\n"}, err
		}
		f.mu.Lock()
		failTrue := f.failTrue
		f.mu.Unlock()
		if len(argv) > 0 && argv[0] == "true" && failTrue {
			return sandbox.Result{Exit: 1}, errors.New("the VM does not answer")
		}
		if len(argv) > 0 && (argv[0] == "true" || argv[0] == "test") {
			cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // test stand-in for the VM
			return sandbox.Result{}, cmd.Run()
		}
		if len(argv) > 0 && argv[0] == "sh" && strings.Contains(workdir, "/work/checks/") {
			// A check sandbox's workspace is crowsnest's throwaway copy: the check may run there.
			cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // test stand-in for the VM
			cmd.Dir = workdir
			out, err := cmd.CombinedOutput()
			return sandbox.Result{Stdout: string(out)}, err
		}
		if len(argv) == 0 || argv[0] != "git" {
			return sandbox.Result{Exit: 1}, errors.New("nothing to kill") // pkill and the like: never on the host
		}
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // test stand-in for the VM
		cmd.Dir = workdir
		out, err := cmd.Output()
		return sandbox.Result{Stdout: string(out)}, err
	}
	return sandbox.Result{}, nil
}

func (f *fakeSbx) callsOf(verb string) [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out [][]string
	for _, call := range f.calls {
		if call[0] == verb {
			out = append(out, call)
		}
	}
	return out
}

type fakeSockets struct {
	mu     sync.Mutex
	opened map[string]string
}

func (s *fakeSockets) Open(_ context.Context, jobID, path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opened == nil {
		s.opened = map[string]string{}
	}
	s.opened[jobID] = path
	return nil
}

func (s *fakeSockets) Close(jobID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.opened, jobID)
}

// sandboxRig is a landing rig with sandboxes switched on and a sandboxed project.
type sandboxRig struct {
	*rig
	sbx       *fakeSbx
	sockets   *fakeSockets
	questions *questions.Service
	project   int64
	repo      string
}

func newSandboxRig(t *testing.T) *sandboxRig {
	t.Helper()
	sbx, sockets, projects := newFakeSbx(t), &fakeSockets{}, &fakeProjects{}
	var asked *questions.Service
	// A stand-in sbx for the check's own process (it runs under the heavy gate as a real
	// command): `exec -w DIR NAME sh -c CMD` runs CMD in DIR for a check sandbox, nothing else.
	// Tests never reach the real sbx.
	fakeBin := filepath.Join(t.TempDir(), "sbx")
	script := "#!/bin/sh\n[ \"$1\" = exec ] && [ \"$2\" = -w ] || exit 125\ncase \"$3\" in */work/checks/*) ;; *) exit 125;; esac\ncd \"$3\" && shift 4 && exec \"$@\"\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "crowsnest-linux-arm64")
	if err := os.WriteFile(binary, []byte("linux binary"), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	r := newLandRig(t, LandingOptions{}, func(o *Options) {
		// A short state directory: the job's socket path must fit a unix socket.
		state, err := os.MkdirTemp("/tmp", "cn-sbx-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(state) })
		o.Launch.StateDir = state
		o.Launch.ClaudeConfigDir = t.TempDir()
		o.Projects = projects
		o.Accept = AcceptOptions{Enabled: true, MaxRounds: 2}
		o.Launch.Guard = &guard.Rules{ProtectedHosts: []string{"nyc1"}}
		o.AskHuman = func(ctx context.Context, input questions.AskInput, caller questions.Caller) (questions.Question, error) {
			return asked.Ask(ctx, input, caller)
		}
		o.Sandbox = &SandboxConfig{Run: sbx.run, Names: sandbox.Names{Prefix: "cntest-unit-"}, Sockets: sockets,
			SbxPath: fakeBin, HostClaudeConfig: filepath.Join(t.TempDir(), "host-claude.json"), LinuxBinary: func() string { return binary }, ProtectedHosts: []string{"nyc1", "server-nyc1.barreleye.app"}}
	})
	asked = questions.New(questions.Options{Store: r.db})
	repo := landRepo(t)
	now := time.Now()
	project, err := r.db.InsertProject(context.Background(), store.ProjectRecord{Slug: "shop", Name: "Shop", Dir: repo, RootDir: repo, LeadStart: "manual", DefaultIsolate: -1, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.EvalSymlinks(repo)
	projects.projects = append(projects.projects, ProjectInfo{ID: project, Slug: "shop", Name: "Shop", Dir: repo, RootDir: root})
	if err := r.db.SetProjectSandbox(context.Background(), project, store.ProjectSandbox{Enabled: true, Hosts: "registry.npmjs.org\nnyc1\n10.0.0.1", CPUs: 2, Memory: "4g"}); err != nil {
		t.Fatal(err)
	}
	return &sandboxRig{rig: r, sbx: sbx, sockets: sockets, questions: asked, project: project, repo: repo}
}

// startSandboxed creates a job in the sandboxed project, playing the agent's SessionStart and
// UserPromptSubmit hooks as the launch types its lines.
func (s *sandboxRig) startSandboxed(brief string) Detail {
	s.t.Helper()
	ctx := context.Background()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		seen := 0
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
			runs := s.fake.Runs()
			for ; seen < len(runs); seen++ {
				line := runs[seen].Keys[0]
				event := "user-prompt-submit"
				if strings.Contains(line, " exec -it ") {
					event = HookSessionStart
				}
				_, _ = s.svc.HandleHook(ctx, event, "j_1", "", HookInput{Source: "startup"})
			}
		}
	}()
	job, err := s.svc.Create(ctx, CreateInput{Brief: brief, Dir: s.repo, ProjectID: s.project}, "")
	if err != nil {
		s.t.Fatal(err)
	}
	return s.get(job.ID)
}

func TestSandboxedJobStartsInItsSandbox(t *testing.T) {
	s := newSandboxRig(t)
	job := s.startSandboxed("Add a widget")
	if !job.Sandbox || job.SandboxName != "cntest-unit-p-1" || job.State != StateRunning {
		t.Fatalf("job = sandbox %v %q state %s (%s: %s)", job.Sandbox, job.SandboxName, job.State, job.Cause, job.CauseDetail)
	}
	paths := s.svc.sandboxPaths(s.project, mustParse(job.ID))
	// The clone: on the job branch at the base, its own .git, the main objects through alternates.
	if out, err := exec.Command("git", "-C", paths.clone, "symbolic-ref", "--short", "HEAD").Output(); err != nil || strings.TrimSpace(string(out)) != job.WorktreeBranch { //nolint:gosec // test
		t.Fatalf("clone branch %q %v", out, err)
	}
	creates := s.sbx.callsOf("create")
	if len(creates) != 1 {
		t.Fatalf("creates = %v", creates)
	}
	create := strings.Join(creates[0], " ")
	for _, want := range []string{"--name cntest-unit-p-1", "--cpus 2", "--memory 4g", "--deny-network nyc1", "--deny-network server-nyc1.barreleye.app",
		"claude " + paths.work, ".git/objects:ro", paths.files + ":ro", paths.transcripts + ":/home/agent/.claude/projects", filepath.Dir(s.svc.sandboxBinaryPath()) + ":ro"} {
		if !strings.Contains(create, want) {
			t.Errorf("create %q lacks %q", create, want)
		}
	}
	// Pre-approved hosts: allowed for this sandbox only; a protected host and an IP never.
	allows := s.sbx.callsOf("policy")
	if len(allows) != 1 || !slices.Equal(allows[0], sandbox.AllowArgs("cntest-unit-p-1", "registry.npmjs.org")) {
		t.Fatalf("allows = %v", allows)
	}
	if s.sockets.opened["j_1"] != paths.socket {
		t.Fatalf("socket = %v", s.sockets.opened)
	}
	// The launch line: variables unset, typed exec, today's argv.
	runs := s.fake.Runs()
	if len(runs) < 2 {
		t.Fatalf("runs = %+v", runs)
	}
	line := runs[0].Keys[0]
	for _, want := range []string{"env -u SSH_AUTH_SOCK -u DOCKER_HOST -u DOCKER_CONTEXT", "sbx exec -it -w " + paths.clone + " cntest-unit-p-1 claude",
		"--session-id", "--permission-mode auto", "--settings", "--mcp-config"} {
		if !strings.Contains(line, want) {
			t.Errorf("launch line %q lacks %q", line, want)
		}
	}
	if strings.HasPrefix(line, "exec ") {
		t.Error("the launch line must not exec: the shell has to come back for a restart")
	}
	// The brief went through the pane, not agent.prompt.
	if len(s.fake.Prompts()) != 0 || !strings.Contains(runs[1].Keys[0], paths.jobFiles+"/brief.md") {
		t.Fatalf("brief: prompts %+v runs %+v", s.fake.Prompts(), runs)
	}
	// Hooks and MCP run the Linux crowsnest and dial the job's own socket; UserPromptSubmit too.
	// The job's files are in its folder of the VM's read-only files mount, and name paths there.
	jobDir := paths.jobFiles
	settings, _ := os.ReadFile(filepath.Join(jobDir, "settings.json")) //nolint:gosec // test
	for _, want := range []string{s.svc.sandboxBinaryPath(), paths.socket, "UserPromptSubmit", "user-prompt-submit", jobDir + "/guard.json"} {
		if !strings.Contains(string(settings), want) {
			t.Errorf("settings.json lacks %q", want)
		}
	}
	if strings.Contains(string(settings), "/run/crowsnest/test.sock") {
		t.Error("settings.json names the host's main socket")
	}
	mcp, _ := os.ReadFile(filepath.Join(jobDir, "mcp.json")) //nolint:gosec // test
	if !strings.Contains(string(mcp), paths.socket) || strings.Contains(string(mcp), "/opt/crowsnest/bin/crowsnest") {
		t.Errorf("mcp.json = %s", mcp)
	}
	if !strings.Contains(line, "--settings "+jobDir+"/settings.json") {
		t.Errorf("the launch line does not name the settings in the files mount: %s", line)
	}
	// The transcripts land in the project's folder, linked from where the host looks.
	if target, err := os.Readlink(paths.hostTranscripts); err != nil || target != paths.vmTranscripts {
		t.Errorf("transcript link = %q %v", target, err)
	}
	// herdr was told: an idle claude, named for the job.
	reports := s.fake.Reports()
	if len(reports) == 0 || reports[0].Source != "crowsnest" || reports[0].Agent != "claude" {
		t.Fatalf("reports = %+v", reports)
	}
	if agent, err := s.fake.AgentGet(context.Background(), AgentName("j_1")); err != nil || agent.PaneID != job.PaneID {
		t.Fatalf("agent name: %+v %v", agent, err)
	}
}

func TestSandboxedJobCommitsComeBackOnDone(t *testing.T) {
	s := newSandboxRig(t)
	ctx := context.Background()
	job := s.startSandboxed("Add a widget")
	paths := s.svc.sandboxPaths(s.project, mustParse(job.ID))
	// The worker edits without committing: done is refused, read from inside.
	writeIn(t, paths.clone, "widget.go", "package widget\n")
	if _, err := s.svc.Done(ctx, job.ID, done); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("done over uncommitted work: %v", err)
	}
	gitIn(t, paths.clone, "add", ".")
	gitIn(t, paths.clone, "commit", "-qm", "widget")
	head := gitIn(t, paths.clone, "rev-parse", "HEAD")
	if _, err := s.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, job.WorkDir, "rev-parse", "HEAD"); got != head {
		t.Fatalf("the host worktree is at %s, the worker at %s", got, head)
	}
	if main := gitIn(t, s.repo, "rev-parse", "HEAD"); main == head {
		t.Fatal("the main checkout moved")
	}
}

func TestSandboxedJobRefusesToStartWithoutSandboxes(t *testing.T) {
	s := newSandboxRig(t)
	s.sbx.fail["create"] = errors.New("sbx create failed (exit 1): not authenticated")
	job, err := s.svc.Create(context.Background(), CreateInput{Brief: "Add a widget", Dir: s.repo, ProjectID: s.project}, "")
	if err != nil {
		t.Fatal(err)
	}
	got := s.get(job.ID)
	if got.State != StateNeedsYou || got.Cause != CauseLaunch || !strings.Contains(got.CauseDetail, "creating the project's VM") {
		t.Fatalf("job = %s %s %q", got.State, got.Cause, got.CauseDetail)
	}
	for _, start := range s.fake.Starts() {
		t.Fatalf("an agent was started on the host: %+v", start)
	}
}

func TestSandboxHostRules(t *testing.T) {
	for host, want := range map[string]bool{"registry.npmjs.org": true, "mise.jdx.dev": true, "nyc1": false, "10.0.0.1": false,
		"*.example.com": false, "localhost": false, "gateway.docker.internal": false, "a.local": false} {
		if got := SandboxHostPattern(host); got != want {
			t.Errorf("SandboxHostPattern(%q) = %v", host, got)
		}
	}
	r := newRig(t, func(o *Options) {
		o.Sandbox = &SandboxConfig{ProtectedHosts: []string{"nyc1", "server-nyc1.barreleye.app"}}
	})
	for host, want := range map[string]bool{"nyc1": true, "NYC1.": true, "server-nyc1.barreleye.app": true, "x.server-nyc1.barreleye.app": true,
		"nyc1.barreleye.app": true, "barreleye.app": false, "registry.npmjs.org": false} {
		if got := r.svc.protectedHost(host); got != want {
			t.Errorf("protectedHost(%q) = %v", host, got)
		}
	}
	if got := SandboxHostList("a.example.com, b.example.com\n\nnyc1 a.example.com"); !slices.Equal(got, []string{"a.example.com", "b.example.com"}) {
		t.Fatalf("SandboxHostList = %v", got)
	}
}

func TestSandboxedCheckRunsInTheProjectVMOnACopy(t *testing.T) {
	s := newSandboxRig(t)
	ctx := context.Background()
	if err := s.db.SetProjectAccept(ctx, s.project, store.ProjectAccept{CheckCommand: "test -f prepared.txt && test -f widget.go", CheckPrepare: "touch prepared.txt"}); err != nil {
		t.Fatal(err)
	}
	job := s.startSandboxed("Add a widget")
	paths := s.svc.sandboxPaths(s.project, mustParse(job.ID))
	writeIn(t, paths.clone, "widget.go", "package widget\n")
	gitIn(t, paths.clone, "add", ".")
	gitIn(t, paths.clone, "commit", "-qm", "widget")
	if _, err := s.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	d := s.get(job.ID)
	if d.AcceptState != AcceptAccepted || d.Evidence == nil || d.Evidence.Mode != CheckModeSandbox {
		t.Fatalf("accept = %s %q evidence %+v", d.AcceptState, d.AcceptDetail, d.Evidence)
	}
	// One VM for the project: the check made none of its own, and its copy was seen inside
	// (names and hashes) before the check ran, then removed.
	if creates := s.sbx.callsOf("create"); len(creates) != 1 {
		t.Fatalf("creates = %v", creates)
	}
	seen := false
	for _, call := range s.sbx.callsOf("exec") {
		joined := strings.Join(call, " ")
		seen = seen || (strings.Contains(joined, "/work/checks/") && strings.Contains(joined, "sandbox-manifest") && strings.Contains(joined, "cntest-unit-p-1"))
	}
	if !seen {
		t.Fatal("the copy was not verified inside the VM")
	}
	if left, _ := os.ReadDir(paths.checks); len(left) != 0 {
		t.Fatalf("the check copy was left: %v", left)
	}
	// A failing check is a failed check, not a pass.
	s2 := newSandboxRig(t)
	if err := s2.db.SetProjectAccept(ctx, s2.project, store.ProjectAccept{CheckCommand: "exit 2"}); err != nil {
		t.Fatal(err)
	}
	job2 := s2.startSandboxed("Break it")
	clone2 := s2.svc.sandboxPaths(s2.project, mustParse(job2.ID)).clone
	writeIn(t, clone2, "x.go", "package x\n")
	gitIn(t, clone2, "add", ".")
	gitIn(t, clone2, "commit", "-qm", "x")
	_, _ = s2.svc.Done(ctx, job2.ID, done)
	if d := s2.get(job2.ID); d.AcceptState == AcceptAccepted || d.Evidence == nil || d.Evidence.ExitCode != 2 {
		t.Fatalf("a failing check: %s %+v", d.AcceptState, d.Evidence)
	}
}

func TestLandingASandboxedJobMergesAndRemovesOnlyItsFolders(t *testing.T) {
	s := newSandboxRig(t)
	ctx := context.Background()
	s.svc.SetLanding(ReviewDefaultOff, landing.ModeFF) // the server says ff; a sandboxed job still gets a merge commit
	job := s.startSandboxed("Add a widget")
	paths := s.svc.sandboxPaths(s.project, mustParse(job.ID))
	writeIn(t, paths.clone, "widget.go", "package widget\n")
	gitIn(t, paths.clone, "add", ".")
	gitIn(t, paths.clone, "commit", "-qm", "widget")
	if _, err := s.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	result, err := s.svc.LandWith(ctx, job.ID, LandMerge, "you", LandFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Job.LandState != LandedMerged || !result.TornDown {
		t.Fatalf("land = %+v", result)
	}
	if parents := strings.Fields(gitIn(t, s.repo, "rev-list", "--parents", "-n", "1", "HEAD")); len(parents) != 3 {
		t.Fatalf("the land was not a merge commit: %v", parents)
	}
	// The project's VM stays for its other jobs; the job's own folders go.
	if len(s.sbx.callsOf("rm")) != 0 || !s.sbx.have[job.SandboxName] {
		t.Fatalf("the project's VM was removed by a job's teardown: %v", s.sbx.callsOf("rm"))
	}
	for _, dir := range []string{filepath.Dir(paths.clone), paths.jobFiles} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("%s is still there: %v", dir, err)
		}
	}
	if _, ok := s.sockets.opened[job.ID]; ok {
		t.Fatal("the job's socket is still open")
	}
	// With the switch off and no live job left, the VM goes.
	s.sbx.daemon = true
	_ = s.db.SetProjectSandbox(ctx, s.project, store.ProjectSandbox{Enabled: false})
	s.svc.ProjectSandboxChanged(ctx, s.project)
	if s.sbx.have[job.SandboxName] {
		t.Fatal("the VM stayed after the switch went off")
	}
}

func TestKillingASandboxedAgentMatchesOnlyItsSession(t *testing.T) {
	s := newSandboxRig(t)
	s.svc.killSandboxAgent(context.Background(), "cntest-unit-p-1", "11111111-2222-3333-4444-555555555555")
	s.svc.killSandboxAgent(context.Background(), "cntest-unit-p-1", "x; rm -rf /")
	calls := s.sbx.callsOf("exec")
	if len(calls) != 1 || calls[0][len(calls[0])-1] != "^claude .*(--session-id|--resume) 11111111-2222-3333-4444-555555555555" {
		t.Fatalf("kills = %v", calls)
	}
}

func TestResumeSandboxesSweepsOnlyWhatThisInstanceOwns(t *testing.T) {
	s := newSandboxRig(t)
	ctx := context.Background()
	job := s.startSandboxed("Keep me")
	// Left behind: the VM of a project switched off with no live job, the user's own, another
	// instance's; a dead job's folders and a check copy.
	other := s.svc.sandboxPaths(77, 98)
	for _, name := range []string{"cntest-unit-p-77", "claude-t", "cn-other-p-1"} {
		s.sbx.have[name] = true
	}
	for _, dir := range []string{other.clone, other.jobFiles, filepath.Join(other.checks, "j_9-3-abc")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	foreign := filepath.Join(s.svc.opts.Launch.StateDir, "sandboxes", "not-ours")
	if err := os.MkdirAll(foreign, 0o700); err != nil {
		t.Fatal(err)
	}
	// Without a running daemon nothing is listed or removed (a status question never starts it).
	if removed := s.svc.ResumeSandboxes(ctx); len(removed) != 0 {
		t.Fatalf("removed with the daemon down: %v", removed)
	}
	s.sbx.daemon = true
	removed := s.svc.ResumeSandboxes(ctx)
	for _, want := range []string{"cntest-unit-p-77", "p-77/work/j-98", "p-77/files/j_98", "p-77/work/checks/j_9-3-abc"} {
		if !slices.Contains(removed, want) {
			t.Errorf("not removed: %s (removed %v)", want, removed)
		}
	}
	for _, kept := range []string{job.SandboxName, "claude-t", "cn-other-p-1"} {
		if !s.sbx.have[kept] {
			t.Errorf("%s was removed", kept)
		}
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Error("a folder crowsnest did not name was removed")
	}
	if _, err := os.Stat(s.svc.sandboxPaths(s.project, mustParse(job.ID)).clone); err != nil {
		t.Error("the live job's clone was removed")
	}
	if s.sockets.opened[job.ID] == "" {
		t.Error("the live job's socket was not reopened")
	}
}

func TestSandboxNetworkApprovals(t *testing.T) {
	s := newSandboxRig(t)
	ctx := context.Background()
	job := s.startSandboxed("Fetch things")
	s.sbx.approvals = `[
	 {"id":"network:boot","sandbox_name":"cntest-unit-p-1","title":"_http._tcp.gateway.docker.internal:443","options":[{"id":"allow"},{"id":"dismiss"}]},
	 {"id":"network:prod","sandbox_name":"cntest-unit-p-1","title":"nyc1:22","options":[{"id":"allow"},{"id":"dismiss"}]},
	 {"id":"network:npm","sandbox_name":"cntest-unit-p-1","title":"registry.npmjs.org:443","options":[{"id":"allow"},{"id":"dismiss"}]},
	 {"id":"network:new","sandbox_name":"cntest-unit-p-1","title":"example.org:443","options":[{"id":"allow"},{"id":"dismiss"}]},
	 {"id":"network:theirs","sandbox_name":"claude-t","title":"example.net:443","options":[{"id":"allow"},{"id":"dismiss"}]}]`
	s.svc.pollSandboxApprovals(ctx)
	s.svc.pollSandboxApprovals(ctx) // the same blocks again: one card, the protected host answered once
	responses := map[string][]string{}
	for _, call := range s.sbx.callsOf("policy") {
		if len(call) > 5 && call[1] == "approval" && call[2] == "respond" {
			responses[call[3]] = append(responses[call[3]], call[5])
		}
	}
	if !slices.Equal(responses["network:prod"], []string{"dismiss"}) || responses["network:npm"][0] != "allow" || responses["network:boot"][0] != "dismiss" {
		t.Fatalf("responses = %v", responses)
	}
	if _, ok := responses["network:theirs"]; ok {
		t.Fatal("another sandbox's approval was answered")
	}
	if _, ok := responses["network:new"]; ok {
		t.Fatal("an unknown host was answered without the human")
	}
	open, err := s.questions.List(ctx, "open")
	if err != nil || len(open) != 1 || !IsSandboxHostQuestion(open[0]) || !strings.Contains(open[0].Title, "example.org:443") {
		t.Fatalf("cards = %+v %v", open, err)
	}
	answered, err := s.questions.Answer(ctx, open[0].ID, questions.AnswerInput{Value: json.RawMessage(`"always"`)})
	if err != nil {
		t.Fatal(err)
	}
	s.svc.SandboxHostSettled(ctx, answered)
	responded := false
	for _, call := range s.sbx.callsOf("policy") {
		responded = responded || strings.Join(call, " ") == "policy approval respond network:new --option allow"
	}
	if !responded {
		t.Fatalf("the approval was not answered: %v", s.sbx.callsOf("policy"))
	}
	settings, _ := s.db.GetProjectSandbox(ctx, s.project)
	if !slices.Contains(SandboxHostList(settings.Hosts), "example.org") {
		t.Fatalf("always did not add the host: %q", settings.Hosts)
	}
	runs := s.fake.Runs()
	if last := runs[len(runs)-1].Keys[0]; !strings.Contains(last, "[crowsnest network] example.org is allowed") {
		t.Fatalf("the agent was not told to retry: %q", last)
	}
	// allow_host: protected refused, listed allowed at once, anything else a card.
	caller := AgentCaller{PaneID: job.PaneID, JobID: job.ID}
	if _, err := s.svc.AskAllowHost(ctx, caller, "server-nyc1.barreleye.app", "deploy"); err == nil {
		t.Fatal("a protected host was not refused")
	}
	if note, err := s.svc.AskAllowHost(ctx, caller, "registry.npmjs.org", "install"); err != nil || !strings.Contains(note, "allowed now") {
		t.Fatalf("listed host: %q %v", note, err)
	}
	if note, err := s.svc.AskAllowHost(ctx, caller, "pypi.org", "I need **requests**"); err != nil || !strings.Contains(note, "Asked the human") {
		t.Fatalf("other host: %q %v", note, err)
	}
	open, _ = s.questions.List(ctx, "open")
	if len(open) != 1 || !strings.Contains(open[0].BodyMD, "The agent says") {
		t.Fatalf("allow_host card = %+v", open)
	}
	if _, err := s.svc.AskAllowHost(ctx, AgentCaller{JobID: "j_99"}, "pypi.org", ""); err == nil {
		t.Fatal("a job that is not sandboxed asked for a host")
	}
}

// Review j_270, finding 1: a link the VM plants under work/ never leads a removal out of it.
func TestSandboxSweepAndTeardownNeverFollowAPlantedLink(t *testing.T) {
	s := newSandboxRig(t)
	ctx := context.Background()
	job := s.startSandboxed("Plant links")
	paths := s.svc.sandboxPaths(s.project, mustParse(job.ID))
	home := t.TempDir() // stands in for the user's home folder
	for _, name := range []string{"Documents", "Keep"} {
		if err := os.MkdirAll(filepath.Join(home, name), 0o700); err != nil {
			t.Fatal(err)
		}
		writeIn(t, filepath.Join(home, name), "precious.txt", "do not delete\n")
	}
	// The VM replaces work/checks with a link to the home folder.
	if err := os.RemoveAll(paths.checks); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, paths.checks); err != nil {
		t.Fatal(err)
	}
	// And a dead job's folder with another.
	if err := os.Symlink(home, filepath.Join(paths.work, "j-77")); err != nil {
		t.Fatal(err)
	}
	s.sbx.daemon = true
	removed := s.svc.ResumeSandboxes(ctx)
	t.Logf("removed %v", removed)
	for _, name := range []string{"Documents", "Keep"} {
		if _, err := os.Stat(filepath.Join(home, name, "precious.txt")); err != nil {
			t.Fatalf("the sweep followed a planted link and removed %s: %v", name, err)
		}
	}
	// The job's own folder replaced with a link before its teardown.
	if err := os.RemoveAll(filepath.Dir(paths.clone)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, filepath.Dir(paths.clone)); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.removeJobFolders(s.project, mustParse(job.ID)); err != nil {
		t.Logf("removeJobFolders: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "Keep", "precious.txt")); err != nil {
		t.Fatalf("a job's teardown followed a planted link: %v", err)
	}
}

// Review j_270, finding 3: done on a sandboxed job with sbx gone is a refusal, not a panic.
func TestSandboxedDoneWithoutSandboxesIsRefused(t *testing.T) {
	r := newRig(t, nil)
	err := r.svc.sandboxDoneGate(context.Background(), store.JobRecord{ID: 4, Sandbox: true, SandboxName: "cn-x-p-1", ProjectID: 1})
	if err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("err = %v", err)
	}
}

// Review j_270, finding 4: a VM that does not answer is not removed while another job uses it.
func TestAVMThatDoesNotAnswerIsKeptWhileAnotherJobUsesIt(t *testing.T) {
	s := newSandboxRig(t)
	ctx := context.Background()
	old := vmAnswerTimeout
	vmAnswerTimeout = time.Second
	t.Cleanup(func() { vmAnswerTimeout = old })
	first := s.startSandboxed("First")
	objects := filepath.Join(gitIn(t, s.repo, "rev-parse", "--path-format=absolute", "--git-common-dir"), "objects")
	s.sbx.failTrue = true
	err := s.svc.ensureProjectVM(ctx, "j_99", s.project, objects, true)
	if err == nil || !strings.Contains(err.Error(), "does not remake it") {
		t.Fatalf("err = %v", err)
	}
	if len(s.sbx.callsOf("rm")) != 0 || !s.sbx.have[first.SandboxName] {
		t.Fatal("the shared VM was removed")
	}
	// A check never remakes it, even alone.
	if err := s.svc.ensureProjectVM(ctx, first.ID, s.project, objects, false); err == nil || len(s.sbx.callsOf("rm")) != 0 {
		t.Fatalf("a check remade the VM: %v", err)
	}
}

// Review j_270, finding 8: the VM goes with the project's last sandboxed job when the switch went
// off meanwhile.
func TestTheVMGoesWithTheLastJobOnceTheSwitchIsOff(t *testing.T) {
	s := newSandboxRig(t)
	ctx := context.Background()
	job := s.startSandboxed("Last one")
	s.sbx.daemon = true
	if _, err := s.svc.SetProjectSandbox(ctx, s.project, ProjectSandbox{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if !s.sbx.have[job.SandboxName] {
		t.Fatal("the VM went while a job still used it")
	}
	paths := s.svc.sandboxPaths(s.project, mustParse(job.ID))
	writeIn(t, paths.clone, "w.go", "package w\n")
	gitIn(t, paths.clone, "add", ".")
	gitIn(t, paths.clone, "commit", "-qm", "w")
	if _, err := s.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.LandWith(ctx, job.ID, LandDiscard, "you", LandFlags{}); err != nil {
		t.Fatal(err)
	}
	if s.sbx.have[job.SandboxName] {
		t.Fatal("the VM stayed after its last job was discarded with the switch off")
	}
}

// Review j_270, finding 5: an agent cannot get a job of a sandboxed project run on the Mac
// without the human, whoever the agent is.
func TestAnAgentsJobOfASandboxedProjectThatWouldRunOnTheMacIsHeld(t *testing.T) {
	d := newDelegateRig(t, DelegationLimits{})
	d.svc.opts.Sandbox = &SandboxConfig{}
	project := sandboxProject(t, d.rig, true)
	// The human ran this job on the Mac ("off"); its agent now delegates within its directory.
	parent, caller := d.parent(CreateInput{Sandbox: SandboxOff})
	d.edit(parent.ID, func(r *store.JobRecord) { r.ProjectID = project })
	for name, input := range map[string]CreateInput{
		"no worktree": {Brief: "Quick fix", Dir: parent.WorkDir, Isolate: new(bool)},
		"a reviewer":  {Brief: "Review it", Dir: parent.WorkDir, Role: "reviewer"},
	} {
		child, err := d.svc.CreateForAgent(context.Background(), input, caller)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := d.get(child.ID)
		if got.Sandbox || got.Cause != CauseApproval {
			t.Errorf("%s: sandbox %v cause %s; it should wait for the human", name, got.Sandbox, got.Cause)
			continue
		}
		question, err := d.questions.Get(context.Background(), got.CauseDetail)
		if err != nil || !strings.Contains(question.BodyMD, "outside the project's sandbox") {
			t.Errorf("%s: the question does not say why: %v %q", name, err, question.BodyMD)
		}
	}
}

// Review j_270, finding 7: allow_host takes only one plain host name.
func TestAllowHostParsing(t *testing.T) {
	for in, want := range map[string]string{"https://registry.npmjs.org": "registry.npmjs.org", "registry.npmjs.org:443": "registry.npmjs.org",
		"http://example.org/path?q": "example.org", " Pypi.Org. ": "pypi.org"} {
		if got := cleanAskedHost(in); got != want {
			t.Errorf("cleanAskedHost(%q) = %q", in, got)
		}
	}
	s := newSandboxRig(t)
	job := s.startSandboxed("Ask")
	caller := AgentCaller{PaneID: job.PaneID, JobID: job.ID}
	if note, err := s.svc.AskAllowHost(context.Background(), caller, "https://registry.npmjs.org", ""); err != nil || !strings.Contains(note, "allowed now") {
		t.Fatalf("a scheme broke the host: %q %v", note, err)
	}
	for _, bad := range []string{"**", "*.com", "--sandbox=claude-t", "a.com,evil.example", "10.0.0.1", "localhost", "https"} {
		if _, err := s.svc.AskAllowHost(context.Background(), caller, bad, ""); err == nil {
			t.Errorf("AskAllowHost(%q) raised a card", bad)
		}
	}
}

func TestSandboxPlacementAndRebuild(t *testing.T) {
	s := newSandboxRig(t)
	ctx := t.Context()
	in := CreateInput{ProjectID: s.project, To: ToJob, Brief: "Make a change"}
	vm, err := s.svc.Placement(ctx, in)
	if err != nil || !vm {
		t.Fatalf("VM placement %v %v", vm, err)
	}
	in.ExpectedSandbox = &vm
	in.Engine = EngineCodex
	if _, err = s.svc.Create(ctx, in, ""); err == nil || !strings.Contains(err.Error(), "location changed") {
		t.Fatalf("stale VM choice: %v", err)
	}
	in.Engine = EngineClaude
	in.Attachments = []string{"unreadable"}
	if _, err = s.svc.Create(ctx, in, ""); err == nil || !strings.Contains(err.Error(), "VM cannot read") {
		t.Fatalf("attachments: %v", err)
	}
	job := s.startSandboxed("First")
	if err := s.svc.RebuildSandbox(ctx, s.project); err == nil {
		t.Fatal("removed active VM")
	}
	if !s.sbx.have[job.SandboxName] {
		t.Fatal("running VM disappeared")
	}
}
