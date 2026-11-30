package httpd

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/update"
)

// fakeUpdater is a scripted Updater.
type fakeUpdater struct {
	available *update.Release
	applyErr  error
	applied   atomic.Int32
	restarted atomic.Int32
	checkErr  error
	found     *update.Release // what Check makes available
	hold      chan struct{}   // when set, Apply waits for it to close
}

var fakeCheckedAt = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

func (f *fakeUpdater) Check(context.Context) (time.Time, error) {
	if f.found != nil {
		f.available = f.found
	}
	return fakeCheckedAt, f.checkErr
}

func (f *fakeUpdater) Available() (update.Release, bool) {
	if f.available == nil {
		return update.Release{}, false
	}
	return *f.available, true
}

func (f *fakeUpdater) Apply(context.Context) (update.Release, error) {
	f.applied.Add(1)
	if f.hold != nil {
		<-f.hold
	}
	if f.applyErr != nil {
		return update.Release{}, f.applyErr
	}
	return update.Release{TagName: "v10.0.0", Version: "10.0.0"}, nil
}

func (f *fakeUpdater) Restart() { f.restarted.Add(1) }

func TestHealthReportsAnAvailableUpdate(t *testing.T) {
	h := newHarness(t, harnessOptions{updater: &fakeUpdater{available: &update.Release{
		TagName: "v10.0.0", Version: "10.0.0", URL: "https://github.com/jclement/crowsnest/releases/tag/v10.0.0",
	}}})
	response := h.do(request(http.MethodGet, "/api/v1/health", ""))
	var envelope struct{ Data HealthResponse }
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	want := HealthResponse{Status: "ok", Version: "v9.9.9-test", UpdateAvailable: true, LatestVersion: "v10.0.0",
		ReleaseURL: "https://github.com/jclement/crowsnest/releases/tag/v10.0.0"}
	if envelope.Data != want {
		t.Fatalf("health %+v, want %+v", envelope.Data, want)
	}
}

func TestAdminUpdateNeedsASession(t *testing.T) {
	updater := &fakeUpdater{}
	h := newHarness(t, harnessOptions{updater: updater})
	if response := h.do(request(http.MethodPost, "/api/v1/admin/update", "")); response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d without a session", response.Code)
	}
	cross := withCookie(request(http.MethodPost, "/api/v1/admin/update", ""), h.login())
	cross.Header.Set("Origin", "https://evil.example")
	if response := h.do(cross); response.Code != http.StatusForbidden {
		t.Fatalf("status %d from another origin", response.Code)
	}
	if updater.applied.Load() != 0 {
		t.Fatal("an update ran for a request that was refused")
	}
}

func TestAdminUpdateInstallsAndRestarts(t *testing.T) {
	updater := &fakeUpdater{}
	h := newHarness(t, harnessOptions{updater: updater})
	response := h.do(withCookie(request(http.MethodPost, "/api/v1/admin/update", ""), h.login()))
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var envelope struct{ Data AdminUpdateResponse }
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data != (AdminUpdateResponse{Updated: true, Version: "v10.0.0", Restarting: true}) {
		t.Fatalf("response %+v", envelope.Data)
	}
	deadline := time.Now().Add(5 * time.Second)
	for updater.restarted.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if updater.restarted.Load() != 1 {
		t.Fatal("the server did not restart after a successful update")
	}
}

func TestAdminUpdateRefusalsAndFailures(t *testing.T) {
	cases := []struct {
		name     string
		updater  Updater
		status   int
		contains string
	}{
		{"no updater", nil, http.StatusConflict, "Self-update is off"},
		{"refused", &fakeUpdater{applyErr: update.ErrDocker}, http.StatusConflict, "pull a new image"},
		{"current", &fakeUpdater{applyErr: &update.Refusal{Reason: "crowsnest v9.9.9 is already the latest release"}}, http.StatusConflict, "already the latest"},
		// A failure's detail stays in the log; the response says what to do.
		{"failed", &fakeUpdater{applyErr: errors.New("GET https://internal/x: verification failed: bad SCT")}, http.StatusBadGateway, "nothing was changed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, harnessOptions{updater: tc.updater})
			response := h.do(withCookie(request(http.MethodPost, "/api/v1/admin/update", ""), h.login()))
			if response.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", response.Code, tc.status, response.Body)
			}
			body := decodeError(t, response)
			if !strings.Contains(body.Message, tc.contains) {
				t.Fatalf("message %q lacks %q", body.Message, tc.contains)
			}
			if strings.Contains(body.Message, "bad SCT") {
				t.Fatal("internal error text leaked into the response")
			}
			if fake, ok := tc.updater.(*fakeUpdater); ok && fake.restarted.Load() != 0 {
				t.Fatal("restarted after a refused or failed update")
			}
		})
	}
}

func TestHealthSaysHowToUpdate(t *testing.T) {
	h := newHarness(t, harnessOptions{install: update.Install{Method: update.MethodHomebrew, Command: update.HomebrewCommand}})
	response := h.do(request(http.MethodGet, "/api/v1/health", ""))
	var envelope struct{ Data HealthResponse }
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.UpdateMethod != update.MethodHomebrew || envelope.Data.UpdateCommand != update.HomebrewCommand {
		t.Fatalf("health %+v", envelope.Data)
	}
}

func TestUpdateCheckReportsWhatItFound(t *testing.T) {
	h := newHarness(t, harnessOptions{updater: &fakeUpdater{found: &update.Release{TagName: "v10.0.0", URL: "https://example.invalid/v10"}}})
	response := h.do(withCookie(request(http.MethodPost, "/api/v1/admin/update/check", ""), h.login()))
	var envelope struct{ Data UpdateCheckResponse }
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || response.Code != http.StatusOK {
		t.Fatalf("status %d, %v: %s", response.Code, err, response.Body)
	}
	if got := envelope.Data; !got.UpdateAvailable || got.LatestVersion != "v10.0.0" || !got.CheckedAt.Equal(fakeCheckedAt) {
		t.Fatalf("response %+v", got)
	}
}

func TestUpdateCheckRefusalsAndFailures(t *testing.T) {
	path := "/api/v1/admin/update/check"
	h := newHarness(t, harnessOptions{updater: &fakeUpdater{checkErr: errors.New("dial tcp 10.1.2.3: refused")}})
	if response := h.do(request(http.MethodPost, path, "")); response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d without a session", response.Code)
	}
	response := h.do(withCookie(request(http.MethodPost, path, ""), h.login()))
	if response.Code != http.StatusBadGateway || strings.Contains(response.Body.String(), "10.1.2.3") {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	off := newHarness(t, harnessOptions{})
	if response := off.do(withCookie(request(http.MethodPost, path, ""), off.login())); response.Code != http.StatusConflict {
		t.Fatalf("status %d with no updater", response.Code)
	}
}

// TestOneUpdateAtATime: a second press, from another tab, while the first is still installing.
func TestOneUpdateAtATime(t *testing.T) {
	updater := &fakeUpdater{hold: make(chan struct{}), applyErr: errors.New("no network")}
	h := newHarness(t, harnessOptions{updater: updater})
	cookie := h.login()
	post := func() int {
		return h.do(withCookie(request(http.MethodPost, "/api/v1/admin/update", ""), cookie)).Code
	}
	first := make(chan int, 1)
	go func() { first <- post() }()
	deadline := time.Now().Add(5 * time.Second)
	for updater.applied.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if code := post(); code != http.StatusConflict {
		t.Errorf("a second update during the first answered %d", code)
	}
	close(updater.hold)
	if code := <-first; code != http.StatusBadGateway {
		t.Errorf("the first update answered %d", code)
	}
	if code := post(); code != http.StatusBadGateway || updater.applied.Load() != 2 {
		t.Errorf("after a failure another attempt must run: %d, %d attempts", code, updater.applied.Load())
	}
}
