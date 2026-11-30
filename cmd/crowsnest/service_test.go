// `crowsnest service` end to end against a fake launchctl, in a temporary home: what install
// records, what it refuses, and that a refusal or a dry run changes nothing. No test reaches a
// real service manager, port or crowsnest.

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/doctor"
	"github.com/jclement/crowsnest/internal/service"
)

// serviceRig is a fake Mac.
type serviceRig struct {
	deps    serviceDeps
	home    string
	plist   string
	loaded  bool     // launchd has the agent
	changes []string // launchctl calls that change something
	live    *doctor.Live
	portErr error
	health  error
}

func newServiceRig(t *testing.T, environ ...string) *serviceRig {
	t.Helper()
	home := t.TempDir()
	// The commands read this process's environment for the session; none of the machine's own
	// may leak into the test.
	for _, name := range append(config.AllEnvNames(), "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR") {
		t.Setenv(name, "")
	}
	t.Setenv("HOME", home)
	rig := &serviceRig{home: home, plist: filepath.Join(home, "Library/LaunchAgents/app.crowsnest.serve.plist")}
	rig.deps = serviceDeps{
		goos: "darwin", home: home, user: "u", uid: 501,
		environ: append([]string{"PATH=/opt/homebrew/bin:/usr/bin", "CROWSNEST_NO_TAILSCALE_DETECT=true"}, environ...),
		run: func(_ context.Context, name string, args ...string) (string, error) {
			switch args[0] {
			case "print":
				if !rig.loaded {
					return "", errors.New("exit status 113")
				}
				return "\tpid = 42\n", nil
			case "print-disabled":
				return "", nil
			case "bootout":
				rig.loaded = false
			case "bootstrap":
				rig.loaded = true
			}
			rig.changes = append(rig.changes, name+" "+args[0])
			return "", nil
		},
		stream: func(_ context.Context, out io.Writer, command []string) error {
			_, err := io.WriteString(out, strings.Join(command, " "))
			return err
		},
		binary:     func() (string, error) { return "/opt/homebrew/bin/crowsnest", nil },
		executable: func(path string) bool { return path == "/opt/homebrew/bin/herdr" },
		live:       func(context.Context, string) *doctor.Live { return rig.live },
		listen:     func(string) error { return rig.portErr },
		healthy:    func(context.Context, config.Config) error { return rig.health },
		sleep:      func(time.Duration) {},
	}
	return rig
}

// run runs `crowsnest service <args>` and returns stdout, stderr and the error.
func (r *serviceRig) run(args ...string) (stdout, stderr string, err error) {
	root := newRootCommand()
	for _, command := range root.Commands() {
		if command.Name() == "service" {
			root.RemoveCommand(command) // the one with the real dependencies
		}
	}
	root.AddCommand(newServiceCommand(r.deps))
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"service"}, args...))
	err = root.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

// untouched fails the test if anything was written or any service changed.
func (r *serviceRig) untouched(t *testing.T) {
	t.Helper()
	if len(r.changes) > 0 {
		t.Errorf("launchctl was called: %v", r.changes)
	}
	entries, err := os.ReadDir(r.home)
	if err != nil || len(entries) > 0 {
		t.Errorf("the home directory has %v (%v)", entries, err)
	}
}

func expectError(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error; want one with %q", parts)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not have %q", err, part)
		}
	}
}

func TestServiceInstallRecordsFlagsAndEnvironment(t *testing.T) {
	rig := newServiceRig(t, "CROWSNEST_POKE_INTERVAL=20m", "GITHUB_TOKEN=t0psecret", "SUPPRESS_AUTH=true",
		"CROWSNEST_TOKEN=t0psecret", "CLAUDE_CODE_MESSAGING_TOKEN=t0psecret", "CROWSNEST_DATA_DIR=data")
	out, _, err := rig.run("install", "--port", "4000", "--bind", "localhost", "--bind", "127.0.0.2")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Command: /opt/homebrew/bin/crowsnest serve --bind=localhost --bind=127.0.0.2 --port=4000",
		"CROWSNEST_POKE_INTERVAL=20m", "GITHUB_TOKEN: its name looks like a secret's", "SUPPRESS_AUTH: ", "Set `no-auth` in config.yaml",
		"herdr      /opt/homebrew/bin/herdr", "claude     not found", "Installed and running",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output does not have %q:\n%s", want, out)
		}
	}
	data, err := os.ReadFile(rig.plist)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data) + out; strings.Contains(text, "t0psecret") || strings.Contains(text, "CROWSNEST_TOKEN") || strings.Contains(text, "MESSAGING_TOKEN") {
		t.Errorf("a secret, or a pane's own variable, came through:\n%s", text)
	}
	spec, err := rig.deps.manager("crowsnest").Installed()
	if err != nil {
		t.Fatal(err)
	}
	if value, _ := service.Value(spec.Env, service.EnvSupervised); value != service.Launchd {
		t.Errorf("%s = %q", service.EnvSupervised, value)
	}
	if value, _ := service.Value(spec.Env, "CROWSNEST_DATA_DIR"); !filepath.IsAbs(value) {
		t.Errorf("the relative data directory stayed %q", value)
	}
	if info, err := os.Stat(filepath.Dir(spec.LogFile)); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the log's directory: %v, %v", info, err)
	}
}

func TestServiceDryRunPrintsTheFileAndChangesNothing(t *testing.T) {
	rig := newServiceRig(t)
	rig.live = &doctor.Live{Running: true} // even while one runs by hand
	out, notes, err := rig.run("install", "--dry-run", "--session", "work")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "<?xml") || !strings.Contains(out, "<string>--session=work</string>") || !strings.Contains(out, "app.crowsnest.serve.work") {
		t.Errorf("stdout is not just the file:\n%s", out)
	}
	if !strings.Contains(notes, "Command: ") || !strings.Contains(notes, "install would be refused") {
		t.Errorf("stderr:\n%s", notes)
	}
	rig.untouched(t)
}

func TestServiceInstallRefuses(t *testing.T) {
	cases := []struct {
		name    string
		environ []string
		args    []string
		setup   func(*serviceRig)
		want    []string
	}{
		{name: "a crowsnest started by hand", setup: func(r *serviceRig) { r.live = &doctor.Live{Running: true} }, want: []string{"already serves", "Ctrl+C"}},
		{name: "one by hand beside the service", setup: func(r *serviceRig) { r.loaded, r.live = true, &doctor.Live{Running: true} }, want: []string{"already serves"}},
		{name: "a port in use", setup: func(r *serviceRig) { r.portErr = errors.New("address already in use") }, want: []string{"cannot listen", "--port"}},
		{name: "a secret as a flag", args: []string{"--password", "hunter2"}, want: []string{"--password-file", "chmod 600"}},
		{name: "a secret by name", args: []string{"--env", "MY_API_KEY"}, want: []string{"not a secret's"}},
		{name: "a value given to --env", args: []string{"--env", "A=hunter2"}, want: []string{"--env A:"}},
		{name: "a login that needs the password left out", environ: []string{"CROWSNEST_USERNAME=u", "CROWSNEST_PASSWORD=hunter2"},
			want: []string{"would not start", "CROWSNEST_PASSWORD is not copied", "`password-file`"}},
		{name: "the demo", args: []string{"--demo"}, want: []string{"leave out --demo"}},
		{name: "root", setup: func(r *serviceRig) { r.deps.uid = 0 }, want: []string{"without sudo"}},
		{name: "a container", setup: func(r *serviceRig) { r.deps.inContainer = true }, want: []string{"container"}},
		{name: "another OS", setup: func(r *serviceRig) { r.deps.goos = "freebsd" }, want: []string{"freebsd"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig := newServiceRig(t, c.environ...)
			if c.setup != nil {
				c.setup(rig)
			}
			out, _, err := rig.run(append([]string{"install"}, c.args...)...)
			expectError(t, err, c.want...)
			if strings.Contains(out+err.Error(), "hunter2") {
				t.Errorf("a secret was printed: %s %v", out, err)
			}
			rig.untouched(t)
		})
	}
}

// Running install again refreshes the service, which is itself the crowsnest that answers.
func TestServiceInstallRefreshesItself(t *testing.T) {
	rig := newServiceRig(t)
	rig.loaded, rig.portErr = true, errors.New("address already in use")
	rig.live = &doctor.Live{Running: true, Supervised: service.Launchd}
	if _, _, err := rig.run("install"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rig.changes, ", "); got != "launchctl bootout, launchctl enable, launchctl bootstrap" {
		t.Errorf("calls: %s", got)
	}
}

func TestServiceInstallSaysWhenItDoesNotAnswer(t *testing.T) {
	rig := newServiceRig(t)
	rig.health = errors.New("connection refused")
	out, _, err := rig.run("install")
	expectError(t, err, "did not answer", "connection refused", "service logs")
	if strings.Contains(out, "Installed and running") {
		t.Errorf("it claims to be running:\n%s", out)
	}
}

func TestServiceCommandsOnAnInstalledService(t *testing.T) {
	rig := newServiceRig(t)
	if _, _, err := rig.run("status"); err == nil || !strings.Contains(err.Error(), "no service is installed") {
		t.Errorf("status before install: %v", err)
	}
	if _, _, err := rig.run("install", "--port", "4000"); err != nil {
		t.Fatal(err)
	}
	out, _, err := rig.run("status")
	if err != nil || !strings.Contains(out, "running (pid 42)") || !strings.Contains(out, "Starts at login: yes") ||
		!strings.Contains(out, "--port=4000") || !strings.Contains(out, "PATH=/opt/homebrew/bin:/usr/bin") {
		t.Errorf("status (%v):\n%s", err, out)
	}
	if out, _, err = rig.run("logs", "-n", "5"); err != nil || out != "tail -n 5 "+filepath.Join(rig.home, ".local/state/crowsnest/crowsnest/service.log") {
		t.Errorf("logs (%v): %s", err, out)
	}
	if out, _, err = rig.run("stop"); err != nil || !strings.Contains(out, "until your next login") {
		t.Errorf("stop (%v): %s", err, out)
	}
	var exit exitCodeError
	if _, _, err = rig.run("status"); !errors.As(err, &exit) || exit.code != 1 {
		t.Errorf("status while stopped: %v", err)
	}
	rig.live = &doctor.Live{Running: true} // one started by hand meanwhile
	_, _, err = rig.run("start")
	expectError(t, err, "already serves")
	rig.live = nil
	if _, _, err = rig.run("start"); err != nil || !rig.loaded {
		t.Errorf("start: %v", err)
	}
	if _, _, err = rig.run("uninstall"); err != nil || rig.loaded {
		t.Errorf("uninstall: %v", err)
	}
	if _, err := os.Stat(rig.plist); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the plist is still there: %v", err)
	}
	if out, _, err = rig.run("uninstall"); err != nil || !strings.Contains(out, "Nothing to remove") {
		t.Errorf("uninstall again (%v): %s", err, out)
	}
}

// A bind that cannot be resolved now (Tailscale is down) must not stop anyone reading the log.
func TestServiceLogsWorkWhenTheConfigDoesNotLoad(t *testing.T) {
	rig := newServiceRig(t)
	if out, _, err := rig.run("logs", "--bind", "no-such-interface"); err != nil || !strings.HasPrefix(out, "tail ") {
		t.Errorf("logs (%v): %s", err, out)
	}
}
