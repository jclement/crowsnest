// crowlink is the foreground computer client. It never stores a pairing on disk.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/jclement/crowsnest/internal/link"
)

type client struct {
	origin, key, name string
	paired            bool
	invite            string
	ui                *console
	rules             *ruleBook
	prompt            chan struct{}
	showCode          func(string)
	confirm           func(context.Context, string) bool
	clipboard         func(context.Context, []byte) error
	previous          map[int]link.Port
}

func main() {
	var invite string
	if len(os.Args) == 3 && os.Args[2] == "--pair" {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 128))
		invite = strings.TrimSpace(string(data))
		if err != nil || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(invite) {
			fmt.Fprintln(os.Stderr, "Invalid invitation")
			os.Exit(2)
		}
	} else if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "Usage: crowlink https://your-crowsnest")
		os.Exit(2)
	}
	u, err := url.Parse(os.Args[1])
	if err != nil || u.User != nil || u.Host == "" || u.RequestURI() != "/" || (u.Scheme != "https" && (u.Scheme != "http" || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback()))) {
		fmt.Fprintln(os.Stderr, "Use the HTTPS origin of your Crowsnest, or HTTP on loopback.")
		os.Exit(2)
	}
	name, _ := os.Hostname()
	name = regexp.MustCompile(`[^a-zA-Z0-9_. -]`).ReplaceAllString(name, "_")
	if name == "" {
		name = "Computer"
	}
	c := client{origin: u.Scheme + "://" + u.Host, key: link.Token(32), name: name[:min(64, len(name))], prompt: make(chan struct{}, 1)}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	c.invite = invite
	c.rules = newRules(c.origin)
	c.ui = startConsole(ctx, cancel, c.origin, c.rules)
	err = c.connect(ctx)
	c.ui.close()
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func (c *client) connect(ctx context.Context) error {
	start := time.Now()
	var err error
	for wait := time.Second; ctx.Err() == nil; wait = min(15*time.Second, wait*2) {
		before := time.Now()
		err = c.run(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if websocket.CloseStatus(err) == websocket.StatusPolicyViolation {
			if !c.paired {
				return errors.New("pairing command expired or already used. Copy a new one from Connect")
			}
			return errors.New("disconnected or replaced. Use Connect to pair again")
		}
		if !c.paired && (c.invite == "" || time.Since(start) > 2*time.Minute) {
			return fmt.Errorf("pairing failed or expired: %w", err)
		}
		if time.Since(before) > 20*time.Second {
			wait = time.Second
		}
		c.note("link", "retry", fmt.Sprintf("Connection lost · retrying in %s", wait))
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
	}
	return nil
}

func (c *client) note(kind, status, text string) {
	if c.ui != nil {
		c.ui.log(event{kind: kind, status: status, text: text})
		return
	}
	fmt.Println(text)
}
func (c *client) dial(ctx context.Context, port int, transfer string) (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	h := http.Header{}
	h.Set("Origin", c.origin)
	h.Set("X-Crowlink", link.Protocol)
	h.Set("X-Crowlink-Key", c.key)
	h.Set("X-Crowlink-Name", c.name)
	if transfer != "" {
		h.Set("X-Crowlink-Transfer", transfer)
	}
	if port == 0 && transfer == "" && !c.paired && c.invite != "" {
		h.Set("X-Crowlink-Invite", c.invite)
	}
	if port != 0 || transfer != "" || c.paired {
		h.Set("X-Crowlink-Resume", "1")
	}
	if port != 0 {
		h.Set("X-Crowlink-Port", strconv.Itoa(port))
	}
	httpClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("use the final Crowsnest address") }}
	ws, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(c.origin, "http")+link.Base+"socket", &websocket.DialOptions{HTTPHeader: h, HTTPClient: httpClient})
	if err != nil && resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	return ws, err
}

// Wall time includes time asleep even on machines whose monotonic clock
// pauses. Discard stale sockets on wake instead of waiting for TCP timeouts.
func watchWake(ctx context.Context, cancel context.CancelFunc) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	monitorWake(ctx, cancel, tick.C, time.Now)
}

func monitorWake(ctx context.Context, cancel context.CancelFunc, tick <-chan time.Time, clock func() time.Time) {
	last := clock().Round(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			now := clock().Round(0)
			if now.Sub(last) > 20*time.Second {
				cancel()
				return
			}
			last = now
		}
	}
}

func (c *client) run(parent context.Context) error {
	ws, err := c.dial(parent, 0, "")
	if err != nil {
		return err
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	defer cancel()
	// Distinguish a user quitting from a broken transport. Do not let a late
	// goodbye from a replaced computer affect the new owner.
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-parent.Done():
		}
		stop, done := context.WithTimeout(ctx, time.Second)
		defer done()
		_ = wsjson.Write(stop, ws, link.Message{Kind: "quit"})
		cancel()
	}()
	go link.Alive(ctx, ws, cancel)
	go watchWake(ctx, cancel)
	active := map[int]net.Listener{}
	defer func() {
		for _, l := range active {
			_ = l.Close()
		}
	}()
	ready := false
	for {
		var m link.Message
		if err := wsjson.Read(ctx, ws, &m); err != nil {
			return err
		}
		switch m.Kind {
		case "code":
			if c.showCode != nil {
				c.showCode(m.Text)
				continue
			}
			c.note("link", "pair", fmt.Sprintf("Enter %q in Connect within two minutes (%s).", m.Text, c.origin))
		case "paired":
			c.paired = true
			ready = true
			c.invite = ""
			c.note("link", "online", "Connected to "+c.origin+" · "+dialog())
		case "ports":
			if !ready {
				return errors.New("unpaired")
			}
			c.listen(ctx, active, m.Ports)
			if err := wsjson.Write(ctx, ws, link.Message{Kind: "status", Text: services(), Ports: m.Ports}); err != nil {
				return err
			}
		default:
			if !ready {
				return errors.New("unpaired")
			}
			go func() {
				result, err := c.handle(ctx, m)
				result.ID = m.ID
				result.Kind = "reply"
				if err != nil {
					result.Error = err.Error()
				}
				if wsjson.Write(ctx, ws, result) != nil {
					cancel()
				}
			}()
		}
	}
}
func (c *client) listen(ctx context.Context, active map[int]net.Listener, ports []link.Port) {
	next := map[int]link.Port{}
	for i := range ports {
		p := &ports[i]
		if p.Port < 1024 || p.Port > 65535 {
			continue
		}
		old := c.previous[p.Port]
		l := active[p.Port]
		if l == nil {
			var err error
			// Keep browser tabs working after a wake, even on a remapped port.
			if old.Local >= 1024 && old.Local != p.Port && old.Project == p.Project {
				l, err = net.Listen("tcp4", link.Addr(old.Local))
			}
			if l == nil {
				l, err = net.Listen("tcp4", link.Addr(p.Port))
			}
			if err != nil {
				l, err = net.Listen("tcp4", link.Addr(0))
			}
			if err != nil {
				p.Error = "Could not bind local port"
				continue
			}
			active[p.Port] = l
			go c.accept(ctx, l, p.Port)
		}
		local := l.Addr().(*net.TCPAddr).Port
		if old.Name != p.Name || old.Local != local || p.Local == 0 {
			label := strings.TrimSpace(fmt.Sprintf("%s %d", p.Name, p.Port))
			c.note("port", "ready", fmt.Sprintf("%s → http://%s", label, l.Addr()))
		}
		p.Local = local
		p.Error = ""
		next[p.Port] = *p
	}
	c.previous = next
	for port, l := range active {
		if _, ok := next[port]; !ok {
			_ = l.Close()
			delete(active, port)
		}
	}
}
func (c *client) accept(ctx context.Context, l net.Listener, port int) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			ws, err := c.dial(ctx, port, "")
			if err != nil {
				_ = conn.Close()
				c.note("port", "error", fmt.Sprintf("Port %d unavailable. Check the development server.", port))
				return
			}
			link.Relay(ctx, ws, conn)
		}()
	}
}
