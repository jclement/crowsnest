// `crowsnest service`: run crowsnest at login and after a crash, as this user (DESIGN.md 16.2).
// The files and the service managers are internal/service's. This file decides what the service
// starts with (the flags given to install, and part of this shell's environment), checks that the
// result would start, and refuses to compete with a crowsnest that already runs.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/doctor"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/service"
)

const (
	// serviceLogName is the LaunchAgent's log, in the session's state directory.
	serviceLogName = "service.log"
	// serviceStartTimeout is how long install waits for the new service to answer.
	serviceStartTimeout = 30 * time.Second
	serviceStartPoll    = 500 * time.Millisecond
	defaultLogLines     = 100
)

// serviceDeps is the outside world, injected so that no test reaches a real service manager.
type serviceDeps struct {
	goos, home, user string
	uid              int
	environ          []string
	inContainer      bool
	run              service.Runner
	// stream runs a command with its output going to out, until it ends or ctx does.
	stream     func(ctx context.Context, out io.Writer, command []string) error
	binary     func() (string, error)
	executable func(path string) bool
	live       func(ctx context.Context, socket string) *doctor.Live
	listen     func(addr string) error
	healthy    func(ctx context.Context, cfg config.Config) error
	sleep      func(time.Duration)
}

func realServiceDeps() serviceDeps {
	home, _ := os.UserHomeDir()
	name := os.Getenv("USER")
	if current, err := user.Current(); err == nil {
		name = current.Username
	}
	return serviceDeps{
		goos: runtime.GOOS, home: home, user: name, uid: os.Getuid(), environ: os.Environ(), inContainer: doctor.InContainer(),
		run: func(ctx context.Context, name string, args ...string) (string, error) {
			cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // launchctl, systemctl or loginctl
			cmd.Env = herdr.ScrubEnv(os.Environ())
			output, err := cmd.CombinedOutput()
			return string(output), err
		},
		stream: func(ctx context.Context, out io.Writer, command []string) error {
			cmd := exec.CommandContext(ctx, command[0], command[1:]...) //nolint:gosec // tail or journalctl
			cmd.Env, cmd.Stdout, cmd.Stderr = herdr.ScrubEnv(os.Environ()), out, out
			return cmd.Run()
		},
		binary: func() (string, error) {
			path, err := os.Executable()
			if err != nil {
				return "", fmt.Errorf("finding the running binary: %w", err)
			}
			return service.StableBinary(service.BinaryLookup{Executable: path, LookPath: exec.LookPath, EvalSymlinks: filepath.EvalSymlinks})
		},
		executable: func(path string) bool {
			info, err := os.Stat(path)
			return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
		},
		live:   askLive,
		listen: doctor.TryListen,
		healthy: func(ctx context.Context, cfg config.Config) error {
			return checkHealth(ctx, io.Discard, cfg, false)
		},
		sleep: time.Sleep,
	}
}

func (d serviceDeps) manager(session string) service.Manager {
	return service.Manager{GOOS: d.goos, Home: d.home, User: d.user, UID: d.uid, Session: session, Run: d.run, Sleep: d.sleep}
}

// supported refuses where there is no per-user service to run.
func (d serviceDeps) supported() error {
	switch {
	case d.inContainer:
		return errors.New("this is a container: let its restart policy keep crowsnest running")
	case d.manager("").Kind() == "":
		return fmt.Errorf("crowsnest service works on macOS (launchd) and Linux (systemd), not on %s", d.goos)
	case d.uid == 0:
		return errors.New("the service belongs to one user and needs no root: run this as yourself, without sudo")
	}
	return nil
}

// ---- The commands ------------------------------------------------------------

func newServiceCommand(deps serviceDeps) *cobra.Command {
	command := &cobra.Command{
		Use:   "service",
		Short: "Run crowsnest at login and after a crash (launchd or systemd, no root)",
		Long: "Installs crowsnest as a service of your own user: a LaunchAgent on macOS, a systemd\n" +
			"user unit on Linux. Each herdr session has its own service: pass --session to act on\n" +
			"another. herdr and its agents keep running when the service stops or restarts.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
		PersistentPreRunE: func(*cobra.Command, []string) error {
			return deps.supported()
		},
	}
	// simple is a subcommand that acts on the service of the session in effect.
	simple := func(use, short string, run func(cmd *cobra.Command, target serviceTarget) error) *cobra.Command {
		return &cobra.Command{Use: use, Short: short, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			target, err := deps.target(cmd)
			if err != nil {
				return err
			}
			return run(cmd, target)
		}}
	}
	command.AddCommand(
		newServiceInstallCommand(deps),
		simple("uninstall", "Stop the service and remove it (herdr and its agents keep running)", deps.uninstall),
		simple("status", "Show the service, its command and its environment (exit 1 when it is not running)", deps.status),
		simple("start", "Start the installed service", deps.start),
		simple("stop", "Stop the service until the next start or login", deps.stop),
		simple("restart", "Restart the service, for example after brew upgrade", deps.restart),
		newServiceLogsCommand(deps),
	)
	return command
}

func newServiceInstallCommand(deps serviceDeps) *cobra.Command {
	var dryRun bool
	var extra []string
	command := &cobra.Command{
		Use:   "install",
		Short: "Install and start the service, or refresh it",
		Long: "Writes the service's file and starts it. The service starts with the flags given here\n" +
			"(none: as a bare `crowsnest serve`) and with a copy of part of this shell's\n" +
			"environment: PATH, locale, XDG directories, proxy settings, where the agents keep\n" +
			"their files, and crowsnest's own CROWSNEST_* options. Secrets are never copied; the\n" +
			"output names each one and where it goes instead. Run install again, with the same\n" +
			"flags, to refresh the copy. A running service is restarted.\n\n" +
			"Refused while a crowsnest started by hand serves the same session or port.",
		Example: "  crowsnest service install --bind tailnet\n" +
			"  crowsnest service install --dry-run\n" +
			"  crowsnest service install --env DOCKER_HOST",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return deps.install(cmd, extra, dryRun) },
	}
	command.Flags().BoolVar(&dryRun, "dry-run", false, "print the file and change nothing")
	command.Flags().StringSliceVar(&extra, "env", nil, "also copy this variable from this shell, by name (repeatable; never a secret)")
	return command
}

func newServiceLogsCommand(deps serviceDeps) *cobra.Command {
	var follow bool
	var lines int
	command := &cobra.Command{
		Use:   "logs",
		Short: "Show the service's log",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			target, err := deps.target(cmd)
			if err != nil {
				return err
			}
			logFile := filepath.Join(target.stateDir, serviceLogName)
			if spec, err := target.manager.Installed(); err == nil && spec.LogFile != "" {
				logFile = spec.LogFile // where it really logs, whatever this shell's XDG_STATE_HOME
			}
			return deps.stream(cmd.Context(), cmd.OutOrStdout(), target.manager.LogCommand(logFile, lines, follow))
		},
	}
	command.Flags().BoolVarP(&follow, "follow", "f", false, "keep showing new lines")
	command.Flags().IntVarP(&lines, "lines", "n", defaultLogLines, "how many lines to show")
	return command
}

// ---- install -----------------------------------------------------------------

// servicePlan is what install would do.
type servicePlan struct {
	manager  service.Manager
	spec     service.Spec
	cfg      config.Config
	captured service.Captured
}

func (d serviceDeps) install(cmd *cobra.Command, extra []string, dryRun bool) error {
	for _, name := range extra {
		if strings.Contains(name, "=") || service.LooksSecret(name) {
			return usageError{fmt.Errorf("--env %s: give the name of a variable set in this shell, and not a secret's", strings.SplitN(name, "=", 2)[0])}
		}
	}
	ctx, out := cmd.Context(), cmd.OutOrStdout()
	plan, err := d.plan(cmd, extra)
	if err != nil {
		return err
	}
	conflict := d.alreadyServing(ctx, plan)
	if dryRun {
		// Only the file goes to stdout, so it can be piped or compared.
		d.describe(cmd.ErrOrStderr(), plan)
		if conflict != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "\nNow, install would be refused: %v\n", conflict)
		}
		_, err := io.WriteString(out, plan.manager.Render(plan.spec))
		return err
	}
	if conflict != nil {
		return conflict
	}
	d.describe(out, plan)
	if err := privateDir(plan.cfg.StateDir); err != nil { // launchd does not create the log's directory
		return err
	}
	if err := plan.manager.Install(ctx, plan.spec); err != nil {
		return err
	}
	if err := d.waitHealthy(ctx, plan); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "\nInstalled and running. It starts at login.\nFirst run? `crowsnest service logs%s` shows the setup link.\n", sessionFlag(plan.spec.Session))
	writeLingering(out, plan.manager, plan.manager.Status(ctx))
	return nil
}

// plan works out the service's file, and loads the config as the service will see it, so a
// service that could not start is refused here rather than left restarting for ever.
func (d serviceDeps) plan(cmd *cobra.Command, extra []string) (servicePlan, error) {
	args, err := config.ServiceFlags(cmd.Flags())
	if err != nil {
		return servicePlan{}, usageError{err}
	}
	captured := service.Capture(service.CaptureOptions{
		GOOS: d.goos, Home: d.home, Environ: installerEnv(d.environ), Extra: extra,
		OptionEnv: config.AllEnvNames(), Withheld: config.SecretEnvNames(),
	})
	for i, item := range captured.Env {
		if captured.Env[i].Value, err = config.ServiceEnvValue(item.Name, item.Value); err != nil {
			return servicePlan{}, err
		}
	}
	cfg, err := loadConfigFrom(cmd.Context(), cmd.Flags(), func(name string) (string, bool) {
		return service.Value(captured.Env, name)
	})
	if err != nil {
		return servicePlan{}, fmt.Errorf("the service would not start: %w%s", err, withheldHint(captured.LeftOut))
	}
	if cfg.Demo || cfg.WebDev {
		return servicePlan{}, errors.New("the service runs the real crowsnest: leave out --demo and --web-dev (and CROWSNEST_DEMO, CROWSNEST_WEB_DEV)")
	}
	binary, err := d.binary()
	if err != nil {
		return servicePlan{}, err
	}
	spec := service.Spec{
		Session: cfg.Session, Binary: binary, Args: append([]string{"serve"}, args...),
		Env: captured.Env, LogFile: filepath.Join(cfg.StateDir, serviceLogName),
	}
	for _, text := range append([]string{spec.Binary, d.home}, spec.Args...) {
		if strings.ContainsAny(text, "\n\r\x00") {
			return servicePlan{}, fmt.Errorf("%q has a line break, which the service's file cannot hold", text)
		}
	}
	return servicePlan{manager: d.manager(cfg.Session), spec: spec, cfg: cfg, captured: captured}, nil
}

// installerEnv is this shell's environment without what is not the person's: an enclosing herdr
// pane's or Claude session's variables, and a crowsnest pane's own (its token among them).
func installerEnv(environ []string) []string {
	var out []string
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		ours := config.KnownEnv(name) || name == "CROWSNEST_HEAVY_DEFER"
		if ours || (!strings.HasPrefix(name, "CROWSNEST") && len(herdr.ScrubEnv([]string{entry})) > 0) {
			out = append(out, entry)
		}
	}
	return out
}

// withheldHint names crowsnest's own variables that were left out: the likely reason a config
// that works in this shell does not load for the service.
func withheldHint(left []service.LeftOut) string {
	var lines []string
	for _, item := range left {
		if key := config.EnvConfigKey(item.Name); key != "" {
			lines = append(lines, fmt.Sprintf("\n  %s is not copied (%s): set `%s` in config.yaml, or pass --%s to install", item.Name, item.Reason, key, key))
		}
	}
	return strings.Join(lines, "")
}

// alreadyServing refuses when another crowsnest serves the session, or anything has the port.
// The service itself may do both: install then refreshes it. It never stops what it finds.
func (d serviceDeps) alreadyServing(ctx context.Context, plan servicePlan) error {
	status := plan.manager.Status(ctx)
	if live := d.live(ctx, agentSocketPath(plan.cfg)); live != nil {
		if status.Running && live.Supervised == status.Kind {
			return nil
		}
		return byHandError(plan.cfg.Session)
	}
	if status.Running {
		return nil // starting, or waiting for first-run setup: the port is its own
	}
	for _, listener := range plan.cfg.Listeners {
		err := d.listen(listener.Addr.String())
		if err == nil || listener.Optional && !strings.Contains(err.Error(), "in use") {
			continue // free, or ::1 on a machine without IPv6
		}
		return fmt.Errorf("cannot listen on %s (%w): stop what uses it (another crowsnest? `crowsnest doctor` can tell), or give the service another --port", listener.Addr, err)
	}
	return nil
}

func byHandError(session string) error {
	return fmt.Errorf("a crowsnest that is not this service already serves the herdr session %q. "+
		"Stop it first (Ctrl+C where it runs; herdr and its agents keep running) and run this again, or choose another --session and --port", session)
}

// waitHealthy waits until the new service runs and answers. Started is not enough: one that
// fails at start is running for a moment each time it is tried.
func (d serviceDeps) waitHealthy(ctx context.Context, plan servicePlan) error {
	err := errors.New("it is not running")
	for waited := time.Duration(0); waited < serviceStartTimeout && ctx.Err() == nil; waited += serviceStartPoll {
		if err = d.healthy(ctx, plan.cfg); err == nil && plan.manager.Status(ctx).Running {
			return nil
		}
		d.sleep(serviceStartPoll)
	}
	flag := sessionFlag(plan.spec.Session)
	return fmt.Errorf("the service is installed but did not answer within %s (%w). `crowsnest service logs%s` says why; it keeps trying until `crowsnest service stop%s` or `uninstall%s`",
		serviceStartTimeout, err, flag, flag, flag)
}

// sessionFlag is what a suggested command needs to reach the same service.
func sessionFlag(session string) string {
	if session == config.DefaultSession {
		return ""
	}
	return " --session " + session
}

// ---- What install and status print -------------------------------------------

// describe shows what the service will run and with what, before anything is written.
func (d serviceDeps) describe(out io.Writer, plan servicePlan) {
	_, _ = fmt.Fprintf(out, "Service: %s (%s)\nFile:    %s\n", plan.manager.Name(), plan.manager.Kind(), plan.manager.File())
	d.writeSpec(out, plan.spec)
	for _, warning := range plan.cfg.Warnings {
		_, _ = fmt.Fprintf(out, "Warning: %s\n", warning)
	}
	if len(plan.captured.LeftOut) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "\nNot copied:")
	others := false
	for _, item := range plan.captured.LeftOut {
		where := ""
		if key := config.EnvConfigKey(item.Name); key != "" {
			where = fmt.Sprintf(". Set `%s` in config.yaml instead", key)
		} else {
			others = true
		}
		_, _ = fmt.Fprintf(out, "  %s: %s%s\n", item.Name, item.Reason, where)
	}
	if others {
		_, _ = fmt.Fprintln(out, "crowsnest does not read the ones without a setting. If an agent needs one, use that tool's own\nsign-in or config file.")
	}
}

// writeSpec prints the command, the environment, and the programs its PATH finds.
func (d serviceDeps) writeSpec(out io.Writer, spec service.Spec) {
	_, _ = fmt.Fprintf(out, "Command: %s\n\nEnvironment, copied from the shell that ran install (run it again, with the same flags, to refresh):\n", spec.Command())
	for _, item := range spec.Env {
		if item.Name != service.EnvSupervised {
			_, _ = fmt.Fprintf(out, "  %s=%s\n", item.Name, item.Value)
		}
	}
	_, _ = fmt.Fprintln(out, "\nFound on that PATH:")
	for _, tool := range service.FindTools(spec.Env, d.executable) {
		path := tool.Path
		if path == "" {
			path = "not found"
		}
		_, _ = fmt.Fprintf(out, "  %-10s %s\n", tool.Name, path)
	}
}

// writeLingering says when a systemd user service would stop at logout, and the fix.
func writeLingering(out io.Writer, manager service.Manager, status service.Status) {
	switch {
	case status.Kind != service.Systemd:
	case status.Lingering == nil:
		_, _ = fmt.Fprintf(out, "\nCould not tell whether lingering is on. Without it the service stops at logout: %s\n", manager.LingerCommand())
	case !*status.Lingering:
		_, _ = fmt.Fprintf(out, "\nLingering is off: the service, herdr and its agents stop when you log out, and the service\ndoes not start at boot. Turn it on (it may ask for a password):\n  %s\n", manager.LingerCommand())
	}
}

// ---- The other commands ------------------------------------------------------

// serviceTarget is the service a subcommand acts on.
type serviceTarget struct {
	manager  service.Manager
	stateDir string
}

func (d serviceDeps) target(cmd *cobra.Command) (serviceTarget, error) {
	session, stateDir, err := config.SessionState(cmd.Flags(), config.Options{})
	return serviceTarget{manager: d.manager(session), stateDir: stateDir}, err
}

// installedStatus is the status of a service that must be installed.
func (t serviceTarget) installedStatus(ctx context.Context) (service.Status, error) {
	status := t.manager.Status(ctx)
	if !status.Installed {
		return status, fmt.Errorf("no service is installed for the herdr session %q; `crowsnest service install%s` installs it", t.manager.Session, sessionFlag(t.manager.Session))
	}
	return status, nil
}

func (d serviceDeps) uninstall(cmd *cobra.Command, target serviceTarget) error {
	status := target.manager.Status(cmd.Context())
	if !status.Installed && !status.Loaded && status.Problem == "" {
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "Nothing to remove: %s is not installed.\n", status.Name)
		return err
	}
	if err := target.manager.Uninstall(cmd.Context()); err != nil {
		return err
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "Stopped and removed %s. herdr, its agents, your data and the logs are untouched.\n", status.Name)
	return err
}

func (d serviceDeps) status(cmd *cobra.Command, target serviceTarget) error {
	out := cmd.OutOrStdout()
	status, err := target.installedStatus(cmd.Context())
	if err != nil {
		return err
	}
	state := "not running"
	if status.Running {
		state = fmt.Sprintf("running (pid %d)", status.PID)
	}
	if status.LastExit != "" {
		state += ", last exit code " + status.LastExit
	}
	login := "yes"
	if !status.AtLogin {
		login = "no"
	}
	if status.Problem != "" {
		state, login = "unknown: "+status.Problem, "unknown"
		if status.Running {
			state = fmt.Sprintf("running (pid %d); %s", status.PID, status.Problem)
		}
	}
	_, _ = fmt.Fprintf(out, "Service: %s (%s)\nFile:    %s\nState:   %s\nStarts at login: %s\n", status.Name, status.Kind, status.File, state, login)
	spec, err := target.manager.Installed()
	if err != nil {
		_, _ = fmt.Fprintf(out, "Its command and environment cannot be shown: %v\n", err)
	} else {
		d.writeSpec(out, spec)
	}
	writeLingering(out, target.manager, status)
	if !status.Running {
		return exitCodeError{code: 1}
	}
	return nil
}

func (d serviceDeps) start(cmd *cobra.Command, target serviceTarget) error {
	return d.startWith(cmd, target, target.manager.Start, "Started")
}

func (d serviceDeps) restart(cmd *cobra.Command, target serviceTarget) error {
	return d.startWith(cmd, target, target.manager.Restart, "Restarted")
}

// startWith starts the service with act, unless another crowsnest serves its session: the two
// would fight over it.
func (d serviceDeps) startWith(cmd *cobra.Command, target serviceTarget, act func(context.Context) error, done string) error {
	ctx := cmd.Context()
	status, err := target.installedStatus(ctx)
	if err != nil {
		return err
	}
	socket := agentSocketPath(config.Config{StateDir: target.stateDir, Session: target.manager.Session})
	if live := d.live(ctx, socket); live != nil && !status.Running {
		return byHandError(target.manager.Session)
	}
	if err := act(ctx); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s %s.\n", done, status.Name)
	return err
}

func (d serviceDeps) stop(cmd *cobra.Command, target serviceTarget) error {
	status, err := target.installedStatus(cmd.Context())
	if err != nil {
		return err
	}
	if err := target.manager.Stop(cmd.Context()); err != nil {
		return err
	}
	again := []string{"`crowsnest service start" + sessionFlag(target.manager.Session) + "`"}
	if status.AtLogin {
		again = slices.Insert(again, 0, "your next login")
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Stopped %s until %s. herdr and its agents keep running.\n", status.Name, strings.Join(again, " or "))
	return err
}
