package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/jclement/crowsnest/internal/link"
)

const transferTimeout = 10 * time.Minute

const crowHelp = `Usage:
  crow send FILE                 Save a file to Downloads on your computer
  crow copy                      Copy UTF-8 text from stdin (also pbcopy)
  crow preview PORT --name NAME  Name a host preview in this project
  crow preview PORT --clear      Remove the name
  crow preview --list            Show active ports on the connected computer
`

func crow(args []string, stdin io.Reader, out, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(out, crowHelp)
		return 0
	}
	reply, err := crowRequest(args, stdin)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if reply.Text != "" {
		_, _ = fmt.Fprintln(out, reply.Text)
	}
	return 0
}

func crowRequest(args []string, stdin io.Reader) (link.Message, error) {
	var req link.Message
	switch {
	case len(args) == 1 && args[0] == "copy":
		data, err := io.ReadAll(io.LimitReader(stdin, link.MaxCopy+1))
		if err != nil {
			return req, err
		}
		if !link.ValidCopy(data) {
			return req, errors.New("copy expects UTF-8 text up to 512 KiB without NUL bytes")
		}
		return askHostWithBody(link.Message{Kind: "copy", Size: int64(len(data))}, bytes.NewReader(data))
	case len(args) == 2 && args[0] == "send":
		info, err := os.Stat(args[1]) //nolint:gosec // file chosen by the invoking user
		if err != nil {
			return req, err
		}
		if !info.Mode().IsRegular() {
			return req, errors.New("send expects a regular file")
		}
		f, err := os.Open(args[1]) //nolint:gosec // file chosen by the invoking user
		if err != nil {
			return req, err
		}
		defer func() { _ = f.Close() }()
		info, err = f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > link.MaxFile {
			return req, errors.New("send expects a regular file up to 256 MiB")
		}
		return askHostWithBody(link.Message{Kind: "send", Text: filepath.Base(args[1]), Size: info.Size()}, f)
	case args[0] == "preview":
		dir, err := os.Getwd()
		if err != nil {
			return req, err
		}
		return askHost(link.Message{Kind: "preview", Text: dir, Args: args[1:]})
	default:
		return req, errors.New(strings.TrimSpace(crowHelp))
	}
}

func (b *Broker) workstation(ctx context.Context, req link.Message, body io.Reader) (link.Message, error) {
	var reply link.Message
	switch req.Kind {
	case "preview":
		return b.preview(req.Text, req.Args)
	case "copy":
		if req.Size < 0 || req.Size > link.MaxCopy {
			return reply, errors.New("clipboard limit is 512 KiB")
		}
		data := make([]byte, req.Size)
		if _, err := io.ReadFull(body, data); err != nil || !link.ValidCopy(data) {
			return reply, errors.New("invalid clipboard text")
		}
		_, err := b.Call(ctx, link.Message{Kind: "copy", Data: data})
		return reply, err
	case "send":
		if !link.ValidFile(req.Text, req.Size) {
			return reply, errors.New("use a plain, visible filename and a file up to 256 MiB")
		}
		return b.sendFile(ctx, req.Text, req.Size, body)
	}
	return reply, errors.New("unknown command")
}

// The broker never opens a path from the wire. Only an approved download
// claims this one-use stream, bound to the exact control connection.
type transfer struct {
	owner *peer
	ctx   context.Context
	body  io.Reader
	size  int64
}

func (b *Broker) sendFile(ctx context.Context, name string, size int64, body io.Reader) (link.Message, error) {
	b.mu.Lock()
	owner := b.current
	if owner == nil || owner.ctx.Err() != nil {
		b.mu.Unlock()
		return link.Message{}, ErrOffline
	}
	if b.transfers == nil {
		b.transfers = make(map[string]*transfer)
	}
	token := link.Token(32)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	b.transfers[token] = &transfer{owner, ctx, body, size}
	b.mu.Unlock()
	defer func() { b.mu.Lock(); delete(b.transfers, token); b.mu.Unlock() }()
	reply, err := b.Call(ctx, link.Message{Kind: "send", Text: name, Size: size, Transfer: token, ID: owner.id})
	if err != nil {
		return link.Message{}, err
	}
	if !link.ValidFile(reply.Text, size) {
		return link.Message{}, errors.New("computer did not confirm download")
	}
	return link.Message{Text: "Saved to Downloads/" + reply.Text}, nil
}

func (b *Broker) download(w http.ResponseWriter, r *http.Request, key, token string) {
	b.mu.Lock()
	t := b.transfers[token]
	if t == nil || t.owner != b.current || t.owner.key != key || t.owner.ctx.Err() != nil {
		b.mu.Unlock()
		http.Error(w, "unavailable", http.StatusForbidden)
		return
	}
	delete(b.transfers, token)
	b.mu.Unlock()
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	buf := make([]byte, link.Chunk)
	for left := t.size; left > 0; {
		n, err := io.ReadFull(t.body, buf[:min(int64(len(buf)), left)])
		if err != nil || ws.Write(t.ctx, websocket.MessageBinary, buf[:n]) != nil {
			return
		}
		left -= int64(n)
	}
	_ = ws.Close(websocket.StatusNormalClosure, "complete")
}

// A label never grants permission to forward a port. Keep the host working
// directory out of websocket messages and use it only for project matching.
type preview struct{ Name, Dir string }

func (b *Broker) loadPreviews(path string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.previewFile = path
	data, err := os.ReadFile(path) //nolint:gosec // host instance configuration
	var saved map[int]preview
	if err == nil && json.Unmarshal(data, &saved) == nil {
		b.previews = saved
	}
}

func (b *Broker) preview(dir string, args []string) (link.Message, error) {
	var reply link.Message
	if len(args) == 1 && args[0] == "--list" {
		status := b.Status()
		if !status.Online {
			return reply, ErrOffline
		}
		var lines []string
		for _, p := range status.Ports {
			dest := "connecting"
			if p.Local > 0 {
				dest = "http://" + link.Addr(p.Local)
			}
			lines = append(lines, fmt.Sprintf("%d → %s  %s", p.Port, dest, p.Name))
		}
		reply.Text = strings.Join(lines, "\n")
		return reply, nil
	}
	naming := len(args) == 3 && args[1] == "--name"
	clearing := len(args) == 2 && args[1] == "--clear"
	if !naming && !clearing {
		return reply, errors.New(strings.TrimSpace(crowHelp))
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1024 || n > 65535 || n == b.serverPort {
		return reply, errors.New("choose a host development port between 1024 and 65535")
	}
	name := ""
	if len(args) == 3 {
		name = strings.TrimSpace(args[2])
		if !safeName.MatchString(name) || !filepath.IsAbs(dir) {
			return reply, errors.New("use 1–64 letters, numbers, spaces, dots, underscores or dashes")
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if m := b.ports[n]; m != nil && m.Project != 0 {
		return reply, errors.New("choose a host port outside the project VM")
	}
	next := make(map[int]preview)
	for k, v := range b.previews {
		if k != n {
			next[k] = v
		}
	}
	reply.Text = fmt.Sprintf("Removed preview name for port %d", n)
	if name != "" {
		next[n] = preview{name, filepath.Clean(dir)}
		reply.Text = fmt.Sprintf("%s · port %d · waiting for forwarding", name, n)
		if m := b.ports[n]; m != nil && m.Local > 0 && b.current != nil && b.current.ctx.Err() == nil {
			reply.Text = fmt.Sprintf("%s → http://%s", name, link.Addr(m.Local))
		}
	}
	if err := writeConfig(b.previewFile, next); err != nil {
		return link.Message{}, err
	}
	b.previews = next
	b.syncPorts()
	return reply, nil
}
