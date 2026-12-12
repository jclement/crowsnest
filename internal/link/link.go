// Package link contains the small, versioned protocol shared with the laptop.
package link

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/coder/websocket"
)

const Base = "/api/v1/connect/"
const Protocol = "crowlink-1"

const (
	MaxCopy = 512 << 10
	MaxFile = 256 << 20
	Chunk   = 64 << 10
)

type Port struct {
	Name string `json:"name,omitempty"`
	Dir  string `json:"dir,omitempty"` // only on authenticated host status

	Auto    bool   `json:"auto,omitempty"`
	Port    int    `json:"port"`
	Local   int    `json:"local,omitempty"`
	Project int64  `json:"project,omitempty"`
	Error   string `json:"error,omitempty"`
}
type Message struct {
	Size     int64  `json:",omitempty"`
	Transfer string `json:",omitempty"`
	Kind     string
	ID       string
	Text     string
	Error    string
	Data     []byte
	Key      []byte
	Args     []string `json:",omitempty"`
	Flags    uint32
	Ports    []Port
}

func Token(n int) string { b := make([]byte, n); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func Addr(p int) string  { return net.JoinHostPort("127.0.0.1", strconv.Itoa(p)) }
func Alive(ctx context.Context, c *websocket.Conn, cancel context.CancelFunc) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			ping, stop := context.WithTimeout(ctx, 8*time.Second)
			err := c.Ping(ping)
			stop()
			if err != nil {
				cancel()
				return
			}
		}
	}
}

// The control connection's lifetime bounds all forwarded streams.
func Relay(ctx context.Context, ws *websocket.Conn, tcp net.Conn) {
	stream := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	defer func() { _ = ws.CloseNow(); _ = tcp.Close() }()
	done := make(chan struct{}, 2)
	copyTo := func(dst, src net.Conn) { _, _ = io.Copy(dst, src); done <- struct{}{} }
	go copyTo(stream, tcp)
	go copyTo(tcp, stream)
	select {
	case <-ctx.Done():
	case <-done:
	}
}
