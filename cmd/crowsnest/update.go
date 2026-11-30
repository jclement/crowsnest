// Self-update (DESIGN.md section 16.1): `crowsnest update`, and the selfUpdater that serve hands
// to the HTTP server for /health's update_available and the /api/v1/admin/update routes. The checking,
// verifying and installing are internal/update's; this file decides when they apply.

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/jclement/crowsnest/internal/doctor"
	"github.com/jclement/crowsnest/internal/httpd"
	"github.com/jclement/crowsnest/internal/update"
)

// selfUpdater ties a background Checker to Apply for the running binary.
type selfUpdater struct {
	client  *update.Client
	checker *update.Checker
	current string
	restart func()
}

// newSelfUpdater returns the updater for serve, already checking in the background, or nil when
// self-update does not apply: --demo (hermetic, never calls out), a development build, or a
// container. restart stops serve, which then starts the new version (restart.go).
func newSelfUpdater(ctx context.Context, demo bool, logger *slog.Logger, restart func()) *selfUpdater {
	if demo || update.Unsupported(version) != nil {
		return nil
	}
	client := update.NewClient(version)
	checker := update.NewChecker(client, version, logger)
	checker.Start(ctx)
	return &selfUpdater{client: client, checker: checker, current: version, restart: restart}
}

// Available is the newer release the background check has seen.
func (u *selfUpdater) Available() (update.Release, bool) { return u.checker.Available() }

// Check is the app's "Check now".
func (u *selfUpdater) Check(ctx context.Context) (time.Time, error) { return u.checker.CheckNow(ctx) }

// Apply asks GitHub again (the background result may be a day old), then verifies and installs
// a newer release over the running binary.
func (u *selfUpdater) Apply(ctx context.Context) (update.Release, error) {
	return applyLatest(ctx, u.client, u.current)
}

// Restart stops serve, which then starts the new version.
func (u *selfUpdater) Restart() { u.restart() }

// wireUpdates gives the HTTP server its updater and says how this crowsnest is updated. Under
// --demo there is neither, unless the hermetic suite asked for a scripted one.
func wireUpdates(ctx context.Context, deps *httpd.Deps, logger *slog.Logger, restart func()) {
	if deps.Config.Demo {
		scripted := newDemoUpdate(os.Getenv(envDemoUpdate), restart)
		if scripted == nil {
			return
		}
		deps.Install, deps.Version = scripted.install, scripted.version
		if scripted.updater != nil {
			deps.Updater = scripted.updater
		}
		return
	}
	deps.Install = update.DetectInstall(version)
	// Assigned only when non-nil: a nil *selfUpdater in the interface would not compare nil.
	if updater := newSelfUpdater(ctx, false, logger, restart); updater != nil {
		deps.Updater = updater
	}
}

// applyLatest is the one path both the CLI and the HTTP route take.
func applyLatest(ctx context.Context, client *update.Client, current string) (update.Release, error) {
	if refusal := update.Unsupported(current); refusal != nil {
		return update.Release{}, refusal
	}
	execPath, err := update.Executable()
	if err != nil {
		return update.Release{}, err
	}
	latest, err := client.Latest(ctx)
	if err != nil {
		return update.Release{}, err
	}
	if !update.Newer(latest.Version, current) {
		return update.Release{}, &update.Refusal{Reason: fmt.Sprintf("crowsnest %s is already the latest release", current)}
	}
	if err := client.Apply(ctx, latest, execPath); err != nil {
		return update.Release{}, err
	}
	return latest, nil
}

// ---- crowsnest update ----------------------------------------------------------------------

// exitUpdateAvailable is `update --check`'s exit code when a newer release exists.
const exitUpdateAvailable = 4

// liveTimeout bounds asking whether a crowsnest is running after an update.
const liveTimeout = 5 * time.Second

func newUpdateCommand() *cobra.Command {
	var checkOnly bool
	command := &cobra.Command{
		Use:     "update",
		Aliases: []string{"upgrade"},
		Short:   "Install the latest release over this binary, after verifying its signature",
		Long: "Asks GitHub for the latest crowsnest release, verifies checksums.txt against its\n" +
			"Sigstore signature from this repository's release workflow, checks the archive's\n" +
			"SHA-256, and replaces this binary. Nothing is installed unless every check passes.\n" +
			"Refused inside a container (pull a new image), for a development build, and for a\n" +
			"Homebrew install (" + update.HomebrewCommand + ").\n" +
			"A running `crowsnest serve` keeps the old version until it is restarted.\n\n" +
			"With --check nothing is installed: it exits 0 when this is the latest release, 4 when\n" +
			"a newer one exists, and 1 when it could not tell.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client := update.NewClient(version)
			if checkOnly {
				return runUpdateCheck(cmd.Context(), cmd.OutOrStdout(), client, version, update.DetectInstall(version))
			}
			return runUpdate(cmd.Context(), cmd.OutOrStdout(), client, version, func(ctx context.Context) *doctor.Live {
				return runningCrowsnest(ctx, cmd.Flags())
			})
		},
	}
	command.Flags().BoolVar(&checkOnly, "check", false, "only report whether a newer release exists (exit 0: up to date, 4: a newer one exists)")
	return command
}

// runUpdateCheck is `crowsnest update --check`.
func runUpdateCheck(ctx context.Context, out io.Writer, client *update.Client, current string, install update.Install) error {
	if refusal := update.Unsupported(current); refusal != nil {
		return refusal
	}
	latest, err := client.Latest(ctx)
	if err != nil {
		return err
	}
	if !update.Newer(latest.Version, current) {
		_, err = fmt.Fprintf(out, "crowsnest %s is up to date (the latest release is %s)\n", current, latest.TagName)
		return err
	}
	if _, err := fmt.Fprintf(out, "crowsnest %s is available (running %s): %s\nupdate with: %s\n", latest.TagName, current, latest.URL, install.Command); err != nil {
		return err
	}
	return exitCodeError{code: exitUpdateAvailable}
}

// runUpdate is `crowsnest update`. running finds a running crowsnest, nil when there is none.
func runUpdate(ctx context.Context, out io.Writer, client *update.Client, current string, running func(context.Context) *doctor.Live) error {
	installed, err := applyLatest(ctx, client, current)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "updated crowsnest %s -> %s (signature and checksum verified)\n%s\n",
		current, installed.TagName, restartAdvice(running(ctx), ownBinary(), current))
	return err
}

// restartAdvice says what a CLI update leaves to do. live is the crowsnest that answered, if one
// did; binary is the file just replaced, and old the version it was.
func restartAdvice(live *doctor.Live, binary, old string) string {
	// A crowsnest from before Live had Executable is judged by its version.
	same := live != nil && (live.Executable == binary && binary != "" || live.Executable == "" && live.Version == old)
	if !same {
		return "a `crowsnest serve` started before this update runs the old version until you restart it"
	}
	how := "stop it (Ctrl+C) and start it again"
	if live.Supervised != "" {
		how = "crowsnest service restart"
	}
	return "the crowsnest that is running is still " + live.Version + ". Restart it to use the new version: " + how + "\n" +
		"herdr and your agents keep running"
}

// runningCrowsnest is the running crowsnest these flags would reach, or nil.
func runningCrowsnest(ctx context.Context, flags *pflag.FlagSet) *doctor.Live {
	ctx, cancel := context.WithTimeout(ctx, liveTimeout)
	defer cancel()
	cfg, err := loadConfig(ctx, flags)
	if err != nil {
		return nil // the update worked; the general advice still holds
	}
	return askLive(ctx, agentSocketPath(cfg))
}

// ownBinary is this binary's path with its symlinks resolved, or "".
func ownBinary() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}
