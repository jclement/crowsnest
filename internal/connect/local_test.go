package connect

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/link"
)

func TestConnectLocal(t *testing.T) {
	state, err := os.MkdirTemp("/tmp", "crow-shell-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(state) }()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b := New(2769)
	closeBroker, err := b.Start(t.Context(), state, exe)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBroker()
	t.Setenv("SSH_AUTH_SOCK", "/existing")
	env := TerminalEnv(state)
	if env["SSH_AUTH_SOCK"] != "" || !strings.HasPrefix(env["PATH"], filepath.Join(state, "connect", "bin")+":") {
		t.Fatal("unexpected shell setup")
	}
	t.Setenv("ZDOTDIR", "/custom")
	if _, overridden := TerminalEnv(state)["ZDOTDIR"]; overridden {
		t.Fatal("custom ZDOTDIR should be preserved")
	}
	t.Setenv("CROWSNEST_CONNECT_SSH", "1")
	if got := TerminalEnv(state)["SSH_AUTH_SOCK"]; got != filepath.Join(state, "connect", "agent.sock") {
		t.Fatal(got)
	}
	b.Fallback(true)
	conn, err := net.DialTimeout("unix", env[SocketEnv], time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err = json.NewEncoder(conn).Encode(link.Message{Kind: "op"}); err != nil {
		t.Fatal(err)
	}
	var result link.Message
	if err = json.NewDecoder(conn).Decode(&result); err != nil || result.Kind != "host" {
		t.Fatal(result, err)
	}
}

func TestConnectPendingRequestCancelled(t *testing.T) {
	b := New(2769)
	ctx, cancel := context.WithCancel(t.Context())
	p := &peer{ctx: ctx, cancel: cancel, out: make(chan link.Message, 3), replies: make(map[string]chan link.Message)}
	b.current = p
	b.Fallback(true)
	result := make(chan error, 1)
	go func() { _, err := b.Call(t.Context(), link.Message{Kind: "op"}); result <- err }()
	req := <-p.out
	b.Disconnect()
	b.receive(p, link.Message{Kind: "reply", ID: req.ID})
	select {
	case err := <-result:
		if !errors.Is(err, ErrOffline) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("call left hanging")
	}
}

func TestConnectTemplateAndRun(t *testing.T) {
	resolve := func(ref string) (string, error) {
		if ref != "op://Demo/Example/Test" {
			return "", errors.New("denied")
		}
		return "fixture", nil
	}
	dir := t.TempDir()
	in, out := filepath.Join(dir, "input"), filepath.Join(dir, "out")
	if err := os.WriteFile(in, []byte("VALUE=op://Demo/Example/Test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := inject([]string{"-i", in, "-o", out}, resolve); err != nil {
		t.Fatal(err)
	}
	if err := inject([]string{"-i", in, "-o", out}, resolve); err == nil {
		t.Fatal("unexpected overwrite")
	}
	if data, err := os.ReadFile(out); err != nil || string(data) != "VALUE=fixture\n" {
		t.Fatal("bad template")
	}
	if _, err := fill("op://Demo/Example/Other", resolve); err == nil {
		t.Fatal("ignored refusal")
	}
	if err := run([]string{"--env-file", in, "--", "sh", "-c", `test "$VALUE" = fixture`}, resolve); err != nil {
		t.Fatal(err)
	}
}

func TestConnectRestartWhileAsleep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resume")
	b := New(2769)
	b.restore(path)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b.confirm(&peer{key: link.Token(32), name: "Laptop", ctx: ctx, cancel: cancel, out: make(chan link.Message, 4)})
	// Simulate a crash (no graceful save), followed by another restart
	// before the computer has woken up.
	second := New(2769)
	second.restore(path)
	if second.Status().Name != "Laptop" || time.Until(second.resume.Until) < 12*time.Hour {
		t.Fatal("missing overnight resume window")
	}
	third := New(2769)
	third.restore(path)
	if third.Status().Name != "Laptop" {
		t.Fatal("restart consumed unused verifier")
	}
	third.Disconnect()
	fourth := New(2769)
	fourth.restore(path)
	if fourth.Status().Name != "" {
		t.Fatal("revocation did not survive restart")
	}
}

func TestConnectResumeVerifier(t *testing.T) {
	b := New(2769)
	p := &peer{name: "mac", key: link.Token(32)}
	b.current = p
	file := filepath.Join(t.TempDir(), "resume")
	b.save(file)
	raw, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(raw), p.key) {
		t.Fatal("missing or plaintext verifier")
	}
	next := New(2769)
	next.restore(file)
	if next.Status().Name != "mac" || next.Status().Online {
		t.Fatal("missing resume window")
	}
	next.Disconnect()
	if next.Status().Name != "" {
		t.Fatal("stale verifier")
	}
}

func TestConnectNoHandoffDuringResolution(t *testing.T) {
	b := New(2769)
	b.Fallback(true)
	req := link.Message{Kind: "op", ID: "first"}
	if _, err := b.Call(t.Context(), req); err == nil || errors.Is(err, ErrFallback) {
		t.Fatal("resolver fell back mid-call")
	}
	b.current = &peer{id: "second", ctx: t.Context()}
	if _, err := b.Call(t.Context(), req); err == nil || !strings.Contains(err.Error(), "computer changed") {
		t.Fatal(err)
	}
}
