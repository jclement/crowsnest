// Package httpd is crowsnest's HTTP server: routing, the security middleware (host, origin,
// auth, headers, request log), the JSON API, the SSE event stream and the embedded SPA.
//
// Request flow, outermost first: request log → security headers → host check → origin check →
// route. Authentication is applied per route, because /health and /auth/login must answer a
// browser that has no session yet. DESIGN.md section 4 is the specification for every check.
package httpd

import (
	"context"
	"errors"
	"fmt"
	"github.com/jclement/crowsnest/internal/agentnames"
	"github.com/jclement/crowsnest/internal/connect"
	"github.com/jclement/crowsnest/internal/machines"
	"github.com/jclement/crowsnest/internal/tsauth"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jclement/crowsnest/internal/approvals"
	"github.com/jclement/crowsnest/internal/attach"
	"github.com/jclement/crowsnest/internal/attention"
	"github.com/jclement/crowsnest/internal/auth"
	"github.com/jclement/crowsnest/internal/browse"
	"github.com/jclement/crowsnest/internal/changes"
	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/digest"
	"github.com/jclement/crowsnest/internal/engines"
	"github.com/jclement/crowsnest/internal/fleet"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/instructions"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/pages"
	"github.com/jclement/crowsnest/internal/pause"
	"github.com/jclement/crowsnest/internal/presence"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/push"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/ratelimit"
	"github.com/jclement/crowsnest/internal/schedule"
	"github.com/jclement/crowsnest/internal/setup"
	"github.com/jclement/crowsnest/internal/spend"
	"github.com/jclement/crowsnest/internal/sysstat"
	"github.com/jclement/crowsnest/internal/term"
	"github.com/jclement/crowsnest/internal/throttle"
	"github.com/jclement/crowsnest/internal/transcript"
	"github.com/jclement/crowsnest/internal/update"
	"github.com/jclement/crowsnest/internal/voice"
)

const (
	// DefaultHeartbeat is how often an idle SSE stream sends a heartbeat event. Under the
	// common 30-60 s proxy idle timeouts, and often enough for the UI to notice a dead link.
	DefaultHeartbeat = 20 * time.Second
	// shutdownGrace is how long in-flight requests get to finish on SIGINT/SIGTERM.
	shutdownGrace = 10 * time.Second
	// readHeaderTimeout bounds slow-loris header dribbling.
	readHeaderTimeout = 10 * time.Second
)

// Deps are the server's collaborators. Config, Auth, Hub and Logger are required.
type Deps struct {
	Connect *connect.Broker
	Clients fs.FS
	// SandboxStatus is the read-only sandbox detection (DESIGN.md 25.2); nil without sbx.
	SandboxStatus func(ctx context.Context) any
	Config        config.Config
	Auth          *auth.Service
	Hub           *hub.Hub
	Logger        *slog.Logger
	Version       string
	// Web is the built SPA (the contents of web/dist, index.html at its root). Nil is allowed
	// only with Config.WebDev, when Vite serves the UI.
	Web fs.FS
	// Heartbeat overrides DefaultHeartbeat; tests shorten it.
	Heartbeat time.Duration

	// Herdr is the session's client and Fleet its cached view. Either may be nil (tests of
	// other routes); the routes that need them then answer 503.
	Herdr        herdr.Client
	Fleet        *fleet.Cache
	HerdrVersion string // reported by /auth/me

	// Terminals builds the bridges behind /term/tui and /term/pane/{id}: herdr's, or the demo's
	// toy. Nil: both routes answer 503.
	Terminals term.Launcher
	// TermQueueBytes overrides DefaultTermQueueBytes; tests shrink it.
	TermQueueBytes int
	// MaxTerminals overrides DefaultMaxTerminals, the cap on open terminal sockets.
	MaxTerminals int

	// Conversations serves /agents/{target}/messages and Orchestrator the /orchestrator routes
	// (M4). Either may be nil; their routes then answer 503.
	Conversations *transcript.Manager
	Orchestrator  *orch.Orchestrator

	// Questions serves the Inbox's /questions routes (M6). Nil: they answer 503.
	Questions *questions.Service

	// Jobs serves /jobs, /roles and /dirs (M7). Nil: they answer 503.
	Jobs *jobs.Service
	// Browse serves the folder picker's /browse routes (DESIGN.md 4.23). Nil: they answer 503.
	Browse *browse.Service
	// Voice is talk mode (M11). Nil (tests): every /voice route answers 404. Otherwise the
	// /voice routes answer 404 while it has no key (voice.Service.Enabled), except /voice/key.
	Voice *voice.Service
	// Journal is read by GET /journal and written for prompts and answers sent from the web
	// app (M8). Nil: an empty journal, nothing recorded.
	Journal *journal.Journal
	// Poker serves POST /orchestrator/poke (M8). Nil: it answers 503.
	Poker *orch.Poker
	// Push serves the /push routes (Web Push, 8.5). Nil: they answer 503.
	Push *push.Service
	// Projects serves /projects and Leads the lead actions (DESIGN.md 21). Nil: 503.
	Projects *projects.Service
	Leads    *projects.Leads
	// FolderTrust records the agents' own folder-trust answer for a project folder the human
	// chose (DESIGN.md 8.2.1) and reads whether a folder is trusted. Nil: neither is offered.
	FolderTrust FolderTrust
	// Engines answers GET /engines with this machine's facts (installed, Codex's models). Nil: the
	// table without them.
	Engines *engines.Catalog
	// Schedule serves /schedule (scheduled tasks, 7.8). Nil: those routes answer 503.
	Schedule *schedule.Service
	// Spend serves /spend and /spend/summary (7.11). Nil: they answer 503.
	Spend *spend.Meter
	// Tender serves /orchestrator/context and /orchestrator/compact (7.9). Nil: 503.
	Tender *orch.Tender
	// Attachments stores pasted and dropped files and hands them to agents (8.6); AttachLayout
	// says where each agent's copies go. Nil: the routes answer 503 and sends refuse files.
	Attachments  *attach.Service
	AttachLayout attach.Layout
	// Handoffs redeems the browser opener's one-time setup ids (GET /setup/open/{id}, setup mode
	// only). Nil: those requests land on the plain setup page.
	Handoffs interface {
		Redeem(id string) (string, bool)
	}
	// Setup makes this the locked first-run server (setup.go): only /health, the setup
	// endpoints and the web app's files, nothing else. Nil for the normal server.
	Setup *setup.Service
	// Names stores an instance name chosen in the Account sheet. Nil: it cannot be changed.
	Names NameStore
	// AgentNames keeps the names given to agents (agent_names.go). Nil: none, and none can be set.
	AgentNames agentnames.KV
	// Approvals serves /approvals (tool-call approvals, 8.7). Nil: those routes answer 503.
	Approvals *approvals.Service
	// Actions redeems the single-use tokens behind a notification's buttons (POST /push/action,
	// 8.7). Nil: that route answers 503.
	Actions ActionRedeemer
	// Updater is self-update (16.1): /health reports what it found, POST /admin/update applies
	// it. Nil (dev builds, --demo, containers): update_available stays false and the route
	// answers 409 with the reason.
	Updater Updater
	// Install is how this crowsnest is updated, for /health (the app's update card). Zero under
	// --demo, where the card offers nothing.
	Install update.Install
	// System serves /system, /settings and /onboarding (doctor, Settings, the first run). Nil:
	// they answer 503.
	System System
	// OpenShell opens a plain shell pane for the checklist's fix commands. Nil: 503.
	OpenShell ShellOpener
	// ShellPane finds or opens the plain shell's pane (More → Terminal, GET /term/shell). It may
	// return a pane id with an error when the shell opened but could not be recorded. Nil: 503.
	ShellPane func(ctx context.Context) (string, error)
	// SpaceTerminal opens or reuses a shell tab in a Space's folder (+ Terminal, POST
	// /spaces/{id}/terminal, DESIGN.md 12.12). Nil: 503.
	SpaceTerminal func(ctx context.Context, workspaceID string) (SpaceTerminal, error)
	CloseTerminal func(ctx context.Context, tabID, paneID string) (bool, error)
	// AdoptSpace makes a Space crowsnest did not make a new project's own (Make a project,
	// layout.Keeper.AdoptSpace). Nil: a create's workspace_id is answered with a note.
	AdoptSpace func(ctx context.Context, workspaceID string, projectID int64) error
	// ProjectSpaces lists and closes a project's own Spaces (Close project, project_close.go). Nil: 503.
	ProjectSpaces ProjectSpaces
	// HerdrVersionNow, when set, reports herdr's version now (it may connect after start);
	// HerdrVersion is used otherwise.
	HerdrVersionNow func() string
	// Stats serves /system/stats (the header's machine strip); Processes measures agents'
	// process trees for /system/agents. Nil: those answer 503 and an empty list.
	Stats     *sysstat.Sampler
	Processes *sysstat.Processes
	// Instructions serves /instructions and /agents-instructions (DESIGN.md 21.3). Nil: 503.
	Instructions *instructions.Service
	// Attention serves /attention and /now (the one queue of what needs the human, DESIGN.md
	// 22); Now says where the Now view's rows and "since you left" are read from. Nil: 503.
	Attention *attention.Service
	Now       NowSources
	// Landing, throttling, the pause, presence and the digest (DESIGN.md 6.11 to 6.14, 7.12).
	// Each may be nil; its routes then answer 503.
	Pause    *pause.Switch
	Throttle *throttle.Throttle
	Presence *presence.Service
	Digest   *digest.Service
	// HeavyDir is the instance's heavy directory (<state>/heavy); HeavyDeferred names an outside
	// `heavy` that `crowsnest heavy` hands commands to ("" when none).
	HeavyDir      string
	HeavyDeferred string
	// Ops serves backups, storage, the update notice and the summary (ops.go). Nil: 503.
	Ops Ops
	// Machines mints scoped tokens and keeps the machine list (DESIGN.md 4.21). Nil: 503.
	Machines *machines.Service
	// Tailscale is sign in with Tailscale (DESIGN.md 4.20). Nil: off.
	Tailscale *tsauth.Gate
	// TailscaleServe publishes crowsnest to the tailnet (DESIGN.md 3.5.1, tsserve.go). Nil: 503.
	TailscaleServe TailscaleServe
	// Changes is the live diff and its viewed marks (DESIGN.md 6.21). Nil: those routes answer
	// 503. (Its Land gate is wired into the jobs service, SetViewedGate.) DemoTouch makes a
	// --demo job edit a file at once (the e2e's handle on "the file changes").
	Changes   *changes.Service
	DemoTouch func(ctx context.Context, jobID string) error
	// Pages serves what agents published (DESIGN.md 24, pages.go). Nil: 503.
	Pages *pages.Service
	// DemoPublish makes the --demo's agent publish its page again, or html when it is given (the
	// e2e's handles on a second version and on a hostile page). Nil outside --demo.
	DemoPublish func(ctx context.Context, html string) error
	// RequireViewed reports Settings' "Require all files viewed before Land" now (live); the
	// Review tab names unsent diff comments in Land's confirmation when it is on. Nil: off.
	RequireViewed func() bool
}

// ActionRedeemer spends a notification's action token (internal/actions.Tokens).
type ActionRedeemer interface {
	Redeem(ctx context.Context, token, action string) (string, error)
}

// Server is the HTTP server. Build it with New, then call Run.
type Server struct {
	deps  Deps
	hosts hostSet
	// addedHosts are names AllowHost added after start (the MagicDNS name, DESIGN.md 3.5.1).
	addedHosts sync.Map
	handler    http.Handler
	heartbeat  time.Duration
	// closing holds the ids of the projects being closed now (project_close.go).
	closing sync.Map
	// sseWriteTimeout is sseWriteTimeout unless a test shortens it.
	sseWriteTimeout time.Duration
	// openStreams counts SSE handlers still running, so tests can see one return.
	openStreams atomic.Int32
	// loginBodyTimeout is loginBodyTimeout unless a test shortens it.
	loginBodyTimeout time.Duration
	// dialogSettle is dialogSettle unless a test shortens it: how long a dialog answer waits to
	// see the dialog go (agents.go).
	dialogSettle time.Duration
	// terminalSlots holds one token per open terminal socket (R1 I5).
	terminalSlots chan struct{}
	// pushTests limits POST /push/test (internal/httpd/push.go).
	pushTests *ratelimit.Limiter
	// updating is held while POST /admin/update works, and for good once it has (update.go).
	updating atomic.Bool
	// commentSends remembers recent comment sends by the browser's id (comments.go, R9-C5).
	commentSends sendResults
	// jobCreates remembers job creates by the browser's Idempotency-Key (job_once.go, R11 N-B4).
	jobCreates jobCreates
	// pageGrants are the capability URLs of HTML pages being read (pages.go).
	pageGrants pageGrants

	// stopping is closed when shutdown begins, so long-lived SSE handlers return promptly
	// instead of holding Shutdown open until its grace period runs out.
	stopping     chan struct{}
	stoppingOnce sync.Once

	// name is the instance name once the Account sheet has changed it (nil: Config.Name).
	name atomic.Pointer[string]
	// color is the highlight colour once the Account sheet has changed it (nil: Config.Color).
	color atomic.Pointer[string]
	// OnListening, when set, is called with each listener's URL once it is bound: serve prints
	// the setup link from it, with the real port.
	OnListening func(url string)
	// Prebound are listeners serve bound early (Bind); Run serves them instead of binding.
	Prebound []net.Listener
	// Early is serve's early-bound listeners already answering (ServeEarly): Run hands it the
	// real handler instead of binding.
	Early *Early
}

// New wires the routes and middleware.
func New(deps Deps) (*Server, error) {
	if deps.Auth == nil || deps.Hub == nil || deps.Logger == nil {
		return nil, errors.New("httpd: Auth, Hub and Logger are required")
	}
	if deps.Web == nil && !deps.Config.WebDev {
		return nil, errors.New("httpd: no web assets; build them (mise run build) or run with --web-dev")
	}
	server := &Server{
		deps:      deps,
		hosts:     newHostSet(deps.Config.HostNames),
		heartbeat: deps.Heartbeat,
		stopping:  make(chan struct{}),

		sseWriteTimeout:  sseWriteTimeout,
		loginBodyTimeout: loginBodyTimeout,
		dialogSettle:     dialogSettle,
	}
	if server.heartbeat <= 0 {
		server.heartbeat = DefaultHeartbeat
	}
	maxTerminals := deps.MaxTerminals
	if maxTerminals <= 0 {
		maxTerminals = DefaultMaxTerminals
	}
	server.terminalSlots = make(chan struct{}, maxTerminals)
	server.pushTests = ratelimit.New(testBurst, testRefill, nil)
	server.handler = server.middleware(server.routes())
	return server, nil
}

// Handler is the full handler with middleware, for tests and for Run.
func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) routes() http.Handler {
	if s.deps.Setup != nil {
		return s.setupRoutes()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.Handle("POST /api/v1/admin/update", s.requireAuth(http.HandlerFunc(s.handleAdminUpdate)))
	mux.Handle("POST /api/v1/admin/update/check", s.requireAuth(http.HandlerFunc(s.handleUpdateCheck)))
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.Handle("GET /api/v1/auth/me", s.requireAuth(http.HandlerFunc(s.handleMe)))
	mux.HandleFunc("GET /api/v1/setup", s.handleSetupInfo)
	mux.HandleFunc("POST /api/v1/setup", s.handleSetup)
	s.registerAccountRoutes(mux)
	mux.Handle("GET /api/v1/events", s.requireAuth(http.HandlerFunc(s.handleEvents)))
	mux.Handle("GET /api/v1/fleet", s.requireAuth(http.HandlerFunc(s.handleFleet)))
	mux.Handle("GET /api/v1/agents/{target}/screen", s.requireAuth(http.HandlerFunc(s.handleScreen)))
	mux.Handle("POST /api/v1/agents/{target}/keys", s.requireAuth(http.HandlerFunc(s.handleKeys)))
	mux.Handle("POST /api/v1/agents/{target}/end", s.requireAuth(http.HandlerFunc(s.handleEndAgent)))
	s.registerConversationRoutes(mux)
	s.registerQuestionRoutes(mux)
	s.registerJobRoutes(mux)
	s.registerBrowseRoutes(mux)
	s.registerLandingRoutes(mux)
	s.registerTidyRoutes(mux)
	s.registerChangesRoutes(mux)
	s.registerAcceptRoutes(mux)
	s.registerSandboxRoutes(mux)
	s.registerConnect(mux)
	s.registerJournalRoutes(mux)
	s.registerScheduleRoutes(mux)
	s.registerProjectRoutes(mux)
	s.registerProjectDeleteRoutes(mux)
	s.registerProjectCloseRoutes(mux)
	s.registerEngineRoutes(mux)
	s.registerVoiceRoutes(mux)
	s.registerPushRoutes(mux)
	s.registerSpendRoutes(mux)
	s.registerAttachmentRoutes(mux)
	s.registerInstructionRoutes(mux)
	s.registerApprovalRoutes(mux)
	s.registerApprovalRuleRoutes(mux)
	s.registerSystemRoutes(mux)
	s.registerTailscaleServeRoutes(mux)
	s.registerStatsRoutes(mux)
	s.registerAttentionRoutes(mux)
	s.registerPageRoutes(mux)
	mux.Handle("GET /api/v1/term/tui", s.requireAuth(http.HandlerFunc(s.handleTermTUI)))
	mux.Handle("GET /api/v1/term/pane/{pane_id}", s.requireAuth(http.HandlerFunc(s.handleTermPane)))
	mux.Handle("GET /api/v1/term/shell", s.requireAuth(http.HandlerFunc(s.handleTermShell)))
	s.registerAgentNameRoutes(mux)
	mux.Handle("POST /api/v1/spaces/{id}/terminal", s.requireAuth(http.HandlerFunc(s.handleSpaceTerminal)))
	mux.Handle("POST /api/v1/tabs/{tab}/close", s.requireAuth(http.HandlerFunc(s.handleCloseTerminal)))
	mux.Handle("POST /api/v1/projects/{ref}/lead-tabs/{tab}/close", s.requireAuth(http.HandlerFunc(s.handleCloseDuplicateLead)))
	s.registerOpsRoutes(mux)
	mux.HandleFunc("/api/", s.handleAPINotFound)
	mux.Handle("/", s.spaHandler())
	return mux
}

// middleware wraps the router in the checks every request passes, outermost first.
func (s *Server) middleware(next http.Handler) http.Handler {
	next = s.withPageContent(next)
	next = s.checkOrigin(next)
	next = s.checkHost(next)
	next = securityHeaders(next)
	return s.trustProxies(s.logRequests(next))
}

// ---- Running -----------------------------------------------------------------

// Run listens on every configured address and serves until ctx is cancelled, then shuts down
// gracefully. An optional listener (::1 from `localhost`) that fails to bind is logged and
// skipped; any other bind failure stops the server before it serves anything.
func (s *Server) Run(ctx context.Context) error {
	var httpServer *http.Server
	var errs chan error
	if s.Early != nil {
		// Already serving "starting" on the early listeners: from now on they get the real handler.
		httpServer, errs = s.Early.server, s.Early.errs
		httpServer.RegisterOnShutdown(s.beginShutdown)
		for _, listener := range s.Early.listeners {
			s.announce(listener)
		}
		handler := s.handler
		s.Early.handler.Store(&handler)
	} else {
		listeners, err := s.listen(ctx)
		if err != nil {
			return err
		}
		httpServer = newHTTPServer(s.handler, s.deps.Logger)
		httpServer.RegisterOnShutdown(s.beginShutdown)
		errs = make(chan error, len(listeners))
		for _, listener := range listeners {
			go func() { errs <- serveOn(httpServer, listener, s.deps.Config) }()
		}
	}
	select {
	case <-ctx.Done():
	case err := <-errs:
		s.closeAll(httpServer)
		return err
	}
	s.deps.Logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutting down: %w", err)
	}
	return nil
}

// Bind opens a listener on every address cfg names (skipping an optional one that cannot be
// bound) and returns them. serve calls it before the slow part of its start (R5: the start test
// reserved a port, then took seconds to bind it, and under a busy test suite another connection
// could take the port meanwhile), and hands the listeners to Server.Prebound; the port is held
// from then on, and a port in use is reported at once rather than after the whole start.
func Bind(ctx context.Context, cfg config.Config, logger *slog.Logger) ([]net.Listener, error) {
	var listeners []net.Listener
	var listenConfig net.ListenConfig
	for _, target := range cfg.Listeners {
		listener, err := listenConfig.Listen(ctx, "tcp", target.Addr.String())
		if err != nil && target.Optional {
			logger.Warn("skipping optional listen address", "addr", target.Addr.String(), "err", err)
			continue
		}
		if err != nil {
			for _, open := range listeners {
				_ = open.Close()
			}
			if errors.Is(err, syscall.EADDRINUSE) {
				return nil, fmt.Errorf("port %d is already in use on %s (from --bind %s): another program (or another crowsnest) has it. "+
					"Stop it, or run on another port: `crowsnest --port %d` (or CROWSNEST_PORT). `crowsnest doctor` says who answers there",
					target.Addr.Port(), target.Addr.Addr(), target.Source, target.Addr.Port()+1)
			}
			return nil, fmt.Errorf("listening on %s (from --bind %s): %w", target.Addr, target.Source, err)
		}
		listeners = append(listeners, listener)
	}
	if len(listeners) == 0 {
		return nil, errors.New("no address could be bound; check --bind")
	}
	return listeners, nil
}

// newHTTPServer is the http.Server every listener is served by.
func newHTTPServer(handler http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
}

// Early is serve's listeners, bound before the slow part of its start and answering at once:
// until Run hands it the real handler, every request gets 503 with Retry-After (DESIGN.md 4.10).
// Before this, a request that reached a crowsnest still starting sat in the kernel's accept queue
// with nothing to answer it, for as long as the start took.
type Early struct {
	listeners []net.Listener
	server    *http.Server
	handler   atomic.Pointer[http.Handler]
	errs      chan error
}

// ServeEarly binds every address cfg names (Bind) and serves them at once with the "starting"
// answer. Close it if the start fails before Run takes it over.
func ServeEarly(ctx context.Context, cfg config.Config, logger *slog.Logger) (*Early, error) {
	raw, err := Bind(ctx, cfg, logger)
	if err != nil {
		return nil, err
	}
	early := &Early{errs: make(chan error, len(raw))}
	early.server = newHTTPServer(http.HandlerFunc(early.serveHTTP), logger)
	limiter := newConnLimiter(maxConnections, maxConnectionsPerPeer)
	for _, listener := range raw {
		wrapped := limiter.wrap(listener)
		early.listeners = append(early.listeners, wrapped)
		go func() { early.errs <- serveOn(early.server, wrapped, cfg) }()
	}
	return early, nil
}

func (e *Early) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if handler := e.handler.Load(); handler != nil {
		(*handler).ServeHTTP(w, r)
		return
	}
	serveStarting(w, r)
}

// Addrs are the early listeners' bound addresses (the real port when --port 0).
func (e *Early) Addrs() []net.Addr {
	addrs := make([]net.Addr, 0, len(e.listeners))
	for _, listener := range e.listeners {
		addrs = append(addrs, listener.Addr())
	}
	return addrs
}

// Close stops serving the early listeners (a start that failed before Run).
func (e *Early) Close() { _ = e.server.Close() }

// serveStarting is the answer while crowsnest starts: 503 with Retry-After, JSON for the API and
// a page that reloads itself for anything else. Nothing is held open.
func serveStarting(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("Retry-After", "1")
	header.Set("Cache-Control", "no-store")
	header.Set("Connection", "close")
	if strings.HasPrefix(r.URL.Path, "/api/") {
		header.Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"code":"STARTING","message":"crowsnest is starting; try again in a moment"}}`)
		return
	}
	header.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><meta http-equiv="refresh" content="1"><title>crowsnest</title><p>crowsnest is starting…</p>`)
}

// announce logs a listener and reports it to OnListening.
func (s *Server) announce(listener net.Listener) {
	s.deps.Logger.Info("listening", "url", s.urlFor(listener.Addr()))
	if s.OnListening != nil {
		s.OnListening(s.urlFor(listener.Addr()))
	}
}

// listen returns the listeners Run serves: Prebound when serve bound them already, else freshly
// bound ones; each is wrapped in the connection limiter, logged and reported to OnListening.
func (s *Server) listen(ctx context.Context) ([]net.Listener, error) {
	raw := s.Prebound
	if raw == nil {
		var err error
		if raw, err = Bind(ctx, s.deps.Config, s.deps.Logger); err != nil {
			return nil, err
		}
	}
	limiter := newConnLimiter(maxConnections, maxConnectionsPerPeer)
	listeners := make([]net.Listener, 0, len(raw))
	for _, listener := range raw {
		listeners = append(listeners, limiter.wrap(listener))
		s.announce(listener)
	}
	return listeners, nil
}

func serveOn(httpServer *http.Server, listener net.Listener, cfg config.Config) error {
	var err error
	if cfg.TLS() {
		err = httpServer.ServeTLS(listener, cfg.TLSCert, cfg.TLSKey)
	} else {
		err = httpServer.Serve(listener)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) closeAll(httpServer *http.Server) {
	s.beginShutdown()
	_ = httpServer.Close()
}

func (s *Server) beginShutdown() {
	s.stoppingOnce.Do(func() { close(s.stopping) })
}

func (s *Server) urlFor(addr net.Addr) string {
	scheme := "http"
	if s.deps.Config.TLS() {
		scheme = "https"
	}
	return scheme + "://" + addr.String()
}
