package connect

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jclement/crowsnest/internal/link"
)

func TestConnectHostPorts(t *testing.T) {
	state := t.TempDir()
	if err := os.Mkdir(Dir(state), 0700); err != nil {
		t.Fatal(err)
	}
	load := func() *Broker {
		b := New(2769)
		ctx, cancel := context.WithCancel(t.Context())
		cancel() // snapshots are supplied below
		b.WatchPorts(ctx, state)
		t.Cleanup(b.Disconnect)
		return b
	}
	b := load()
	ctx, cancel := context.WithCancel(t.Context())
	p := &peer{ctx: ctx, cancel: cancel, out: make(chan link.Message, 32)}
	b.replace(p)
	if err := b.Forward(5432, 0, nil); err == nil {
		t.Fatal("manual host forward ignored exclusion")
	}
	if err := b.Forward(8000, 1, func() (int, func(), error) { return 49800, func() {}, nil }); err != nil {
		t.Fatal(err)
	}
	scan := func() {
		b.reconcile(p, map[int]string{80: "127.0.0.1", 2769: "127.0.0.1", 5432: "127.0.0.1", 5173: "::1", 49800: "127.0.0.1"}, nil)
	}
	scan()
	first := b.Status()
	if len(first.Ports) != 2 || first.Ports[0].Port != 5173 || !first.Ports[0].Auto || first.Ports[1].Project != 1 {
		t.Fatalf("unexpected forwards %+v", first.Ports)
	}
	live := b.ports[5173].ctx
	scan()
	if live.Err() != nil {
		t.Fatal("unchanged listener interrupted")
	}
	b.reconcile(p, nil, nil)
	if live.Err() == nil || len(b.Status().Ports) != 1 {
		t.Fatal("stale listener or missing sandbox")
	}
	scan()
	if err := b.SetPortPolicy(PortPolicy{Enabled: true, Excluded: []int{5432, 5173, 5432}}); err != nil {
		t.Fatal(err)
	}
	if len(b.Status().Ports) != 1 {
		t.Fatal("exclusion failed to stop existing forward")
	}
	scan()
	if len(b.Status().Ports) != 1 {
		t.Fatal("excluded port returned")
	}
	if err := b.SetPortPolicy(PortPolicy{Enabled: true, Excluded: []int{70000}}); err == nil {
		t.Fatal("invalid exclusion")
	}
	if !slices.Equal(load().Status().Policy.Excluded, []int{5173, 5432}) {
		t.Fatal("host did not remember exclusions")
	}
	if err := b.SetPortPolicy(PortPolicy{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	scan()
	if len(b.Status().Ports) != 1 || load().Status().Policy.Enabled {
		t.Fatal("disabled discovery still running")
	}
	if err := os.WriteFile(filepath.Join(Dir(state), "ports.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if status := load().Status(); status.Policy.Enabled || status.PortWarning == "" {
		t.Fatal("broken config should disable automatic forwarding")
	}
}

func TestConnectFindLocalListener(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	port := listener.Addr().(*net.TCPAddr).Port
	found, err := ownListeners(t.Context(), -1)
	if err != nil || found[port] != "127.0.0.1" {
		t.Fatalf("missing test listener: %v", err)
	}
}
