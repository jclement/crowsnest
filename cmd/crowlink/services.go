package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/link"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/sys/unix"
)

func dialog() string {
	if runtime.GOOS == "darwin" {
		return "osascript"
	}
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		for _, name := range []string{"zenity", "kdialog", "yad"} {
			if _, err := exec.LookPath(name); err == nil {
				return name
			}
		}
	}
	return "terminal"
}
func services() string {
	list := []string{"Prompts via " + dialog()}
	if _, err := exec.LookPath("op"); err == nil {
		list = append(list, "1Password · ask each read")
	}
	if os.Getenv("SSH_AUTH_SOCK") != "" {
		list = append(list, "SSH · ask each login")
	}
	return strings.Join(list, "\n")
}

// All display strings are plain data. No shell interpolation or server-supplied scripts.
func ask(ctx context.Context, text string) bool {
	switch d := dialog(); d {
	case "osascript":
		//nolint:gosec // constant script, text passed separately as argv
		return exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `on run argv
 display dialog (item 1 of argv) with title "Crowsnest" buttons {"Deny", "Allow once"} default button "Deny" cancel button "Deny"
end run`, text).Run() == nil
	case "zenity", "yad":
		return exec.CommandContext(ctx, d, "--question", "--no-markup", "--title=Crowsnest", "--default-cancel", "--text="+text).Run() == nil //nolint:gosec // fixed helper names
	case "kdialog":
		return exec.CommandContext(ctx, "kdialog", "--warningyesno", text, "--defaultno").Run() == nil //nolint:gosec // fixed chooser and argument vector
	default:
		f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return false
		}
		defer func() { _ = f.Close() }()
		_, _ = fmt.Fprintf(f, "%s\nType yes to allow once > ", text)
		// A blocked reader left behind after a timeout could consume the
		// answer to the next prompt. Wait for a complete line on the TTY.
		fd := f.Fd()
		if fd > math.MaxInt32 {
			return false
		}
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		for ctx.Err() == nil {
			n, err := unix.Poll(poll, 200)
			if errors.Is(err, unix.EINTR) || (n == 0 && err == nil) {
				continue
			}
			if err != nil || poll[0].Revents&unix.POLLIN == 0 {
				return false
			}
			var line [128]byte
			n, err = f.Read(line[:])
			return err == nil && ctx.Err() == nil && string(line[:n]) == "yes\n"
		}
		return false
	}
}

var clean = regexp.MustCompile(`^[[:print:]]{1,1000}$`)
var errDenied = errors.New("declined or prompt unavailable")

func (c *client) handle(parent context.Context, m link.Message) (link.Message, error) {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	var result link.Message
	select {
	case c.prompt <- struct{}{}:
		defer func() { <-c.prompt }()
	default:
		return result, errors.New("another request is pending")
	}
	confirm := func(question string) bool {
		prompt := c.confirm
		if prompt == nil {
			prompt = ask
		}
		return prompt(ctx, c.origin+"\n\n"+question)
	}
	switch m.Kind {
	case "open":
		u, err := url.Parse(m.Text)
		if err != nil || !clean.MatchString(m.Text) || u.User != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return result, errors.New("expected a web URL")
		}
		if !confirm("Open this URL here?\n" + m.Text) {
			return result, errDenied
		}
		tool := "xdg-open"
		if runtime.GOOS == "darwin" {
			tool = "open"
		}
		return result, exec.CommandContext(ctx, tool, m.Text).Run() //nolint:gosec // approved absolute web URL
	case "op":
		if !strings.HasPrefix(m.Text, "op://") || !clean.MatchString(m.Text) {
			return result, errors.New("expected op://vault/item/field")
		}
		if !confirm("Send this 1Password value to the host process?\n" + m.Text) {
			return result, errDenied
		}
		out, err := exec.CommandContext(ctx, "op", "read", m.Text).Output() //nolint:gosec // single approved reference
		if err != nil || len(out) > 256<<10 {
			return result, errors.New("1Password read failed or value too large")
		}
		result.Data = out
		return result, nil
	case "keys", "sign":
		return sign(ctx, m, confirm)
	default:
		return result, errors.New("unsupported request")
	}
}

// Only OpenSSH user authentication can be requested. Never expose the local
// agent protocol or accept an arbitrary signing payload from a remote process.
func sign(ctx context.Context, m link.Message, confirm func(string) bool) (link.Message, error) {
	var result link.Message
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", os.Getenv("SSH_AUTH_SOCK"))
	if err != nil {
		return result, errors.New("no local SSH agent")
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	a := agent.NewClient(conn)
	if m.Kind == "keys" {
		keys, err := a.List()
		if err != nil {
			return result, err
		}
		for _, k := range keys {
			result.Data = append(result.Data, ssh.Marshal(struct{ Blob []byte }{k.Blob})...)
		}
		return result, nil
	}
	var req struct {
		Session               []byte
		Type                  byte
		User, Service, Method string
		Signed                bool
		Algorithm             string
		Key                   []byte
		Rest                  []byte `ssh:"rest"`
	}
	key, err := ssh.ParsePublicKey(m.Key)
	if err != nil || ssh.Unmarshal(m.Data, &req) != nil || req.Type != 50 || len(req.Session) < 16 || req.Service != "ssh-connection" || req.Method != "publickey" || !req.Signed || string(req.Key) != string(m.Key) || len(req.Rest) != 0 || !clean.MatchString(req.User) {
		return result, errors.New("only ordinary SSH login requests are supported")
	}
	if !confirm("Allow one SSH login as " + req.User + "?\nDestination unverified\n" + ssh.FingerprintSHA256(key)) {
		return result, errDenied
	}
	sig, err := a.SignWithFlags(key, m.Data, agent.SignatureFlags(m.Flags))
	if err != nil {
		return result, err
	}
	result.Data = ssh.Marshal(sig)
	return result, nil
}
