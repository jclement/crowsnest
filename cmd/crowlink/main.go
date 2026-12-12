// crowlink is the foreground computer client. It never stores a pairing on disk.
package main

import (
	"context"
	"errors"
	"fmt"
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
	prompt            chan struct{}
	showCode          func(string)
	confirm           func(context.Context, string) bool
}

func main() {
	if len(os.Args) != 2 {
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
	for wait := time.Second; ctx.Err() == nil; wait = min(15*time.Second, wait*2) {
		err = c.run(ctx)
		if ctx.Err() != nil {
			return
		}
		if websocket.CloseStatus(err) == websocket.StatusPolicyViolation {
			fmt.Println("Disconnected or replaced. Use Connect to pair again.")
			return
		}
		if !c.paired {
			fmt.Fprintln(os.Stderr, "Pairing failed or expired.", err)
			os.Exit(1)
		}
		fmt.Println("Connection interrupted. Reconnecting…")
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
func (c *client) dial(ctx context.Context, port int) (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	h := http.Header{}
	h.Set("Origin", c.origin)
	h.Set("X-Crowlink", link.Protocol)
	h.Set("X-Crowlink-Key", c.key)
	h.Set("X-Crowlink-Name", c.name)
	if port != 0 || c.paired {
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
func (c *client) run(parent context.Context) error {
	ws, err := c.dial(parent, 0)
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
			fmt.Printf("Open Connect on %s and enter %q within two minutes.\n", c.origin, m.Text)
		case "paired":
			c.paired = true
			ready = true
			fmt.Printf("Connected to %s · Ctrl+C to quit\n%s\n", c.origin, services())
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
	keep := map[int]bool{}
	for i := range ports {
		p := &ports[i]
		if p.Port < 1024 || p.Port > 65535 {
			continue
		}
		keep[p.Port] = true
		l := active[p.Port]
		if l == nil {
			var err error
			l, err = net.Listen("tcp4", link.Addr(p.Port))
			if err != nil {
				l, err = net.Listen("tcp4", link.Addr(0))
			}
			if err != nil {
				p.Error = "Could not bind local port"
				continue
			}
			active[p.Port] = l
			go c.accept(ctx, l, p.Port)
			fmt.Printf("Port %d → http://%s\n", p.Port, l.Addr())
		}
		p.Local = l.Addr().(*net.TCPAddr).Port
		p.Error = ""
	}
	for port, l := range active {
		if !keep[port] {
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
			ws, err := c.dial(ctx, port)
			if err != nil {
				_ = conn.Close()
				fmt.Fprintf(os.Stderr, "Port %d unavailable. Check the development server.\n", port)
				return
			}
			link.Relay(ctx, ws, conn)
		}()
	}
}
