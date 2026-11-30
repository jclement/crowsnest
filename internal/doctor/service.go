// Whether crowsnest is installed as a service (DESIGN.md 16.2), runs as one, and starts at login.
// It asks launchd or systemd through Env, so a fake machine never reaches the real ones.

package doctor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jclement/crowsnest/internal/service"
)

func (r *runner) serviceCheck(ctx context.Context) {
	check := Check{ID: "machine.service", Group: GroupMachine, Title: "Service (starts at login)"}
	manager := service.Manager{
		GOOS: r.env.GOOS, Home: r.env.Home, User: filepath.Base(r.env.Home), UID: os.Getuid(), Session: r.in.Config.Session,
		ReadFile: r.env.ReadFile,
		Run: func(ctx context.Context, name string, args ...string) (string, error) {
			return r.env.Run(ctx, commandTimeout, name, args...)
		},
	}
	if name, ok := r.env.Getenv("USER"); ok && name != "" {
		manager.User = name
	}
	switch {
	case !r.configOK():
		return // the session is not known
	case r.env.InContainer():
		check.Status, check.Detail = StatusSkip, "in a container: its restart policy starts crowsnest again"
	case manager.Kind() == "":
		check.Status, check.Detail = StatusSkip, "not available on "+r.env.GOOS
	default:
		describeService(&check, manager, manager.Status(ctx))
	}
	r.add(check)
}

// describeService fills in check from what the service manager said.
func describeService(check *Check, manager service.Manager, status service.Status) {
	if !status.Installed {
		check.Status, check.Detail = StatusInfo, "not installed: crowsnest does not start at login or after a crash"
		check.Fix = "Stop this crowsnest if it runs (its agents carry on), then run `crowsnest service install`"
		return
	}
	check.Status = StatusOK
	running := "not running"
	if status.Running {
		running = fmt.Sprintf("running (pid %d)", status.PID)
	}
	login := "starts at login"
	if !status.AtLogin {
		login = "does not start at login"
	}
	check.Detail = fmt.Sprintf("installed (%s, %s), %s, %s", status.Kind, status.Name, running, login)
	switch {
	case status.Problem != "":
		check.Status, check.Detail = StatusWarn, fmt.Sprintf("installed (%s, %s), but %s", status.Kind, status.Name, status.Problem)
		check.Fix = "Run `crowsnest service status` in a terminal you logged in to as yourself"
	case !status.Running:
		check.Status = StatusWarn
		check.Fix = "`crowsnest service logs` says why; `crowsnest service start` starts it"
	case !status.AtLogin:
		check.Status = StatusWarn
		check.Fix = "Run `crowsnest service install` again with the same flags to turn it back on"
	case status.Lingering != nil && !*status.Lingering:
		check.Status = StatusWarn
		check.Detail += "; lingering is off, so it and its agents stop when you log out, and it does not start at boot"
		check.Fix = "Turn lingering on"
		check.Command = manager.LingerCommand()
	}
}
