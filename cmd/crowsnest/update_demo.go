// A scripted self-update for the hermetic suite (web/e2e/hermetic/update.spec.ts).
//
// It exists only under --demo with CROWSNEST_DEMO_UPDATE set, like the other CROWSNEST_DEMO_*
// fakes. It never contacts GitHub and never writes a file. Its restart is the real one: the demo
// process stops and execs its own, unchanged binary, which then says it is the new version.

package main

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"time"

	"github.com/jclement/crowsnest/internal/update"
)

// envDemoUpdate picks the scripted update: one of the demoUpdate values below.
const envDemoUpdate = "CROWSNEST_DEMO_UPDATE"

const (
	demoUpdateSelf      = "self"      // a newer release that installs
	demoUpdateFail      = "fail"      // a newer release whose verification fails
	demoUpdateCheck     = "check"     // a newer release that only "Check now" finds
	demoUpdateHomebrew  = "homebrew"  // a newer release, and brew owns the binary
	demoUpdateContainer = "container" // a container, which never checks
	demoUpdateDone      = "done"      // what the fake sets for the process its restart starts
)

const (
	demoOldVersion = "v1.0.0"
	demoNewVersion = "v1.1.0"
	// demoApplyTime is long enough for a test to see the progress line.
	demoApplyTime = 700 * time.Millisecond
)

// demoUpdate is a scripted updater, the install it pretends to be, and the version it reports.
type demoUpdate struct {
	updater *demoUpdater // nil where a real one would be (a container)
	install update.Install
	version string
}

// newDemoUpdate returns the scripted update for mode, or nil for an unknown or empty one.
func newDemoUpdate(mode string, restart func()) *demoUpdate {
	self := update.Install{Method: update.MethodSelf, Command: update.SelfCommand}
	scripted := &demoUpdate{updater: &demoUpdater{restart: restart}, install: self, version: demoOldVersion}
	switch mode {
	case demoUpdateSelf:
		scripted.updater.found.Store(true)
	case demoUpdateFail:
		scripted.updater.found.Store(true)
		scripted.updater.fails = true
	case demoUpdateCheck:
		scripted.updater.hidden = true
	case demoUpdateHomebrew:
		scripted.updater.found.Store(true)
		scripted.install = update.Install{Method: update.MethodHomebrew, Command: update.HomebrewCommand}
	case demoUpdateContainer:
		scripted.updater = nil
		scripted.install = update.Install{Method: update.MethodContainer, Command: update.ContainerCommand}
	case demoUpdateDone:
		scripted.version = demoNewVersion
	default:
		return nil
	}
	return scripted
}

// demoUpdater implements httpd.Updater without a network or a file.
type demoUpdater struct {
	found   atomic.Bool
	hidden  bool // Check finds the release
	fails   bool // Apply fails
	restart func()
}

func (u *demoUpdater) Available() (update.Release, bool) {
	if !u.found.Load() {
		return update.Release{}, false
	}
	return update.Release{Version: demoNewVersion[1:], TagName: demoNewVersion,
		URL: "https://github.com/jclement/crowsnest/releases/tag/" + demoNewVersion}, true
}

func (u *demoUpdater) Check(context.Context) (time.Time, error) {
	if u.hidden {
		u.found.Store(true)
	}
	return time.Now(), nil
}

func (u *demoUpdater) Apply(context.Context) (update.Release, error) {
	time.Sleep(demoApplyTime)
	if u.fails {
		return update.Release{}, errors.New("demo: the signature did not verify")
	}
	release, ok := u.Available()
	if !ok {
		return update.Release{}, &update.Refusal{Reason: "crowsnest is already the latest release"}
	}
	return release, nil
}

// Restart tells the next process, through the environment it inherits, that it is the new one.
func (u *demoUpdater) Restart() {
	_ = os.Setenv(envDemoUpdate, demoUpdateDone)
	u.restart()
}
