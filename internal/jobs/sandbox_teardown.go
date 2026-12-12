// Removing what sandboxed jobs leave (DESIGN.md 25.8): at a job's teardown, when a project's
// switch is turned off, and the startup sweep.
//
// A job's teardown ends its own agent (only its session), closes its socket and removes its clone
// and files; the project's VM stays for the project's other jobs. The VM is removed when the
// project's switch is turned off and no live sandboxed job of it is left, or by the startup sweep
// on the same rule. The sweep also reopens the socket of every live sandboxed job and marks its
// pane again (both are in memory), and removes job folders and check copies no live job owns.
// Only names and folders this instance makes are touched (Names.Owns): never another instance's
// VMs, never the user's own (claude-t). Transcripts stay, as host Claude's do: spend and receipts
// read them after a job ends.

package jobs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/sandbox"
	"github.com/jclement/crowsnest/internal/store"
)

// teardownSandbox ends job's agent and removes its folders from the project's VM. Each step that
// fails is on the timeline; the sweep takes what is left.
func (s *Service) teardownSandbox(ctx context.Context, job Job) {
	cfg := s.opts.Sandbox
	record, err := s.opts.Store.GetJob(ctx, mustParse(job.ID))
	if err != nil || record.SandboxName == "" || record.ProjectID == 0 {
		return
	}
	if job.PaneID != "" && s.opts.Herdr != nil {
		orch.MarkSandboxPane(s.opts.Herdr, job.PaneID, false)
		callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
		_ = s.opts.Herdr.PaneReleaseAgent(callCtx, job.PaneID, sandboxSource, "claude")
		cancel()
	}
	if cfg == nil {
		_ = s.Journal(ctx, job.ID, EventLand, "Teardown: sandboxes are not available on this server now, so the job's folders in "+record.SandboxName+" were left", nil)
		return
	}
	paths := s.jobSandboxPaths(record)
	if head, err := s.workerHead(ctx, record.SandboxName, paths.clone, record.WorktreeBranch); err == nil && head != "" {
		if current, err := landing.Head(ctx, record.WorkDir); err == nil && current != head {
			_ = s.Journal(ctx, job.ID, EventLand, "Teardown: the worker's last commit "+shortHash(head)+" was never brought back (it came after the commits that were checked); it goes with its clone", nil)
		}
	}
	s.killSandboxAgent(ctx, record.SandboxName, record.ClaudeSessionID)
	if cfg.Sockets != nil {
		cfg.Sockets.Close(job.ID)
	}
	if err := s.removeJobFolders(record.ProjectID, record.ID); err != nil {
		_ = s.Journal(ctx, job.ID, EventLand, "Teardown: the job's sandbox folders were not all removed: "+oneLine(err.Error(), 200), nil)
	} else {
		_ = s.Journal(ctx, job.ID, EventLand, "Teardown: removed the job's clone and files from the project's VM "+record.SandboxName, nil)
	}
	// The project's switch may have gone off while this job was live: its VM goes with its last job.
	s.ProjectSandboxChanged(ctx, record.ProjectID)
}

// workerHead is the worker's branch head, read inside the VM.
func (s *Service) workerHead(ctx context.Context, name, clone, branch string) (string, error) {
	if branch == "" {
		return "", nil
	}
	callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	defer cancel()
	out, err := s.opts.Sandbox.Run(callCtx, sandbox.ExecArgs(name, clone, false, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)...)
	return strings.TrimSpace(out.Stdout), err
}

// removeJobFolders removes job number n's work and files folders of project projectID, through
// the project's root (sandbox_fs.go): a link the VM planted under work/ leads nowhere.
func (s *Service) removeJobFolders(projectID, n int64) error {
	root, err := s.projectRoot(projectID)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	rel := s.sandboxPaths(projectID, n).rel()
	var first error
	for _, dir := range []string{rel.job, rel.files} {
		if err := root.RemoveAll(dir); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// liveSandbox reports whether job record r still owns its folders: not torn down, and either not
// finished or finished and waiting to be landed or discarded.
func liveSandbox(r store.JobRecord) bool {
	if !r.Sandbox || r.SandboxName == "" || !r.TornDownAt.IsZero() {
		return false
	}
	return !State(r.State).Terminal() || r.LandState == ""
}

// liveSandboxJobs are the live sandboxed jobs, by project.
func (s *Service) liveSandboxJobs(ctx context.Context) (map[int64][]store.JobRecord, error) {
	records, err := s.opts.Store.ListSandboxedJobs(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64][]store.JobRecord{}
	for _, r := range records {
		if liveSandbox(r) {
			out[r.ProjectID] = append(out[r.ProjectID], r)
		}
	}
	return out, nil
}

// ProjectSandboxChanged applies a change of project id's sandbox settings to its VM: switched off
// with no live sandboxed job left, the VM goes; still on, any new pre-approved host is allowed
// (caps and mounts are fixed when the VM is made: a new cap applies to the next VM).
func (s *Service) ProjectSandboxChanged(ctx context.Context, id int64) {
	if s.opts.Sandbox == nil || id == 0 {
		return
	}
	settings, err := s.opts.Store.GetProjectSandbox(ctx, id)
	if err != nil {
		return
	}
	name := s.opts.Sandbox.Names.Project(id)
	if !s.sbxDaemonRunning(ctx) {
		return
	}
	exists, err := s.sandboxExists(ctx, name)
	if err != nil || !exists {
		return
	}
	if settings.Enabled {
		ok := s.allowProjectHosts(ctx, "", name, SandboxHostList(settings.Hosts))
		old, _ := s.opts.Store.GetKV(ctx, setupKey(name))
		state, rest, _ := strings.Cut(old, " ")
		hash, hosts, _ := strings.Cut(rest, " ")
		if state == "Applied" || state == "Network" {
			v := s.sandboxSettingsFor(ctx, id)
			applied := SandboxHostList(hosts)
			state = "Applied"
			if !ok {
				state = "Network"
			} else {
				for _, h := range v.hosts {
					if !slices.Contains(applied, h) {
						applied = append(applied, h)
					}
				}
			}
			_ = s.opts.Store.SetKV(ctx, setupKey(name), state+" "+hash+" "+strings.Join(applied, ","))
		}
		return
	}
	live, err := s.liveSandboxJobs(ctx)
	if err != nil || len(live[id]) > 0 {
		return // the VM goes once its last live job is landed or discarded (the sweep)
	}
	s.removeSandbox(ctx, name)
	if root, err := s.projectRoot(id); err == nil {
		_ = root.RemoveAll(s.sandboxPaths(id, 0).rel().checks)
		_ = root.Close()
	}
}

// ResumeSandboxes runs once at start-up: it reopens the agent socket of every live sandboxed job
// and marks its pane, then (when sbx's daemon already runs: the sweep must not start it) removes
// this instance's VMs whose project is switched off with no live sandboxed job, and folders no
// live job owns. It returns what it removed.
func (s *Service) ResumeSandboxes(ctx context.Context) []string {
	cfg := s.opts.Sandbox
	if cfg == nil {
		return nil
	}
	live, err := s.liveSandboxJobs(ctx)
	if err != nil {
		s.opts.Logger.Warn("listing sandboxed jobs", "err", err)
		return nil
	}
	liveJobs := map[string]bool{}
	for _, records := range live {
		for _, r := range records {
			liveJobs[FormatID(r.ID)] = true
			if r.PaneID != "" && s.opts.Herdr != nil {
				orch.MarkSandboxPane(s.opts.Herdr, r.PaneID, true)
			}
			paths := s.jobSandboxPaths(r)
			if _, err := os.Stat(paths.sockDir); err == nil && cfg.Sockets != nil {
				if err := cfg.Sockets.Open(ctx, FormatID(r.ID), paths.socket); err != nil {
					s.opts.Logger.Warn("reopening a sandboxed job's socket", "job", FormatID(r.ID), "err", err)
				}
			}
		}
	}
	if _, err := os.Stat(filepath.Join(s.opts.Launch.StateDir, "sandboxes")); err != nil && len(live) == 0 {
		return nil // never used here: not even a status question to sbx
	}
	if !s.sbxDaemonRunning(ctx) {
		return nil
	}
	var removed []string
	callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	out, err := cfg.Run(callCtx, sandbox.ListArgs()...)
	cancel()
	if err == nil {
		list, err := sandbox.ParseList(out.Stdout)
		if err != nil {
			s.opts.Logger.Warn("reading sbx ls", "err", err)
		}
		for _, sb := range list {
			project, ok := cfg.Names.Owns(sb.Name)
			if !ok || len(live[project]) > 0 || s.projectSandboxed(ctx, project) {
				continue
			}
			s.removeSandbox(ctx, sb.Name)
			removed = append(removed, sb.Name)
		}
	}
	removed = append(removed, s.sweepFolders(liveJobs)...)
	if len(removed) > 0 {
		s.opts.Logger.Info("removed sandbox leftovers no live job owns", "removed", strings.Join(removed, ", "))
	}
	return removed
}

// sweepFolders removes, under every project VM's folders, job folders no live job owns, every
// check copy (no check runs at start-up) and the staging folder, listing and removing through each
// project's root (sandbox_fs.go).
func (s *Service) sweepFolders(liveJobs map[string]bool) []string {
	var removed []string
	projects, _ := os.ReadDir(filepath.Join(s.opts.Launch.StateDir, "sandboxes"))
	for _, project := range projects {
		id, err := strconv.ParseInt(strings.TrimPrefix(project.Name(), "p-"), 10, 64)
		if !project.IsDir() || !strings.HasPrefix(project.Name(), "p-") || err != nil || id <= 0 {
			continue
		}
		root, err := s.projectRoot(id)
		if err != nil {
			continue
		}
		list := func(dir string) []os.DirEntry {
			f, err := root.Open(dir)
			if err != nil {
				return nil
			}
			defer func() { _ = f.Close() }()
			entries, _ := f.ReadDir(-1)
			return entries
		}
		remove := func(dir string) {
			if root.RemoveAll(dir) == nil {
				removed = append(removed, project.Name()+"/"+dir)
			}
		}
		for _, entry := range list("work") {
			n, err := strconv.ParseInt(strings.TrimPrefix(entry.Name(), "j-"), 10, 64)
			if strings.HasPrefix(entry.Name(), "j-") && err == nil && !liveJobs[FormatID(n)] {
				remove("work/" + entry.Name())
			}
		}
		for _, entry := range list("files") {
			if _, err := ParseID(entry.Name()); err == nil && !liveJobs[entry.Name()] {
				remove("files/" + entry.Name())
			}
		}
		for _, entry := range list("work/checks") {
			remove("work/checks/" + entry.Name())
		}
		if _, err := root.Lstat(stagingDir); err == nil {
			remove(stagingDir)
		}
		_ = root.Close()
	}
	return removed
}

// sbxDaemonRunning asks sbx's daemon status, which never starts it.
func (s *Service) sbxDaemonRunning(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	defer cancel()
	out, err := s.opts.Sandbox.Run(ctx, "daemon", "status", "--json")
	return err == nil && strings.Contains(strings.ToLower(out.Stdout), `"running"`)
}
