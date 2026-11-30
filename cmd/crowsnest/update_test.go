package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/doctor"
	"github.com/jclement/crowsnest/internal/httpd"
	"github.com/jclement/crowsnest/internal/update"
)

// fakeGitHub answers releases/latest with a signed-looking v1.2.3 for this platform.
func fakeGitHub(t *testing.T) *update.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"tag_name":"v1.2.3","html_url":"https://example.invalid/v1.2.3","assets":[
			{"name":"crowsnest_1.2.3_%s_%s.tar.gz","browser_download_url":"https://example.invalid/a"},
			{"name":"checksums.txt","browser_download_url":"https://example.invalid/c"},
			{"name":"checksums.txt.sigstore.json","browser_download_url":"https://example.invalid/b"}]}`,
			runtime.GOOS, runtime.GOARCH)
	}))
	t.Cleanup(server.Close)
	return &update.Client{API: server.URL, HTTP: server.Client(), UserAgent: "test",
		Verify: func(_, _ []byte, _ string) error { return errors.New("tests never install") }}
}

func TestUpdateCheckExitCodes(t *testing.T) {
	if update.InContainer() {
		t.Skip("self-update is refused inside a container")
	}
	brew := update.Install{Method: update.MethodHomebrew, Command: update.HomebrewCommand}
	cases := []struct {
		name, current string
		client        *update.Client
		wantCode      int
		wantOutput    []string
	}{
		{"a newer release", "v1.0.0", fakeGitHub(t), exitUpdateAvailable,
			[]string{"crowsnest v1.2.3 is available (running v1.0.0)", update.HomebrewCommand}},
		{"up to date", "v1.2.3", fakeGitHub(t), 0, []string{"crowsnest v1.2.3 is up to date"}},
		{"ahead of the latest", "v1.3.0", fakeGitHub(t), 0, []string{"crowsnest v1.3.0 is up to date (the latest release is v1.2.3)"}},
		{"GitHub out of reach", "v1.0.0", &update.Client{API: "http://127.0.0.1:1", HTTP: http.DefaultClient}, 1, nil},
		{"a development build", "dev", fakeGitHub(t), 1, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := runUpdateCheck(context.Background(), &out, tc.client, tc.current, brew)
			if code := exitCodeFor(err); code != tc.wantCode {
				t.Fatalf("exit code %d (%v), want %d", code, err, tc.wantCode)
			}
			for _, want := range tc.wantOutput {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output %q lacks %q", out.String(), want)
				}
			}
		})
	}
}

func TestUpdateRefusesADevBuild(t *testing.T) {
	running := func(context.Context) *doctor.Live {
		t.Error("looked for a running crowsnest although nothing was installed")
		return nil
	}
	err := runUpdate(context.Background(), &bytes.Buffer{}, fakeGitHub(t), "dev", running)
	var refusal *update.Refusal
	if !errors.As(err, &refusal) || !strings.Contains(err.Error(), "development build") {
		t.Fatalf("want the dev-build refusal, got %v", err)
	}
}

func TestUpgradeIsUpdate(t *testing.T) {
	command, _, err := newRootCommand().Find([]string{"upgrade"})
	if err != nil || command.Name() != "update" {
		t.Fatalf("`crowsnest upgrade` finds %q, %v", command.Name(), err)
	}
}

func TestRestartAdvice(t *testing.T) {
	const binary, old = "/home/u/bin/crowsnest", "v1.0.0"
	cases := []struct {
		name string
		live *doctor.Live
		same bool
	}{
		{"nothing running", nil, false},
		{"the binary just replaced", &doctor.Live{Version: old, Executable: binary}, true},
		{"another binary of the same version", &doctor.Live{Version: old, Executable: "/opt/crowsnest"}, false},
		{"one too old to name its binary, same version", &doctor.Live{Version: old}, true},
		{"one too old to name its binary, another version", &doctor.Live{Version: "v0.9.0"}, false},
	}
	for _, tc := range cases {
		advice := restartAdvice(tc.live, binary, old)
		if same := strings.Contains(advice, "is still v1.0.0"); same != tc.same || !strings.Contains(strings.ToLower(advice), "restart") {
			t.Errorf("%s: %q", tc.name, advice)
		}
	}
	service := restartAdvice(&doctor.Live{Version: old, Executable: binary, Supervised: "launchd"}, binary, old)
	if !strings.Contains(service, "crowsnest service restart") {
		t.Errorf("a service: %q", service)
	}
}

// TestDemoUpdateNeedsItsVariable: --demo alone has no updater and nothing for the card to offer,
// and the variable does nothing without --demo.
func TestDemoUpdateNeedsItsVariable(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	deps := httpd.Deps{Config: config.Config{Demo: true}, Version: "v9"}
	wireUpdates(context.Background(), &deps, logger, func() {})
	if deps.Updater != nil || deps.Install != (update.Install{}) || deps.Version != "v9" {
		t.Fatalf("plain --demo got %+v %+v %q", deps.Updater, deps.Install, deps.Version)
	}
	t.Setenv(envDemoUpdate, demoUpdateSelf)
	wireUpdates(context.Background(), &deps, logger, func() {})
	if _, ok := deps.Updater.(*demoUpdater); !ok || deps.Version != demoOldVersion {
		t.Fatalf("the scripted update is off: %+v %q", deps.Updater, deps.Version)
	}
	real := httpd.Deps{Version: version}
	wireUpdates(context.Background(), &real, logger, func() {}) // a test binary is a dev build
	if real.Updater != nil || real.Install.Method != update.MethodDev || real.Version != version {
		t.Fatalf("%s worked without --demo: %+v %+v", envDemoUpdate, real.Updater, real.Install)
	}
}
