package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/connect"
	"github.com/jclement/crowsnest/internal/link"
)

func TestConnectWakeAfterSleep(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ticks := make(chan time.Time, 2)
	ticks <- time.Time{}
	ticks <- time.Time{}
	samples := []time.Time{time.Unix(0, 0), time.Unix(2, 0), time.Unix(8*3600, 0)}
	go monitorWake(ctx, cancel, ticks, func() time.Time {
		now := samples[0]
		samples = samples[1:]
		return now
	})
	select {
	case <-ctx.Done():
		if len(ticks) != 0 {
			t.Fatal("disconnected during ordinary tick")
		}
	case <-time.After(time.Second):
		t.Fatal("stale control socket after wake")
	}
}

func TestConnectWorkstation(t *testing.T) {
	state, err := os.MkdirTemp("/tmp", "crow-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(state) }()
	t.Setenv("HOME", state)
	t.Setenv(connect.SocketEnv, filepath.Join(connect.Dir(state), "control.sock"))
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	var current atomic.Pointer[connect.Broker]
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { current.Load().Socket(w, r) }))
	defer server.Close()
	start := func() (*connect.Broker, func()) {
		b := connect.New(2769)
		stop, e := b.Start(ctx, state, "/unused")
		if e != nil {
			t.Fatal(e)
		}
		current.Store(b)
		return b, stop
	}
	b, stop := start()
	defer func() { stop() }()
	var allow atomic.Bool
	copied := make(chan []byte, 1)
	c := &client{origin: server.URL, key: link.Token(32), name: "Laptop", invite: b.Invite(), prompt: make(chan struct{}, 1),
		confirm: func(_ context.Context, msg string) bool {
			if strings.Contains(msg, "fixture text") {
				t.Error("clipboard content in prompt")
			}
			return allow.Load()
		},
		clipboard: func(_ context.Context, data []byte) error { copied <- data; return nil }}
	done := make(chan error, 1)
	go func() { done <- c.connect(ctx) }()
	defer func() {
		cancel()
		if e := <-done; e != nil && !errors.Is(e, context.Canceled) && !strings.Contains(e.Error(), "replaced") {
			t.Error(e)
		}
	}()
	waitFor(t, func() bool { return b.Status().Services != "" })
	src := filepath.Join(state, "test file.bin")
	data := bytes.Repeat([]byte{1, 2, 0, 255, 3}, 300000)
	if err = os.WriteFile(src, data, 0600); err != nil {
		t.Fatal(err)
	}
	send := func() int { return connect.Shim([]string{"crow", "send", src}) }
	if send() == 0 {
		t.Fatal("denied file accepted")
	}
	if _, err = os.Stat(filepath.Join(state, "Downloads")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("touched Downloads on denial")
	}
	allow.Store(true)
	for i := range 2 {
		if send() != 0 {
			t.Fatalf("file transfer %d failed", i+1)
		}
	}
	for _, name := range []string{"test file.bin", "test file (1).bin"} {
		got, e := os.ReadFile(filepath.Join(state, "Downloads", name))
		if e != nil || !bytes.Equal(data, got) {
			t.Fatalf("corrupt download %s, %v", name, e)
		}
	}
	if err = os.WriteFile(src, nil, 0600); err != nil || send() != 0 {
		t.Fatal("empty file transfer failed")
	}
	if files, e := os.ReadDir(filepath.Join(state, "Downloads")); e != nil || len(files) != 3 {
		t.Fatal("left partial downloads", files, e)
	}
	copyText := func() int {
		input, e := os.Open(src)
		if e != nil {
			t.Fatal(e)
		}
		defer func() { _ = input.Close() }()
		old := os.Stdin
		os.Stdin = input
		defer func() { os.Stdin = old }()
		return connect.Shim([]string{"pbcopy"})
	}
	text := bytes.Repeat([]byte("fixture text ✓\n"), 10000)
	if err = os.WriteFile(src, text, 0600); err != nil {
		t.Fatal(err)
	}
	allow.Store(false)
	if copyText() == 0 || len(copied) != 0 {
		t.Fatal("denied clipboard write")
	}
	allow.Store(true)
	if copyText() != 0 || !bytes.Equal(<-copied, text) {
		t.Fatal("clipboard write failed")
	}
	if connect.Shim([]string{"crow", "preview", "5173", "--name", "UI"}) != 0 {
		t.Fatal("naming failed")
	}
	if len(b.Status().Ports) > 0 {
		t.Fatal("label created a forward")
	}
	if err = b.Forward(5173, 0, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return b.Status().Ports[0].Local != 0 })
	if p := b.Status().Ports[0]; p.Name != "UI" || p.Dir == "" {
		t.Fatal(p)
	}
	stop()
	b, stop = start()
	waitFor(t, func() bool { return b.Status().Services != "" })
	if err = b.Forward(5173, 0, nil); err != nil {
		t.Fatal(err)
	}
	if b.Status().Ports[0].Name != "UI" {
		t.Fatal("label lost on restart")
	}
	if connect.Shim([]string{"crow", "preview", "5173", "--clear"}) != 0 || b.Status().Ports[0].Name != "" {
		t.Fatal("could not clear label")
	}
	b.Disconnect()
	if _, err = os.Stat(filepath.Join(connect.Dir(state), "resume.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("resume verifier retained")
	}
}
func TestConnectWorkstationLimits(t *testing.T) {
	for _, name := range []string{"", "../test", "dir/file", "a\\b", ".profile", "file\nname", "bad\u202efile", "file:stream"} {
		if link.ValidFile(name, 1) {
			t.Error(name)
		}
	}
	if link.ValidFile("image", link.MaxFile+1) || link.ValidFile("image", -1) || link.ValidCopy([]byte{0}) || link.ValidCopy([]byte{255}) || link.ValidCopy(bytes.Repeat([]byte("a"), link.MaxCopy+1)) {
		t.Error("invalid content accepted")
	}
}
