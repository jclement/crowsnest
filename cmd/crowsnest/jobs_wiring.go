// Wiring for jobs (M7): the jobs service with its launcher configuration, the roles from
// ~/.config/crowsnest/roles, --notify-url for "tell Jeff", the transcript-based heartbeat (M4's
// tailer), and the supervisor tick. Under --demo the board is seeded with scripted jobs.

package main

import (
	"context"
	"errors"
	"github.com/jclement/crowsnest/internal/connect"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/jclement/crowsnest/internal/agentid"
	"github.com/jclement/crowsnest/internal/approvals"
	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/guard"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/herdr/fake"
	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/instructions"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/layout"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/service"
	"github.com/jclement/crowsnest/internal/store"
	"github.com/jclement/crowsnest/internal/transcript"
)

// envDemoLimit, set to 1 under --demo, seeds the fleet's usage limit so the banner shows (6.17).
const envDemoLimit = "CROWSNEST_DEMO_LIMIT"

// jobRefs are the services built after the jobs service that it reads through closures.
type jobRefs struct {
	orchestrator  *orch.Orchestrator
	conversations *transcript.Manager
	// questions asks the human about jobs an agent wants beyond its own directory (R2-H1). It is
	// set once startQuestions returns, while the agent socket may already be serving, hence atomic.
	questions atomic.Pointer[questions.Service]
	// notify tells Jeff something (the log, and the --notify-url POST when set); the poker's
	// draft alert goes through it too.
	notify func(text string)
	// projects are the projects and their leads (DESIGN.md 21); nil in tests that need none.
	projects *projectWiring
	// layout names, orders and opens the session's workspaces (DESIGN.md 5.2); shared with leads.
	layout *layout.Keeper
	// instructions is the instruction layers (DESIGN.md 21.3), built before the jobs service.
	instructions *instructions.Service
	// guard is the guard hook's rules and approvals the tool-call approvals (DESIGN.md 8.7).
	guard     *guard.Rules
	approvals *approvals.Service
	// ctl are the pause, throttle and presence (landing_wiring.go).
	ctl *controls
	// sandbox runs sandboxed workers (DESIGN.md 25); nil without sbx.
	sandbox *sandboxWiring
}

// newJobService builds the jobs service. refs is filled in by serve once the orchestrator and
// the transcript manager exist.
func newJobService(cfg config.Config, client herdr.Client, db *store.Store, events *hub.Hub, socket string, identity *agentid.Registry, refs *jobRefs, journalLog *journal.Journal, files *attachWiring, meter jobs.SpendReader, logger *slog.Logger) *jobs.Service {
	binDir, executable := executablePaths()
	roles, problems := jobs.LoadRoles(rolesDir(cfg))
	for _, problem := range problems {
		logger.Warn("skipping a role file", "err", problem)
	}
	notify := func(text string) { logger.Info("job notice", "text", text) }
	if cfg.NotifyURL != "" {
		post := refs.ctl.notifyURL(questions.NewTextNotifier(cfg.NotifyURL, nil, logger))
		notify = func(text string) {
			logger.Info("job notice", "text", text)
			post(text)
		}
	}
	refs.notify = notify
	alert := func(text string) {
		// A supervisor alert is journalled as well as sent, so the Journal shows what Jeff was told.
		journalLog.Add(context.Background(), journal.KindAlert, text, nil)
		notify(text)
	}
	claudeDir := claudeConfigDir(cfg)
	var projectSource jobs.ProjectSource
	if refs.projects != nil {
		projectSource = refs.projects.source()
	}
	var pauseSwitch jobs.PauseSwitch
	var startThrottle jobs.StartThrottle
	var landingOpts jobs.LandingOptions
	var extraEnv map[string]string
	if refs.ctl != nil {
		pauseSwitch, startThrottle, landingOpts, extraEnv = refs.ctl.pause, refs.ctl.throttle, refs.ctl.landing, refs.ctl.heavyEnv()
	}
	questionsReceived := func(id int64) {
		if service := refs.questions.Load(); service != nil {
			service.MarkReceived(context.Background(), id)
		}
	}
	return jobs.New(jobs.Options{
		Pause: pauseSwitch, Throttle: startThrottle, Landing: landingOpts,
		Accept: acceptOptions(cfg, executable), Budgets: budgetOptions(cfg), Limits: fleetLimits(db, events),
		SpendToday: spendDayLimits(meter), OnViolation: violationJournal(journalLog), OnReceived: questionsReceived,
		Projects: projectSource,
		Layout:   refs.layout,
		Sandbox:  refs.sandbox.jobsConfig(),
		Store:    db, Hub: events, Logger: logger, Herdr: client, Roles: roles, Notify: alert, DefaultModel: cfg.JobModel,
		Attachments: files, Spend: meter, Instructions: jobInstructions(refs.instructions),
		Launch: jobs.LaunchOptions{
			StateDir: cfg.StateDir, Executable: executable, AgentSocket: socket, BinDir: binDir, BasePath: connect.Path(cfg.StateDir),
			Session: cfg.Session, PermissionMode: cfg.PermissionMode, ClaudeConfigDir: claudeDir,
			Identity: identity, RemoteControlPrefix: jobRemoteControlPrefix(cfg), Guard: refs.guard, ExtraEnv: connect.PaneEnv(cfg.StateDir, extraEnv),
			WorktreeRoot: demoWorktreeRoot(cfg),
		},
		ApprovalPending: func(ctx context.Context, jobID string) bool {
			return refs.approvals != nil && refs.approvals.PendingForJob(ctx, jobID)
		},
		Orchestrator: func() jobs.OrchestratorInfo {
			if refs.orchestrator == nil {
				return jobs.OrchestratorInfo{}
			}
			status := refs.orchestrator.Status()
			ready := status.State == orch.StateIdle || status.State == orch.StateWorking
			return jobs.OrchestratorInfo{PaneID: status.PaneID, Ready: ready}
		},
		Activity: transcriptActivity(claudeDir, cfg.Dir, refs),
		CancelQuestions: func(ctx context.Context, jobID, reason string) {
			if service := refs.questions.Load(); service != nil {
				service.CancelForJob(ctx, jobID, reason)
			}
		},
		CancelQuestion: func(ctx context.Context, questionID, reason string) {
			if service := refs.questions.Load(); service != nil {
				_, _ = service.CancelWithReason(ctx, questionID, reason)
			}
		},
		AskHuman: func(ctx context.Context, input questions.AskInput, caller questions.Caller) (questions.Question, error) {
			service := refs.questions.Load()
			if service == nil {
				return questions.Question{}, errors.New("the inbox is not ready yet")
			}
			return service.Ask(ctx, input, caller)
		},
	})
}

// jobInstructions keeps a nil service a nil interface, so the jobs service falls back to the
// bare role prompt rather than calling through a nil pointer.
func jobInstructions(service *instructions.Service) jobs.InstructionLayers {
	if service == nil {
		return nil
	}
	return service
}

// transcriptActivity reports when a job agent's transcript last grew (its file's mtime) and the
// last tool call the tailer saw.
func transcriptActivity(claudeDir, orchestratorDir string, refs *jobRefs) jobs.ActivityFunc {
	return func(ctx context.Context, job jobs.Job) (time.Time, string) {
		dir, session := job.WorkDir, job.SessionID
		if job.AgentName == jobs.OrchestratorName && refs.orchestrator != nil {
			dir, session = orchestratorDir, refs.orchestrator.Status().SessionID
		}
		if session == "" || dir == "" {
			return time.Time{}, ""
		}
		path, err := transcript.Locate(claudeDir, dir, session)
		if err != nil {
			return time.Time{}, ""
		}
		info, err := os.Stat(path)
		if err != nil {
			return time.Time{}, ""
		}
		return info.ModTime(), lastTool(ctx, refs.conversations, job.PaneID)
	}
}

// lastTool is the summary of the newest tool card in the agent's conversation that is not plumbing
// (jobs.IsPlumbingTool).
func lastTool(ctx context.Context, conversations *transcript.Manager, paneID string) string {
	if conversations == nil || paneID == "" {
		return ""
	}
	page, err := conversations.Messages(ctx, paneID, "", 20)
	if err != nil {
		return ""
	}
	for i := len(page.Messages) - 1; i >= 0; i-- {
		if tool := page.Messages[i].Tool; tool != nil && !jobs.IsPlumbingTool(tool.Name) {
			if tool.Summary != "" {
				return tool.Name + ": " + tool.Summary
			}
			return tool.Name
		}
	}
	return ""
}

// executablePaths is the path agents are told to run crowsnest by (their hooks, their MCP server,
// the directory put on their PATH) and its directory. It is a path that survives an upgrade when
// there is one: an installed crowsnest's own path is in a directory its package manager replaces
// (Homebrew's Caskroom/<version>), and every running agent's hooks pointed there, so a
// `brew upgrade` under running agents would have left their stop hook, approvals and tools
// pointing at nothing (found before upgrading Jeff's machine to v0.3.0). Otherwise the running
// binary, symlinks resolved.
func executablePaths() (binDir, executable string) {
	path, err := os.Executable()
	if err != nil {
		return "", ""
	}
	if stable, err := service.StableBinary(service.BinaryLookup{Executable: path, LookPath: exec.LookPath, EvalSymlinks: filepath.EvalSymlinks}); err == nil {
		return filepath.Dir(stable), stable
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return filepath.Dir(path), path
}

// rolesDir is ~/.config/crowsnest/roles (next to the config file).
// demoWorktreeRoot is where the demo's worktrees go (beside its repositories under
// <state>/demo-src, as jobs.SeedDemoLanding makes them), so they are inside the folder a job's
// worktree must be in to be removed; "" (herdr's own folder) outside the demo.
func demoWorktreeRoot(cfg config.Config) string {
	if !cfg.Demo {
		return ""
	}
	return filepath.Join(cfg.StateDir, "demo-src", ".worktrees")
}

func rolesDir(cfg config.Config) string {
	if cfg.ConfigFile != "" {
		return filepath.Join(filepath.Dir(cfg.ConfigFile), "roles")
	}
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "crowsnest", "roles")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".config", "crowsnest", "roles")
	}
	return ""
}

// startJobs runs the supervisor (and, under --demo, seeds the board).
func startJobs(ctx context.Context, service *jobs.Service, client herdr.Client, projectOf func(string) (int64, string), stateDir string, logger *slog.Logger) {
	if demo, ok := client.(*fake.Demo); ok {
		panes := jobs.DemoPanes{PaneOf: demo.PaneOf, DialogOf: demo.DialogCommand, ProjectOf: projectOf}
		if err := jobs.SeedDemo(ctx, service, panes); err != nil {
			logger.Warn("seeding the demo jobs", "err", err)
		}
		if os.Getenv(envDemoLimit) == "1" {
			defer jobs.SeedDemoLimit(ctx, service)
		}
		if err := jobs.SeedDemoLanding(ctx, service, stateDir, demo.RealGitWorktrees); err != nil {
			logger.Warn("seeding the landing demo", "err", err)
		}
		return // the demo's jobs are scripted; the supervisor would "recover" them
	}
	service.Recover(ctx) // decisions and land requests that landed just before a restart
	go service.Run(ctx, 0)
}
