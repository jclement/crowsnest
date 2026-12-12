//go:build !windows

package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"

	"golang.org/x/term"
)

func openConsole() (*os.File, func(), error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	fd := int(f.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, func() { _ = term.Restore(fd, state); _ = f.Close() }, nil
}
func agentConfigured() bool {
	info, err := os.Stat(os.Getenv("SSH_AUTH_SOCK")) //nolint:gosec // check only whether the configured agent socket exists
	return err == nil && info.Mode()&os.ModeSocket != 0
}
func localAgent(ctx context.Context) (io.ReadWriteCloser, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", os.Getenv("SSH_AUTH_SOCK"))
}
func openBrowser(ctx context.Context, raw string) error {
	tool := "xdg-open"
	if runtime.GOOS == "darwin" {
		tool = "open"
	}
	return exec.CommandContext(ctx, tool, raw).Run() //nolint:gosec // approved web URL
}

func writeClipboard(ctx context.Context, data []byte) error {
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "darwin":
		cmd = exec.CommandContext(ctx, "/usr/bin/pbcopy")
	case os.Getenv("WAYLAND_DISPLAY") != "":
		cmd = exec.CommandContext(ctx, "wl-copy", "--type", "text/plain;charset=utf-8")
	default:
		cmd = exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-in")
	}
	cmd.Stdin = bytes.NewReader(data)
	return cmd.Run()
}
