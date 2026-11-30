// The service's files against golden copies, what is captured from a shell, the stable binary
// path, and the exact launchctl and systemctl calls. Every call goes to a fake runner and every
// file into a temporary home: nothing here reaches a real service manager.

package service

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// awkwardSpec has every character the two formats must escape.
func awkwardSpec() Spec {
	return Spec{
		Session: "work", Binary: "/opt/homebrew/bin/crowsnest",
		Args:    []string{"serve", "--bind=tailnet", "--bind=localhost", "--session=work", `--name=a "b" & <c> 100% $HOME \x`},
		Env:     []Var{{"LANG", "en_CA.UTF-8"}, {"PATH", "/opt/homebrew/bin:/usr/bin:/home/u/100% \"mine\" & $x\\y"}},
		LogFile: "/home/u/.local/state/crowsnest/work/service.log",
	}
}

func TestFilesMatchGoldenCopies(t *testing.T) {
	for goos, golden := range map[string]string{"darwin": "launchd.plist", "linux": "systemd.service"} {
		t.Run(goos, func(t *testing.T) {
			got := Manager{GOOS: goos, Home: "/home/u", Session: "work"}.Render(awkwardSpec())
			path := filepath.Join("testdata", golden)
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("%s differs (go test ./internal/service -update rewrites it):\n%s", golden, got)
			}
		})
	}
}

// What status shows is read back from the file, so it must be what was written.
func TestInstalledReadsBackWhatWasRendered(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			want := awkwardSpec()
			m := Manager{GOOS: goos, Home: "/home/u", Session: "work"}
			m.ReadFile = func(string) ([]byte, error) { return []byte(m.Render(want)), nil }
			got, err := m.Installed()
			if err != nil {
				t.Fatal(err)
			}
			want.Env = supervisedEnv(want.Env, m.Kind())
			if goos == "linux" {
				want.LogFile = "" // the journal
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("read back\n%+v\nwant\n%+v", got, want)
			}
		})
	}
}

func TestInstalledRefusesAHandEditedUnit(t *testing.T) {
	m := Manager{GOOS: "linux", ReadFile: func(string) ([]byte, error) { return []byte("ExecStart=/bin/crowsnest serve\n"), nil }}
	if _, err := m.Installed(); err == nil || !strings.Contains(err.Error(), "by hand") {
		t.Errorf("err = %v", err)
	}
}

func TestNamesAndFiles(t *testing.T) {
	cases := []struct{ goos, session, name, file string }{
		{"darwin", "crowsnest", "app.crowsnest.serve", "/h/Library/LaunchAgents/app.crowsnest.serve.plist"},
		{"darwin", "work", "app.crowsnest.serve.work", "/h/Library/LaunchAgents/app.crowsnest.serve.work.plist"},
		{"linux", "crowsnest", "crowsnest.service", "/h/.config/systemd/user/crowsnest.service"},
		{"linux", "work", "crowsnest-work.service", "/h/.config/systemd/user/crowsnest-work.service"},
	}
	for _, c := range cases {
		m := Manager{GOOS: c.goos, Home: "/h", Session: c.session}
		if m.Name() != c.name || m.File() != c.file {
			t.Errorf("%s/%s: %s at %s", c.goos, c.session, m.Name(), m.File())
		}
	}
}

func TestSupervisor(t *testing.T) {
	for value, want := range map[string]string{"launchd": Launchd, "systemd": Systemd, "": "", "1": ""} {
		if got := Supervisor(func(string) (string, bool) { return value, true }); got != want {
			t.Errorf("%q: %q, want %q", value, got, want)
		}
	}
}

// ---- Environment ---------------------------------------------------------------

func TestCapture(t *testing.T) {
	got := Capture(CaptureOptions{
		GOOS: "darwin", Home: "/home/u", Extra: []string{"DOCKER_HOST", "MY_TOKEN"},
		OptionEnv: []string{"CROWSNEST_BIND", "CROWSNEST_TLS_KEY", "CROWSNEST_JOB_BUDGET_TOKENS", "CROWSNEST_NO_AUTH", "SUPPRESS_AUTH"},
		Withheld:  []string{"CROWSNEST_NO_AUTH", "SUPPRESS_AUTH"},
		Environ: []string{
			"PATH=/opt/homebrew/bin:./bin::/usr/bin:/opt/homebrew/bin", "LANG=en_CA.UTF-8", "EDITOR=vi", "KEYBOARD=us", "LC_ALL=",
			"CROWSNEST_BIND=tailnet", "CROWSNEST_JOB_BUDGET_TOKENS=5000", "CROWSNEST_TLS_KEY=/k.pem",
			"SUPPRESS_AUTH=true", "CROWSNEST_NO_AUTH=true", "CROWSNEST_SUPERVISED=systemd",
			"GITHUB_TOKEN=t0psecret", "ANTHROPIC_API_KEY=t0psecret", "MY_TOKEN=t0psecret", "DOCKER_HOST=unix:///d.sock",
			"HTTPS_PROXY=http://me:t0psecret@proxy:8080", "HTTP_PROXY=http://proxy:8080", "TZ=a\nb",
			"SSH_AUTH_SOCK=/tmp/ssh-abc/agent.1", "XDG_RUNTIME_DIR=/run/mine",
		},
	})
	want := []Var{
		{"CROWSNEST_BIND", "tailnet"}, {"CROWSNEST_JOB_BUDGET_TOKENS", "5000"}, {"DOCKER_HOST", "unix:///d.sock"},
		{"HTTP_PROXY", "http://proxy:8080"}, {"LANG", "en_CA.UTF-8"}, {"PATH", "/opt/homebrew/bin:/usr/bin"}, {"XDG_RUNTIME_DIR", "/run/mine"},
	}
	if !slices.Equal(got.Env, want) {
		t.Errorf("env = %v\nwant  %v", got.Env, want)
	}
	var left []string
	for _, item := range got.LeftOut {
		left = append(left, item.Name)
		if strings.Contains(item.Reason, "t0psecret") {
			t.Errorf("%s: the reason has the value in it", item.Name)
		}
	}
	wantLeft := []string{"ANTHROPIC_API_KEY", "CROWSNEST_NO_AUTH", "CROWSNEST_TLS_KEY", "GITHUB_TOKEN", "HTTPS_PROXY", "MY_TOKEN", "SSH_AUTH_SOCK", "SUPPRESS_AUTH", "TZ"}
	if !slices.Equal(left, wantLeft) {
		t.Errorf("left out %v\nwant     %v", left, wantLeft)
	}
	for _, goos := range []string{"darwin", "linux"} {
		file := Manager{GOOS: goos, Home: "/home/u"}.Render(Spec{Binary: "/b", Args: []string{"serve"}, Env: got.Env})
		if strings.Contains(file, "t0psecret") {
			t.Errorf("%s: a secret is in the file", goos)
		}
	}
}

func TestCaptureKeepsAnSSHAgentSocketUnderHome(t *testing.T) {
	got := Capture(CaptureOptions{Home: "/home/u", Environ: []string{"SSH_AUTH_SOCK=/home/u/.gnupg/S.gpg-agent.ssh"}})
	if len(got.Env) != 1 || len(got.LeftOut) != 0 {
		t.Errorf("captured %+v", got)
	}
}

func TestLooksSecret(t *testing.T) {
	for _, name := range []string{"API_KEY", "github_token", "GH_PAT", "DB_PASSWORD", "AWS_SECRET_ACCESS_KEY", "OPENAI_APIKEY", "SMTP_PASS", "GOOGLE_APPLICATION_CREDENTIALS", "NPMTOKEN"} {
		if !LooksSecret(name) {
			t.Errorf("%s does not look secret", name)
		}
	}
	for _, name := range []string{"PATH", "KEYBOARD", "COMPASS", "LANG", "CROWSNEST_JOB_BUDGET_TOKENS", "SSH_AUTH_SOCK"} {
		if LooksSecret(name) {
			t.Errorf("%s looks secret", name)
		}
	}
}

func TestFindToolsTakesTheFirstOnThePath(t *testing.T) {
	programs := []string{"/b/git", "/a/herdr", "/b/herdr"}
	tools := FindTools([]Var{{"PATH", "/a:/b"}}, func(path string) bool { return slices.Contains(programs, path) })
	found := map[string]string{}
	for _, tool := range tools {
		found[tool.Name] = tool.Path
	}
	if found["herdr"] != "/a/herdr" || found["git"] != "/b/git" || found["claude"] != "" {
		t.Errorf("found %v", found)
	}
}

// ---- Binary path ---------------------------------------------------------------

func TestStableBinary(t *testing.T) {
	const cask = "/opt/homebrew/Caskroom/crowsnest/0.2.0/crowsnest"
	cases := []struct {
		name, executable, onPath string
		links                    map[string]string // path -> the file it leads to
		want, wantErr            string
	}{
		{name: "cask, resolved", executable: cask, links: map[string]string{cask: cask, "/opt/homebrew/bin/crowsnest": cask}, want: "/opt/homebrew/bin/crowsnest"},
		{name: "cask, through the link", executable: "/opt/homebrew/bin/crowsnest", links: map[string]string{"/opt/homebrew/bin/crowsnest": cask}, want: "/opt/homebrew/bin/crowsnest"},
		{name: "cask, linked elsewhere on PATH", executable: cask, onPath: "/h/bin/crowsnest", links: map[string]string{cask: cask, "/h/bin/crowsnest": cask}, want: "/h/bin/crowsnest"},
		{name: "cask with no link", executable: cask, links: map[string]string{cask: cask}, wantErr: "brew link"},
		{name: "the link leads to another version", executable: cask, links: map[string]string{cask: cask, "/opt/homebrew/bin/crowsnest": "/other"}, wantErr: "brew link"},
		{name: "plain binary", executable: "/h/.local/bin/crowsnest", links: map[string]string{"/h/.local/bin/crowsnest": "/h/.local/bin/crowsnest"}, want: "/h/.local/bin/crowsnest"},
		{name: "another crowsnest first on PATH", executable: "/h/a", onPath: "/h/b", links: map[string]string{"/h/a": "/h/a", "/h/b": "/h/b"}, want: "/h/a"},
		{name: "relative on PATH", executable: "/h/a", onPath: "bin/crowsnest", links: map[string]string{"/h/a": "/h/a", "bin/crowsnest": "/h/a"}, want: "/h/a"},
		{name: "go run", executable: "/tmp/go-build1/exe/crowsnest", links: map[string]string{"/tmp/go-build1/exe/crowsnest": "/tmp/go-build1/exe/crowsnest"}, wantErr: "temporary"},
		{name: "replaced while running", executable: "/h/a (deleted)", wantErr: "replaced by an upgrade"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := StableBinary(BinaryLookup{
				Executable: c.executable,
				LookPath: func(string) (string, error) {
					if c.onPath == "" {
						return "", errors.New("not found")
					}
					return c.onPath, nil
				},
				EvalSymlinks: func(path string) (string, error) {
					if target, ok := c.links[path]; ok {
						return target, nil
					}
					return "", os.ErrNotExist
				},
			})
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("got %q, err %v; want an error with %q", got, err, c.wantErr)
				}
				return
			}
			if err != nil || got != c.want {
				t.Errorf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

// ---- Service managers ----------------------------------------------------------

// fakeLaunchd is launchctl as far as Manager uses it.
type fakeLaunchd struct {
	loaded, disabled bool
	// lingers is how many more times a booted-out agent is still listed.
	lingers int
	leaving bool
	calls   []string // without the read-only ones
}

func (f *fakeLaunchd) run(_ context.Context, name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	switch args[0] {
	case "print":
		if f.leaving {
			if f.lingers--; f.lingers < 0 {
				f.loaded, f.leaving = false, false
			}
		}
		if !f.loaded {
			return "Could not find service", errors.New("exit status 113")
		}
		return "gui/501/app.crowsnest.serve = {\n\tstate = running\n\tpid = 42\n\tlast exit code = (never exited)\n\tendpoints = {\n\t\tpid = 7\n\t}\n}\n", nil
	case "print-disabled":
		if f.disabled {
			return "disabled services = {\n\t\"app.crowsnest.serve\" => disabled\n}\n", nil
		}
		return "disabled services = {\n\t\"app.crowsnest.serve.work\" => disabled\n\t\"app.crowsnest.serve\" => enabled\n}\n", nil
	}
	f.calls = append(f.calls, line)
	switch args[0] {
	case "bootout":
		f.leaving = true
	case "bootstrap":
		if f.loaded {
			return "Bootstrap failed: 5: Input/output error", errors.New("exit status 5")
		}
		f.loaded = true
	}
	return "", nil
}

func launchdManager(t *testing.T, fake *fakeLaunchd) Manager {
	t.Helper()
	return Manager{GOOS: "darwin", Home: t.TempDir(), UID: 501, Session: "crowsnest", Run: fake.run, Sleep: func(time.Duration) {}}
}

func expectCalls(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("calls:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

const launchdTarget = "gui/501/app.crowsnest.serve"

func TestLaunchdInstallStatusAndUninstall(t *testing.T) {
	ctx, fake := context.Background(), &fakeLaunchd{}
	m := launchdManager(t, fake)
	if status := m.Status(ctx); status.Installed || status.Loaded || status.Running || status.AtLogin {
		t.Errorf("before: %+v", status)
	}
	if err := m.Install(ctx, awkwardSpec()); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, fake.calls, "launchctl enable "+launchdTarget, "launchctl bootstrap gui/501 "+m.File())
	if info, err := os.Stat(m.File()); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the plist: %v, %v", info, err)
	}
	status := m.Status(ctx)
	if !status.Installed || !status.Running || status.PID != 42 || !status.AtLogin || status.LastExit != "" {
		t.Errorf("after: %+v", status)
	}
	fake.disabled = true
	if m.Status(ctx).AtLogin {
		t.Error("a disabled agent starts at login")
	}
	fake.calls = nil
	if err := m.Uninstall(ctx); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, fake.calls, "launchctl bootout "+launchdTarget)
	if _, err := os.Stat(m.File()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the plist is still there: %v", err)
	}
}

// A bootstrap before launchd has let go of the old agent fails, so a refresh waits for it.
func TestLaunchdRefreshWaitsForTheOldAgent(t *testing.T) {
	fake := &fakeLaunchd{loaded: true, lingers: 3}
	m := launchdManager(t, fake)
	if err := m.Install(context.Background(), awkwardSpec()); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, fake.calls, "launchctl bootout "+launchdTarget, "launchctl enable "+launchdTarget, "launchctl bootstrap gui/501 "+m.File())
}

func TestLaunchdUninstallKeepsTheFileWhenTheAgentWillNotStop(t *testing.T) {
	ctx, fake := context.Background(), &fakeLaunchd{}
	m := launchdManager(t, fake)
	if err := m.Install(ctx, awkwardSpec()); err != nil {
		t.Fatal(err)
	}
	fake.lingers = 1_000_000
	if err := m.Uninstall(ctx); err == nil || !strings.Contains(err.Error(), "still stopping") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(m.File()); err != nil {
		t.Errorf("the plist is gone while the agent still runs: %v", err)
	}
}

func TestLaunchdStartStopRestart(t *testing.T) {
	ctx, fake := context.Background(), &fakeLaunchd{loaded: true}
	m := launchdManager(t, fake)
	for _, act := range []func(context.Context) error{m.Restart, m.Stop, m.Start} {
		if err := act(ctx); err != nil {
			t.Fatal(err)
		}
	}
	expectCalls(t, fake.calls, "launchctl kill SIGTERM "+launchdTarget, "launchctl bootout "+launchdTarget,
		"launchctl enable "+launchdTarget, "launchctl bootstrap gui/501 "+m.File())
}

func TestSystemd(t *testing.T) {
	ctx := context.Background()
	var calls []string
	show := "LoadState=not-found\nActiveState=inactive\nMainPID=0\nUnitFileState=\nExecMainStatus=0\n"
	linger := "Linger=no\n"
	m := Manager{GOOS: "linux", Home: t.TempDir(), User: "jeff", Session: "crowsnest"}
	m.Run = func(_ context.Context, name string, args ...string) (string, error) {
		switch {
		case name == "loginctl":
			return linger, nil
		case slices.Contains(args, "show"):
			return show, nil
		}
		calls = append(calls, strings.Join(append([]string{name}, args...), " "))
		return "", nil
	}
	if err := m.Install(ctx, awkwardSpec()); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, calls, "systemctl --user daemon-reload", "systemctl --user enable --now crowsnest.service")

	show = "LoadState=loaded\nActiveState=active\nMainPID=42\nUnitFileState=enabled\nExecMainStatus=0\n"
	status := m.Status(ctx)
	if !status.Installed || !status.Running || status.PID != 42 || !status.AtLogin || status.Lingering == nil || *status.Lingering {
		t.Errorf("status: %+v", status)
	}
	linger = "Linger=yes\n"
	if status := m.Status(ctx); status.Lingering == nil || !*status.Lingering {
		t.Errorf("lingering on: %+v", status)
	}

	calls = nil // a refresh of a running service restarts it: enable --now would not
	if err := m.Install(ctx, awkwardSpec()); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, calls, "systemctl --user daemon-reload", "systemctl --user enable --now crowsnest.service", "systemctl --user restart crowsnest.service")

	calls = nil
	for _, act := range []func(context.Context) error{m.Stop, m.Start, m.Restart, m.Uninstall} {
		if err := act(ctx); err != nil {
			t.Fatal(err)
		}
	}
	expectCalls(t, calls, "systemctl --user stop crowsnest.service", "systemctl --user start crowsnest.service",
		"systemctl --user restart crowsnest.service", "systemctl --user disable --now crowsnest.service", "systemctl --user daemon-reload")
	if _, err := os.Stat(m.File()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the unit is still there: %v", err)
	}
}

func TestSystemdThatDoesNotAnswer(t *testing.T) {
	m := Manager{GOOS: "linux", Home: t.TempDir(), User: "jeff", Session: "crowsnest"}
	m.Run = func(context.Context, string, ...string) (string, error) {
		return "Failed to connect to bus", errors.New("exit status 1")
	}
	if status := m.Status(context.Background()); !strings.Contains(status.Problem, "Failed to connect to bus") {
		t.Errorf("status: %+v", status)
	}
	if err := m.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "Failed to connect to bus") {
		t.Errorf("start: %v", err)
	}
}

func TestLogCommand(t *testing.T) {
	darwin := Manager{GOOS: "darwin", Session: "crowsnest"}.LogCommand("/s/service.log", 50, true)
	expectCalls(t, darwin, "tail", "-n", "50", "-F", "/s/service.log")
	linux := Manager{GOOS: "linux", Session: "work"}.LogCommand("", 50, true)
	expectCalls(t, linux, "journalctl", "--user", "--unit", "crowsnest-work.service", "--lines", "50", "--no-pager", "--follow")
}
