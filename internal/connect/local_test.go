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
