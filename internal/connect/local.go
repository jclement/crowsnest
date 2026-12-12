package connect

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/link"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const SocketEnv = "CROWSNEST_CONNECT_SOCKET"

// A login shell can reorder PATH after herdr supplies its environment. Restore
// the normal dotfile directory immediately, run the user's startup files as
// usual, and put the shims first once, just before the first interactive prompt.
const zshEnv = `unset ZDOTDIR
if [[ -r "$HOME/.zshenv" ]]; then
  source "$HOME/.zshenv"
fi
if [[ -o interactive && -n "$CROWSNEST_CONNECT_BIN" ]]; then
  _crowsnest_connect_path() {
    precmd_functions=( "${(@)precmd_functions:#_crowsnest_connect_path}" )
    if [[ -d "$CROWSNEST_CONNECT_BIN" && "$path[1]" != "$CROWSNEST_CONNECT_BIN" ]]; then
      path=( "$CROWSNEST_CONNECT_BIN" "$path[@]" )
    fi
    if [[ -n "$CROWSNEST_CONNECT_AGENT" && -S "$CROWSNEST_CONNECT_AGENT" ]]; then
      export SSH_AUTH_SOCK="$CROWSNEST_CONNECT_AGENT"
    fi
    unfunction _crowsnest_connect_path
  }
  precmd_functions+=( _crowsnest_connect_path )
fi
`

// Shell is for panes whose parent predates Connect. All paths are shell quoted.
func Shell(state string) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	d := Dir(state)
	return "export CROWSNEST_CONNECT_SOCKET=" + quote(filepath.Join(d, "control.sock")) + " CROWSNEST_CONNECT_BIN=" + quote(filepath.Join(d, "bin")) + " SSH_AUTH_SOCK=" + quote(filepath.Join(d, "agent.sock")) + " PATH=" + quote(filepath.Join(d, "bin")) + ":\"$PATH\""
}

func Dir(state string) string { return filepath.Join(state, "connect") }
func PaneEnv(state string, base map[string]string) map[string]string {
	if base == nil {
		base = map[string]string{}
	}
	d := Dir(state)
	if _, err := os.Stat(filepath.Join(d, "control.sock")); err != nil {
		return base
	}
	base[SocketEnv] = filepath.Join(d, "control.sock")
	base["CROWSNEST_CONNECT_BIN"] = filepath.Join(d, "bin")
	if _, custom := os.LookupEnv("ZDOTDIR"); !custom && base["ZDOTDIR"] == "" {
		base["ZDOTDIR"] = d
	}
	// Preserve existing host agents unless the owner opts into laptop SSH.
	if os.Getenv("SSH_AUTH_SOCK") == "" || os.Getenv("CROWSNEST_CONNECT_SSH") == "1" {
		base["SSH_AUTH_SOCK"] = filepath.Join(d, "agent.sock")
		base["CROWSNEST_CONNECT_AGENT"] = base["SSH_AUTH_SOCK"]
	}
	return base
}
func Path(state string) string {
	path := os.Getenv("PATH")
	if bin := PaneEnv(state, nil)["CROWSNEST_CONNECT_BIN"]; bin != "" {
		path = bin + ":" + path
	}
	return path
}
func TerminalEnv(state string) map[string]string {
	env := PaneEnv(state, nil)
	if len(env) == 0 {
		return nil
	}
	env["PATH"] = Path(state)
	return env
}
func Environ(state string) []string {
	env := PaneEnv(state, nil)
	env["PATH"] = Path(state)
	out := []string{}
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		if _, ok := env[name]; !ok {
			out = append(out, item)
		}
	}
	for name, value := range env {
		out = append(out, name+"="+value)
	}
	return out
}
func (b *Broker) Start(parent context.Context, state, exe string) (func(), error) {
	ctx, cancel := context.WithCancel(parent)
	d := Dir(state)
	b.shell = Shell(state)
	bin := filepath.Join(d, "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		cancel()
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(d, ".zshenv"), []byte(zshEnv), 0600); err != nil {
		cancel()
		return nil, err
	}
	for _, tool := range []string{"op", "open", "xdg-open", "crow", "pbcopy"} {
		path := filepath.Join(bin, tool)
		old, err := os.Readlink(path)
		if err == nil && old == exe {
			continue
		}
		if err == nil {
			_ = os.Remove(path)
		}
		if err := os.Symlink(exe, path); err != nil {
			cancel()
			return nil, err
		}
	}
	var listeners []net.Listener
	resumeFile := filepath.Join(d, "resume.json")
	closeAll := func() {
		cancel()
		for _, l := range listeners {
			_ = l.Close()
		}
		b.Disconnect()
	}
	for _, name := range []string{"control.sock", "agent.sock"} {
		path := filepath.Join(d, name)
		if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
			old, err := net.DialTimeout("unix", path, time.Second)
			if err == nil {
				_ = old.Close()
				closeAll()
				return nil, errors.New("connect already running in this state directory")
			}
			_ = os.Remove(path)
		}
		l, err := net.Listen("unix", path)
		if err != nil {
			closeAll()
			return nil, err
		}
		listeners = append(listeners, l)
		if name == "control.sock" {
			b.restore(resumeFile)
			b.loadPreviews(filepath.Join(d, "previews.json"))
			go func() {
				tick := time.NewTicker(time.Hour)
				defer tick.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-tick.C:
						b.mu.Lock()
						if b.current != nil && b.current.ctx.Err() == nil {
							b.checkpoint()
						}
						b.mu.Unlock()
					}
				}
			}()
		}
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				go b.serveLocal(ctx, conn, name == "agent.sock")
			}
		}()
	}
	return func() {
		b.save(resumeFile)
		closeAll()
	}, nil
}

func (b *Broker) serveLocal(parent context.Context, conn net.Conn, isSSH bool) {
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(parent, func() { _ = conn.Close() })
	defer stop()
	if isSSH {
		_ = agent.ServeAgent(&loginAgent{b, parent}, conn)
		return
	}
	ctx, cancel := context.WithTimeout(parent, 100*time.Second)
	defer cancel()
	_ = conn.SetDeadline(time.Now().Add(100 * time.Second))
	var req link.Message
	reader := bufio.NewReaderSize(conn, 8192)
	header, err := reader.ReadSlice('\n')
	if err != nil || json.Unmarshal(header, &req) != nil {
		return
	}
	if req.Kind == "send" || req.Kind == "copy" || req.Kind == "preview" {
		if req.Kind == "send" {
			_ = conn.SetDeadline(time.Now().Add(transferTimeout))
			ctx, cancel = context.WithTimeout(parent, transferTimeout)
			defer cancel()
		}
		var body io.Reader = reader
		if req.Kind == "send" && req.Size > 0 {
			body = &fileReader{conn: conn, Reader: reader}
		}
		reply, e := b.workstation(ctx, req, body)
		if e != nil {
			reply.Error = e.Error()
		}
		reply.Kind = "reply"
		_ = json.NewEncoder(conn).Encode(reply)
		return
	}
	if req.Kind == "op-mode" {
		status := b.Status()
		answer := link.Message{Kind: "reply", ID: status.ID}
		switch {
		case status.Online:
		case status.Name != "":
			answer.Error = "computer reconnecting"
		case status.Fallback:
			answer.Kind = "host"
		default:
			answer.Error = ErrOffline.Error()
		}
		_ = json.NewEncoder(conn).Encode(answer)
		return
	}
	if req.Kind != "open" && req.Kind != "op" {
		return
	}
	if req.Kind == "open" {
		req.Text = b.rewrite(req.Text)
	}
	reply, err := b.Call(ctx, link.Message{Kind: req.Kind, Text: req.Text, Args: req.Args, ID: req.ID})
	if errors.Is(err, ErrFallback) || (req.Kind == "open" && errors.Is(err, ErrOffline)) {
		reply.Kind = "host"
	} else if err != nil {
		reply.Error = err.Error()
	}
	_ = json.NewEncoder(conn).Encode(reply)
}
func (b *Broker) rewrite(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Port() == "" || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback()) {
		return raw
	}
	for _, p := range b.Status().Ports {
		if fmt.Sprint(p.Port) == u.Port() && p.Local > 0 {
			u.Host = link.Addr(p.Local)
			return u.String()
		}
	}
	return raw
}

// Shim returns -1 when invoked under the normal Crowsnest executable name.
func Shim(argv []string) int {
	tool := filepath.Base(argv[0])
	if tool == "crow" || tool == "pbcopy" {
		args := argv[1:]
		if tool == "pbcopy" {
			args = append([]string{"copy"}, args...)
		}
		return crow(args, os.Stdin, os.Stdout, os.Stderr)
	}
	if tool != "op" && tool != "open" && tool != "xdg-open" {
		return -1
	}
	req := link.Message{Kind: "open"}
	if tool == "op" {
		req.Kind = "op"
	}
	if len(argv) > 1 {
		req.Text = argv[len(argv)-1]
	}
	if tool == "op" {
		if result, handled := localOp(argv[1:]); handled {
			return result
		}
		req.Args = argv[1:]
		if len(argv) != 3 || argv[1] != "read" {
			req.Text = ""
		}
	}
	if tool != "op" && (len(argv) != 2 || (!strings.HasPrefix(req.Text, "http://") && !strings.HasPrefix(req.Text, "https://"))) {
		return runHost(tool, argv[1:])
	}
	reply, err := askHost(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if reply.Kind == "host" {
		return runHost(tool, argv[1:])
	}
	if _, err = os.Stdout.Write(reply.Data); err != nil {
		return 1
	}
	return 0
}

// Do not read the file in the shim until the computer accepts the transfer.
type fileReader struct {
	conn net.Conn
	io.Reader
}

func (f *fileReader) Read(buf []byte) (int, error) {
	if f.conn != nil {
		if err := json.NewEncoder(f.conn).Encode(link.Message{Kind: "ready"}); err != nil {
			return 0, err
		}
		f.conn = nil
	}
	return f.Reader.Read(buf)
}

func askHost(req link.Message) (link.Message, error) {
	return askHostWithBody(req, nil)
}

func askHostWithBody(req link.Message, body io.Reader) (link.Message, error) {
	var reply link.Message
	conn, err := net.DialTimeout("unix", os.Getenv(SocketEnv), time.Second) //nolint:gosec // local Unix socket only
	if err != nil {
		return reply, errors.New("cannot reach Crowsnest Connect")
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(110 * time.Second))
	if req.Kind == "send" {
		_ = conn.SetDeadline(time.Now().Add(transferTimeout + 10*time.Second))
	}
	if json.NewEncoder(conn).Encode(req) != nil {
		return reply, errors.New("cannot send request to Connect")
	}
	decoder := json.NewDecoder(conn)
	if req.Kind == "send" && req.Size > 0 {
		var start link.Message
		if decoder.Decode(&start) != nil {
			return reply, errors.New("computer disconnected")
		}
		if start.Error != "" {
			return reply, errors.New(start.Error)
		}
		if start.Kind != "ready" {
			return reply, errors.New("computer did not request file")
		}
	}
	if body != nil {
		_, writeErr := io.CopyN(conn, body, req.Size)
		if writeErr != nil {
			_ = conn.(*net.UnixConn).CloseWrite()
		}
	}
	if decoder.Decode(&reply) != nil {
		return reply, errors.New("computer disconnected")
	}
	if reply.Error != "" {
		return reply, errors.New(reply.Error)
	}
	if reply.Kind != "reply" && reply.Kind != "host" {
		return reply, errors.New("invalid Connect response")
	}
	return reply, nil
}
func runHost(tool string, args []string) int {
	self, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) || strings.Contains(dir, "/.devtun/") {
			continue
		}
		candidate := filepath.Join(dir, tool)
		real, err := filepath.EvalSymlinks(candidate)
		if err != nil || real == self || strings.Contains(real, "/.devtun/") {
			continue
		}
		if _, err := exec.LookPath(real); err != nil {
			continue
		}
		cmd := exec.Command(real, args...) //nolint:gosec // explicit host CLI, same arguments supplied by the local caller
		cmd.Stdout, cmd.Stdin, cmd.Stderr = os.Stdout, os.Stdin, os.Stderr
		if err := cmd.Run(); err != nil {
			if cmd.ProcessState != nil {
				return cmd.ProcessState.ExitCode()
			}
			return 1
		}
		return 0
	}
	fmt.Fprintln(os.Stderr, "No host", tool, "found")
	return 127
}

type loginAgent struct {
	b   *Broker
	ctx context.Context
}

var errUnsupported = errors.New("connect only supports SSH login")

func (*loginAgent) Add(agent.AddedKey) error       { return errUnsupported }
func (*loginAgent) Remove(ssh.PublicKey) error     { return errUnsupported }
func (*loginAgent) RemoveAll() error               { return errUnsupported }
func (*loginAgent) Lock([]byte) error              { return errUnsupported }
func (*loginAgent) Unlock([]byte) error            { return errUnsupported }
func (*loginAgent) Signers() ([]ssh.Signer, error) { return nil, errUnsupported }
func (*loginAgent) Extension(string, []byte) ([]byte, error) {
	return nil, agent.ErrExtensionUnsupported
}
func (a *loginAgent) List() ([]*agent.Key, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	reply, err := a.b.Call(ctx, link.Message{Kind: "keys"})
	if err != nil {
		return nil, err
	}
	var keys []*agent.Key
	for data := reply.Data; len(data) > 0; {
		var row struct {
			Blob []byte
			Rest []byte `ssh:"rest"`
		}
		if err := ssh.Unmarshal(data, &row); err != nil {
			return nil, err
		}
		key, err := ssh.ParsePublicKey(row.Blob)
		if err != nil {
			return nil, err
		}
		keys = append(keys, &agent.Key{Format: key.Type(), Blob: row.Blob, Comment: "Crowsnest"})
		data = row.Rest
	}
	return keys, nil
}
func (a *loginAgent) Sign(k ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	return a.SignWithFlags(k, data, 0)
}
func (a *loginAgent) SignWithFlags(k ssh.PublicKey, data []byte, f agent.SignatureFlags) (*ssh.Signature, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 100*time.Second)
	defer cancel()
	reply, err := a.b.Call(ctx, link.Message{Kind: "sign", Key: k.Marshal(), Data: data, Flags: uint32(f)})
	if err != nil {
		return nil, err
	}
	var sig ssh.Signature
	if err := ssh.Unmarshal(reply.Data, &sig); err != nil {
		return nil, err
	}
	return &sig, nil
}
