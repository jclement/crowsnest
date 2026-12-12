package main

import (
	"context"
	"errors"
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

func TestConnectDesktopSignIn(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	script := `#!/bin/sh
case "$1" in
  whoami)
    if [ "$FAKE_SIGNED_IN" = yes ]; then echo "test account"; exit 0; fi
    echo 'not signed in - private diagnostic' >&2; exit 1;;
  signin) printf 'private test output'; echo "private test detail" >&2;;
  *) exit 2;;
esac`
	if err := os.WriteFile(filepath.Join(dir, "op"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	rules := loadRules(filepath.Join(dir, "rules.json"))
	ui := &console{rules: rules}
	allow := false
	asks := 0
	c := client{origin: "https://example.test", rules: rules, ui: ui, prompt: make(chan struct{}, 1), confirm: func(_ context.Context, _ string) bool { asks++; return allow }}
	invoke := func(args ...string) (link.Message, error) {
		return c.handle(t.Context(), link.Message{Kind: "op", Args: args})
	}
	t.Setenv("FAKE_SIGNED_IN", "no")
	if r, err := invoke(); err != nil || !strings.Contains(string(r.Data), "op signin") || asks != 0 {
		t.Fatal("expected local usage instructions")
	}
	if _, err := invoke("signin"); !errors.Is(err, errDenied) {
		t.Fatal("should require explicit approval")
	}
	allow = true
	for range 2 {
		r, err := invoke("signin")
		if err != nil || strings.Contains(string(r.Data), "private") {
			t.Fatal("unexpected sign-in output")
		}
	}
	if asks != 3 {
		t.Fatal("sign-in must always ask")
	}
	for _, opt := range []string{"--raw", "--force", "--account=other"} {
		if _, err := invoke("signin", opt); err == nil {
			t.Fatal("accepted", opt)
		}
	}
	if asks != 3 {
		t.Fatal("unsafe request reached approval")
	}
	r, err := invoke("whoami")
	if err == nil || !strings.Contains(err.Error(), "not signed in") || strings.Contains(err.Error(), "private") || len(r.Data) > 0 {
		t.Fatal("unsafe or unhelpful whoami failure")
	}
	if item := ui.items()[0]; item.status != "error" || !strings.Contains(item.detail, "not signed in") {
		t.Fatal("missing activity detail")
	}
	for _, name := range []string{"op whoami", "op account list"} {
		key := scope{"op", name}
		if err := rules.set(key, always); err != nil || loadRules(rules.path).get(key) != always {
			t.Fatal("missing persistent command approval")
		}
	}
	t.Setenv("FAKE_SIGNED_IN", "yes")
	c.rules = loadRules(rules.path)
	allow = false
	if r, err := invoke("whoami"); err != nil || string(r.Data) != "test account\n" || asks != 4 {
		t.Fatal("saved status approval should survive restart")
	}
	for _, target := range []scope{{"op", "op read op://demo/item/field"}, {"signin", "op signin"}, {"op", "op whoami --account other"}} {
		if rules.set(target, always) == nil {
			t.Fatal("overbroad approval")
		}
	}
}

func TestConnectReadSessionScope(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "op"), []byte("#!/bin/sh\nprintf 'test value'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	rules := loadRules(filepath.Join(dir, "rules.json"))
	ui := &console{rules: rules}
	asks := 0
	c := client{origin: "https://example.test", prompt: make(chan struct{}, 1), rules: rules, ui: ui,
		confirm: func(context.Context, string) bool { asks++; return false }}
	check := func(command string, allowed bool) {
		t.Helper()
		before := asks
		reply, err := c.handle(t.Context(), link.Message{Kind: "op", Args: strings.Fields(command)})
		if allowed {
			if err != nil || asks != before || string(reply.Data) != "test value" {
				t.Fatalf("expected remembered approval for %s", command)
			}
		} else if !errors.Is(err, errDenied) || asks != before+1 || len(reply.Data) != 0 {
			t.Fatalf("expected separate approval for %s", command)
		}
	}
	for _, command := range []string{
		"--account demo read op://projects/dev/token",
		"--account demo item get dev --vault projects --fields token",
	} {
		check(command, false)
		// Select the denied action and grant this exact request for the session.
		for _, key := range []byte("g\rj\r") {
			ui.press(key)
		}
		check(command, true)
		for _, part := range []string{"demo", "projects", "dev", "token"} {
			check(strings.ReplaceAll(command, part, "other"), false)
		}
		check(command+" --format=json", false)
	}
}
