// The service check against fake launchd and systemd answers.

package doctor

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/service"
)

func TestServiceCheck(t *testing.T) {
	const (
		unit   = "/home/u/.config/systemd/user/crowsnest.service"
		show   = "systemctl --user show crowsnest.service --property=LoadState,ActiveState,MainPID,UnitFileState,ExecMainStatus"
		linger = "loginctl show-user u --property=Linger"
		up     = "LoadState=loaded\nActiveState=active\nMainPID=42\nUnitFileState=enabled\n"
	)
	cases := []struct {
		name      string
		installed bool
		container bool
		outputs   map[string]string
		failing   bool
		want      Status
		detail    string
		command   string
	}{
		{name: "not installed", want: StatusInfo, detail: "not installed"},
		{name: "container", container: true, want: StatusSkip, detail: "container"},
		{name: "fine", installed: true, outputs: map[string]string{show: up, linger: "Linger=yes\n"}, want: StatusOK, detail: "running (pid 42), starts at login"},
		{name: "lingering off", installed: true, outputs: map[string]string{show: up, linger: "Linger=no\n"}, want: StatusWarn, detail: "lingering is off", command: "loginctl enable-linger u"},
		{name: "stopped", installed: true, outputs: map[string]string{show: strings.Replace(up, "MainPID=42", "MainPID=0", 1)}, want: StatusWarn, detail: "not running"},
		{name: "not at login", installed: true, outputs: map[string]string{show: strings.Replace(up, "=enabled", "=disabled", 1)}, want: StatusWarn, detail: "does not start at login"},
		{name: "no answer", installed: true, failing: true, want: StatusWarn, detail: "did not answer"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			machine := healthyMachine()
			if c.installed {
				machine.files[unit] = "x"
			}
			for key, output := range c.outputs {
				machine.outputs[key] = output
			}
			machine.failing[show] = c.failing
			env := machine.envFor()
			env.GOOS = "linux"
			env.InContainer = func() bool { return c.container }
			r := &runner{in: Inputs{Config: config.Config{Session: "crowsnest"}}, env: env.withDefaults()}
			r.serviceCheck(context.Background())
			check, ok := r.report.Find("machine.service")
			if !ok || check.Status != c.want || !strings.Contains(check.Detail, c.detail) || check.Command != c.command {
				t.Errorf("check = %+v", check)
			}
		})
	}
}

func TestLiveSaysWhetherItRunsAsAService(t *testing.T) {
	for supervised, want := range map[string]string{service.Launchd: "Runs as a service: yes, launchd", "": "Runs as a service: no"} {
		var out bytes.Buffer
		if err := Write(&out, Report{Live: &Live{Running: true, Supervised: supervised}}, Style{}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q: no %q in\n%s", supervised, want, out.String())
		}
	}
}
