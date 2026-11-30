package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/service"
)

// recordedExec stands in for syscall.Exec, which a test must never reach. Like a failed exec it
// returns, and it reads the secrets from the handover pipe as the new process would.
type recordedExec struct {
	t       *testing.T
	calls   int
	path    string
	argv    []string
	environ []string
	secrets map[string]string
	err     error
}

func (r *recordedExec) exec(path string, argv, environ []string) error {
	r.calls++
	r.path, r.argv, r.environ = path, argv, environ
	for _, entry := range environ {
		text, ok := strings.CutPrefix(entry, secretsFDEnv+"=")
		if !ok {
			continue
		}
		fd, err := strconv.Atoi(text)
		if err != nil {
			r.t.Fatal(err)
		}
		// A duplicate: the descriptor itself is still execWithSecrets's to close.
		handed, err := syscall.Dup(fd)
		if err != nil {
			r.t.Fatal(err)
		}
		file := os.NewFile(uintptr(handed), "handover")
		payload, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil {
			r.t.Fatal(err)
		}
		if err := json.Unmarshal(payload, &r.secrets); err != nil {
			r.t.Fatal(err)
		}
	}
	return r.err
}

func TestFinishDecidesWhetherToReexec(t *testing.T) {
	failure := errors.New("shutting down: deadline exceeded")
	cases := []struct {
		name         string
		requested    bool
		stopped      bool
		supervisedBy string
		serveErr     error
		wantExec     int
	}{
		{name: "an ordinary stop"},
		{name: "serve failed, no update", serveErr: failure},
		{name: "an update, run by hand", requested: true, wantExec: 1},
		{name: "an update, but the shutdown was not clean", requested: true, serveErr: failure, wantExec: 1},
		{name: "an update under launchd", requested: true, supervisedBy: service.Launchd},
		{name: "an update under systemd", requested: true, supervisedBy: service.Systemd},
		{name: "stopped by a signal during the restart", requested: true, stopped: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := restartRequest{stopped: tc.stopped}
			request.requested.Store(tc.requested)
			recorded := &recordedExec{t: t}
			if err := request.finish(tc.serveErr, tc.supervisedBy, recorded.exec); !errors.Is(err, tc.serveErr) {
				t.Fatalf("finish returned %v, want serve's own %v", err, tc.serveErr)
			}
			if recorded.calls != tc.wantExec {
				t.Fatalf("exec called %d times, want %d", recorded.calls, tc.wantExec)
			}
		})
	}
}

// TestRestartKeepsArgumentsAndEnvironment: the new binary starts as this one did, with the
// secrets in the pipe and never in its environment.
func TestRestartKeepsArgumentsAndEnvironment(t *testing.T) {
	t.Setenv("CROWSNEST_TEST_KEPT", "yes")
	const secret = "restart-check-91c2"
	request := restartRequest{secrets: map[string]string{"CROWSNEST_PASSWORD": secret}}
	request.requested.Store(true)
	recorded := &recordedExec{t: t}
	if err := request.finish(nil, "", recorded.exec); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if recorded.path != self || !slices.Equal(recorded.argv, os.Args) {
		t.Fatalf("exec %q %q, want %q %q", recorded.path, recorded.argv, self, os.Args)
	}
	for _, want := range []string{"CROWSNEST_TEST_KEPT=yes", restartedEnv + "=1"} {
		if !slices.Contains(recorded.environ, want) {
			t.Errorf("the environment lacks %s", want)
		}
	}
	if strings.Contains(strings.Join(recorded.environ, "\n"), secret) {
		t.Error("the password is in the new process's environment")
	}
	if recorded.secrets["CROWSNEST_PASSWORD"] != secret {
		t.Errorf("handed-over secrets %v", recorded.secrets)
	}
}

func TestRestartWithoutSecretsHandsOverNoPipe(t *testing.T) {
	var request restartRequest
	request.requested.Store(true)
	recorded := &recordedExec{t: t}
	if err := request.finish(nil, "", recorded.exec); err != nil {
		t.Fatal(err)
	}
	for _, entry := range recorded.environ {
		if strings.HasPrefix(entry, secretsFDEnv+"=") {
			t.Fatalf("a pipe with nothing in it: %s", entry)
		}
	}
}

func TestAFailedExecExitsAsBefore(t *testing.T) {
	var request restartRequest
	request.requested.Store(true)
	recorded := &recordedExec{t: t, err: syscall.ENOENT}
	if err := request.finish(nil, "", recorded.exec); err != nil || recorded.calls != 1 {
		t.Fatalf("finish returned %v after %d execs; want nil after 1", err, recorded.calls)
	}
}

// TestOnlyAKnownSupervisorStopsTheReexec joins service.Supervisor to finish, as runServe does.
func TestOnlyAKnownSupervisorStopsTheReexec(t *testing.T) {
	for value, wantExec := range map[string]int{service.Launchd: 0, service.Systemd: 0, "": 1, "yes": 1} {
		getenv := func(name string) (string, bool) { return value, name == service.EnvSupervised }
		var request restartRequest
		request.requested.Store(true)
		recorded := &recordedExec{t: t}
		if err := request.finish(nil, service.Supervisor(getenv), recorded.exec); err != nil || recorded.calls != wantExec {
			t.Errorf("%s=%q: %d execs (%v), want %d", service.EnvSupervised, value, recorded.calls, err, wantExec)
		}
	}
}

func TestRestartMarkerIsTakenOnce(t *testing.T) {
	t.Setenv(restartedEnv, "1")
	if !takeRestartMarker() {
		t.Fatal("the marker was not seen")
	}
	if takeRestartMarker() {
		t.Fatal("the marker stayed in the environment, where children would inherit it")
	}
}

func TestChildrenOf(t *testing.T) {
	output := "    1     0\n  501     1\n  777   501\n  778   501\n 5010   777\nnot a line\n"
	if got := childrenOf(output, 501); !slices.Equal(got, []int{777, 778}) {
		t.Fatalf("children %v", got)
	}
}

// TestReapLeavesNoZombie: a child nobody waits for, as a herdr server is after a restart, is gone
// once it exits.
func TestReapLeavesNoZombie(t *testing.T) {
	path, err := exec.LookPath("true")
	if err != nil {
		t.Skip("no `true` command")
	}
	process, err := os.StartProcess(path, []string{"true"}, &os.ProcAttr{})
	if err != nil {
		t.Fatal(err)
	}
	pid := process.Pid
	done := make(chan struct{})
	go func() {
		reap(pid)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("reap did not return after the child exited")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("the child is still there (a zombie?): %v", err)
	}
}
