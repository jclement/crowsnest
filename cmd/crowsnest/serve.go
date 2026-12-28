// `crowsnest serve`: load and check the config, open the database, connect to (or start) the herdr
// session, keep the fleet cache running, and run the HTTP server until SIGINT or SIGTERM. With
// --demo the herdr session is the in-memory fake with its scripted demo fleet. The orchestrator
// and the conversation tailer start here too (orchestrator.go), and so do the questions inbox and
// the agent socket (questions.go), and talk mode, on while an ElevenLabs key is configured or set in Settings (voice.go).

package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/jclement/crowsnest/internal/connect"
	"github.com/jclement/crowsnest/internal/machines"
	"github.com/jclement/crowsnest/internal/tsauth"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/jclement/crowsnest/internal/actions"
	"github.com/jclement/crowsnest/internal/agentid"
	"github.com/jclement/crowsnest/internal/auth"
	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/demostory"
	"github.com/jclement/crowsnest/internal/doctor"
	"github.com/jclement/crowsnest/internal/fleet"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/herdr/fake"
	"github.com/jclement/crowsnest/internal/httpd"
	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/instructions"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/layout"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/service"
	"github.com/jclement/crowsnest/internal/store"
	"github.com/jclement/crowsnest/internal/sysstat"
	"github.com/jclement/crowsnest/internal/system"
	"github.com/jclement/crowsnest/internal/term"
	"github.com/jclement/crowsnest/internal/transcript"
	"github.com/jclement/crowsnest/web"
)

// sessionCleanupInterval is how often expired login sessions are deleted.
const sessionCleanupInterval = time.Hour

func newServeCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Serve the web app (the default command)",
		Args:  cobra.NoArgs,
		RunE:  runServe,
	}
}

func runServe(cmd *cobra.Command, _ []string) error {
	restarted := takeRestartMarker()
	if restarted {
		adoptChildren() // before anything here starts a child of its own
	}
	var request restartRequest
	err := runServer(cmd, restarted, &request)
	// Only now: everything runServer deferred (the demo's files, the database, children) is done.
	return request.finish(err, service.Supervisor(os.LookupEnv), syscall.Exec)
}

// runServer is one run of the server, from the config to a clean stop. restarted says a
// self-update's restart started this process; request records a restart asked for in this run.
func runServer(cmd *cobra.Command, restarted bool, request *restartRequest) error {
	restored, err := restoreHandedOverSecrets()
	if err != nil {
		return err
	}
	// The re-executed process (restored) never re-executes again. A failed re-exec is not
	// fatal: the secrets stay in this process's initial environment, as they did before the
	// re-exec existed, and children still never inherit them (UnsetSecretEnv).
	if !restored {
		if err := reexecWithoutSecrets(); err != nil {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "crowsnest: could not drop secrets from its own environment:", err)
		}
	}
	cfg, err := loadConfig(cmd.Context(), cmd.Flags())
	secrets := config.SecretEnvSnapshot() // for the Settings reload only (system_wiring.go reloader)
	request.secrets = secrets             // and for a restart (restart.go)
	config.UnsetSecretEnv()               // loaded or refused, nothing after this needs them (R1 H1)
	if err != nil {
		return err
	}
	if !cfg.WebDev && !web.HasApp() {
		return errors.New("this binary was built without the web app; build it with `mise run build`")
	}
	cfg, cleanupDemo, err := demoState(cfg)
	if err != nil {
		return err
	}
	defer cleanupDemo()
	home, _ := os.UserHomeDir()
	logs := system.NewLogRing(home)
	logger := slog.New(logs.Handler(newLogger().Handler()))
	slog.SetDefault(logger)
	logger.Info("starting crowsnest", "name", cfg.Name, "version", version, "config", cfg)
	for _, warning := range cfg.Warnings {
		logger.Warn(warning)
	}
	if cfg.TailnetName != "" {
		logger.Info("Tailscale name allowed as a host, so `tailscale serve` reaches this crowsnest", "name", cfg.TailnetName, "turn_off", "--no-tailscale-detect")
	}
	if err := privateDir(cfg.StateDir); err != nil {
		return err
	}
	if cfg.NoAuth {
		logger.Warn(noAuthWarning(cfg))
	}

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	hooks := defaultServeHooks()
	hooks.logs, hooks.reload, hooks.open = logs, reloader(cmd.Flags(), secrets), browserOpener(cfg, logger)
	if restarted {
		hooks.open = nil // the page that asked for the update reconnects by itself
	}
	hooks.restart = func() { request.requested.Store(true) }
	err = serve(ctx, cfg, logger, hooks)
	request.stopped = ctx.Err() != nil
	return err
}

// serveHooks are the seams serve's tests use: how herdr is reached (a test passes a fake and
// checks nothing reaches it before setup), and where the setup link goes besides the log.
type serveHooks struct {
	connect  func(ctx context.Context, cfg config.Config, logger *slog.Logger) (herdr.Client, string, error)
	setupURL func(link, token string)
	// logs keeps recent warnings for the System page (nil in tests); reload re-reads the config
	// with saved settings (nil: settings cannot be changed in the app).
	logs   *system.LogRing
	reload func(stored map[string]string) (config.Config, error)
	// open opens a URL in the browser (--open); nil never opens (tests).
	open func(url string)
	// doctorEnv, when set, is the machine the doctor and the start gate see (tests); nil: the
	// real one (or --demo's scripted one).
	doctorEnv *doctor.Env
	// restart records that serve is ending for a self-update's restart; nil records nothing.
	restart func()
}

func defaultServeHooks() serveHooks { return serveHooks{connect: connectHerdr} }

// noAuthWarning is the startup warning under --no-auth. On a tailnet bind it says who "anyone
// who can reach this port" is: every tailnet peer the ACL lets through, including nodes shared
// into the tailnet by other people (R1 I7).
func noAuthWarning(cfg config.Config) string {
	warning := "AUTHENTICATION IS OFF (--no-auth): anyone who can reach this port has a shell as you"
	for _, listener := range cfg.Listeners {
		if config.IsTailnet(listener.Addr.Addr().Unmap()) {
			return warning + ". On the tailnet that is every peer your Tailscale ACL lets reach this port, including nodes other people have shared into your tailnet"
		}
	}
	return warning
}

// serve wires the services together and blocks until ctx ends, or until a self-update from the
// browser has installed a new binary and asks for a restart.
//
// With no login configured or stored it first runs the locked setup phase (setup.go) and only
// continues once an owner exists: herdr, the orchestrator and the agent socket never start
// before then.
func serve(ctx context.Context, cfg config.Config, logger *slog.Logger, hooks serveHooks) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	restart := func() {
		if hooks.restart != nil {
			hooks.restart()
		}
		stop()
	}
	if err := prepareUpgrade(ctx, cfg, logger); err != nil {
		return err
	}
	db, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return fmt.Errorf("opening database %s: %w", cfg.DatabasePath(), err)
	}
	defer func() { _ = db.Close() }()
	recordVersion(ctx, db, logger)

	mode, err := decideLogin(ctx, cfg, db)
	if err != nil {
		return err
	}
	logLoginMode(logger, cfg, mode)
	if mode == loginSetup && cfg.TailscaleServe {
		logger.Info("publishing to your tailnet waits until first-run setup has an owner: the setup page is never published")
	}
	if mode == loginSetup {
		if err := runSetupPhase(ctx, cfg, db, logger, hooks); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
	}
	cfg = storedName(ctx, cfg, db)
	// The port is bound now, before the slow part of the start, and held from here on: a port in
	// use is reported at once, and nothing can take it while the services are wired (the test
	// that reserved a port and bound it seconds later lost it about one run in five to the
	// parallel suite's own connections).
	// They answer at once from here on: 503 with Retry-After until the server is ready, so a
	// browser reconnecting across a restart is told to retry rather than left waiting on a
	// connection nobody answers.
	early, err := httpd.ServeEarly(ctx, cfg, logger)
	if err != nil {
		return err
	}
	handedOver := false
	defer func() {
		if !handedOver {
			early.Close()
		}
	}()

	authService, err := auth.New(ctx, auth.Options{Username: cfg.Username, Password: cfg.Password, NoAuth: cfg.NoAuth}, db)
	if err != nil {
		return err
	}
	go cleanSessions(ctx, authService, logger)

	events := hub.New()
	defer events.Close()
	var broker *connect.Broker
	if !cfg.Demo {
		_, executable := executablePaths()
		b := connect.New(cfg.Port)
		closeBroker, startErr := b.Start(ctx, cfg.StateDir, executable)
		if startErr != nil {
			logger.Warn("Connect unavailable", "error", startErr)
		} else {
			b.WatchPorts(ctx, cfg.StateDir)
			broker = b
			defer closeBroker()
		}
	}
	client, herdrVersion, err := hooks.connect(ctx, cfg, logger)
	if err != nil {
		return err
	}
	keeper := layout.New(layout.Options{TerminalEnv: connect.TerminalEnv(cfg.StateDir), Herdr: client, Store: db, OrchestratorDir: cfg.Dir, HomeDir: userHome(), Logger: logger})
	fleetCache := fleet.New(fleet.Options{Client: client, Spaces: spaceRefs(keeper), TerminalTabs: keeper.TerminalTabs, Hub: events, Session: cfg.Session, Logger: logger, TranscriptFound: transcriptFound(claudeConfigDir(cfg))})
	go fleetCache.Run(ctx)
	talk, err := startVoice(cfg, db, events, logger)
	if err != nil {
		return err
	}
	live := &liveServices{}
	live.config.set(cfg)
	journalLog := journal.New(db, events, logger, nil)
	sys := newSystem(cfg, db, events, journalLog, client, agentSocketPath(cfg), hooks, live, logger)
	identity := agentid.New(db, nil)
	startTokenSweeper(ctx, client, identity, logger)
	agentSocket := agentSocketPath(cfg)
	ctl := newControls(cfg, db, events, journalLog, logger)
	ctl.run(ctx, cfg.Demo)
	live.ctl.Store(ctl)
	refs := &jobRefs{ctl: ctl, layout: keeper, guard: guardRules(cfg, logger), projects: newProjectWiring(cfg, db, events), instructions: instructions.New(instructions.Options{Store: db, RolesDir: rolesDir(cfg), Hub: events, Logger: logger, Journal: journalLog})}
	approvalLinks := &approvalWiring{journal: journalLog, projects: refs.projects.service}
	approvalService, err := newApprovals(cfg, db, events, refs.guard, approvalLinks, logger)
	if err != nil {
		return err
	}
	refs.approvals = approvalService
	refs.sandbox = newSandboxWiring(cfg, refs.guard)
	files, err := newAttachments(cfg, db, events, refs, logger)
	if err != nil {
		return err
	}
	var jobServiceRef atomic.Pointer[jobs.Service]
	// Spend is metered only here, in the normal phase: setup mode (above) returns before any of
	// this, so no transcript is read until an owner exists.
	meter := newSpendMeter(cfg, db, events, refs, jobServiceRef.Load, logger)
	jobService := newJobService(cfg, client, db, events, agentSocket, identity, refs, journalLog, files, meter, logger)
	defer jobService.StopChecks() // a clean stop ends running checks and removes their copies (R9-C7)
	jobServiceRef.Store(jobService)
	live.jobs.Store(jobService)
	refs.projects.jobs.Store(jobService)
	go live.applyJobDefaults(ctx, cfg)
	approvalLinks.jobs.Store(jobService)
	files.jobs = jobService
	go files.run(ctx, events, refs.questions.Load)
	pushService, pusher, err := startPush(ctx, cfg, db, events, ctl, pushDescriber(jobService, refs.projects), logger)
	if err != nil {
		return err
	}
	approvalLinks.pusher.Store(pusher)
	pageService, err := newPages(ctx, cfg, db, events, refs, jobService, logger)
	if err != nil {
		return err
	}
	pageService.pusher.Store(pusher)
	runApprovals(ctx, approvalService, fleetCache, logger)
	digests := &digestProxy{}
	scheduling := &scheduleProxy{refs: refs}
	questionService, stopQuestions, err := startQuestions(ctx, cfg, client, db, identity, events, jobService, speakerOf(talk), pusher, agentSocket,
		standingHooks{Context: standingContext(cfg, refs, refs.questions.Load, jobService), Ack: ackStandingContext(refs)}, files, approvalService, refs.instructions, refs.projects.subjectOf, projectReader{w: refs.projects, jobs: jobService}, sys, ctl, digests, pageService, scheduling, refs.sandbox, logger)
	refs.questions.Store(questionService)
	defer stopQuestions() // deferred after db.Close, so it runs first
	if err != nil {
		return err
	}
	if cfg.Demo {
		seedDemoLayers(ctx, refs.instructions, logger) // before any demo agent starts with them
	}
	orchestrator, conversations := startOrchestrator(ctx, cfg, client, db, identity, events, agentSocket, talk, journalLog, refs.guard, refs.instructions,
		orchGate{gate: sys.Gate, launch: sys.LaunchSettings(orchestratorRemoteControl)}, ctl, keeper.HomePane(), logger)
	sys.SetOrchestrator(orchestrator)
	greet := greeter(ctx, client, orchestrator, logger)
	live.greeter.Store(&greet)
	refs.orchestrator, refs.conversations = orchestrator, conversations
	refs.instructions.SetStandingStale(func(subject string) bool {
		if subject == orch.Name {
			return orchestrator.Status().InstructionsStale
		}
		if leads := refs.projects.leads.Load(); leads != nil {
			for _, lead := range leads.Running() {
				if projects.Subject(lead.Project.Slug) == subject {
					return lead.Agent.Status().InstructionsStale
				}
			}
		}
		return false
	})
	wireGuidance(refs, orchestrator, questionService, logger)
	var projectOf func(string) (int64, string)
	if cfg.Demo {
		projectOf = seedDemoProjects(ctx, cfg, refs.projects, logger)
		claimDemoSpaces(ctx, client, keeper, refs.projects) // before a lead opens its pane
	}
	// After a restore, take stock of the agents herdr really has (DESIGN.md 4.17). The restore
	// left the pause switch on, so nothing is dispatched meanwhile; the stock-taking can wait for
	// herdr, so it runs in the background and the app comes up.
	go reconcileRestore(ctx, db, fleetCache, journalLog, logger)
	refs.sandbox.start(ctx, jobService) // sandboxed workers: resume and sweep before the supervisor, then network cards (DESIGN.md 25)
	startJobs(ctx, jobService, client, projectOf, cfg.StateDir, logger)
	if cfg.Demo && projectOf != nil {
		if id, dir := projectOf(demostory.Dir(demostory.Website)); dir != "" {
			if err := jobs.SeedDemoDiffs(ctx, jobService, dir, id); err != nil {
				logger.Warn("seeding the diff demo", "err", err)
			}
		}
	}
	go keeper.Run(ctx) // names and orders the session's workspaces (DESIGN.md 5.2)
	changeService := startChanges(ctx, cfg, db, events, jobService, refs.projects.service, logger)
	if cfg.Demo {
		go seedDemoComments(ctx, changeService, logger) // demo_comments.go
		if err := pageService.seedDemo(ctx, false, ""); err != nil {
			logger.Warn("seeding the demo's pages", "err", err)
		}
	}
	// "Require all files viewed before Land" (live), enforced in the jobs service's one Land path
	// so an agent's approved land request passes it too (R7-C07).
	jobService.SetViewedGate(func(ctx context.Context, jobID, head string) error {
		if !live.config.get().RequireViewedBeforeLand {
			return nil
		}
		return changeService.LandViewed(ctx, jobID, head)
	})
	if demo, ok := client.(*fake.Demo); ok {
		// After the jobs: each demo approval and question names the job whose pane raised it.
		inbox := demoInbox{demo: demo, jobs: jobService, approvals: approvalService, questions: questionService, files: files, stateDir: cfg.StateDir}
		if err := startDemoInbox(ctx, inbox, logger); err != nil {
			return err
		}
	}
	startSpend(ctx, cfg, meter, jobService, logger)
	var pokerRef atomic.Pointer[orch.Poker]
	scheduleService := startSchedule(ctx, cfg, db, events, journalLog, jobService, client, &pokerRef, ctl, questionService, logger)
	scheduling.service.Store(scheduleService)
	tender := newTender(cfg, client, db, journalLog, orchestrator, conversations, logger)
	live.tender.Store(tender)
	poker := startPoker(ctx, cfg, db, events, pokeServices{
		orchestrator: orchestrator, jobs: jobService, questions: questionService, talk: talk, journal: journalLog, alert: refs.notify,
		tasks: scheduleTasks{service: scheduleService}, tender: tender, leads: refs.projects.leads.Load, ctl: ctl,
	}, client, logger)
	pokerRef.Store(poker)
	live.poker.Store(poker)
	tasksFor := func(projectID int64) orch.TaskSource {
		return scheduleTasks{service: scheduleService, projectID: projectID}
	}
	refs.projects.taskSource.Store(&tasksFor)
	refs.projects.useInstructions(refs.instructions, logger)
	refs.projects.useUpkeep(leadUpkeep{jobs: jobService, questions: questionService, conversations: conversations, poker: poker, tender: tender})
	leads := refs.projects.startLeads(ctx, leadDeps{
		cfg: cfg, client: client, layout: keeper, db: db, events: events, journal: journalLog, identity: identity, agentSocket: agentSocket, guard: refs.guard, logger: logger, ctl: ctl,
		onStatus: func(project projects.Project, status orch.Status) {
			if status.PaneID != "" {
				go func() { _ = conversations.Pin(ctx, status.Name) }()
			}
			standingReplies.status(ctx, status.Name, status.State == orch.StateIdle, status.PaneID)
			if status.State == orch.StateIdle || status.State == orch.StateWorking {
				// A lead that just became ready takes the job waiting for it now, not at the
				// supervisor's next tick (which --demo does not run at all).
				go jobService.DispatchStanding(context.WithoutCancel(ctx))
			}
			events.Publish(hub.Event{Type: "lead", Data: projects.LeadStatus{Status: status, ProjectID: project.ID, Slug: project.Slug, Running: true}})
		},
	})
	approvalLinks.leads.Store(leads)
	if cfg.Demo {
		// Before the server answers (it serves "starting" until Run): a page opened at once finds
		// the demo's leads already launched, rather than racing a goroutine that starts them.
		seedDemoExtras(ctx, refs.projects, leads, scheduleService, refs.instructions, logger)
	}

	attentionService, nowSources := startAttention(ctx, attentionDeps{
		db: db, events: events, fleet: fleetCache, approvals: approvalService, questions: questionService, jobs: jobService,
		projects: refs.projects.service, orchestrator: orchestrator, leads: leads, meter: meter, pages: pageService.Service, logger: logger,
	})

	digestService := startDigest(ctx, digestDeps{cfg: cfg, db: db, journal: journalLog, client: client, orchestrator: orchestrator,
		questions: questionService, approvals: approvalService, meter: meter, projects: refs.projects.service, ctl: ctl, sys: sys, logger: logger})
	digests.service.Store(digestService)
	ctl.presence.SetOnDNDEnd(dndSummary(refs.notify))
	deps := httpd.Deps{Connect: broker, Clients: assets,
		Pause: ctl.pause, Throttle: ctl.throttle, Presence: ctl.presence, Digest: digestService,
		HeavyDir: ctl.heavyDir, HeavyDeferred: ctl.heavyDeferred,
		Config: cfg, Auth: authService, Hub: events, Logger: logger, Version: version,
		Herdr: client, Fleet: fleetCache, HerdrVersion: herdrVersion,
		Orchestrator: orchestrator, Conversations: conversations,
		Terminals: terminals(cfg), Questions: questionService, Jobs: jobService, Voice: talk,
		Journal: journalLog, Poker: poker, Push: pushService, Schedule: scheduleService, Tender: tender,
		Attachments: files.service, AttachLayout: files.layout, Spend: meter,
		Names: db, AgentNames: db, Projects: refs.projects.service, Leads: leads, Instructions: refs.instructions, Approvals: approvalService, Actions: &actions.Tokens{Store: db},
		System: sys, OpenShell: openShell(cfg, client), ShellPane: shellPane(cfg, client, db, identity), SpaceTerminal: spaceTerminal(keeper, identity),
		CloseTerminal: func(ctx context.Context, tabID, paneID string) (bool, error) {
			return keeper.CloseTerminal(ctx, tabID, paneID, identity.HasPane)
		}, AdoptSpace: keeper.AdoptSpace, ProjectSpaces: keeper, HerdrVersionNow: herdrVersionNow(client),
		Processes: sysstat.NewProcesses(), Attention: attentionService, Now: nowSources,
		Pages:   pageService.Service,
		Changes: changeService, RequireViewed: func() bool { return live.config.get().RequireViewedBeforeLand },
		FolderTrust: newFolderTrust(cfg, live.config.get), Engines: engineCatalog(cfg),
	}
	if cfg.Demo {
		deps.DemoPublish = func(ctx context.Context, html string) error { return pageService.seedDemo(ctx, true, html) }
		deps.DemoTouch = func(ctx context.Context, id string) error { return jobs.DemoDiffTouch(ctx, jobService, id) }
	}
	if cfg.Demo {
		if err := seedDemoTree(cfg); err != nil {
			logger.Warn("making the demo's folder tree", "err", err)
		}
	}
	deps.SandboxStatus = func(ctx context.Context) any { return refs.sandbox.status(ctx) }
	deps.Browse = newBrowser(cfg, browserSources{jobs: jobService, projects: refs.projects.service, fleet: fleetCache})
	// The nightly clean-up and the automatic backup are automation: the pause switch holds both
	// (DESIGN.md 6.13). Clean up now and Download backup are the human's and are not held.
	// The nightly run also closes Spaces settled jobs left open for a week (j_125 plan, step 11).
	cleanup := newRetention(live.config.get, db, journalLog, ctl.paused, func(ctx context.Context) {
		jobService.CloseStaleSpaces(ctx, jobs.StaleSpaceAge)
		jobService.CloseFinishedTabs(ctx)
	}, logger)
	if !cfg.Demo {
		go cleanup.RunNightly(ctx)
		// Tabs left by jobs that finished before this start (or while crowsnest was down).
		time.AfterFunc(2*time.Minute, func() {
			if ctx.Err() == nil && !ctl.paused() {
				jobService.CloseFinishedTabs(ctx)
			}
		})
		go backupScheduler{cfg: live.config.get, db: db, journal: journalLog, paused: ctl.paused, logger: logger}.run(ctx)
	}
	deps.Machines = &machines.Service{Store: db}
	deps.Tailscale = tsauth.New(tsauth.Options{Enabled: cfg.TailscaleAuth, KV: db, Port: cfg.Port})
	var serverRef atomic.Pointer[httpd.Server]
	tailnet, waitTailnet := startTailscaleServe(ctx, tailscaleServeWiring{cfg: cfg, db: db, journal: journalLog, server: serverRef.Load, addrs: early.Addrs(), logger: logger})
	defer waitTailnet() // the published address goes before crowsnest does
	deps.TailscaleServe = tailnet
	live.tsserve.Store(tailnet)
	deps.Stats = startStats(ctx, cfg, events, fleetCache, func() bool {
		server := serverRef.Load()
		return server != nil && server.OpenStreams() > 0
	}, logger)
	deps.Ops = &opsWiring{cfg: live.config.get, db: db, retention: cleanup, jobs: jobService, questions: refs.questions.Load,
		approvals: approvalService, orch: orchestrator, stats: deps.Stats}
	if !cfg.WebDev {
		deps.Web = web.Dist()
	}
	wireUpdates(ctx, &deps, logger, restart)
	server, err := httpd.New(deps)
	if err != nil {
		return err
	}
	serverRef.Store(server)
	server.Early, handedOver = early, true
	var readyOnce sync.Once
	server.OnListening = func(url string) {
		readyOnce.Do(func() { logReady(ctx, sys, []string{browsableBase(url)}, logger) })
	}
	return server.Run(ctx)
}

// connectHerdr returns the session's client and the herdr version. --demo gets the fake with the
// demo fleet, animated until ctx ends; otherwise the named session is connected to, and its server
// started (detached, never stopped by crowsnest) if nothing answers.
func connectHerdr(ctx context.Context, cfg config.Config, logger *slog.Logger) (herdr.Client, string, error) {
	if cfg.Demo {
		demo := fake.NewDemo()
		if err := demo.EnableTranscripts(claudeConfigDir(cfg), 0); err != nil {
			return nil, "", fmt.Errorf("writing the demo transcripts: %w", err)
		}
		go demo.Run(ctx, fake.DefaultDemoStep)
		logger.Info("demo mode: using the in-memory herdr with a scripted fleet", "herdr_version", fake.Version)
		return demo, fake.Version, nil
	}
	if err := herdr.ValidateSessionName(cfg.Session, cfg.AllowDefaultSession); err != nil {
		return nil, "", err
	}
	// herdr may be missing or slow to start: serve comes up anyway and connects in the
	// background, so the app can explain and things start once herdr is there (DESIGN.md 3.4).
	lazy := herdr.NewLazy()
	go lazy.Connect(ctx, herdr.SessionOptions{
		Environ: connect.Environ(cfg.StateDir), Name: cfg.Session, AllowDefault: cfg.AllowDefaultSession, LogDir: cfg.StateDir, Logger: logger,
	}, func(session *herdr.Session) {
		logger.Info("connected to herdr", "session", session.Name, "socket", session.SocketPath,
			"herdr_version", session.Pong.Version, "protocol", session.Pong.Protocol, "started", session.Started)
		if session.Pong.Protocol != herdr.ProtocolVersion {
			logger.Warn("herdr speaks a different protocol than crowsnest was built for; some features may misbehave",
				"herdr_protocol", session.Pong.Protocol, "expected", herdr.ProtocolVersion)
		}
	})
	return lazy, "", nil
}

// terminals picks the bridges behind the terminal routes. --demo gets the built-in toy: the fake
// herdr has no terminals, and a demo instance must never hand out a real shell.
func terminals(cfg config.Config) term.Launcher {
	if cfg.Demo {
		return term.DemoLauncher{}
	}
	return term.HerdrLauncher{Session: cfg.Session, ClientStateDir: cfg.TerminalClientStateDir()}
}

// cleanSessions deletes expired sessions every hour until ctx ends.
func cleanSessions(ctx context.Context, service *auth.Service, logger *slog.Logger) {
	ticker := time.NewTicker(sessionCleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if removed, err := service.Cleanup(ctx); err != nil {
				logger.Warn("cleaning up sessions", "err", err)
			} else if removed > 0 {
				logger.Info("removed expired sessions", "count", removed)
			}
		}
	}
}

// spaceRefs tells the fleet which workspaces are crowsnest's and what for (the Space tree,
// DESIGN.md 12.12), from what the layout keeper's last pass found.
func spaceRefs(keeper *layout.Keeper) func() []fleet.SpaceRef {
	kinds := map[layout.Kind]fleet.SpaceKind{layout.KindOrchestrator: fleet.SpaceHome, layout.KindProject: fleet.SpaceProject, layout.KindJob: fleet.SpaceJob}
	return func() []fleet.SpaceRef {
		var refs []fleet.SpaceRef
		for _, space := range keeper.OpenSpaces() {
			if kind, ok := kinds[space.Kind]; ok {
				refs = append(refs, fleet.SpaceRef{ID: space.ID, Kind: kind, ProjectID: space.ProjectID, JobID: space.JobID})
			}
		}
		return refs
	}
}

// spaceTerminal is + Terminal (DESIGN.md 12.12): a shell tab in a Space's folder through the
// layout keeper, never in a pane crowsnest minted an agent token for.
func spaceTerminal(keeper *layout.Keeper, identity *agentid.Registry) func(context.Context, string) (httpd.SpaceTerminal, error) {
	return func(ctx context.Context, workspaceID string) (httpd.SpaceTerminal, error) {
		opened, err := keeper.OpenTerminal(ctx, workspaceID, identity.HasPane)
		if errors.Is(err, layout.ErrNoSpace) {
			return httpd.SpaceTerminal{}, httpd.ErrNoSpace
		}
		return httpd.SpaceTerminal{PaneID: opened.PaneID, TabID: opened.TabID, Label: opened.Label, Reused: opened.Reused}, err
	}
}

// transcriptFound tells the fleet whether a Claude conversation's transcript is on disk
// (fleet.Options.TranscriptFound), for agents crowsnest did not start. A transcript found stays
// found; one not found is looked for again after a while, not on every poll of the fleet.
func transcriptFound(configDir string) func(cwd, sessionID string) bool {
	if configDir == "" {
		return nil
	}
	const retry = 30 * time.Second
	var mu sync.Mutex
	found := map[string]bool{}
	missedAt := map[string]time.Time{}
	return func(cwd, sessionID string) bool {
		key := cwd + "\x00" + sessionID
		mu.Lock()
		if found[key] || time.Since(missedAt[key]) < retry {
			ok := found[key]
			mu.Unlock()
			return ok
		}
		mu.Unlock()
		_, err := transcript.Locate(configDir, cwd, sessionID)
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			found[key] = true
			delete(missedAt, key)
			return true
		}
		missedAt[key] = time.Now()
		return false
	}
}
