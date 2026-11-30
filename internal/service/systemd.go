// systemd: the user unit, reading it back, and systemctl and loginctl.

package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// ---- The unit ----------------------------------------------------------------

// renderUnit writes the user unit.
//
//   - Restart=always, not on-failure: a self-update exits 0 on purpose, and on-failure would
//     leave crowsnest stopped after it. `systemctl --user stop` still stops it.
//   - KillMode=process: herdr, and every agent under it, is in this unit's cgroup when crowsnest
//     started it. The default would kill them all at each stop or restart.
//   - OOMPolicy=continue, for the same reason: one agent's build running out of memory must not
//     stop the service.
//   - StartLimitIntervalSec=0: never give up (a tailnet bind fails until Tailscale is up);
//     RestartSec keeps a crash loop from spinning.
func renderUnit(spec Spec) string {
	var b strings.Builder
	b.WriteString("# Written by `crowsnest service install`; run it again to change this file.\n")
	b.WriteString("[Unit]\nDescription=crowsnest (herdr session " + spec.Session + ")\nStartLimitIntervalSec=0\n\n")
	b.WriteString("[Service]\nType=exec\n")
	// systemd does not expand $ in the program's path, only in its arguments.
	b.WriteString("ExecStart=" + unitQuote(spec.Binary))
	for _, arg := range spec.Args {
		b.WriteString(" " + strings.ReplaceAll(unitQuote(arg), "$", "$$"))
	}
	b.WriteString("\nWorkingDirectory=~\n")
	for _, item := range supervisedEnv(spec.Env, Systemd) {
		b.WriteString("Environment=" + unitQuote(item.Name+"="+item.Value) + "\n")
	}
	b.WriteString("Restart=always\nRestartSec=5\nKillMode=process\nOOMPolicy=continue\n\n")
	b.WriteString("[Install]\nWantedBy=default.target\n")
	return b.String()
}

// unitQuote quotes a word for a unit file: C-style escapes, and % doubled because systemd
// expands specifiers.
func unitQuote(word string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(word) + `"`
}

// unitWords splits a line of unitQuote's words and undoes the quoting.
func unitWords(line string) ([]string, error) {
	var words []string
	for line = strings.TrimSpace(line); line != ""; line = strings.TrimSpace(line) {
		if line[0] != '"' {
			return nil, errors.New("it was changed by hand (a value is not quoted as crowsnest writes it)")
		}
		end := 1
		for end < len(line) && line[end] != '"' {
			if line[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(line) {
			return nil, errors.New("it has an unfinished quote")
		}
		words = append(words, strings.NewReplacer(`\\`, `\`, `\"`, `"`, `%%`, `%`).Replace(line[1:end]))
		line = line[end+1:]
	}
	return words, nil
}

// parseUnit reads back what renderUnit wrote: the command and the environment.
func parseUnit(text string) (Spec, error) {
	var spec Spec
	for line := range strings.Lines(text) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		if key != "ExecStart" && key != "Environment" {
			continue
		}
		words, err := unitWords(value)
		if err != nil {
			return Spec{}, err
		}
		switch {
		case len(words) == 0:
			continue
		case key == "Environment":
			name, content, _ := strings.Cut(words[0], "=")
			spec.Env = append(spec.Env, Var{name, content})
		default:
			spec.Binary = words[0]
			for _, arg := range words[1:] {
				spec.Args = append(spec.Args, strings.ReplaceAll(arg, "$$", "$"))
			}
		}
	}
	if spec.Binary == "" {
		return Spec{}, errors.New("it has no ExecStart")
	}
	return spec, nil
}

// ---- systemctl and loginctl --------------------------------------------------

func (m Manager) systemctl(ctx context.Context, args ...string) error {
	return m.command(ctx, "systemctl", append([]string{"--user"}, args...)...)
}

// LingerCommand turns lingering on. crowsnest prints it and never runs it: it may ask for
// privileges.
func (m Manager) LingerCommand() string { return "loginctl enable-linger " + shellQuote(m.User) }

func (m Manager) systemdStatus(ctx context.Context, status *Status) {
	output, err := m.Run(ctx, "systemctl", "--user", "show", m.Name(),
		"--property=LoadState,ActiveState,MainPID,UnitFileState,ExecMainStatus")
	if err != nil {
		status.Problem = "systemd's user manager did not answer"
		if text := strings.TrimSpace(output); text != "" {
			status.Problem += ": " + text
		}
		return
	}
	values := properties(output)
	status.Loaded = values["LoadState"] == "loaded"
	status.PID, _ = strconv.Atoi(values["MainPID"])
	status.Running = values["ActiveState"] == "active" && status.PID > 0
	status.AtLogin = values["UnitFileState"] == "enabled"
	if code := values["ExecMainStatus"]; code != "0" {
		status.LastExit = code
	}
	output, err = m.Run(ctx, "loginctl", "show-user", m.User, "--property=Linger")
	if linger, ok := properties(output)["Linger"]; err == nil && ok {
		on := linger == "yes"
		status.Lingering = &on
	}
}

// properties reads "Name=value" lines.
func properties(output string) map[string]string {
	values := map[string]string{}
	for line := range strings.Lines(output) {
		if name, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			values[name] = value
		}
	}
	return values
}
