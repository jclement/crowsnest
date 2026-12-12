package sandbox

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestEnvStripsAgentAndDockerVariables(t *testing.T) {
	got := Env([]string{"PATH=/bin", "SSH_AUTH_SOCK=/tmp/agent", "DOCKER_HOST=unix:///colima", "DOCKER_CONTEXT=colima",
		"CROWSNEST_TOKEN=cnt_x", "CROWSNEST_SOCKET=/s", "HOME=/Users/x"})
	want := []string{"PATH=/bin", "HOME=/Users/x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Env = %v, want %v", got, want)
	}
}

func TestNames(t *testing.T) {
	n := Names{Prefix: DefaultPrefix("crowsnest")}
	if got := n.Project(3); got != "cn-crowsnest-p-3" || !ValidName(got) {
		t.Fatalf("Project = %q", got)
	}
	if id, ok := n.Owns("cn-crowsnest-p-3"); !ok || id != 3 {
		t.Fatalf("Owns = %d %v", id, ok)
	}
	for _, name := range []string{"claude-t", "cntest-p-1", "cn-crowsnest-p-x", "cn-crowsnest-p-1-evil", "cn-other-p-1", "cn-crowsnest-", "cn-crowsnest-p-0", "cn-crowsnest-j-1"} {
		if _, ok := n.Owns(name); ok {
			t.Errorf("Owns(%q) = true; crowsnest must never claim a name it did not make", name)
		}
	}
	if _, ok := (Names{}).Owns("p-1"); ok {
		t.Fatal("an empty prefix owns nothing")
	}
	if DefaultPrefix("") != "cn-" || CleanPrefix("CNTest_e2e") != "cntest-e2e-" || CleanPrefix("!!!") != "" {
		t.Fatal("prefix cleaning")
	}
}

func TestCreateArgs(t *testing.T) {
	spec := CreateSpec{Name: "cntest-j-1", Agent: "claude", Workspace: "/state/sb/clone", CPUs: 4, Memory: "8g",
		Deny: []string{"nyc1", "server-nyc1.barreleye.app"},
		Mounts: []Mount{{Host: "/repo/.git/objects", ReadOnly: true}, {Host: "/state/sb/sock"},
			{Host: "/state/sb/transcripts", Guest: "/home/agent/.claude/projects"}}}
	got, err := CreateArgs(spec)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"create", "--no-input", "--no-progress", "--name", "cntest-j-1", "--cpus", "4", "--memory", "8g",
		"--deny-network", "nyc1", "--deny-network", "server-nyc1.barreleye.app",
		"claude", "/state/sb/clone", "/repo/.git/objects:ro", "/state/sb/sock", "/state/sb/transcripts:/home/agent/.claude/projects"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CreateArgs =\n%q\nwant\n%q", got, want)
	}
	bad := []CreateSpec{
		{Name: "bad_name", Agent: "claude", Workspace: "/w", CPUs: 1, Memory: "1g"},
		{Name: "ok-1", Agent: "codex", Workspace: "/w", CPUs: 1, Memory: "1g"},
		{Name: "ok-1", Agent: "claude", Workspace: "rel", CPUs: 1, Memory: "1g"},
		{Name: "ok-1", Agent: "claude", Workspace: "/w", CPUs: 0, Memory: "1g"},
		{Name: "ok-1", Agent: "claude", Workspace: "/w", CPUs: 1, Memory: "lots"},
		{Name: "ok-1", Agent: "claude", Workspace: "/w", CPUs: 1, Memory: "1g", Mounts: []Mount{{Host: "relative"}}},
		{Name: "ok-1", Agent: "claude", Workspace: "/w", CPUs: 1, Memory: "1g", Mounts: []Mount{{Host: "/a:b"}}},
		{Name: "ok-1", Agent: "claude", Workspace: "/w", CPUs: 1, Memory: "1g", Mounts: []Mount{{Host: "/a", Guest: "/b", ReadOnly: true}}},
	}
	for _, spec := range bad {
		if _, err := CreateArgs(spec); err == nil {
			t.Errorf("CreateArgs(%+v) accepted a spec it should refuse", spec)
		}
	}
}

func TestOtherArgs(t *testing.T) {
	if got := ExecArgs("sb", "/w", true, "claude", "--x"); !reflect.DeepEqual(got, []string{"exec", "-it", "-w", "/w", "sb", "claude", "--x"}) {
		t.Fatalf("ExecArgs = %q", got)
	}
	if got := AllowArgs("sb", "registry.npmjs.org"); !reflect.DeepEqual(got, []string{"policy", "allow", "network", "registry.npmjs.org", "--sandbox", "sb"}) {
		t.Fatalf("AllowArgs = %q (it must always be sandbox-scoped)", got)
	}
	if got := RemoveArgs("sb"); !reflect.DeepEqual(got, []string{"rm", "--force", "sb"}) {
		t.Fatalf("RemoveArgs = %q", got)
	}
}

func TestParseApprovals(t *testing.T) {
	out := `[{"created_at":"x","detail":"Protocol: TCP\nno matching allow rule (default deny)","id":"network:S8vA","options":[{"id":"allow","label":"Allow"},{"id":"dismiss","label":"Dismiss"}],"sandbox_name":"cntest-j-1","title":"registry.example.com:443"},
	{"id":"network:boot","options":[{"id":"allow"}],"sandbox_name":"cntest-j-1","title":"_http._tcp.gateway.docker.internal:443"}]`
	list, err := ParseApprovals(out)
	if err != nil || len(list) != 2 {
		t.Fatalf("ParseApprovals = %v, %v", list, err)
	}
	host, port := list[0].HostPort()
	if host != "registry.example.com" || port != "443" || !list[0].Offers("allow") || list[0].Offers("deny") || list[0].BootNoise() {
		t.Fatalf("approval 0 = %+v (%s %s)", list[0], host, port)
	}
	if !list[1].BootNoise() {
		t.Fatal("the boot SRV lookup must be recognised as noise")
	}
	if wrapped, err := ParseApprovals(`{"approvals":[]}`); err != nil || len(wrapped) != 0 {
		t.Fatalf("wrapped = %v %v", wrapped, err)
	}
	if _, err := ParseApprovals(`{"what":1}`); err == nil {
		t.Fatal("an unknown shape must be an error, not an empty list")
	}
}

func TestParseList(t *testing.T) {
	list, err := ParseList(`[{"name":"cntest-j-1","status":"running"}]`)
	if err != nil || len(list) != 1 || list[0].Name != "cntest-j-1" {
		t.Fatalf("ParseList = %v %v", list, err)
	}
	if _, err := ParseList(`[{"status":"running"}]`); err == nil {
		t.Fatal("an entry without a name must be refused")
	}
}

type fakeSbx map[string]Result

func (f fakeSbx) run(_ context.Context, args ...string) (Result, error) {
	r, ok := f[strings.Join(args, " ")]
	if !ok {
		return Result{Exit: 1}, &CommandError{Args: args, Result: Result{Exit: 1, Stderr: "unexpected"}, Err: errors.New("exit 1")}
	}
	if r.Exit != 0 {
		return r, &CommandError{Args: args, Result: r, Err: errors.New("exit")}
	}
	return r, nil
}

func TestProbe(t *testing.T) {
	found := func(string) (string, error) { return "/opt/homebrew/bin/sbx", nil }
	ok := fakeSbx{
		"version":              {Stdout: "sbx version v0.56.0 2b95 (build 1)"},
		"daemon status --json": {Stdout: `{"status":"running"}`},
		"diagnose --json":      {Stdout: `{"checks":[{"id":"authentication","status":"pass"},{"id":"global-network-policy","status":"pass"}]}`},
	}
	binary := func() string { return "/x/crowsnest-linux-arm64" }
	for _, arch := range []string{"amd64", "arm64"} {
		linux := &Prober{Run: ok.run, LookPath: found, LinuxBinary: binary, GOOS: "linux", GOARCH: arch}
		if status := linux.Probe(context.Background()); !status.Ready() {
			t.Fatal(arch, status)
		}
	}
	p := &Prober{Run: ok.run, LookPath: found, LinuxBinary: binary, GOOS: "darwin", GOARCH: "arm64"}
	if s := p.Probe(context.Background()); s.State != StateReady || s.Version != "0.56.0" {
		t.Fatalf("ready probe = %+v", s)
	}
	cases := map[State]*Prober{
		StateUnsupported: {Run: ok.run, LookPath: found, GOOS: "darwin", GOARCH: "amd64"},
		StateMissing:     {Run: ok.run, LookPath: func(string) (string, error) { return "", errors.New("no") }, GOOS: "darwin", GOARCH: "arm64"},
		StateDaemonDown: {Run: fakeSbx{"version": ok["version"], "daemon status --json": {Stdout: `{"status":"stopped"}`}}.run,
			LookPath: found, GOOS: "darwin", GOARCH: "arm64"},
		StateSignedOut: {Run: fakeSbx{"version": ok["version"], "daemon status --json": ok["daemon status --json"],
			"diagnose --json": {Stdout: `{"checks":[{"id":"authentication","status":"fail"}]}`}}.run, LookPath: found, GOOS: "darwin", GOARCH: "arm64"},
		StateNoBinary: {Run: ok.run, LookPath: found, LinuxBinary: func() string { return "" }, GOOS: "darwin", GOARCH: "arm64"},
	}
	for want, prober := range cases {
		if got := prober.Probe(context.Background()); got.State != want {
			t.Errorf("probe = %+v, want %s", got, want)
		}
	}
	old := fakeSbx{"version": {Stdout: "sbx version v0.55.0"}}
	if s := (&Prober{Run: old.run, LookPath: found, GOOS: "darwin", GOARCH: "arm64"}).Probe(context.Background()); s.State != StateUnsupported {
		t.Fatalf("an untested version must be unsupported: %+v", s)
	}
}

// The probe must never start the daemon or a VM: only version, daemon status and diagnose.
func TestProbeNeverStartsAnything(t *testing.T) {
	var calls []string
	run := func(_ context.Context, args ...string) (Result, error) {
		calls = append(calls, strings.Join(args, " "))
		return Result{Stdout: map[string]string{"version": "v0.56.0", "daemon": `{"status":"running"}`, "diagnose": `{"checks":[{"id":"x","status":"pass"}]}`}[args[0]]}, nil
	}
	p := &Prober{Run: run, LookPath: func(string) (string, error) { return "sbx", nil }, GOOS: "darwin", GOARCH: "arm64"}
	p.Probe(context.Background())
	p.Probe(context.Background())
	for _, call := range calls {
		if call != "version" && call != "daemon status --json" && call != "diagnose --json" {
			t.Errorf("probe ran `sbx %s`", call)
		}
	}
	if n := strings.Count(strings.Join(calls, "|"), "diagnose"); n != 1 {
		t.Errorf("diagnose ran %d times in two probes; it is cached for a day", n)
	}
}

func TestRecheckAfterLogin(t *testing.T) {
	authenticated := false
	p := &Prober{GOOS: "linux", GOARCH: "amd64", LookPath: func(string) (string, error) { return "sbx", nil }, Run: func(_ context.Context, args ...string) (Result, error) {
		auth := "fail"
		if authenticated {
			auth = "pass"
		}
		return Result{Stdout: map[string]string{"version": "0.56.0", "daemon": `{"status":"running"}`, "diagnose": `{"checks":[{"id":"authentication","status":"` + auth + `"}]}`}[args[0]]}, nil
	}}
	if p.Probe(t.Context()).State != StateSignedOut {
		t.Fatal("expected login prompt")
	}
	authenticated = true
	if !p.Probe(Refresh(t.Context())).Ready() {
		t.Fatal("manual recheck did not refresh diagnosis")
	}
}
