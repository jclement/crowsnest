package connect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/link"
	psnet "github.com/shirou/gopsutil/v4/net"
)

// The host owns these choices across disconnects and computer replacements.
type PortPolicy struct {
	Enabled  bool  `json:"enabled"`
	Excluded []int `json:"excluded"`
}

func (b *Broker) WatchPorts(ctx context.Context, state string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.policyFile = filepath.Join(Dir(state), "ports.json")
	policy := PortPolicy{Enabled: true, Excluded: []int{5432}}
	raw, err := os.ReadFile(b.policyFile) //nolint:gosec // private instance configuration
	if !errors.Is(err, os.ErrNotExist) && (err != nil || json.Unmarshal(raw, &policy) != nil || policy.validate() != nil) {
		b.portWarning = "Could not load host port settings. Save valid settings to resume forwarding."
		b.policy = PortPolicy{}
	} else {
		b.policy = policy
	}
	name, _ := os.Hostname()
	go func() {
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			b.mu.Lock()
			p := b.current
			active := p != nil && p.ctx.Err() == nil && b.policy.Enabled
			b.mu.Unlock()
			if !active {
				continue
			}
			var ports map[int]string
			var err error
			if !strings.EqualFold(p.name, name) {
				poll, stop := context.WithTimeout(ctx, 4*time.Second)
				ports, err = ownListeners(poll, os.Getpid())
				stop()
			}
			b.reconcile(p, ports, err)
		}
	}()
}

func (policy PortPolicy) validate() error {
	for _, port := range policy.Excluded {
		if port < 1024 || port > 65535 {
			return errors.New("enter excluded ports between 1024 and 65535")
		}
	}
	return nil
}

func (b *Broker) SetPortPolicy(policy PortPolicy) error {
	if err := policy.validate(); err != nil {
		return err
	}
	policy.Excluded = slices.Clone(policy.Excluded)
	slices.Sort(policy.Excluded)
	policy.Excluded = slices.Compact(policy.Excluded)
	b.changes.Lock()
	defer b.changes.Unlock()
	if b.policyFile == "" {
		return errors.New("host port settings unavailable")
	}
	tmp, err := os.CreateTemp(filepath.Dir(b.policyFile), ".ports-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	err = json.NewEncoder(tmp).Encode(policy)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp.Name(), b.policyFile); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.policy = policy
	b.portWarning = ""
	for n, m := range b.ports {
		if m.Project == 0 && (slices.Contains(policy.Excluded, n) || (!policy.Enabled && m.Auto)) {
			m.cancel()
			delete(b.ports, n)
		}
	}
	b.syncPorts()
	return nil
}

// Reconcile a single snapshot, retaining unchanged mappings and explicit VM
// previews. A stale poll must never attach a port to the next pairing.
func (b *Broker) reconcile(p *peer, found map[int]string, err error) {
	b.changes.Lock()
	defer b.changes.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	if p != b.current || p.ctx.Err() != nil || !b.policy.Enabled {
		return
	}
	b.portWarning = ""
	if err != nil {
		b.portWarning = "Could not read local listeners. Check the host or forward a port manually."
		found = nil
	}
	for _, m := range b.ports {
		if m.Project != 0 {
			delete(found, m.host)
		}
	}
	changed := false
	for n, m := range b.ports {
		if m.Auto && found[n] != m.address {
			m.cancel()
			delete(b.ports, n)
			changed = true
		}
	}
	var add []int
	for n := range found {
		if n >= 1024 && n <= 65535 && n != b.serverPort && b.ports[n] == nil && !slices.Contains(b.policy.Excluded, n) {
			add = append(add, n)
		}
	}
	slices.Sort(add)
	for _, n := range add {
		if len(b.ports) >= 32 {
			b.portWarning = "32 ports forwarded. Exclude unused ports to make room."
			break
		}
		ctx, cancel := context.WithCancel(context.Background())
		b.ports[n] = &mapping{Port: link.Port{Port: n, Auto: true}, host: n, address: found[n], ctx: ctx, cancel: cancel}
		changed = true
	}
	if changed {
		b.syncPorts()
	}
}

// Only local socket metadata is used. Never probe a network or connect to a
// service to discover it. Prefer IPv4 for dual-stack listeners.
func ownListeners(ctx context.Context, skipPID int) (map[int]string, error) {
	ports := map[int]string{}
	add := func(ip string, port int) {
		switch ip {
		case "127.0.0.1", "0.0.0.0", "*":
			ports[port] = "127.0.0.1"
		case "::", "::1":
			if ports[port] == "" {
				ports[port] = "::1"
			}
		}
	}
	uid := os.Geteuid()
	if runtime.GOOS == "darwin" {
		out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-u", strconv.Itoa(uid), "-iTCP", "-sTCP:LISTEN", "-Fn").Output() //nolint:gosec // only the numeric effective UID varies
		if err != nil {
			return nil, err
		}
		skip := false
		for line := range strings.SplitSeq(string(out), "\n") {
			if strings.HasPrefix(line, "p") {
				skip = line == "p"+strconv.Itoa(skipPID)
			}
			if skip || !strings.HasPrefix(line, "n") {
				continue
			}
			host, value, e := net.SplitHostPort(line[1:])
			port, e2 := strconv.Atoi(value)
			if e == nil && e2 == nil {
				add(host, port)
			}
		}
		return ports, nil
	}
	rows, err := psnet.ConnectionsWithContext(ctx, "tcp")
	if err != nil {
		return nil, fmt.Errorf("read local listeners: %w", err)
	}
	for _, row := range rows {
		if row.Status == "LISTEN" && len(row.Uids) > 0 && int(row.Uids[0]) == uid && int(row.Pid) != skipPID {
			add(row.Laddr.IP, int(row.Laddr.Port))
		}
	}
	return ports, nil
}
