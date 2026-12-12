package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/jclement/crowsnest/internal/link"
)

var ticketPattern = regexp.MustCompile("^[a-f0-9]{64}$")

func (c *client) receiveFile(parent context.Context, m link.Message) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.New("home directory unavailable")
	}
	dir := filepath.Join(home, "Downloads")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", errors.New("cannot access Downloads")
	}
	f, err := os.CreateTemp(dir, ".crowlink-*")
	if err != nil {
		return "", errors.New("cannot create a file in Downloads")
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	ws, err := c.dial(ctx, 0, m.Transfer)
	if err != nil {
		return "", errors.New("file transfer unavailable")
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(link.Chunk)
	for left := m.Size; left > 0; {
		kind, data, e := ws.Read(ctx)
		if e != nil || kind != websocket.MessageBinary || len(data) == 0 || int64(len(data)) > left {
			return "", errors.New("incomplete download")
		}
		if _, e = f.Write(data); e != nil {
			return "", errors.New("could not write download")
		}
		left -= int64(len(data))
	}
	if _, _, err = ws.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure || ctx.Err() != nil {
		return "", errors.New("download interrupted")
	}
	if f.Close() != nil {
		return "", errors.New("could not finish download")
	}
	// Link atomically publishes the complete file without replacing an
	// existing path (including a symlink) or making it executable.
	ext := filepath.Ext(m.Text)
	for i := 0; i < 1000; i++ {
		name := m.Text
		if i > 0 {
			name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
		}
		err = os.Link(f.Name(), filepath.Join(dir, name))
		if err == nil {
			return name, nil
		}
		if !errors.Is(err, os.ErrExist) {
			break
		}
	}
	return "", errors.New("cannot save file in Downloads")
}

func (c *client) handleDownload(parent, ctx context.Context, m link.Message, row *event, release func()) (result link.Message, err error) {

	row.text = fmt.Sprintf("%s · %d bytes", m.Text, m.Size)
	row.rule = scope{"send", "Files to Downloads"}
	if !link.ValidFile(m.Text, m.Size) || !ticketPattern.MatchString(m.Transfer) {
		release()
		row.text = "Invalid file"
		return result, errors.New("invalid download request")
	}
	allowed := c.approve(ctx, row.rule, "Save this file in Downloads?\n"+row.text+"\nExisting files will be kept.")
	release()
	if !allowed {
		return result, errDenied
	}
	result.Text, err = c.receiveFile(parent, m)
	if err == nil {
		row.text = "Downloads/" + result.Text
	}
	return result, err
}
