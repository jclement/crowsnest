// Package service runs crowsnest as a per-user service (DESIGN.md 16.2): a LaunchAgent on macOS,
// a systemd user unit on Linux, never as root. It renders the file, captures the environment it
// carries (environment.go), picks a binary path that survives an upgrade (binary.go), and drives
// launchctl and systemctl.
//
// Every outside command goes through Manager.Run, so nothing in the tests reaches a real service
// manager. doctor builds a Manager from its own injected environment for the same reason.
package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Supervisor kinds: the values of EnvSupervised.
const (
	Launchd = "launchd"
	Systemd = "systemd"
)

// EnvSupervised is set in the service's file and names what restarts crowsnest when it exits.
// herdr.ScrubEnv keeps it from every child, so an agent's own crowsnest never believes it is
// supervised.
const EnvSupervised = "CROWSNEST_SUPERVISED"

// defaultSession is the session whose service has the plain name (config.DefaultSession; this
// package does not import config).
const defaultSession = "crowsnest"

const (
	// settleTimeout is how long a stopped LaunchAgent may take to leave launchd. launchd allows
	// 20 seconds between SIGTERM and SIGKILL; a bootstrap before it has gone fails.
	settleTimeout = 30 * time.Second
	settlePoll    = 250 * time.Millisecond
)

// Supervisor says what restarts this process when it exits: Launchd, Systemd, or "" when nothing
// is known to. Self-update asks it: with a supervisor crowsnest exits, without one it must start
// the new binary itself. getenv is os.LookupEnv outside tests.
func Supervisor(getenv func(string) (string, bool)) string {
	switch value, _ := getenv(EnvSupervised); value {
	case Launchd, Systemd:
		return value
	}
	return ""
}

// Var is one environment variable of the service.
type Var struct{ Name, Value string }

// Spec is everything the service's file says.
type Spec struct {
	Session string
	Binary  string   // absolute, and stable across upgrades (StableBinary)
	Args    []string // "serve" and its flags
	Env     []Var    // sorted by name; never a secret
	LogFile string   // launchd only: systemd logs to the journal
}

// Command is the service's command line as a person would type it.
func (s Spec) Command() string {
	words := []string{shellQuote(s.Binary)}
	for _, arg := range s.Args {
		words = append(words, shellQuote(arg))
	}
	return strings.Join(words, " ")
}

// shellQuote quotes word for a POSIX shell when it needs quoting.
func shellQuote(word string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:,@+", r)
	}
	if word != "" && strings.IndexFunc(word, func(r rune) bool { return !plain(r) }) < 0 {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// Status is what the service manager says about one session's service.
type Status struct {
	Kind      string // Launchd or Systemd
	Name      string // the label or unit name
	File      string
	Installed bool // the file exists
	Loaded    bool // the service manager knows it
	Running   bool
	PID       int
	AtLogin   bool // it starts by itself at login
	// Lingering is systemd only: whether the user's services run without a login. Nil when it
	// could not be told, and on macOS.
	Lingering *bool
	LastExit  string // the last exit code, when there was one
	Problem   string // why the service manager could not be asked
}

// Runner runs a command and returns its combined output.
type Runner func(ctx context.Context, name string, args ...string) (string, error)

// Manager installs and controls the service of one herdr session.
type Manager struct {
	GOOS    string
	Home    string
	User    string // for loginctl
	UID     int
	Session string
	Run     Runner
	// ReadFile reads the installed file; nil means os.ReadFile.
	ReadFile func(path string) ([]byte, error)
	// Sleep waits between polls; nil means time.Sleep.
	Sleep func(time.Duration)
}

// Kind is the service manager for this OS, or "" where there is none.
func (m Manager) Kind() string {
	switch m.GOOS {
	case "darwin":
		return Launchd
	case "linux":
		return Systemd
	}
	return ""
}

// Name is the LaunchAgent's label or the unit's name. A session other than the default is part
// of it, so two instances coexist.
func (m Manager) Name() string {
	suffix := ""
	if m.Session != defaultSession {
		suffix = m.Session
	}
	switch {
	case m.Kind() == Launchd && suffix != "":
		return "app.crowsnest.serve." + suffix
	case m.Kind() == Launchd:
		return "app.crowsnest.serve"
	case suffix != "":
		return "crowsnest-" + suffix + ".service"
	}
	return "crowsnest.service"
}

// File is where the plist or unit lives. The systemd path ignores the shell's XDG_CONFIG_HOME:
// what counts is the user manager's, which does not read the shell's profile.
func (m Manager) File() string {
	if m.Kind() == Launchd {
		return filepath.Join(m.Home, "Library", "LaunchAgents", m.Name()+".plist")
	}
	return filepath.Join(m.Home, ".config", "systemd", "user", m.Name())
}

// Render is the file Install would write for spec.
func (m Manager) Render(spec Spec) string {
	if m.Kind() == Launchd {
		return renderPlist(m.Name(), m.Home, spec)
	}
	return renderUnit(spec)
}

// Installed reads the installed file back, for status. Its error is fs.ErrNotExist when there is
// none.
func (m Manager) Installed() (Spec, error) {
	data, err := m.readFile(m.File())
	if err != nil {
		return Spec{}, err
	}
	spec, err := Spec{}, error(nil)
	if m.Kind() == Launchd {
		spec, err = parsePlist(data)
	} else {
		spec, err = parseUnit(string(data))
	}
	if err != nil {
		return Spec{}, fmt.Errorf("reading %s: %w", m.File(), err)
	}
	spec.Session = m.Session
	return spec, nil
}

func (m Manager) readFile(path string) ([]byte, error) {
	if m.ReadFile != nil {
		return m.ReadFile(path)
	}
	return os.ReadFile(path)
}

// Status asks the service manager. It only reads.
func (m Manager) Status(ctx context.Context) Status {
	status := Status{Kind: m.Kind(), Name: m.Name(), File: m.File()}
	_, err := m.readFile(status.File)
	status.Installed = err == nil
	if status.Kind == Launchd {
		m.launchdStatus(ctx, &status)
	} else {
		m.systemdStatus(ctx, &status)
	}
	return status
}

// Install writes the file and starts the service, restarting one that already runs. The caller
// has checked that nothing else serves the session.
func (m Manager) Install(ctx context.Context, spec Spec) error {
	before := m.Status(ctx)
	if err := writeFile(m.File(), m.Render(spec)); err != nil {
		return err
	}
	if m.Kind() == Launchd {
		return m.bootstrap(ctx)
	}
	if err := m.systemctl(ctx, "daemon-reload"); err != nil {
		return err
	}
	if err := m.systemctl(ctx, "enable", "--now", m.Name()); err != nil {
		return err
	}
	if before.Running {
		return m.systemctl(ctx, "restart", m.Name())
	}
	return nil
}

// Uninstall stops the service and removes its file. herdr and its agents carry on.
func (m Manager) Uninstall(ctx context.Context) error {
	if m.Kind() == Launchd {
		if err := m.bootout(ctx); err != nil {
			return err
		}
		return removeFile(m.File())
	}
	if err := m.systemctl(ctx, "disable", "--now", m.Name()); err != nil {
		return err
	}
	if err := removeFile(m.File()); err != nil {
		return err
	}
	return m.systemctl(ctx, "daemon-reload")
}

// Start starts an installed service that is stopped.
func (m Manager) Start(ctx context.Context) error {
	if m.Kind() == Systemd {
		return m.systemctl(ctx, "start", m.Name())
	}
	if m.Status(ctx).Loaded {
		return m.launchctl(ctx, "kickstart", m.target())
	}
	return m.bootstrap(ctx)
}

// Stop stops the service until it is started again or the next login. With KeepAlive a
// LaunchAgent only stays stopped when it is unloaded.
func (m Manager) Stop(ctx context.Context) error {
	if m.Kind() == Systemd {
		return m.systemctl(ctx, "stop", m.Name())
	}
	return m.bootout(ctx)
}

// Restart restarts the service, or starts it when it is stopped. On macOS it asks the process to
// end (SIGTERM, as a normal stop) and KeepAlive starts the next one.
func (m Manager) Restart(ctx context.Context) error {
	if m.Kind() == Systemd {
		return m.systemctl(ctx, "restart", m.Name())
	}
	if m.Status(ctx).Running {
		return m.launchctl(ctx, "kill", "SIGTERM", m.target())
	}
	return m.Start(ctx)
}

// LogCommand is the command that shows the service's last lines, and follows them.
func (m Manager) LogCommand(logFile string, lines int, follow bool) []string {
	count := fmt.Sprint(lines)
	command := []string{"journalctl", "--user", "--unit", m.Name(), "--lines", count, "--no-pager"}
	if m.Kind() == Launchd {
		command = []string{"tail", "-n", count}
	}
	if follow && m.Kind() == Launchd {
		command = append(command, "-F") // by name: it survives the file being replaced
	} else if follow {
		command = append(command, "--follow")
	}
	if m.Kind() == Launchd {
		command = append(command, logFile)
	}
	return command
}

// command runs name and turns a failure into an error that carries what it printed.
func (m Manager) command(ctx context.Context, name string, args ...string) error {
	output, err := m.Run(ctx, name, args...)
	if err == nil {
		return nil
	}
	line := strings.Join(append([]string{name}, args...), " ")
	if text := strings.TrimSpace(output); text != "" {
		return fmt.Errorf("running `%s`: %w: %s", line, err, text)
	}
	return fmt.Errorf("running `%s`: %w", line, err)
}

func (m Manager) sleep(d time.Duration) {
	if m.Sleep != nil {
		m.Sleep(d)
		return
	}
	time.Sleep(d)
}

// writeFile replaces path in one step, so the service manager never reads half a file.
func writeFile(path, text string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	temp, err := os.CreateTemp(dir, ".crowsnest-*") // mode 0600
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	defer func() { _ = os.Remove(temp.Name()) }() // gone already after the rename
	_, writeErr := temp.WriteString(text)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("removing %s: %w", path, err)
	}
	return nil
}
