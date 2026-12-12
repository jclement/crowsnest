package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Tested sbx versions: crowsnest offers sandboxes only inside this range, because sbx ships
// weekly with breaking changes (DESIGN.md 25.9). Raise MaxVersion after testing a new release.
var (
	MinVersion = [3]int{0, 56, 0}
	MaxVersion = [3]int{0, 57, 0} // exclusive
)

// State is what detection found, worst first.
type State string

const (
	StateMissing     State = "missing"     // no sbx on PATH
	StateUnsupported State = "unsupported" // wrong platform or untested version
	StateDaemonDown  State = "daemon_down" // sbx answers, its daemon does not run
	StateSignedOut   State = "signed_out"  // sbx diagnose says not authenticated
	StateNoPolicy    State = "no_policy"   // the global network policy was never initialised
	StateNoBinary    State = "no_binary"   // no Linux crowsnest for hooks inside the VM
	StateReady       State = "ready"
)

// Status is one detection: the state, a sentence for the human and the command that fixes it.
type Status struct {
	State   State     `json:"state"`
	Version string    `json:"version,omitempty"`
	Detail  string    `json:"detail"`
	Fix     string    `json:"fix,omitempty"`
	At      time.Time `json:"at"`
}

// Ready reports whether sandboxes can be used.
func (s Status) Ready() bool { return s.State == StateReady }

// Prober runs detection. Every probe is read-only: `sbx version`, `sbx daemon status --json`,
// and at most once a day `sbx diagnose --json` (it goes to the network). It never runs `sbx ls`
// or `sbx exec`, which start things.
type Prober struct {
	Run Runner
	// LookPath finds sbx (exec.LookPath when nil).
	LookPath func(string) (string, error)
	// LinuxBinary reports the Linux crowsnest mounted into sandboxes ("" when there is none).
	LinuxBinary func() string
	// GOOS and GOARCH default to the running ones (tests set them).
	GOOS, GOARCH string
	// DiagnoseEvery is how often diagnose runs (default 24 h).
	DiagnoseEvery time.Duration
	// NoDiagnose skips `sbx diagnose` (it goes to the network): doctor runs it only with --deep.
	NoDiagnose bool
	Now        func() time.Time

	mu          sync.Mutex
	diagnosedAt time.Time
	diagnosis   diagnosis
}

type diagnosis struct {
	ran                  bool
	authenticated        bool
	policy               bool
	virtualizationFailed bool
}

// Probe detects whether sandboxes can be used now. It is cheap enough for the System page: two
// short local commands, plus diagnose once a day.
func (p *Prober) Probe(ctx context.Context) Status {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	status := p.probe(ctx)
	status.At = now()
	return status
}

func Supported(os, arch string) bool {
	return os == "darwin" && arch == "arm64" || os == "linux" && (arch == "amd64" || arch == "arm64")
}

func (p *Prober) probe(ctx context.Context) Status {
	goos, goarch := p.GOOS, p.GOARCH
	if goos == "" {
		goos, goarch = runtime.GOOS, runtime.GOARCH
	}
	if !Supported(goos, goarch) {
		return Status{State: StateUnsupported, Detail: "Local VMs require Linux x86-64 or ARM64 with KVM, or an Apple silicon Mac."}
	}
	look := p.LookPath
	if look == nil {
		look = exec.LookPath
	}
	if _, err := look(Binary); err != nil {
		if goos == "linux" {
			return Status{State: StateMissing, Detail: "Install sbx on the Linux host and enable KVM.", Fix: "https://docs.docker.com/ai/sandboxes/install"}
		}
		return Status{State: StateMissing, Detail: "Docker Sandboxes (sbx) is not installed.", Fix: "brew install --cask sbx"}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := p.Run(ctx, "version")
	if err != nil {
		return Status{State: StateUnsupported, Detail: "sbx is installed but `sbx version` failed: " + err.Error()}
	}
	version, ok := parseVersion(out.Stdout)
	if !ok {
		return Status{State: StateUnsupported, Detail: "sbx printed a version crowsnest cannot read: " + firstLine(out.Stdout, 120)}
	}
	text := fmt.Sprintf("%d.%d.%d", version[0], version[1], version[2])
	if !inRange(version) {
		return Status{State: StateUnsupported, Version: text,
			Detail: fmt.Sprintf("sbx %s is outside the versions crowsnest is tested with (%d.%d.x).", text, MinVersion[0], MinVersion[1])}
	}
	daemon, err := p.Run(ctx, "daemon", "status", "--json")
	if err != nil || !daemonRunning(daemon.Stdout) {
		return Status{State: StateDaemonDown, Version: text, Detail: "The sandbox daemon is not running.", Fix: "sbx daemon start"}
	}
	if d := p.diagnose(ctx); !p.NoDiagnose && d.ran {
		if d.virtualizationFailed {
			return Status{State: StateUnsupported, Version: text, Detail: "Local virtualization is unavailable. On Linux check KVM access for the Crowsnest service user."}
		}
		if !d.authenticated {
			return Status{State: StateSignedOut, Version: text, Detail: "sbx is not signed in to Docker.", Fix: "sbx login"}
		}
		if !d.policy {
			return Status{State: StateNoPolicy, Version: text, Detail: "sbx's network policy was never initialised.", Fix: "sbx policy init balanced"}
		}
	}
	if p.LinuxBinary != nil && p.LinuxBinary() == "" {
		return Status{State: StateNoBinary, Version: text,
			Detail: "No Linux crowsnest binary for hooks inside the sandbox.", Fix: "mise run build:linux (or set CROWSNEST_SANDBOX_BINARY)"}
	}
	return Status{State: StateReady, Version: text, Detail: "Sandboxes: ready (sbx " + text + ")."}
}

// diagnose runs `sbx diagnose --json` at most once per DiagnoseEvery and remembers the answer.
// A diagnose that fails or prints nothing readable is not a verdict: the probe goes on.
func (p *Prober) diagnose(ctx context.Context) diagnosis {
	if p.NoDiagnose {
		return diagnosis{}
	}
	every := p.DiagnoseEvery
	if every <= 0 {
		every = 24 * time.Hour
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !forceProbe(ctx) && p.diagnosis.ran && time.Since(p.diagnosedAt) < every {
		return p.diagnosis
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	out, err := p.Run(ctx, "diagnose", "--json")
	if err != nil && out.Stdout == "" {
		return diagnosis{}
	}
	d, ok := parseDiagnosis(out.Stdout)
	if !ok {
		return diagnosis{}
	}
	p.diagnosis, p.diagnosedAt = d, time.Now()
	return d
}

func parseDiagnosis(out string) (diagnosis, bool) {
	var report struct {
		Checks []struct {
			ID, Status, Message string
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil || len(report.Checks) == 0 {
		return diagnosis{}, false
	}
	d := diagnosis{ran: true, authenticated: true, policy: true}
	for _, check := range report.Checks {
		switch check.ID {
		case "virtualization":
			d.virtualizationFailed = check.Status == "fail"
		case "authentication":
			d.authenticated = check.Status == "pass"
		case "global-network-policy":
			d.policy = check.Status == "pass"
		}
	}
	return d, true
}

var versionPattern = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

func parseVersion(out string) ([3]int, bool) {
	m := versionPattern.FindStringSubmatch(out)
	if m == nil {
		return [3]int{}, false
	}
	var v [3]int
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return [3]int{}, false
		}
		v[i] = n
	}
	return v, true
}

func inRange(v [3]int) bool { return compare(v, MinVersion) >= 0 && compare(v, MaxVersion) < 0 }

func compare(a, b [3]int) int {
	for i := range a {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func daemonRunning(out string) bool {
	var status struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		return false
	}
	return strings.EqualFold(status.Status, "running")
}

type refreshKey struct{}

func Refresh(ctx context.Context) context.Context { return context.WithValue(ctx, refreshKey{}, true) }
func forceProbe(ctx context.Context) bool         { return ctx.Value(refreshKey{}) == true }
