//go:build !windows

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/connect"
	"github.com/jclement/crowsnest/internal/link"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Authenticate to a disposable, pinned SSH server using a throwaway in-memory
// agent. This exercises both agent sockets and the real userauth wire format.
func TestConnectSSH(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "link-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "test.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	t.Setenv("SSH_AUTH_SOCK", path)
	keys := agent.NewKeyring()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err = keys.Add(agent.AddedKey{PrivateKey: private}); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, e := l.Accept()
			if e != nil {
				return
			}
			go func() { defer func() { _ = conn.Close() }(); _ = agent.ServeAgent(keys, conn) }()
		}
	}()
	b := connect.New(2769)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	closeAll, err := b.Start(ctx, dir, exe)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	srv := httptest.NewServer(http.HandlerFunc(b.Socket))
	defer srv.Close()
	approvals := make(chan string, 1)
	c := client{origin: srv.URL, key: link.Token(32), invite: b.Invite(), name: "Test", prompt: make(chan struct{}, 1), confirm: func(_ context.Context, q string) bool { approvals <- q; return true }}
	go func() { _ = c.run(ctx) }()
	waitFor(t, func() bool { return b.Status().Online })
	sock, err := net.DialTimeout("unix", filepath.Join(connect.Dir(dir), "agent.sock"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sock.Close() }()
	_ = sock.SetDeadline(time.Now().Add(10 * time.Second))
	_, serverKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(serverKey)
	if err != nil {
		t.Fatal(err)
	}
	server := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if !k.(ssh.CryptoPublicKey).CryptoPublicKey().(ed25519.PublicKey).Equal(private.Public()) {
			return nil, ssh.ErrNoAuth
		}
		return nil, nil
	}}
	server.AddHostKey(signer)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		conn, e := listener.Accept()
		if e != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _, _, _ = ssh.NewServerConn(conn, server)
	}()
	addr := listener.Addr().String()
	tcp, err := net.DialTimeout("tcp4", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tcp.Close() }()
	_ = tcp.SetDeadline(time.Now().Add(10 * time.Second))
	config := &ssh.ClientConfig{User: "tester", HostKeyCallback: ssh.FixedHostKey(signer.PublicKey()), Auth: []ssh.AuthMethod{ssh.PublicKeysCallback(agent.NewClient(sock).Signers)}}
	conn, _, _, err := ssh.NewClientConn(tcp, addr, config)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	select {
	case request := <-approvals:
		if !strings.Contains(request, "tester") {
			t.Fatal("missing user")
		}
	default:
		t.Fatal("login lacked approval")
	}
}
