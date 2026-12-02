// The service's environment. launchd and systemd do not read a login shell's profile, so herdr,
// claude, codex, git and everything from Homebrew or mise would not be found, by crowsnest or by
// the agents that inherit its environment. `crowsnest service install` therefore copies a short
// list of variables from the shell it runs in, PATH first.
//
// It is a list of what to keep, not of what to drop: a shell's environment is full of
// credentials, and the service's file is plain text that every agent can read. Anything that
// looks like a secret is left out even when it is on the list or asked for by name, and the
// caller says so.

package service

import (
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// keepNames are the variables copied besides crowsnest's own options. launchd and systemd set
// HOME, USER, SHELL and (launchd) TMPDIR themselves.
var keepNames = []string{
	"PATH", "LANG", "LC_ALL", "LC_CTYPE", "TZ",
	// Where crowsnest finds its config, database and state, so the service uses the same ones.
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME",
	// Where the agents and their tools keep theirs.
	"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GNUPGHOME",
	"MISE_DATA_DIR", "MISE_CONFIG_DIR", "MISE_CACHE_DIR", "MISE_STATE_DIR",
	// How this network is reached.
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS",
	"CROWSNEST_HEAVY_DEFER",
}

// sshAgentSocket is copied only when it lies under the home directory (gpg-agent, 1Password).
// Any other is made anew at each login, and launchd sets its own.
const sshAgentSocket = "SSH_AUTH_SOCK"

// countsNotSecrets look like secrets by name and are not.
var countsNotSecrets = []string{"CROWSNEST_JOB_BUDGET_TOKENS"}

// CaptureOptions say what Capture keeps.
type CaptureOptions struct {
	GOOS    string
	Home    string
	Environ []string
	// OptionEnv are the variables crowsnest's options read (config.AllEnvNames).
	OptionEnv []string
	// Withheld are never copied whatever their names look like: serve's secrets and the switches
	// that turn the login off (config.SecretEnvNames). A SUPPRESS_AUTH left in some shell must
	// not turn off a service's login for good.
	Withheld []string
	// Extra are names the person asked for (--env).
	Extra []string
}

// LeftOut is a variable that was not copied, and why.
type LeftOut struct {
	Name   string
	Reason string
	// Wanted is true when it would have been copied but for Reason: the service will differ from
	// a crowsnest started in this shell.
	Wanted bool
}

// Captured is the environment for the service's file.
type Captured struct {
	Env     []Var // sorted by name
	LeftOut []LeftOut
}

// Capture picks the service's environment out of a shell's.
func Capture(opts CaptureOptions) Captured {
	var out Captured
	for _, entry := range opts.Environ {
		name, value, _ := strings.Cut(entry, "=")
		if name == "" || value == "" || name == EnvSupervised {
			continue
		}
		wanted := opts.wants(name)
		reason := ""
		switch {
		case slices.Contains(opts.Withheld, name):
			reason, wanted = "a secret, or a switch for the login", true
		case LooksSecret(name):
			reason = "its name looks like a secret's"
		case !wanted:
			continue
		case name == sshAgentSocket && !slices.Contains(opts.Extra, name) && !within(opts.Home, value):
			reason, wanted = "this socket lasts only as long as this login", false
		case hasURLPassword(value):
			reason = "its value has a password in it"
		case strings.IndexFunc(value, unicode.IsControl) >= 0:
			reason = "its value has a line break or another control character"
		}
		if reason != "" {
			out.LeftOut = append(out.LeftOut, LeftOut{Name: name, Reason: reason, Wanted: wanted})
			continue
		}
		if name == "PATH" {
			value = cleanPath(value)
		}
		out.Env = append(out.Env, Var{name, value})
	}
	slices.SortFunc(out.Env, func(a, b Var) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(out.LeftOut, func(a, b LeftOut) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func (o CaptureOptions) wants(name string) bool {
	// Linux's user manager sets XDG_RUNTIME_DIR itself. On macOS nothing does, so a shell that
	// sets it has moved crowsnest's agent socket and the service must follow.
	if name == "XDG_RUNTIME_DIR" {
		return o.GOOS == "darwin"
	}
	return name == sshAgentSocket || slices.Contains(keepNames, name) ||
		slices.Contains(o.OptionEnv, name) || slices.Contains(o.Extra, name)
}

// LooksSecret reports whether a variable's name says it holds a credential.
func LooksSecret(name string) bool {
	if slices.Contains(countsNotSecrets, name) {
		return false
	}
	upper := strings.ToUpper(name)
	for _, part := range []string{"TOKEN", "SECRET", "PASSW", "PASSPHRASE", "CREDENTIAL", "APIKEY"} {
		if strings.Contains(upper, part) {
			return true
		}
	}
	// Whole words only: KEYBOARD and PATH are not secrets.
	for word := range strings.SplitSeq(upper, "_") {
		if slices.Contains([]string{"KEY", "KEYS", "PASS", "PAT"}, word) {
			return true
		}
	}
	return false
}

// hasURLPassword reports whether value is a URL that carries a password (a proxy's often does).
func hasURLPassword(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.User == nil {
		// Unparseable, but still shaped like user:password@host.
		return err != nil && strings.Contains(value, "://") && strings.Contains(value, "@")
	}
	_, has := parsed.User.Password()
	return has
}

// within reports whether path is dir or lies under it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// cleanPath drops repeats and entries that are not absolute. A relative entry is looked up in
// whatever directory an agent works in, so a repository could supply its own `git`.
func cleanPath(value string) string {
	var kept []string
	for dir := range strings.SplitSeq(value, ":") {
		if filepath.IsAbs(dir) && !slices.Contains(kept, dir) {
			kept = append(kept, dir)
		}
	}
	return strings.Join(kept, ":")
}

// Value is the value of name in env, and whether it is there.
func Value(env []Var, name string) (string, bool) {
	for _, item := range env {
		if item.Name == name {
			return item.Value, true
		}
	}
	return "", false
}

// Tool is a program crowsnest or its agents need, and where the service's PATH finds it.
type Tool struct{ Name, Path string } // Path is "" when it is not found

// FindTools looks the usual programs up on the service's PATH. executable reports whether a path
// is a program that can be run.
func FindTools(env []Var, executable func(path string) bool) []Tool {
	path, _ := Value(env, "PATH")
	var tools []Tool
	for _, name := range []string{"herdr", "claude", "codex", "agy", "git", "tailscale"} {
		tool := Tool{Name: name}
		for dir := range strings.SplitSeq(path, ":") {
			if candidate := filepath.Join(dir, name); dir != "" && executable(candidate) {
				tool.Path = candidate
				break
			}
		}
		tools = append(tools, tool)
	}
	return tools
}
