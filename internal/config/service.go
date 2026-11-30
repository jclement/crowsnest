// What `crowsnest service` needs to know about the options (DESIGN.md 16.2): the flags to record
// in the service's file, which of them are paths, where a secret goes instead, and the session
// to act on.

package config

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/pflag"
)

// secretValueOptions hold a secret itself rather than the path of a file that holds one.
var secretValueOptions = []string{optPassword, optElevenLabsAPIKey, optNotifyURL}

// pathOptions are files and directories. A service does not start in the directory `install` ran
// in, so a relative one is made absolute.
var pathOptions = []string{
	optConfig, optDataDir, optDir, optPasswordFile, optTLSCert, optTLSKey, optElevenLabsKeyFile,
	optNotifyURLFile, optProtectedHostsFile, optBrowseRoot,
}

// ServiceFlags returns the flags that were given, as arguments for the service to start with, in
// --help order. A flag whose value is a secret is refused: the service's file is plain text, and
// its command line is visible in ps.
func ServiceFlags(flags *pflag.FlagSet) ([]string, error) {
	var args []string
	for _, opt := range options {
		flag := flags.Lookup(opt.name)
		if flag == nil || !flag.Changed {
			continue
		}
		if slices.Contains(secretValueOptions, opt.name) {
			return nil, fmt.Errorf("--%s would be written into the service's file; put it in a file only you can read (chmod 600) and pass --%s-file, or set `%s-file` in config.yaml",
				opt.name, opt.name, opt.name)
		}
		values := []string{flag.Value.String()}
		if opt.kind == kindList {
			values, _ = flags.GetStringSlice(opt.name)
		}
		for _, value := range values {
			value, err := servicePath(opt.name, value)
			if err != nil {
				return nil, err
			}
			args = append(args, "--"+opt.name+"="+value)
		}
	}
	return args, nil
}

// ServiceEnvValue is an option variable's value for the service: a relative path made absolute,
// anything else as it is.
func ServiceEnvValue(name, value string) (string, error) {
	for _, opt := range options {
		if !slices.Contains(opt.env, name) {
			continue
		}
		if opt.kind != kindList {
			return servicePath(opt.name, value)
		}
		parts := strings.Split(value, ",")
		for i, part := range parts {
			part, err := servicePath(opt.name, strings.TrimSpace(part))
			if err != nil {
				return "", err
			}
			parts[i] = part
		}
		return strings.Join(parts, ","), nil
	}
	return value, nil
}

// servicePath makes a path option's value absolute. "" and "~/…" mean the same anywhere.
func servicePath(option, value string) (string, error) {
	if !slices.Contains(pathOptions, option) || value == "" || value == "~" || strings.HasPrefix(value, "~/") {
		return value, nil
	}
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", fmt.Errorf("making --%s %q absolute: %w", option, value, err)
	}
	return absolute, nil
}

// EnvConfigKey is the config-file key to use instead of an environment variable: its option, or
// for a secret the option that names a file holding it. "" when no option reads the variable.
func EnvConfigKey(env string) string {
	for _, opt := range options {
		if !slices.Contains(opt.env, env) {
			continue
		}
		if slices.Contains(secretValueOptions, opt.name) {
			return opt.name + "-file"
		}
		return opt.name
	}
	return ""
}

// SessionState resolves only the session and its state directory. Controlling a service must
// work while the rest of the config does not load: `--bind tailnet` fails whenever Tailscale is
// down, which is just when someone wants its status and log.
func SessionState(flags *pflag.FlagSet, opts Options) (session, stateDir string, err error) {
	opts.fillDefaults()
	home, err := opts.HomeDir()
	if err != nil {
		return "", "", fmt.Errorf("finding home directory: %w", err)
	}
	l := &loader{flags: flags, opts: opts, home: home, sources: map[string]string{}}
	if _, err := l.readFile(); err != nil {
		return "", "", err
	}
	session = l.str(optSession)
	if !sessionNamePattern.MatchString(session) {
		return "", "", fmt.Errorf("--session %q is not a valid herdr session name; use letters, digits, '.', '_' or '-'", session)
	}
	return session, l.stateDir(session), nil
}

// stateDir is where a session's logs and sockets live: per session, so two crowsnests on two
// sessions never share them.
func (l *loader) stateDir(session string) string {
	return filepath.Join(l.xdgDir("XDG_STATE_HOME", ".local/state"), "crowsnest", session)
}
