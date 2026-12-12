// Sandboxed workers' wiring (DESIGN.md 25): the sbx runner, this instance's sandbox names, the
// Linux crowsnest mounted into each VM, and the per-job agent sockets, which need the agent API
// server built after the jobs service (lazySockets bridges the two).
//
// On a machine without sbx, or under --demo, the jobs service gets no sandbox configuration at
// all. A project requiring sbx blocks eligible jobs until the service is repaired.

package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"

	"github.com/jclement/crowsnest/internal/agentapi"
	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/guard"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/sandbox"
)

// Environment variables for sandboxes.
const (
	// envSandboxBinary names the Linux crowsnest to mount (default: crowsnest-linux-<arch> beside
	// the running binary; `mise run build:linux` puts it beside ./bin/crowsnest).
	envSandboxBinary = "CROWSNEST_SANDBOX_BINARY"
	// envSandboxPrefix overrides the prefix of this instance's sandbox names (tests use cntest-).
	envSandboxPrefix = "CROWSNEST_SANDBOX_PREFIX"
)

// lazySockets is jobs.JobSockets until the agent API server exists.
type lazySockets struct {
	inner atomic.Pointer[agentapi.JobSockets]
}

func (l *lazySockets) Open(ctx context.Context, jobID, path string) error {
	if inner := l.inner.Load(); inner != nil {
		return inner.Open(ctx, jobID, path)
	}
	return errors.New("the agent socket is not up yet")
}

func (l *lazySockets) Close(jobID string) {
	if inner := l.inner.Load(); inner != nil {
		inner.Close(jobID)
	}
}

// sandboxWiring is what serve keeps of the sandbox configuration.
type sandboxWiring struct {
	config  *jobs.SandboxConfig
	sockets *lazySockets
	prober  *sandbox.Prober
}

// newSandboxWiring builds the sandbox configuration, or nil when sbx is not installed or this is
// the demo.
func newSandboxWiring(cfg config.Config, rules *guard.Rules) *sandboxWiring {
	if cfg.Demo {
		return nil
	}
	path, err := exec.LookPath(sandbox.Binary)
	if err != nil {
		return nil
	}
	prefix := sandbox.DefaultPrefix(cfg.Session)
	if override := sandbox.CleanPrefix(os.Getenv(envSandboxPrefix)); override != "" {
		prefix = override
	}
	run := sandbox.ExecRunner(path)
	guest, err := extractGuest(cfg.StateDir)
	if err != nil {
		slog.Warn("extracting Linux sandbox helper", "error", err)
	}
	binary := func() string {
		if guest != "" && err == nil {
			return guest
		}
		return linuxBinary()
	}
	prober := &sandbox.Prober{Run: run, LinuxBinary: binary}
	sockets := &lazySockets{}
	var protected []string
	if rules != nil {
		protected = append(protected, rules.ProtectedHosts...)
	}
	return &sandboxWiring{prober: prober, sockets: sockets, config: &jobs.SandboxConfig{
		Run: run, Names: sandbox.Names{Prefix: prefix}, Prober: prober, LinuxBinary: binary,
		ProtectedHosts: protected, Sockets: sockets, SbxPath: path,
	}}
}

// linuxBinary finds the Linux crowsnest for hooks inside a VM ("" when there is none).
func linuxBinary() string {
	if path := os.Getenv(envSandboxBinary); path != "" {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() { //nolint:gosec // the user's own setting, a path read only to check it exists
			return path
		}
		return ""
	}
	if runtime.GOOS == "linux" {
		self, _ := os.Executable()
		return self
	}
	name := "crowsnest-linux-" + runtime.GOARCH
	var candidates []string
	if self, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(self); err == nil {
			self = resolved
		}
		candidates = append(candidates, filepath.Join(filepath.Dir(self), name))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate
		}
	}
	return ""
}

// jobsConfig is the jobs service's option (nil without sandboxes).
func (w *sandboxWiring) jobsConfig() *jobs.SandboxConfig {
	if w == nil {
		return nil
	}
	return w.config
}

// serveSockets connects the per-job sockets to the agent API server.
func (w *sandboxWiring) serveSockets(ctx context.Context, server *agentapi.Server) {
	if w == nil {
		return
	}
	w.sockets.inner.Store(agentapi.NewJobSockets(ctx, server))
}

// start resumes the live sandboxed jobs (sockets, panes) and sweeps what no live job owns, before
// the supervisor runs (so no check it resumes is swept, and no pane is typed into unmarked), then
// watches network approvals.
func (w *sandboxWiring) start(ctx context.Context, service *jobs.Service) {
	if w == nil {
		return
	}
	service.ResumeSandboxes(ctx)
	go service.RunSandboxNetwork(ctx)
}

// status is the System page's detection ("" state when sbx is not installed).
func (w *sandboxWiring) status(ctx context.Context) sandbox.Status {
	if w == nil {
		if !sandbox.Supported(runtime.GOOS, runtime.GOARCH) {
			return sandbox.Status{State: sandbox.StateUnsupported, Detail: "Local workers need an Apple silicon Mac or Linux x86-64 or ARM64 with KVM."}
		}
		if runtime.GOOS == "linux" {
			return sandbox.Status{State: sandbox.StateMissing, Detail: "Restore sbx on the Linux service PATH and restart Crowsnest. Local VMs require KVM.", Fix: "https://docs.docker.com/ai/sandboxes/install"}
		}
		return sandbox.Status{State: sandbox.StateMissing, Detail: "sbx unavailable at startup. Install or restore sbx, then restart Crowsnest.", Fix: "brew install --cask sbx"}
	}
	return w.prober.Probe(ctx)
}
