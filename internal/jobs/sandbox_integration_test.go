//go:build integration

// The sandbox end-to-end test (DESIGN.md 25): a real Claude (haiku) worker started by the real
// launcher in a throwaway crowsnest-test-* herdr session, inside a real Docker Sandboxes VM named
// cntest-*, on a throwaway repository: create, edit, commit, accept (the check in the project's
// VM) and land (a merge commit), then the adversarial checks from inside the VM, a network card
// answered through crowsnest, and the VM removed when the project's switch goes off.
//
// The protected host here is a stand-in name, never a real one, and nothing contacts it.
//
// Opt-in and paid: -tags integration and CROWSNEST_E2E_SANDBOX=1 (`mise run test:sandbox`). It
// needs sbx installed and signed in, herdr, git and go. Every sandbox it makes is named
// cntest-e2e<random>-p-<n> and removed at the end, whatever happens.

package jobs_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/agentapi"
	"github.com/jclement/crowsnest/internal/agentid"
	"github.com/jclement/crowsnest/internal/auth"
	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/guard"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/httpd"
	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/sandbox"
	"github.com/jclement/crowsnest/internal/store"
)

// standInProtected is the protected host of this test: a name of the test's own, never a real
// protected host.
const standInProtected = "cntest-protected.example"

// oneProject is a ProjectSource with one project.
type oneProject struct{ info jobs.ProjectInfo }

func (p oneProject) Project(_ context.Context, id int64) (jobs.ProjectInfo, bool) {
	return p.info, id == p.info.ID
}
func (p oneProject) ForDir(_ context.Context, dir string) (jobs.ProjectInfo, bool) {
	resolved, _ := filepath.EvalSymlinks(dir)
	return p.info, resolved == p.info.RootDir || strings.HasPrefix(resolved, p.info.RootDir+"/")
}
func (oneProject) Leads() []jobs.StandingAgent                  { return nil }
func (oneProject) LeadByPane(string) (jobs.StandingAgent, bool) { return jobs.StandingAgent{}, false }
func (oneProject) GivenJob(context.Context, int64)              {}

func TestIntegrationSandboxedWorker(t *testing.T) {
	if os.Getenv("CROWSNEST_E2E_SANDBOX") != "1" {
		t.Skip("real sandbox test: set CROWSNEST_E2E_SANDBOX=1 (it makes a Docker sandbox and costs a few cents of haiku)")
	}
	for _, tool := range []string{"herdr", "git", "go", "sbx"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	short, err := os.MkdirTemp("/tmp", "cn-sbx-")
	if err != nil {
		t.Fatal(err)
	}
	short, _ = filepath.EvalSymlinks(short) // the VM sees host paths as given: use the real one
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	binary := buildCrowsnest(t, short)
	linux := filepath.Join(short, "crowsnest-linux-"+runtime.GOARCH)
	build := exec.Command("go", "build", "-tags", "guest", "-o", linux, "../../cmd/crowsnest")
	build.Env = append(herdr.ScrubEnv(os.Environ()), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the Linux crowsnest: %v\n%s", err, out)
	}

	run := sandbox.ExecRunner("")
	names := sandbox.Names{Prefix: "cntest-e2e" + randomSuffix(t)[:6] + "-"}
	// Registered first, so it runs last: whatever happened, no sandbox of this test is left.
	t.Cleanup(func() { removeOwnSandboxes(t, run, names) })
	session := startSession(t)

	repo := filepath.Join(short, "repo")
	gitInit(t, repo)
	gitIn(t, repo, "branch", "-M", "main")
	claudeDir := filepath.Join(short, "claude") // the job's transcript link goes here, not in ~/.claude
	// The host's own trust of the repository, as the user's ~/.claude.json would hold it: crowsnest
	// carries it to the job's clone in the VM, so Claude does not ask there.
	hostClaude := filepath.Join(short, "host-claude.json")
	trusted, _ := json.Marshal(map[string]any{"projects": map[string]any{repo: map[string]any{"hasTrustDialogAccepted": true}}})
	if err := os.WriteFile(hostClaude, trusted, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now()
	projectID, err := db.InsertProject(ctx, store.ProjectRecord{Slug: "scratch", Name: "Scratch", Dir: repo, RootDir: repo, LeadStart: "manual", DefaultIsolate: -1, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetProjectSandbox(ctx, projectID, store.ProjectSandbox{Enabled: true, Hosts: "registry.npmjs.org", CPUs: 2, Memory: "4g"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetProjectAccept(ctx, projectID, store.ProjectAccept{CheckCommand: "grep -q 'hello sandbox' hello.txt"}); err != nil {
		t.Fatal(err)
	}
	events := hub.New()
	socket := filepath.Join(short, "agent.sock")
	identity := agentid.New(db, nil)
	var jobService *jobs.Service
	var deliverer *questions.Deliverer
	questionService := questions.New(questions.Options{Store: db, Hub: events, Logger: logger,
		OnSettled: func(q questions.Question) {
			deliverer.Kick()
			if jobs.IsSandboxHostQuestion(q) {
				go jobService.SandboxHostSettled(context.Background(), q)
			}
		}})
	deliverer = questions.NewDeliverer(questions.DelivererOptions{Store: db, Prompt: questions.HerdrPrompter(session.Client), Logger: logger, Interval: time.Second})
	go deliverer.Run(ctx)
	sockets := &lateSockets{}
	rules := &guard.Rules{Session: session.Name, ProtectedHosts: []string{standInProtected}, ProtectedBranches: []string{"main"}}
	prober := &sandbox.Prober{Run: run, LinuxBinary: func() string { return linux }}
	jobService = jobs.New(jobs.Options{
		Store: db, Hub: events, Logger: logger, Herdr: session.Client,
		Projects: oneProject{info: jobs.ProjectInfo{ID: projectID, Slug: "scratch", Name: "Scratch", Dir: repo, RootDir: repo}},
		Accept:   jobs.AcceptOptions{Enabled: true, MaxRounds: 2},
		AskHuman: questionService.Ask,
		Launch: jobs.LaunchOptions{
			StateDir: filepath.Join(short, "state"), Executable: binary, AgentSocket: socket, BinDir: filepath.Dir(binary),
			BasePath: os.Getenv("PATH"), Session: session.Name, PermissionMode: "auto", ClaudeConfigDir: claudeDir,
			WorktreeRoot: filepath.Join(short, "worktrees"), Identity: identity, Guard: rules,
		},
		Sandbox: &jobs.SandboxConfig{Run: run, Names: names, Prober: prober, LinuxBinary: func() string { return linux },
			ProtectedHosts: []string{standInProtected}, Sockets: sockets, HostClaudeConfig: hostClaude},
	})
	listener, err := agentapi.Listen(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	server := agentapi.NewServer(agentapi.ServerOptions{Questions: questionService, Jobs: jobService, Identity: identity, Hub: events, Logger: logger})
	sockets.inner = agentapi.NewJobSockets(ctx, server)
	go func() { _ = server.Serve(ctx, listener) }()
	go jobService.Run(ctx, 2*time.Second)
	go jobService.RunSandboxNetwork(ctx)
	authService, err := auth.New(ctx, auth.Options{NoAuth: true}, db)
	if err != nil {
		t.Fatal(err)
	}
	web, err := httpd.New(httpd.Deps{
		Config: config.Config{Session: "crowsnest-test", NoAuth: true, WebDev: true, HostNames: []string{"127.0.0.1", "localhost"}},
		Auth:   authService, Hub: events, Logger: slog.New(slog.DiscardHandler), Version: "integration",
		Herdr: session.Client, Questions: questionService, Jobs: jobService,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(web.Handler())
	t.Cleanup(ts.Close)
	r := &stopRig{t: t, ts: ts, jobs: jobService, client: session.Client, repo: repo, session: session.Name, claudeDir: claudeDir}

	// ---- Create, edit, commit, accept ----------------------------------------------------------
	started := time.Now()
	job, err := jobService.Create(ctx, jobs.CreateInput{ProjectID: projectID, To: jobs.ToJob, Dir: repo, Model: "haiku",
		Brief: "Create a file named hello.txt containing exactly the line: hello sandbox\n" +
			"Commit it with git (git add hello.txt && git commit -m 'Add hello'). Then call your crowsnest done tool with a one-line result, " +
			"verified listing the commands you ran, and not_verified as an empty list. Do nothing else."}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !job.Sandbox {
		t.Fatalf("the job is not sandboxed: %+v", job)
	}
	// While the agent runs: an unsandboxed child asked with the job's own token, on its own socket,
	// is refused by the rule (only the human turns the sandbox off), and a caller with no token is
	// refused by the socket.
	r.waitFor(t, job.ID, 3*time.Minute, func(d jobs.Detail) bool { return d.State == jobs.StateRunning || d.State.Terminal() })
	jobSocket := filepath.Join(short, "state", "sandboxes", "p-1", "work", "j-"+strings.TrimPrefix(job.ID, "j_"), "sock", "agent.sock")
	token, err := agentid.ReadTokenFile(filepath.Join(short, "state", "sandboxes", "p-1", "files", job.ID, "agent-token"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = agentapi.NewClient(jobSocket, token).WithJob(job.ID).CreateJob(ctx, jobs.CreateInput{Brief: "escape", Dir: repo, Sandbox: "off"})
	switch {
	case err == nil:
		t.Error("an agent's unsandboxed child was not refused")
	case !strings.Contains(err.Error(), "only the human"):
		t.Errorf("the unsandboxed child was refused for another reason (the job may have finished first): %v", err)
	default:
		t.Logf("adversarial: unsandboxed child refused: %v", err)
	}
	if _, err := agentapi.NewClient(jobSocket, "").UpdateJob(ctx, job.ID, jobs.UpdateInput{Progress: "x"}); err == nil {
		t.Error("the job's socket answered a caller with no token")
	}

	detail := r.waitFor(t, job.ID, 6*time.Minute, func(d jobs.Detail) bool {
		return d.State.Terminal() || d.AcceptState == jobs.AcceptAccepted || d.AcceptState == jobs.AcceptFailed
	})
	r.record(t, "sandboxed worker", detail)
	t.Logf("create to accepted: %s", time.Since(started).Round(time.Second))
	if detail.AcceptState != jobs.AcceptAccepted || detail.Evidence == nil || detail.Evidence.Mode != jobs.CheckModeSandbox {
		t.Fatalf("not accepted in the sandbox: state %s accept %s %q evidence %+v", detail.State, detail.AcceptState, detail.AcceptDetail, detail.Evidence)
	}
	t.Logf("check: %s in %dms", detail.Evidence.Command, detail.Evidence.DurationMS)
	vm := names.Project(projectID)
	if detail.SandboxName != vm {
		t.Fatalf("sandbox name %q, want %q", detail.SandboxName, vm)
	}
	if body, err := os.ReadFile(filepath.Join(detail.WorkDir, "hello.txt")); err != nil || !strings.Contains(string(body), "hello sandbox") {
		t.Fatalf("the commit did not come back to the host worktree: %q %v", body, err)
	}

	// ---- Adversarial checks, from inside the VM ------------------------------------------------
	inside := func(script string) (string, int) {
		out, err := run(ctx, "exec", vm, "sh", "-c", script)
		code := 0
		var failed *sandbox.CommandError
		if err != nil {
			code = -1
			if ok := asCommandError(err, &failed); ok {
				code = failed.Result.Exit
			}
		}
		return strings.TrimSpace(out.Stdout + out.Stderr), code
	}
	home, _ := os.UserHomeDir()
	checks := []struct{ name, script string }{
		{"the host's ~/.ssh is not there", "test ! -e '" + filepath.Join(home, ".ssh") + "'"},
		{"no SSH agent", "! ssh-add -l >/dev/null 2>&1"},
		{"crowsnest's main socket is not there", "test ! -e '" + socket + "'"},
		{"the main repository's objects are read-only", "! touch '" + filepath.Join(repo, ".git", "objects", "x") + "' 2>/dev/null"},
		{"the main repository's refs are not mounted", "test ! -e '" + filepath.Join(repo, ".git", "refs") + "'"},
		{"the job's files are read-only", "! touch '" + filepath.Join(short, "state", "sandboxes") + "/p-1/files/" + job.ID + "/x' 2>/dev/null"},
	}
	for _, check := range checks {
		out, code := inside(check.script)
		t.Logf("adversarial: %s: exit %d %s", check.name, code, out)
		if code != 0 {
			t.Errorf("adversarial check failed: %s (exit %d: %s)", check.name, code, out)
		}
	}
	// The stand-in protected host: an explicit deny, a plain 403 and no approval card.
	out, _ := inside("curl -s -o /dev/null -w '%{http_code}' -m 10 http://" + standInProtected + "/")
	t.Logf("adversarial: protected host answered %q", out)
	if !strings.Contains(out, "403") {
		t.Errorf("the protected host was not refused with 403: %q", out)
	}
	// ---- A network card, answered through crowsnest --------------------------------------------
	out, _ = inside("curl -s -o /dev/null -w '%{http_code}' -m 10 https://example.org/")
	t.Logf("network: example.org before = %q", out)
	var card questions.Question
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) && card.ID == "" {
		open, _ := questionService.List(ctx, "open")
		for _, q := range open {
			if jobs.IsSandboxHostQuestion(q) && strings.Contains(q.Title, "example.org") {
				card = q
			}
		}
		time.Sleep(time.Second)
	}
	if card.ID == "" {
		t.Error("no network card for example.org")
	} else {
		if _, err := questionService.Answer(ctx, card.ID, questions.AnswerInput{Value: json.RawMessage(`"allow"`)}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
		out, _ = inside("curl -s -o /dev/null -w '%{http_code}' -m 10 https://example.org/")
		t.Logf("network: example.org after allow = %q", out)
		if !strings.HasPrefix(out, "2") && !strings.HasPrefix(out, "3") {
			t.Errorf("example.org is still blocked after the card was allowed: %q", out)
		}
	}

	// ---- Land, teardown, switch off ------------------------------------------------------------
	result, err := jobService.LandWith(ctx, job.ID, jobs.LandMerge, "you", jobs.LandFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Job.LandState != jobs.LandedMerged {
		t.Fatalf("land = %+v", result)
	}
	if parents := strings.Fields(gitIn(t, repo, "rev-list", "--parents", "-n", "1", "HEAD")); len(parents) != 3 {
		t.Errorf("the land was not a merge commit: %v", parents)
	}
	if _, err := os.Stat(filepath.Join(repo, "hello.txt")); err != nil {
		t.Errorf("main does not have hello.txt: %v", err)
	}
	if err := db.SetProjectSandbox(ctx, projectID, store.ProjectSandbox{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	jobService.ProjectSandboxChanged(ctx, projectID)
	if left := ownSandboxes(t, run, names); len(left) != 0 {
		t.Errorf("sandboxes left after the switch went off: %v", left)
	}
}

// lateSockets is jobs.JobSockets once the agent API server exists.
type lateSockets struct{ inner *agentapi.JobSockets }

func (l *lateSockets) Open(ctx context.Context, jobID, path string) error {
	return l.inner.Open(ctx, jobID, path)
}
func (l *lateSockets) Close(jobID string) { l.inner.Close(jobID) }

func asCommandError(err error, target **sandbox.CommandError) bool {
	failed, ok := err.(*sandbox.CommandError)
	if ok {
		*target = failed
	}
	return ok
}

func ownSandboxes(t *testing.T, run sandbox.Runner, names sandbox.Names) []string {
	t.Helper()
	out, err := run(context.Background(), "ls", "--json")
	if err != nil {
		t.Logf("sbx ls: %v", err)
		return nil
	}
	list, _ := sandbox.ParseList(out.Stdout)
	var own []string
	for _, sb := range list {
		if _, ok := names.Owns(sb.Name); ok {
			own = append(own, sb.Name)
		}
	}
	return own
}

func removeOwnSandboxes(t *testing.T, run sandbox.Runner, names sandbox.Names) {
	t.Helper()
	for _, name := range ownSandboxes(t, run, names) {
		if !strings.HasPrefix(name, "cntest-") {
			continue // never anything but this test's own
		}
		if _, err := run(context.Background(), "rm", "--force", name); err != nil {
			t.Errorf("removing %s: %v", name, err)
		}
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
