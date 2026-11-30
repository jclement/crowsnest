// Restarting serve after a self-update (DESIGN.md section 16.1).
//
// Run by hand, nothing starts crowsnest again when it exits. So after an update serve stops as it
// does for SIGTERM (the HTTP server shut down, running checks and the tailnet child stopped, the
// database closed) and then replaces itself with the new binary: execve, with the same process
// id, arguments, terminal and working directory. Because the process never exits, a supervisor
// that did not say it is there (a hand-written launchd agent or systemd unit, tmux) sees nothing
// and starts no second copy. Under `crowsnest service`, which says so in CROWSNEST_SUPERVISED,
// serve exits and is started again.
//
// Three things differ from a fresh start:
//
//   - Secrets. serve removed them from its environment (secretenv.go), so they go to the new
//     binary through the same pipe. Versions therefore depend on each other here: a newer
//     crowsnest must keep reading CROWSNEST_SECRETS_FD.
//   - Children. After execve they are still this process's children, but the new program has
//     never heard of them. The ones meant to end have ended (a lifeline pipe is close-on-exec, so
//     a watchdog that was somehow left sees its end close). A herdr server that crowsnest started
//     is meant to stay. Nobody would wait for it if it exited later, leaving a zombie, so the new
//     process waits for every child it inherited.
//   - The browser. --open does nothing: the page that asked for the update reconnects.

package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// restartedEnv marks the process a restart exec'd. It is removed at once, so no child sees it.
	restartedEnv = "CROWSNEST_RESTARTED"
	// supervisedEnv is set by the service file `crowsnest service install` writes.
	supervisedEnv = "CROWSNEST_SUPERVISED"
)

// execFunc is syscall.Exec, which returns only when it failed. Tests pass their own.
type execFunc func(path string, argv, environ []string) error

// restartRequest carries a restart from the update route to runServe, which acts on it only once
// everything serve started has stopped.
type restartRequest struct {
	requested atomic.Bool
	// stopped: the process was also asked to stop (SIGINT, SIGTERM), and that wins.
	stopped bool
	// secrets are the secret variables this process was started with.
	secrets map[string]string
}

// supervisor names what starts crowsnest again when it exits, or "" when nothing said it does.
func supervisor(getenv func(string) (string, bool)) string {
	switch value, _ := getenv(supervisedEnv); value {
	case "launchd", "systemd":
		return value
	}
	return ""
}

// finish ends runServe. serveErr is how serve ended. After an update it replaces this process
// through execve and does not return; otherwise, or when that fails, it returns serveErr and the
// process exits.
func (r *restartRequest) finish(serveErr error, supervisedBy string, execve execFunc) error {
	if !r.requested.Load() || r.stopped {
		return serveErr
	}
	if supervisedBy != "" {
		slog.Info("exiting after the update; the service manager starts the new version", "supervisor", supervisedBy)
		return serveErr
	}
	if serveErr != nil {
		// Most likely a connection outlived the shutdown's grace. Everything has been stopped
		// anyway, and execve closes what is left; staying down would be worse.
		slog.Warn("stopping before the restart was not clean; restarting anyway", "err", serveErr)
	}
	slog.Info("starting the new version in place")
	if err := r.reexec(execve); err != nil {
		slog.Error("could not start the new version, which is installed; start crowsnest again by hand", "err", err)
	}
	return serveErr
}

// reexec replaces this process with the binary now at its path. It returns only on failure.
func (r *restartRequest) reexec(execve execFunc) error {
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("finding this binary: %w", err)
	}
	return execWithSecrets(executable, append(os.Environ(), restartedEnv+"=1"), r.secrets, execve)
}

// takeRestartMarker reports whether this process was exec'd by a restart, and removes the mark.
func takeRestartMarker() bool {
	_, restarted := os.LookupEnv(restartedEnv)
	_ = os.Unsetenv(restartedEnv)
	return restarted
}

// ---- Inherited children ----------------------------------------------------------------------

// adoptTimeout bounds the one `ps` at the start of a restarted process.
const adoptTimeout = 5 * time.Second

// adoptChildren waits, in the background, for every child this process had before it was exec'd.
// It must run before anything else starts a child: those are os/exec's to wait for.
func adoptChildren() {
	ctx, cancel := context.WithTimeout(context.Background(), adoptTimeout)
	defer cancel()
	ps := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=,ppid=")
	output, err := ps.Output()
	if err != nil {
		slog.Warn("could not list the processes kept across the restart", "err", err)
		return
	}
	for _, pid := range childrenOf(string(output), os.Getpid()) {
		if pid != ps.Process.Pid {
			go reap(pid)
		}
	}
}

// childrenOf picks parent's children out of `ps -A -o pid=,ppid=` output.
func childrenOf(output string, parent int) []int {
	var children []int
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[1] != strconv.Itoa(parent) {
			continue
		}
		if pid, err := strconv.Atoi(fields[0]); err == nil {
			children = append(children, pid)
		}
	}
	return children
}

// reap waits until the child pid has exited, so it does not stay a zombie.
func reap(pid int) {
	for {
		if _, err := syscall.Wait4(pid, nil, 0, nil); err != syscall.EINTR { //nolint:errorlint // Wait4 returns a bare Errno
			return
		}
	}
}
