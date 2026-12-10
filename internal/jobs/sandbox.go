// Sandboxed workers, phase 1 (DESIGN.md 25): which jobs are sandboxed.
//
// A project's switch (off by default, experimental) makes its workers run in a Docker sandbox.
// Whether a job is sandboxed is fixed when it is created, like its engine, and only the human can
// choose "off" for one job of a sandboxed project: a lead, the orchestrator or a job agent asking
// for "off" is refused, and a sandboxed agent's child is sandboxed too (or held for the human).
//
// Phase 1 sandboxes Claude workers in a git repository (builders and other isolating roles); a
// reviewer, a fix job and a Codex or agy job run as they do today. With the switch off nothing
// here changes how a job starts.

package jobs

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/jclement/crowsnest/internal/sandbox"
	"github.com/jclement/crowsnest/internal/store"
)

// Sandbox choices in CreateInput.Sandbox.
const (
	SandboxDefault = ""    // the project's setting
	SandboxOff     = "off" // the human's choice for this job only
)

// sandboxChoice validates CreateInput.Sandbox.
func sandboxChoice(choice string) (string, error) {
	switch c := strings.ToLower(strings.TrimSpace(choice)); c {
	case "", "default":
		return SandboxDefault, nil
	case SandboxOff:
		return SandboxOff, nil
	}
	return "", invalid("sandbox must be left out (the project's setting) or \"off\"")
}

// sandboxEligible reports whether a job of this shape can run in a sandbox in phase 1.
func sandboxEligible(r store.JobRecord) bool {
	return r.Dir != "" && r.ProjectID != 0 && r.Engine == EngineClaude && r.Isolate && r.ReviewOf == 0 && r.FixOf == 0 && r.Role != "reviewer"
}

// projectSandboxed reports whether project id has sandboxed workers switched on.
func (s *Service) projectSandboxed(ctx context.Context, id int64) bool {
	if id == 0 || s.opts.Sandbox == nil {
		return false
	}
	settings, err := s.opts.Store.GetProjectSandbox(ctx, id)
	return err == nil && settings.Enabled
}

// applySandbox decides record.Sandbox for a new job: the project's setting unless the choice is
// off, and on for an eligible child of a sandboxed parent whatever the project says now.
func (s *Service) applySandbox(ctx context.Context, record *store.JobRecord, choice string, parent *store.JobRecord) {
	if choice == SandboxOff || !sandboxEligible(*record) || s.opts.Sandbox == nil {
		record.Sandbox = false
		return
	}
	record.Sandbox = (parent != nil && parent.Sandbox) || s.projectSandboxed(ctx, record.ProjectID)
}

// SandboxConfig is what the jobs service needs to run sandboxed workers.
type SandboxConfig struct {
	// Run runs sbx (sandbox.ExecRunner in serve, a fake in tests).
	Run sandbox.Runner
	// Names gives this instance's sandboxes their names; only those are ever removed.
	Names sandbox.Names
	// Prober is the read-only detection the System page shows; a job does not start while it
	// says sandboxes are not ready.
	Prober *sandbox.Prober
	// LinuxBinary is the host path of the Linux crowsnest mounted into each sandbox for hooks,
	// MCP and the guard ("" when there is none: a sandboxed job then refuses to start).
	LinuxBinary func() string
	// ProtectedHosts get a sandbox-scoped deny at creation and are never offered as a card.
	ProtectedHosts []string
	// Sockets opens and closes each sandboxed job's own agent socket.
	Sockets JobSockets
	// SbxPath is the sbx executable typed into the job's pane ("sbx" on PATH when empty).
	SbxPath string
}

// JobSockets serves one agent socket per sandboxed job, its callers pinned to that job (DESIGN.md
// 25.3).
type JobSockets interface {
	// Open listens at path for job id; a second Open for the same job replaces the first.
	Open(ctx context.Context, jobID, path string) error
	// Close stops job id's listener and removes its socket.
	Close(jobID string)
}

// ProjectSandbox is a project's Sandbox card (DESIGN.md 25.2): its settings, and whether this
// server can run sandboxes at all.
type ProjectSandbox struct {
	Enabled bool   `json:"enabled"`
	Hosts   string `json:"hosts"`   // pre-approved hosts, one per line
	CPUs    int    `json:"cpus"`    // 0: a third of the cores
	Memory  string `json:"memory"`  // "": 8g
	Prepare string `json:"prepare"` // run once in the project's VM when it is made ("" for none)
	// Available is false on a server without sbx: the switch has no effect there.
	Available bool `json:"available"`
	// VM is the project's VM's name.
	VM string `json:"vm,omitempty"`
	// DefaultCPUs and DefaultMemory are what 0 and "" mean.
	DefaultCPUs   int    `json:"default_cpus"`
	DefaultMemory string `json:"default_memory"`
}

// ProjectSandboxOf reads project id's Sandbox card.
func (s *Service) ProjectSandboxOf(ctx context.Context, id int64) (ProjectSandbox, error) {
	settings, err := s.opts.Store.GetProjectSandbox(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ProjectSandbox{}, ErrNotFound
		}
		return ProjectSandbox{}, err
	}
	view := ProjectSandbox{Enabled: settings.Enabled, Hosts: settings.Hosts, CPUs: settings.CPUs, Memory: settings.Memory, Prepare: settings.Prepare,
		Available: s.opts.Sandbox != nil, DefaultCPUs: defaultSandboxCPUs(), DefaultMemory: defaultSandboxMemory}
	if s.opts.Sandbox != nil {
		view.VM = s.opts.Sandbox.Names.Project(id)
	}
	return view, nil
}

// SetProjectSandbox saves project id's Sandbox card (the human's, from the web app) and applies it
// to the project's VM. Hosts are cleaned to plain host names; protected hosts never go on the list.
func (s *Service) SetProjectSandbox(ctx context.Context, id int64, input ProjectSandbox) (ProjectSandbox, error) {
	if input.CPUs < 0 || input.CPUs > 64 {
		return ProjectSandbox{}, invalid("cpus must be 0 (crowsnest's default) to 64")
	}
	memory := strings.ToLower(strings.TrimSpace(input.Memory))
	if memory != "" && !sandboxMemory.MatchString(memory) {
		return ProjectSandbox{}, invalid("memory must be like 8g or 4096m, or empty for crowsnest's default")
	}
	if input.Enabled && s.opts.Sandbox == nil {
		return ProjectSandbox{}, invalid("sandboxes are not available on this server (sbx is not installed); the switch would do nothing")
	}
	var hosts []string
	for _, host := range SandboxHostList(input.Hosts) {
		if !s.protectedHost(host) {
			hosts = append(hosts, host)
		}
	}
	if len(input.Prepare) > 4000 {
		return ProjectSandbox{}, invalid("the prepare script is longer than 4000 bytes; put it in a script in the repository")
	}
	err := s.opts.Store.SetProjectSandbox(ctx, id, store.ProjectSandbox{Enabled: input.Enabled, Hosts: strings.Join(hosts, "\n"),
		CPUs: input.CPUs, Memory: memory, Prepare: strings.TrimSpace(input.Prepare)})
	if errors.Is(err, store.ErrNotFound) {
		return ProjectSandbox{}, ErrNotFound
	}
	if err != nil {
		return ProjectSandbox{}, err
	}
	s.ProjectSandboxChanged(ctx, id)
	return s.ProjectSandboxOf(ctx, id)
}

var sandboxMemory = regexp.MustCompile(`^[1-9][0-9]{0,5}[mg]$`)
