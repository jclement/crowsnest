package main

import (
	"context"
	"errors"
	"io"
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

func TestHandoff(t *testing.T) {
	b := connect.New(2769)
	server := httptest.NewServer(http.HandlerFunc(b.Socket))
	defer server.Close()
	defer b.Disconnect()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	start := func(name string) (*client, chan error) {
		t.Helper()
		codes := make(chan string, 1)
		c := &client{origin: server.URL, key: link.Token(32), name: name, prompt: make(chan struct{}, 1), showCode: func(s string) { codes <- s }}
		done := make(chan error, 1)
		go func() { done <- c.run(ctx) }()
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case err := <-done:
			t.Fatal(err)
		case code := <-codes:
			if b.Pair("wrong") == nil {
				t.Fatal("wrong code accepted")
			}
			if err := b.Pair(code); err != nil {
				t.Fatal(err)
			}
			if b.Pair(code) == nil {
				t.Fatal("code reused")
			}
		}
		return c, done
	}
	first, done := start("first")
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "hello preview") }))
	defer site.Close()
	port := site.Listener.Addr().(*net.TCPAddr).Port
	if err := b.Forward(port, 0, nil); err != nil {
		t.Fatal(err)
	}
	check := func(name string) {
		t.Helper()
		for ctx.Err() == nil {
			s := b.Status()
			if s.Name != name || len(s.Ports) != 1 {
				t.Fatalf("unexpected pairing %+v", s)
			}
			local := s.Ports[0].Local
			if local == 0 {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			if local == port {
				t.Fatal("collision not remapped")
			}
			req, err := http.NewRequestWithContext(ctx, "GET", "http://"+link.Addr(local), nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = res.Body.Close() }()
			body, err := io.ReadAll(res.Body)
			if err != nil || string(body) != "hello preview" {
				t.Fatalf("forwarding %q %v", body, err)
			}
			return
		}
		t.Fatal(ctx.Err())
	}
	check("first")
	b.Fallback(true)
	if _, err := b.Call(ctx, link.Message{Kind: "op", Text: "invalid"}); err == nil || errors.Is(err, connect.ErrFallback) {
		t.Fatal("invalid read must not fall back")
	}
	_, secondDone := start("second")
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected connection to end")
		}
	case <-ctx.Done():
		t.Fatal("superseded client remained active")
	}
	check("second")
	b.Remove(port)
	b.Disconnect()
	select {
	case err := <-secondDone:
		if err == nil {
			t.Fatal("expected connection to end")
		}
	case <-ctx.Done():
		t.Fatal("disconnect failed")
	}
	if err := first.run(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("retired laptop could resume: %v", err)
	}
	if _, err := b.Call(ctx, link.Message{Kind: "op"}); !errors.Is(err, connect.ErrFallback) {
		t.Fatal(err)
	}
}

func TestConnectApproval(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	const fake = "#!/bin/sh\n[ \"$#\" = 2 ] && [ \"$1\" = read ] && [ \"$2\" = op://Demo/Item/Field ] || exit 1\nprintf 'example'\n"
	if err := os.WriteFile(filepath.Join(dir, "op"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	var prompts []string
	allow := false
	c := client{origin: "https://example.test", prompt: make(chan struct{}, 1), confirm: func(_ context.Context, text string) bool {
		prompts = append(prompts, text)
		return allow
	}}
	read := link.Message{Kind: "op", Text: "op://Demo/Item/Field"}
	for _, m := range []link.Message{read, {Kind: "open", Text: "https://example.test/preview"}} {
		if r, err := c.handle(t.Context(), m); !errors.Is(err, errDenied) || len(r.Data) != 0 {
			t.Fatalf("denial returned %+v, %v", r, err)
		}
	}
	allow = true
	r, err := c.handle(t.Context(), read)
	if err != nil || string(r.Data) != "example" {
		t.Fatalf("approved fake read %+v, %v", r, err)
	}
	for _, m := range []link.Message{{Kind: "op", Text: "run"}, {Kind: "open", Text: "file:///tmp/demo"}} {
		if _, err := c.handle(t.Context(), m); err == nil {
			t.Fatal("unsupported operation")
		}
	}
	if len(prompts) != 3 || !strings.Contains(prompts[0], c.origin) || !strings.Contains(prompts[0], read.Text) || prompts[2] != prompts[0] {
		t.Fatalf("expected an approval on each request, got %q", prompts)
	}
}
