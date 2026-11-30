// launchd: the LaunchAgent's plist, reading it back, and launchctl.

package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// throttleSeconds is the least time between two starts, so a crash loop does not spin.
const throttleSeconds = 10

// ---- The plist ---------------------------------------------------------------

// renderPlist writes the LaunchAgent.
//
//   - KeepAlive is unconditional: a self-update exits 0 on purpose, so "only after a failure"
//     would leave crowsnest stopped after every update.
//   - AbandonProcessGroup: herdr and its agents must outlive crowsnest. herdr is started in its
//     own session, which launchd already leaves alone; this keeps it so whatever else changes.
//   - ProcessType Interactive: agents' builds inherit it, and the other types are throttled.
func renderPlist(label, home string, spec Spec) string {
	var b strings.Builder
	b.WriteString(xml.Header)
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<!-- Written by `crowsnest service install`; run it again to change this file. -->\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	text := func(key, value string) {
		fmt.Fprintf(&b, "\t<key>%s</key>\n\t<string>%s</string>\n", key, xmlText(value))
	}
	yes := func(key string) { fmt.Fprintf(&b, "\t<key>%s</key>\n\t<true/>\n", key) }
	text("Label", label)
	b.WriteString("\t<key>ProgramArguments</key>\n\t<array>\n")
	for _, arg := range append([]string{spec.Binary}, spec.Args...) {
		fmt.Fprintf(&b, "\t\t<string>%s</string>\n", xmlText(arg))
	}
	b.WriteString("\t</array>\n\t<key>EnvironmentVariables</key>\n\t<dict>\n")
	for _, item := range supervisedEnv(spec.Env, Launchd) {
		fmt.Fprintf(&b, "\t\t<key>%s</key>\n\t\t<string>%s</string>\n", xmlText(item.Name), xmlText(item.Value))
	}
	b.WriteString("\t</dict>\n")
	text("WorkingDirectory", home)
	yes("RunAtLoad")
	yes("KeepAlive")
	fmt.Fprintf(&b, "\t<key>ThrottleInterval</key>\n\t<integer>%d</integer>\n", throttleSeconds)
	text("ProcessType", "Interactive")
	yes("AbandonProcessGroup")
	text("StandardOutPath", spec.LogFile)
	text("StandardErrorPath", spec.LogFile)
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

// supervisedEnv is env with EnvSupervised set to kind, sorted by name.
func supervisedEnv(env []Var, kind string) []Var {
	out := slices.DeleteFunc(slices.Clone(env), func(item Var) bool { return item.Name == EnvSupervised })
	out = append(out, Var{EnvSupervised, kind})
	slices.SortFunc(out, func(a, b Var) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func xmlText(value string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(value)) // a bytes.Buffer never fails
	return b.String()
}

// parsePlist reads back what renderPlist wrote: the arguments, the environment and the log file.
// It understands only that shape (strings, one level of array or dict), which is all it needs.
func parsePlist(data []byte) (Spec, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var spec Spec
	var words []string
	var topKey, envKey string
	depth := 0 // how many <dict> and <array> elements are open
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Spec{}, fmt.Errorf("parsing the plist: %w", err)
		}
		switch element := token.(type) {
		case xml.EndElement:
			if element.Name.Local == "dict" || element.Name.Local == "array" {
				depth--
			}
		case xml.StartElement:
			switch element.Name.Local {
			case "dict", "array":
				depth++
			case "key", "string":
				var value string
				if err := decoder.DecodeElement(&value, &element); err != nil {
					return Spec{}, fmt.Errorf("parsing the plist: %w", err)
				}
				switch isKey := element.Name.Local == "key"; {
				case isKey && depth == 1:
					topKey = value
				case isKey:
					envKey = value
				case depth == 2 && topKey == "ProgramArguments":
					words = append(words, value)
				case depth == 2 && topKey == "EnvironmentVariables":
					spec.Env = append(spec.Env, Var{envKey, value})
				case depth == 1 && topKey == "StandardErrorPath":
					spec.LogFile = value
				}
			}
		}
	}
	if len(words) == 0 {
		return Spec{}, errors.New("it has no ProgramArguments")
	}
	spec.Binary, spec.Args = words[0], words[1:]
	return spec, nil
}

// ---- launchctl ---------------------------------------------------------------

// domain is the user's GUI login. It exists only while they are logged in at the screen.
func (m Manager) domain() string { return "gui/" + strconv.Itoa(m.UID) }

func (m Manager) target() string { return m.domain() + "/" + m.Name() }

func (m Manager) launchctl(ctx context.Context, args ...string) error {
	return m.command(ctx, "launchctl", args...)
}

// loaded reports whether launchd has the agent, and what it prints about it.
func (m Manager) loaded(ctx context.Context) (string, bool) {
	output, err := m.Run(ctx, "launchctl", "print", m.target())
	return output, err == nil
}

// bootstrap loads the agent, which starts it (RunAtLoad). One that is loaded already is unloaded
// first: launchd keeps the plist it read at load.
func (m Manager) bootstrap(ctx context.Context) error {
	if err := m.bootout(ctx); err != nil {
		return err
	}
	// An agent turned off earlier (`launchctl disable`, Login Items) is refused by bootstrap.
	if err := m.launchctl(ctx, "enable", m.target()); err != nil {
		return err
	}
	if err := m.launchctl(ctx, "bootstrap", m.domain(), m.File()); err != nil {
		return fmt.Errorf("%w\nlaunchd loads it only while you are logged in at this Mac's screen; %s stays in place and is loaded at your next login", err, m.File())
	}
	return nil
}

// bootout unloads the agent and waits until launchd has let go of it. Not loaded is fine.
func (m Manager) bootout(ctx context.Context) error {
	if _, loaded := m.loaded(ctx); !loaded {
		return ctx.Err() // a cancelled question is not "not loaded"
	}
	// bootout can report "in progress" while crowsnest shuts down, so what counts is whether it
	// is gone in the end.
	bootoutErr := m.launchctl(ctx, "bootout", m.target())
	for waited := settlePoll; waited <= settleTimeout; waited += settlePoll {
		if _, loaded := m.loaded(ctx); !loaded {
			return ctx.Err()
		}
		m.sleep(settlePoll)
	}
	if bootoutErr != nil {
		return bootoutErr
	}
	return fmt.Errorf("%s is still stopping after %s; try again in a moment", m.Name(), settleTimeout)
}

// launchdStatus fills in status. `launchctl print` is meant for people, so only three
// long-standing lines are read; the first of each is the agent's own.
func (m Manager) launchdStatus(ctx context.Context, status *Status) {
	output, loaded := m.loaded(ctx)
	status.Loaded = loaded
	if loaded {
		status.PID, _ = strconv.Atoi(printedValue(output, "pid"))
		status.Running = status.PID > 0
		if code := printedValue(output, "last exit code"); code != "" && !strings.HasPrefix(code, "(") {
			status.LastExit = code // "(never exited)" is not a code
		}
	}
	if !status.Installed {
		return
	}
	disabled, err := m.Run(ctx, "launchctl", "print-disabled", m.domain())
	if err != nil {
		status.Problem = "launchd could not say whether it starts at login"
		return
	}
	status.AtLogin = true
	for line := range strings.Lines(disabled) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), " => ")
		if name == strconv.Quote(m.Name()) && (value == "disabled" || value == "true") {
			status.AtLogin = false
		}
	}
}

// printedValue is the value of the first "name = value" line.
func printedValue(output, name string) string {
	for line := range strings.Lines(output) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), name+" = "); ok {
			return value
		}
	}
	return ""
}
