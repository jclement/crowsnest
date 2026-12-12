// Package connect owns the current laptop. Only a confirmed pairing replaces
// it. A resume must prove ownership of the last confirmed pairing.
package connect

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/jclement/crowsnest/internal/link"
)

type peer struct {
	name, key, code, id string
	services            string
	ctx                 context.Context
	cancel              context.CancelFunc
	out                 chan link.Message
	replies             map[string]chan link.Message
}
type mapping struct {
	link.Port
	ctx     context.Context
	cancel  context.CancelFunc
	address string
	host    int
	release func()
}
type Broker struct {
	mu          sync.Mutex
	changes     sync.Mutex
	current     *peer
	pending     map[string]*peer
	ports       map[int]*mapping
	shell       string
	serverPort  int
	policy      PortPolicy
	policyFile  string
	portWarning string
	fallback    bool
	invite      string
	expires     time.Time
	resume      resumeRecord
	resumeFile  string
	previewFile string
	previews    map[int]preview
	transfers   map[string]*transfer
}

func New(port int) *Broker {
	return &Broker{pending: make(map[string]*peer), ports: make(map[int]*mapping), serverPort: port}
}

type Status struct {
	Policy      PortPolicy  `json:"policy"`
	PortWarning string      `json:"portWarning,omitempty"`
	ID          string      `json:"id,omitempty"`
	Shell       string      `json:"shell"`
	Name        string      `json:"name"`
	Online      bool        `json:"online"`
	Services    string      `json:"services"`
	Ports       []link.Port `json:"ports"`
	Fallback    bool        `json:"fallback"`
}

func (b *Broker) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := Status{Policy: b.policy, PortWarning: b.portWarning, Shell: b.shell, Fallback: b.fallback, Ports: b.list()}
	if p := b.current; p != nil {
		s.Name = p.name
		s.ID = p.id
		s.Online = p.ctx.Err() == nil
		s.Services = p.services
	} else if time.Now().Before(b.resume.Until) {
		s.Name = b.resume.Name
	}
	return s
}
func (b *Broker) list() []link.Port {
	ports := make([]link.Port, 0, len(b.ports))
	for _, m := range b.ports {
		port := m.Port
		if preview, ok := b.previews[m.Port.Port]; ok && m.Project == 0 {
			port.Name = preview.Name
			port.Dir = preview.Dir
		}
		ports = append(ports, port)
	}
	slices.SortFunc(ports, func(a, c link.Port) int { return a.Port - c.Port })
	return ports
}
func (b *Broker) syncPorts() {
	if p := b.current; p != nil {
		ports := b.list()
		for i := range ports {
			ports[i].Dir = ""
		}
		p.send(link.Message{Kind: "ports", Ports: ports})
	}
}
func (p *peer) send(msg link.Message) {
	select {
	case p.out <- msg:
	default:
		p.cancel()
	}
}
func (b *Broker) replace(p *peer) {
	if old := b.current; old != nil {
		old.cancel()
	}
	b.current = p
	for _, m := range b.ports {
		m.Local = 0
		m.Error = ""
	}
	if p != nil {
		b.checkpoint()
		p.send(link.Message{Kind: "paired"})
		b.syncPorts()
	}
}

// Invite leaves the current computer connected until redemption.
func (b *Broker) Invite() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.invite = link.Token(32)
	b.expires = time.Now().Add(2 * time.Minute)
	return b.invite
}

func (b *Broker) Pair(code string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.pending[strings.ToLower(strings.TrimSpace(code))]
	if p == nil || p.ctx.Err() != nil {
		return errors.New("code expired or incorrect. Check the terminal on the new computer")
	}
	b.confirm(p)
	return nil
}

func (b *Broker) confirm(p *peer) {
	b.invite = ""
	b.resume = resumeRecord{}
	for _, other := range b.pending {
		if other != p {
			other.cancel()
		}
	}
	clear(b.pending)
	b.replace(p)
}
func (b *Broker) Disconnect() { b.disconnect(nil) }
func (b *Broker) disconnect(owner *peer) {
	b.changes.Lock()
	defer b.changes.Unlock()
	b.mu.Lock()
	if owner != nil && owner != b.current {
		b.mu.Unlock()
		return
	}
	b.revoke()
	b.replace(nil)
	b.resume = resumeRecord{}
	if owner == nil {
		b.invite = ""
		for _, p := range b.pending {
			p.cancel()
		}
		clear(b.pending)
	}
	old := b.ports
	b.ports = make(map[int]*mapping)
	b.mu.Unlock()
	for _, m := range old {
		m.cancel()
		if m.release != nil {
			m.release()
		}
	}
}
func (b *Broker) Fallback(on bool) { b.mu.Lock(); defer b.mu.Unlock(); b.fallback = on }

type Publisher func() (int, func(), error)

func (b *Broker) Forward(port int, project int64, publish Publisher) error {
	b.changes.Lock()
	defer b.changes.Unlock()
	b.mu.Lock()
	_, used := b.ports[port]
	excluded := project == 0 && (slices.Contains(b.policy.Excluded, port) || (b.portWarning != "" && !b.policy.Enabled))
	ready := b.current != nil && b.current.ctx.Err() == nil
	full := len(b.ports) >= 32
	b.mu.Unlock()
	if !ready {
		return errors.New("connect a computer first")
	}
	if excluded {
		return errors.New("port excluded on this host. Edit host port settings to forward it")
	}
	if used || full || port < 1024 || port > 65535 || port == b.serverPort {
		return errors.New("choose an unused development port between 1024 and 65535, excluding Crowsnest (32 ports maximum)")
	}
	m := &mapping{Port: link.Port{Port: port, Project: project}, host: port}
	if publish != nil {
		host, release, err := publish()
		if err != nil {
			return err
		}
		m.host, m.release = host, release
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	m.ctx, m.cancel = context.WithCancel(context.Background())
	b.ports[port] = m
	b.syncPorts()
	return nil
}
func (b *Broker) Remove(port int) {
	b.changes.Lock()
	defer b.changes.Unlock()
	b.mu.Lock()
	m := b.ports[port]
	if m != nil {
		m.cancel()
	}
	delete(b.ports, port)
	b.syncPorts()
	b.mu.Unlock()
	if m != nil && m.release != nil {
		m.release()
	}
}

var safeName = regexp.MustCompile(`^[a-zA-Z0-9_. -]{1,64}$`)
var safeKey = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (b *Broker) Socket(w http.ResponseWriter, r *http.Request) {
	h := r.Header
	key := h.Get("X-Crowlink-Key")
	if h.Get("X-Crowlink") != link.Protocol || !safeKey.MatchString(key) {
		http.Error(w, "client version mismatch", 400)
		return
	}
	if ticket := h.Get("X-Crowlink-Transfer"); ticket != "" {
		b.download(w, r, key, ticket)
		return
	}
	if h.Get("X-Crowlink-Port") != "" {
		b.stream(w, r, key)
		return
	}
	name := h.Get("X-Crowlink-Name")
	if !safeName.MatchString(name) {
		http.Error(w, "bad device name", 400)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	p := &peer{id: link.Token(8), name: name, key: key, ctx: ctx, cancel: cancel, out: make(chan link.Message, 32), replies: make(map[string]chan link.Message)}
	b.mu.Lock()
	ticket := h.Get("X-Crowlink-Invite")
	if h.Get("X-Crowlink-Resume") == "1" || (ticket != "" && b.current != nil && b.current.key == key) {
		switch {
		case b.current != nil && b.current.key == key:
			p.id = b.current.id
		case b.current == nil && time.Now().Before(b.resume.Until) && sha256.Sum256([]byte(key)) == b.resume.Hash:
			b.resume = resumeRecord{}
		default:
			b.mu.Unlock()
			_ = conn.Close(websocket.StatusPolicyViolation, "Pairing ended or replaced")
			return
		}
		b.replace(p)
	} else if ticket != "" {
		if ticket != b.invite || !time.Now().Before(b.expires) {
			b.mu.Unlock()
			_ = conn.Close(websocket.StatusPolicyViolation, "Command expired or already used")
			return
		}
		b.confirm(p)
	} else {
		if len(b.pending) >= 16 {
			b.mu.Unlock()
			_ = conn.Close(websocket.StatusTryAgainLater, "Too many pending pairings")
			return
		}
		p.code = link.Token(6)
		b.pending[p.code] = p
		p.send(link.Message{Kind: "code", Text: p.code})
	}
	b.mu.Unlock()
	timer := time.AfterFunc(2*time.Minute, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.pending[p.code] == p {
			p.cancel()
		}
	})
	defer timer.Stop()
	defer func() {
		cancel()
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.pending[p.code] == p {
			delete(b.pending, p.code)
		}
	}()
	go link.Alive(ctx, conn, cancel)
	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case msg := <-p.out:
				if wsjson.Write(ctx, conn, msg) != nil {
					return
				}
			}
		}
	}()
	for {
		var msg link.Message
		if wsjson.Read(ctx, conn, &msg) != nil {
			return
		}
		if msg.Kind == "quit" {
			b.disconnect(p)
			return
		}
		b.receive(p, msg)
	}
}

func (b *Broker) receive(p *peer, msg link.Message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if p != b.current {
		return
	}
	switch msg.Kind {
	case "status":
		if len(msg.Text) < 256 {
			p.services = msg.Text
		}
		for _, port := range msg.Ports {
			if m := b.ports[port.Port]; m != nil && m.Project == port.Project {
				m.Local = port.Local
				m.Error = port.Error
			}
		}
	case "reply":
		if ch := p.replies[msg.ID]; ch != nil {
			delete(p.replies, msg.ID)
			ch <- msg
		}
	}
}

var ErrOffline = errors.New("no computer connected. Open Connect in Crowsnest")
var ErrFallback = errors.New("use host tool")

func (b *Broker) Call(ctx context.Context, msg link.Message) (link.Message, error) {
	b.mu.Lock()
	p := b.current
	// A multi-reference invocation must finish on its original pairing.
	if msg.ID != "" && (p == nil || p.id != msg.ID) {
		b.mu.Unlock()
		return link.Message{}, errors.New("computer changed during the command. Start it again")
	}
	if p == nil {
		fallback := b.fallback && time.Now().After(b.resume.Until)
		b.mu.Unlock()
		if fallback && msg.Kind == "op" {
			return link.Message{}, ErrFallback
		}
		return link.Message{}, ErrOffline
	}
	if p.ctx.Err() != nil {
		b.mu.Unlock()
		return link.Message{}, errors.New("computer reconnecting")
	}
	msg.ID = link.Token(16)
	reply := make(chan link.Message, 1)
	p.replies[msg.ID] = reply
	p.send(msg)
	b.mu.Unlock()
	defer func() { b.mu.Lock(); delete(p.replies, msg.ID); b.mu.Unlock() }()
	select {
	case <-ctx.Done():
		return link.Message{}, ctx.Err()
	case <-p.ctx.Done():
		return link.Message{}, ErrOffline
	case result := <-reply:
		if p.ctx.Err() != nil {
			return link.Message{}, ErrOffline
		}
		if result.Error != "" {
			return link.Message{}, errors.New(result.Error)
		}
		return result, nil
	}
}

func (b *Broker) stream(w http.ResponseWriter, r *http.Request, key string) {
	var port int
	_, err := fmt.Sscan(r.Header.Get("X-Crowlink-Port"), &port)
	b.mu.Lock()
	p, m := b.current, b.ports[port]
	b.mu.Unlock()
	if err != nil || p == nil || p.key != key || m == nil || p.ctx.Err() != nil {
		http.Error(w, "unavailable", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithCancel(p.ctx)
	defer cancel()
	stop := context.AfterFunc(m.ctx, cancel)
	defer stop()
	addr := link.Addr(m.host)
	if m.address != "" {
		addr = net.JoinHostPort(m.address, fmt.Sprint(m.host))
	}
	tcp, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		http.Error(w, "development server unavailable", http.StatusBadGateway)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		_ = tcp.Close()
		return
	}
	link.Relay(ctx, ws, tcp)
}
