package config

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func parsedFlags(t *testing.T, args ...string) *pflag.FlagSet {
	t.Helper()
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	RegisterFlags(flags)
	if err := flags.Parse(args); err != nil {
		t.Fatal(err)
	}
	return flags
}

func TestServiceFlags(t *testing.T) {
	config, err := filepath.Abs("c.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ServiceFlags(parsedFlags(t, "--config", "c.yaml", "--bind", "tailnet,localhost", "--no-auth", "--model=", "--data-dir", "~/d"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--no-auth=true", "--bind=tailnet", "--bind=localhost", "--model=", "--data-dir=~/d", "--config=" + config}
	if !slices.Equal(got, want) {
		t.Errorf("flags %v\nwant  %v", got, want)
	}
	for _, name := range secretValueOptions {
		if _, err := ServiceFlags(parsedFlags(t, "--"+name, "hunter2")); err == nil || strings.Contains(err.Error(), "hunter2") || !knownOption(name+"-file") {
			t.Errorf("--%s: err = %v; it must be refused, without its value, and have a -file form", name, err)
		}
	}
}

// Every option that names a file or directory must be in pathOptions, or a relative one would
// mean something else to the service.
func TestPathOptionsAreComplete(t *testing.T) {
	for _, opt := range options {
		named := strings.HasSuffix(opt.name, "-file") || strings.HasSuffix(opt.name, "dir") || strings.HasPrefix(opt.name, "tls-") || opt.name == optConfig
		if named && !slices.Contains(pathOptions, opt.name) {
			t.Errorf("--%s looks like a path and is not in pathOptions", opt.name)
		}
	}
}

func TestServiceEnvValueAndConfigKey(t *testing.T) {
	if got, err := ServiceEnvValue("CROWSNEST_BROWSE_ROOTS", "/srv,rel"); err != nil || !strings.HasPrefix(got, "/srv,/") {
		t.Errorf("browse roots = %q, %v", got, err)
	}
	if got, err := ServiceEnvValue("PATH", "rel"); err != nil || got != "rel" {
		t.Errorf("PATH = %q, %v", got, err)
	}
	for env, want := range map[string]string{
		"CROWSNEST_PASSWORD": "password-file", "CROWSNEST_PASSWORD_FILE": "password-file", "CROWSNEST_TLS_KEY": "tls-key",
		"SUPPRESS_AUTH": "no-auth", "GITHUB_TOKEN": "",
	} {
		if got := EnvConfigKey(env); got != want {
			t.Errorf("%s: %q, want %q", env, got, want)
		}
	}
}

func TestSessionStateNeedsNothingElseToLoad(t *testing.T) {
	opts := Options{
		Getenv:  func(string) (string, bool) { return "", false },
		HomeDir: func() (string, error) { return t.TempDir(), nil },
	}
	session, stateDir, err := SessionState(parsedFlags(t, "--session", "work", "--bind", "no-such-interface"), opts)
	if err != nil || session != "work" || !strings.HasSuffix(stateDir, "/.local/state/crowsnest/work") {
		t.Errorf("session %q, state %q, %v", session, stateDir, err)
	}
	if _, _, err := SessionState(parsedFlags(t, "--session", "../x"), opts); err == nil {
		t.Error("a session name that escapes its directory was accepted")
	}
}
