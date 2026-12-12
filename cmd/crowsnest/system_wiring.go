// Wiring for internal/system in serve: the doctor as the running server sees it, settings
// changed in the app (validated by reloading the config with the process's own flags, applied
// live where a service can take it), the orchestrator's start gate, the setup shell, and the
// friendly start-up lines.

package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/jclement/crowsnest/internal/connect"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/spf13/pflag"

	"github.com/jclement/crowsnest/internal/agentid"
	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/doctor"
	"github.com/jclement/crowsnest/internal/fleet"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/opener"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/service"
	"github.com/jclement/crowsnest/internal/store"
	"github.com/jclement/crowsnest/internal/sysstat"
	"github.com/jclement/crowsnest/internal/system"
	"github.com/jclement/crowsnest/internal/term"
	"github.com/jclement/crowsnest/internal/tsserve"
)

// envDemoDoctor picks the --demo scripted machine's state (doctor.DemoStates).
const envDemoDoctor = "CROWSNEST_DEMO_DOCTOR"

// setupWorkspace is the herdr workspace label of the checklist's shell.
const setupWorkspace = "setup"

// liveServices are the services a settings change is applied to, set as they are built.
type liveServices struct {
	// greet sends the first-run greeting (set once the orchestrator exists).
	greeter atomic.Pointer[func()]
	poker   atomic.Pointer[orch.Poker]
	tender  atomic.Pointer[orch.Tender]
	jobs    atomic.Pointer[jobs.Service]
	system  atomic.Pointer[system.Service]
	// ctl are the throttle and review settings (landing_wiring.go).
	ctl atomic.Pointer[controls]
	// config is the config with the settings changed in the app applied (backups and retention
	// read it on every pass, ops.go).
	config liveConfig
	// tsserve publishes to the tailnet; its setting applies at once (tsserve_wiring.go).
	tsserve atomic.Pointer[tsserve.Service]
}

// greet runs the first-run greeting, when it is wired.
func (l *liveServices) greet() {
	if greet := l.greeter.Load(); greet != nil {
		go (*greet)()
	}
}

// apply pushes the settings that apply live into the services.
func (l *liveServices) apply(_ config.Config, next config.Config) {
	if current := l.config.value.Load(); current != nil {
		l.config.set(current.WithSettings(next))
	}
	if poker := l.poker.Load(); poker != nil {
		poker.SetInterval(next.PokeInterval)
	}
	if tender := l.tender.Load(); tender != nil {
		tender.SetThresholds(next.CompactAt, next.FreshAt)
	}
	l.applyJobDefaults(context.Background(), next)
	applyAcceptConfig(next, l.jobs.Load())
	if ctl := l.ctl.Load(); ctl != nil {
		ctl.applyConfig(next, l.jobs.Load())
	}
	if publisher := l.tsserve.Load(); publisher != nil && publisher.Enabled() != next.TailscaleServe {
		publisher.SetEnabled(next.TailscaleServe)
	}
}

// applyJobDefaults sets the jobs' default engine (auto resolved against what is installed) and
// model.
func (l *liveServices) applyJobDefaults(ctx context.Context, cfg config.Config) {
	service, sys := l.jobs.Load(), l.system.Load()
	if service == nil || sys == nil {
		return
	}
	engine := sys.Selection(ctx).Jobs
	service.SetDefaults(engine, cfg.JobModel)
}

// reloader returns the function that loads the config again with saved settings: the
// process's own flags and environment, as at start, with the secret variables start removed
// from the environment read from secrets instead (config.SecretEnvSnapshot).
func reloader(flags *pflag.FlagSet, secrets map[string]string) func(map[string]string) (config.Config, error) {
	if flags == nil {
		return nil
	}
	getenv := func(name string) (string, bool) {
		if value, ok := os.LookupEnv(name); ok {
			return value, true
		}
		value, ok := secrets[name]
		return value, ok
	}
	return func(stored map[string]string) (config.Config, error) {
		return config.Load(flags, config.Options{Stored: stored, StrictStored: true, Getenv: getenv})
	}
}

// newSystem builds the system service. In --demo the doctor looks at a scripted machine.
func newSystem(cfg config.Config, db *store.Store, events *hub.Hub, journalLog *journal.Journal, client herdr.Client, socket string, hooks serveHooks, live *liveServices, logger *slog.Logger) *system.Service {
	lazy, _ := client.(*herdr.Lazy)
	env := doctor.Env{}
	if cfg.Demo {
		state := os.Getenv(envDemoDoctor)
		if !doctor.ValidDemoState(state) {
			state = doctor.DemoAllGreen
		}
		env = doctor.DemoEnv(state)
	}
	if hooks.doctorEnv != nil {
		env = *hooks.doctorEnv
	}
	sys := system.New(system.Options{
		Config: cfg, Version: version, KV: db, Journal: journalLog, Hub: events, Logs: hooks.logs, Herdr: lazy,
		AgentSocket: socket, Executable: ownBinary(), Supervised: service.Supervisor(os.LookupEnv), Reload: hooks.reload, Apply: live.apply, Env: env, Logger: logger,
		OnStarted: func() { live.greet() },
	})
	live.system.Store(sys)
	return sys
}

// herdrVersionNow reports the connected herdr's version for /auth/me.
func herdrVersionNow(client herdr.Client) func() string {
	lazy, ok := client.(*herdr.Lazy)
	if !ok {
		return nil
	}
	return func() string {
		if session := lazy.Session(); session != nil {
			return session.Pong.Version
		}
		return ""
	}
}

// openShell returns the checklist's shell opener: a workspace "setup" in the orchestrator's
// folder (so signing in to Claude there also answers its folder-trust question), with the fix
// command typed into its shell.
func openShell(cfg config.Config, client herdr.Client) func(ctx context.Context, command string) (string, error) {
	return func(ctx context.Context, command string) (string, error) {
		if cfg.Demo {
			return "", errors.New("the demo has no real shell")
		}
		if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
			return "", fmt.Errorf("creating %s: %w", cfg.Dir, err)
		}
		created, err := client.WorkspaceCreate(ctx, herdr.WorkspaceCreateParams{Label: setupWorkspace, Cwd: cfg.Dir, Env: connect.TerminalEnv(cfg.StateDir)})
		if err != nil {
			return "", err
		}
		paneID := created.RootPane.ID
		if command == "" {
			return paneID, nil
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if info, err := client.PaneProcessInfo(ctx, paneID); err == nil && len(info.ForegroundProcesses) > 0 {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		time.Sleep(500 * time.Millisecond) // the shell prints its prompt after it shows up
		return paneID, client.PaneRun(ctx, paneID, command)
	}
}

// userHome is the user's home directory, "" when it cannot be told (herdr's own default then).
func userHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// shellPane is More → Terminal's pane (internal/term/shell.go): found by its recorded id, or
// opened in the home directory. Under --demo the herdr client is the fake and the terminals are
// the demo toy, so no shell ever runs; the pane is only something for the toy to stand in for.
func shellPane(cfg config.Config, client herdr.Client, db *store.Store, identity *agentid.Registry) func(ctx context.Context) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "" // herdr's own default directory
	}
	panes := &term.ShellPanes{Env: connect.TerminalEnv(cfg.StateDir), Herdr: client, Store: db, NotFound: store.ErrNotFound, AgentPane: identity.HasPane, Home: home}
	return panes.Pane
}

// logReady prints the few friendly lines after the server is up: the URL and the doctor's
// one-line summary, with the hint to run `crowsnest doctor`. The doctor runs in the background
// so it never delays serving.
func logReady(ctx context.Context, service *system.Service, urls []string, logger *slog.Logger) {
	go func() {
		report := service.Report(ctx, true)
		if ctx.Err() != nil {
			return
		}
		logger.Info("doctor: "+report.Summary, "verdict", report.Verdict, "more", "crowsnest doctor")
		if stderrIsTerminal() {
			marker := "✓ ready"
			if report.Verdict == doctor.StatusFail {
				marker = "! not ready yet: open the app for the checklist, or run `crowsnest doctor`"
			}
			fmt.Fprintf(os.Stderr, "\n  crowsnest is running: %s\n  %s\n  %s   (details: crowsnest doctor)\n\n", strings.Join(urls, "  "), marker, report.Summary)
		}
	}()
}

// startStats starts the machine-stats sampler: every two seconds while a browser has the event
// stream open, the host's (or the container's cgroup's) CPU, memory, load and data-volume disk,
// with the number of working agents from the fleet. --demo samples the real machine too: the
// numbers are harmless and make the strip look alive.
func startStats(ctx context.Context, cfg config.Config, events *hub.Hub, fleetCache *fleet.Cache, active func() bool, logger *slog.Logger) *sysstat.Sampler {
	sampler := sysstat.New(sysstat.Options{
		Source: &sysstat.HostSource{DataDir: cfg.DataDir}, Hub: events, Active: active, Logger: logger,
		Working: func() int {
			view, err := fleetCache.Fleet(ctx)
			if err != nil {
				return -1
			}
			working := 0
			for _, agent := range view.Agents {
				if agent.Status == herdr.StatusWorking {
					working++
				}
			}
			return working
		},
	})
	go sampler.Run(ctx)
	return sampler
}

// browserOpener returns serve's --open: it decides once (internal/opener) and opens URLs with the
// chosen opener, logging what it did or why it did not. The opener's environment is scrubbed of
// crowsnest's secrets like every child's.
func browserOpener(cfg config.Config, logger *slog.Logger) func(url string) {
	decision := opener.Decide(cfg.Open, opener.Detect(stderrIsTerminal(), doctor.InContainer()))
	return func(url string) {
		if decision.Command == nil {
			logger.Debug("not opening a browser", "reason", decision.Reason)
			return
		}
		if err := opener.Open(decision, url, herdr.ScrubEnv(os.Environ())); err != nil {
			logger.Warn("could not open a browser; use the link above", "err", err)
			return
		}
		logger.Info("opened the setup page in your browser (the link above works too)", "via", decision.Via)
	}
}

// firstGreeting is typed into the orchestrator once, after the first-run checklist's Start, so
// the person lands in Chat with a message from it rather than an empty page. One short turn. It
// wears a poke's header, so Chat shows it as a compact automatic row rather than as something the
// person typed, and the orchestrator treats it as one (its instructions cover pokes).
func firstGreeting(now time.Time) string {
	return "[crowsnest poke " + now.UTC().Format("2006-01-02T15:04Z") + "]\n" +
		"- first run: the person who just set up crowsnest opened Chat for the first time. Greet them in two or three short " +
		"sentences: you are this crowsnest's orchestrator, and they can give you a job, ask you something, or ask what the " +
		"agents are doing. Do not start any work."
}

// greetingWait is how long the greeting waits for the orchestrator to be ready (a folder-trust
// question answered on the checklist, a slow first start).
const greetingWait = 10 * time.Minute

// greeter returns the first-run greeting: it waits for the orchestrator to be idle, then types
// the greeting once. A greeting that cannot be sent is logged and dropped: it is a courtesy.
func greeter(ctx context.Context, client herdr.Client, orchestrator *orch.Orchestrator, logger *slog.Logger) func() {
	return func() {
		deadline := time.Now().Add(greetingWait)
		for time.Now().Before(deadline) && ctx.Err() == nil {
			if orchestrator.Status().State == orch.StateIdle {
				sendCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
				_, err := orch.Prompt(sendCtx, client, orch.Name, orch.PromptRequest{Text: firstGreeting(time.Now()), ExpectAgent: orch.Name})
				cancel()
				if err != nil {
					logger.Warn("sending the first-run greeting", "err", err)
				}
				return
			}
			time.Sleep(time.Second)
		}
	}
}
