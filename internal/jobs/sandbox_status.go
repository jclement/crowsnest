package jobs

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"

	"github.com/jclement/crowsnest/internal/sandbox"
)

func setupKey(name string) string { return "sandbox.setup." + name }
func vmSettingsKey(v sandboxSettings) string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%d/%s/%s", v.cpus, v.memory, v.prepare)))
}

// Keep the applied settings separate from the editable defaults. Only a digest of
// the prepare command is needed to detect drift.
func (s *Service) recordSetup(ctx context.Context, name string, v sandboxSettings, state string) {
	_ = s.opts.Store.SetKV(ctx, setupKey(name), state+" "+vmSettingsKey(v)+" "+strings.Join(v.hosts, ","))
}

func (s *Service) describeVM(ctx context.Context, view *ProjectSandbox, id int64) {
	live, err := s.liveSandboxJobs(ctx)
	if err != nil {
		view.Runtime = "Cannot verify active jobs"
		return
	}
	view.Live = len(live[id])
	if !s.sbxDaemonRunning(ctx) {
		return
	}
	exists, err := s.sandboxExists(ctx, view.VM)
	if err != nil {
		view.Runtime = "VM status unavailable"
		return
	}
	if !exists {
		view.Runtime = "Starts with the next sandboxed job"
		return
	}
	view.Exists = true
	value, _ := s.opts.Store.GetKV(ctx, setupKey(view.VM))
	state, rest, _ := strings.Cut(value, " ")
	hash, hosts, _ := strings.Cut(rest, " ")
	view.Runtime = state
	if state == "" {
		view.Runtime = "Existing VM · setup unknown"
		return
	}
	v := s.sandboxSettingsFor(ctx, id)
	if state == "Applied" && (hash != vmSettingsKey(v) || hosts != strings.Join(v.hosts, ",")) {
		view.Runtime = "Pending rebuild"
	}
	if state == "Failed" {
		view.Runtime = "Setup failed · see the launch timeline"
	}
	if state == "Network" {
		view.Runtime = "Network update failed · save again to retry"
	}
}

func (s *Service) RebuildSandbox(ctx context.Context, id int64) error {
	cfg := s.opts.Sandbox
	if cfg == nil {
		return invalid("sbx unavailable")
	}
	name := cfg.Names.Project(id)
	lock, _ := vmLocks.LoadOrStore(name, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	if err := s.sandboxUsable(ctx); err != nil {
		return err
	}
	live, err := s.liveSandboxJobs(ctx)
	if err != nil {
		return err
	}
	if len(live[id]) != 0 {
		return invalid("land or discard the remaining sandboxed jobs before rebuilding")
	}
	if _, err := s.opts.Store.GetProjectSandbox(ctx, id); err != nil {
		return err
	}
	exists, err := s.sandboxExists(ctx, name)
	if err != nil || !exists {
		return err
	}
	if _, err = cfg.Run(ctx, sandbox.RemoveArgs(name)...); err != nil {
		return err
	}
	return s.opts.Store.DeleteKV(ctx, setupKey(name))
}
