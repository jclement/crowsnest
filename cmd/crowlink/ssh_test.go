//go:build !windows

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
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
	testConnectSSH(t, false)
}

func TestConnectOpenSSH(t *testing.T) {
	if os.Getenv("CROWSNEST_TEST_OPENSSH") != "1" {
		t.Skip("set CROWSNEST_TEST_OPENSSH=1 for local OpenSSH")
	}
	testConnectSSH(t, true)
}

func testConnectSSH(t *testing.T, native bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	root := "/tmp"
	if native {
		var err error
		root, err = os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir, err := os.MkdirTemp(root, ".link-test-")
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
	var key any = private
	if native {
		key, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = keys.Add(agent.AddedKey{PrivateKey: key}); err != nil {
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
	if native {
		pub, e := keys.List()
		if e != nil || len(pub) != 1 {
			t.Fatal("expected a single generated public key")
		}
		testLocalSSH(t, ctx, dir, listener, serverKey, pub[0])
		select {
		case request := <-approvals:
			if !strings.Contains(request, "Host key") {
				t.Fatal("missing host key")
			}
		default:
			t.Fatal("missing approval")
		}
		return
	}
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

// Run a single OpenSSH exchange over a loopback connection accepted by the
// test. Pin the throwaway host key and restrict the sole login to /bin/echo connect-login-ok.
func testLocalSSH(t *testing.T, ctx context.Context, dir string, l net.Listener, private ed25519.PrivateKey, public *agent.Key) {
	t.Helper()
	u, err := user.Current()
	if err != nil || u.Uid == "0" {
		t.Fatal("test requires an ordinary user")
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if e := os.WriteFile(path, data, 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	block, err := ssh.MarshalPrivateKey(private, "test")
	if err != nil {
		t.Fatal(err)
	}
	host := write("host", pem.EncodeToMemory(block))
	key, err := ssh.NewPublicKey(private.Public())
	if err != nil {
		t.Fatal(err)
	}
	known := write("known", fmt.Appendf(nil, "[127.0.0.1]:%s %s", port, ssh.MarshalAuthorizedKey(key)))
	authorized := write("authorized", fmt.Appendf(nil, "restrict %s", ssh.MarshalAuthorizedKey(public)))
	config := write("config", fmt.Appendf(nil, "HostKey %s\nAuthorizedKeysFile %s\nAllowUsers %s\nAuthenticationMethods publickey\nDisableForwarding yes\nForceCommand /bin/echo connect-login-ok\n", host, authorized, u.Username))
	done := make(chan error, 1)
	go func() {
		conn, e := l.Accept()
		if e != nil {
			done <- e
			return
		}
		defer func() { _ = conn.Close() }()
		f, e := conn.(*net.TCPConn).File()
		if e != nil {
			done <- e
			return
		}
		defer func() { _ = f.Close() }()
		server := exec.CommandContext(ctx, "/usr/sbin/sshd", "-i", "-e", "-f", config)
		var log bytes.Buffer
		server.Stdin, server.Stdout, server.Stderr = f, f, &log
		err := server.Run()
		// In inetd mode sshd exits 255 when the client sends SSH_MSG_DISCONNECT.
		// Require a completed authenticated session and the explicit disconnect.
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 255 && strings.Contains(log.String(), "Accepted publickey") && strings.Contains(log.String(), "disconnected by user") {
			err = nil
		}
		if err != nil {
			err = fmt.Errorf("%w: %s", err, log.String())
		}
		done <- err
	}()
	cmd := exec.CommandContext(ctx, "ssh", "-F", "/dev/null", "-p", port, "-o", "BatchMode=yes", "-o", "IdentityFile=none", "-o", "IdentityAgent="+filepath.Join(connect.Dir(dir), "agent.sock"), "-o", "UserKnownHostsFile="+known, "-o", "StrictHostKeyChecking=yes", "-o", "PubkeyAuthentication=host-bound", u.Username+"@127.0.0.1", "true")
	if out, e := cmd.CombinedOutput(); e != nil || !strings.Contains(string(out), "connect-login-ok") {
		t.Fatalf("local SSH: %v %s", e, out)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
}

func TestConnectSSHHostPermission(t *testing.T) {
	makeKey := func() ssh.PublicKey {
		public, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		key, err := ssh.NewPublicKey(public)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	host, user, other := makeKey(), makeKey(), makeKey()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	if err := os.Mkdir(filepath.Join(dir, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, ".ssh", "known_hosts")
	data := fmt.Appendf(nil, "other.test %s*.test %srepo.test %s", ssh.MarshalAuthorizedKey(other), ssh.MarshalAuthorizedKey(host), ssh.MarshalAuthorizedKey(host))
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if knownHostLabel(host) != "repo.test" || knownHostLabel(user) != "" {
		t.Fatal("wrong local name")
	}
	target := hostScope("git", host, user)
	path := filepath.Join(dir, "rules.json")
	book := loadRules(path)
	if err := book.set(target, session); err != nil || loadRules(path).get(target) != "" {
		t.Fatal("bad session approval")
	}
	if err := book.set(target, always); err != nil {
		t.Fatal(err)
	}
	reloaded := loadRules(path)
	if reloaded.get(target) != always {
		t.Fatal("missing host-specific approval")
	}
	for _, different := range []scope{hostScope("git", other, user), hostScope("git", host, other), hostScope("admin", host, user), {"ssh", target.Target}} {
		if reloaded.get(different) != "" {
			t.Fatal("overbroad SSH rule")
		}
	}
}
