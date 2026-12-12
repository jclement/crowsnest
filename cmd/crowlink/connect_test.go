package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jclement/crowsnest/internal/connect"
	"github.com/jclement/crowsnest/internal/link"
)

func waitFor(t *testing.T, check func() bool) {
	t.Helper()
	until := time.Now().Add(7 * time.Second)
	for time.Now().Before(until) {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for connection")
}

func TestConnectInviteAndResume(t *testing.T) {
	b := connect.New(2769)
	defer b.Disconnect()
	conns := make(chan net.Conn, 10)
	server := httptest.NewUnstartedServer(http.HandlerFunc(b.Socket))
	server.Config.ConnState = func(conn net.Conn, state http.ConnState) {
		if state == http.StateHijacked {
			conns <- conn
		}
	}
	server.Start()
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	computer := func(invite string) *client {
		return &client{origin: server.URL, key: link.Token(32), invite: invite, name: "Mac", prompt: make(chan struct{}, 1)}
	}
	expired := b.Invite()
	ticket := b.Invite()
	if err := computer(expired).run(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatal("superseded invite", err)
	}
	<-conns
	owner := computer(ticket)
	done := make(chan error, 1)
	go func() { done <- owner.connect(ctx) }()
	first := <-conns
	waitFor(t, func() bool { return b.Status().Services != "" })
	id := b.Status().ID
	if err := computer(ticket).run(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatal("reused invite", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return !b.Status().Online })
	waitFor(t, func() bool { return b.Status().Online && b.Status().Services != "" })
	if b.Status().ID != id {
		t.Fatal("lost pairing")
	}
	successor := computer(b.Invite())
	go func() { _ = successor.run(ctx) }()
	waitFor(t, func() bool { return b.Status().Online && b.Status().ID != id })
	select {
	case e := <-done:
		if e == nil || !strings.Contains(e.Error(), "replaced") {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal("retired computer did not exit")
	}
}

func TestConnectRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.json")
	book := loadRules(path)
	web := scope{Kind: "open"}
	op := scope{"op", "op read op://example/item/field"}
	ui := console{rules: book}
	ui.log(event{kind: "open", rule: web})
	ui.log(event{kind: "op", rule: op})
	for _, k := range []byte("j\rjj\r") {
		ui.press(k)
	}
	if book.get(web) != always || loadRules(path).get(web) != always {
		t.Fatal("missing saved rule")
	}
	if err := book.set(op, session); err != nil {
		t.Fatal(err)
	}
	if book.get(op) != session || loadRules(path).get(op) != "" {
		t.Fatal("session rule escaped")
	}
	if err := book.set(scope{"ssh", "unknown"}, always); err == nil {
		t.Fatal("broad SSH approval")
	}
	if err := book.set(web, session); err != nil || loadRules(path).get(web) != "" {
		t.Fatal("stale saved grant")
	}
	if err := book.set(web, block); err != nil {
		t.Fatal(err)
	}
	if loadRules(path).get(web) != block {
		t.Fatal("missing block")
	}
	for _, k := range []byte("g j\rjjjj\r") {
		ui.press(k)
	}
	if loadRules(path).get(web) != "" || book.get(web) != "" {
		t.Fatal("rule deletion failed")
	}
}

func TestConnectPrettyPrompt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	file := filepath.Join(dir, "prettyprompt")
	if err := os.WriteFile(file, []byte("#!/bin/sh\nprintf '%s' \"$TEST_CHOICE\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if dialog() != "prettyprompt" {
		t.Fatal(dialog())
	}
	c := client{origin: "https://example.test", rules: loadRules(filepath.Join(dir, "rules.json"))}
	s := scope{Kind: "open"}
	for _, choice := range []string{`{"status":"cancelled"}`, `{"status":"timeout"}`, `{"status":"ok","value":"unexpected"}`, "garbage"} {
		t.Setenv("TEST_CHOICE", choice)
		if c.approve(t.Context(), s, "open?") {
			t.Fatal("bad dialog answer accepted")
		}
	}
	t.Setenv("TEST_CHOICE", `{"status":"ok","value":"Allow for this session"}`)
	if !c.approve(t.Context(), s, "open?") {
		t.Fatal("grant failed")
	}
	t.Setenv("TEST_CHOICE", "")
	if !c.approve(t.Context(), s, "open?") {
		t.Fatal("missing grant")
	}
	if c.approve(t.Context(), scope{Kind: "op", Target: "example"}, "read?") {
		t.Fatal("web grant crossed services")
	}
}

func TestConnectReadCommands(t *testing.T) {
	for _, cmd := range []string{"read -n op://a/b/c", "item get Example --fields label=demo", "--account work item list --format=json", "vault list", "whoami"} {
		if _, err := checkOp(strings.Fields(cmd)); err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
	}
	for _, cmd := range []string{"read --out-file x op://a/b/c", "--config x whoami", "run -- test", "item delete Example", "--account x item get Demo --session=x"} {
		if _, err := checkOp(strings.Fields(cmd)); err == nil {
			t.Fatal(cmd)
		}
	}
}
