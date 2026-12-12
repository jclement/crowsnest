package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"

	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

func openConsole() (*os.File, func(), error) {
	f, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	fd := int(f.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	out := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err = windows.GetConsoleMode(out, &mode); err == nil {
		err = windows.SetConsoleMode(out, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
	if err != nil {
		_ = term.Restore(fd, state)
		_ = f.Close()
		return nil, nil, err
	}
	return f, func() { _ = windows.SetConsoleMode(out, mode); _ = term.Restore(fd, state); _ = f.Close() }, nil
}
func agentConfigured() bool { return true }
func localAgent(_ context.Context) (io.ReadWriteCloser, error) {
	return os.OpenFile(`\\.\pipe\openssh-ssh-agent`, os.O_RDWR, 0)
}
func openBrowser(_ context.Context, raw string) error {
	file, err := windows.UTF16PtrFromString(raw)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, file, nil, nil, windows.SW_SHOWNORMAL)
}

func writeClipboard(ctx context.Context, data []byte) error {
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `[Console]::InputEncoding=[Text.Encoding]::UTF8; Set-Clipboard -Value ([Console]::In.ReadToEnd())`)
	cmd.Stdin = bytes.NewReader(data)
	return cmd.Run()
}
