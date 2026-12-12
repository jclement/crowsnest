package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
)

func dialog() string {
	if _, err := exec.LookPath("prettyprompt"); err == nil {
		return "prettyprompt"
	}
	if runtime.GOOS == "darwin" {
		return "osascript"
	}
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		for _, name := range []string{"zenity", "kdialog", "yad"} {
			if _, err := exec.LookPath(name); err == nil {
				return name
			}
		}
	}
	return "terminal"
}
func (c *client) choose(ctx context.Context, target scope, q string) string {
	text := c.origin + "\n\n" + q
	if c.confirm != nil {
		if c.confirm(ctx, text) {
			return once
		}
		return deny
	}
	labels := target.options(false)
	kind := target.Kind
	if kind == "ssh-host" {
		kind = "ssh"
	}
	title := map[string]string{"copy": "Replace clipboard text?", "send": "Save a file?", "open": "Open a web link?", "ssh": "Approve SSH login?", "op": "Allow 1Password access?", "signin": "Sign in on this computer?"}[kind]
	program := dialog()
	var args []string
	switch program {
	case "prettyprompt":
		// Remote text must not become a Markdown link or formatting.
		esc := strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`", "<", "&lt;", ">", "&gt;")
		theme, icon := "danger", "lock.fill"
		if target.Kind == "open" {
			theme, icon = "auto", "globe"
		}
		if kind == "ssh" {
			icon = "key.fill"
		}
		args = []string{"choose", title, "--message", esc.Replace(text), "--json", "--theme", theme, "--icon", icon, "--screen", "focused", "--select", deny}
		for _, s := range labels {
			label := s
			if target.Kind == "ssh-host" && (s == session || s == always) {
				label += "\tOnly this user and key pair from " + c.origin
			}
			if target.Kind == "op" && s == always {
				label += "\tOnly " + target.Target + " from " + c.origin
			}
			if target.Kind == "open" && (s == session || s == always || s == block) {
				label += "\tAll web links from " + c.origin
			}
			args = append(args, "-o", label)
		}
		if deadline, ok := ctx.Deadline(); ok {
			args = append(args, "--timeout", fmt.Sprint(max(1, int(time.Until(deadline).Seconds()))), "--on-timeout", "cancel")
		}
	case "osascript":
		program = "/usr/bin/osascript"
		args = []string{"-e", `on run argv
 set answer to choose from list (items 3 thru -1 of argv) with title (item 1 of argv) with prompt (item 2 of argv) default items {"Deny"}
 if answer is false then return "Deny"
 return item 1 of answer
end run`, title, text}
		args = append(args, labels...)
	case "zenity", "yad":
		args = []string{"--list", "--no-markup", "--title=" + title, "--text=" + text, "--column=Decision"}
		if program == "yad" {
			args = append(args, "--separator=")
		}
		args = append(args, labels...)
	case "kdialog":
		args = []string{"--title", title, "--menu", text}
		for _, l := range labels {
			args = append(args, l, l)
		}
	default:
		if c.ui != nil {
			return c.ui.ask(ctx, title+" · "+text, labels)
		}
		return deny
	}
	data, err := exec.CommandContext(ctx, program, args...).Output() //nolint:gosec // fixed dialog programs, literal arguments
	if err != nil || ctx.Err() != nil {
		return deny
	}
	value := strings.TrimSpace(string(data))
	if program == "prettyprompt" {
		var result struct{ Status, Value string }
		if json.Unmarshal(data, &result) != nil || result.Status != "ok" {
			return deny
		}
		value = result.Value
	}
	if !slices.Contains(labels, value) {
		return deny
	}
	return value
}

func (c *client) approve(ctx context.Context, target scope, q string) bool {
	v := c.rules.get(target)
	if v != "" {
		return v == session || v == always
	}
	v = c.choose(ctx, target, q)
	if ctx.Err() != nil {
		return false
	}
	if v == once {
		return true
	}
	if v == deny || c.rules == nil {
		return false
	}
	if err := c.rules.set(target, v); err != nil {
		c.note("rule", "error", "Could not save rule. Request denied.")
		return false
	}
	return v == session || v == always
}
