package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jclement/crowsnest/internal/link"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func services() string {
	list := []string{"Prompts via " + dialog(), "Downloads · clipboard writes · named previews"}
	if _, err := exec.LookPath("op"); err == nil {
		list = append(list, "1Password · local sign-in and read-only commands")
	}
	if agentConfigured() {
		list = append(list, "SSH · remember host-bound logins")
	} else {
		list = append(list, "SSH · no local agent socket")
	}
	return strings.Join(list, "\n")
}

var clean = regexp.MustCompile(`^[[:print:]]{1,1000}$`)
var errDenied = errors.New("declined or prompt unavailable")

func (c *client) handle(parent context.Context, m link.Message) (result link.Message, err error) {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	if m.Kind == "keys" {
		return sign(ctx, m, nil)
	}
	row := event{kind: clip(m.Kind, 4), status: "error", text: "Unsupported request"}
	if m.Kind == "sign" {
		row.kind = "ssh"
		row.text = "SSH login"
	}
	defer func() {
		if err == nil {
			row.status = "allowed"
		} else if errors.Is(err, errDenied) {
			row.status = "denied"
		} else {
			row.detail = err.Error()
			if row.rule.Kind == "" {
				row.text = row.detail
			} else {
				row.text += " · " + row.detail
			}
		}
		c.ui.log(row)
		if c.ui == nil && c.rules != nil {
			fmt.Printf("%s · %s · %s\n", row.kind, row.status, plain(row.text))
		}
	}()
	select {
	case c.prompt <- struct{}{}:
		release := sync.OnceFunc(func() { <-c.prompt })
		defer release()
		if m.Kind == "send" {
			return c.handleDownload(parent, ctx, m, &row, release)
		}
	case <-ctx.Done():
		return result, ctx.Err()
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	switch m.Kind {
	case "copy":
		if !link.ValidCopy(m.Data) {
			return result, errors.New("expected UTF-8 text up to 512 KiB")
		}
		row.text = fmt.Sprintf("Replace clipboard · %d bytes", len(m.Data))
		row.rule = scope{"copy", "Clipboard writes"}
		if !c.approve(ctx, row.rule, row.text+"?\nSession approval allows all clipboard writes from this Crowsnest.") {
			return result, errDenied
		}
		write := c.clipboard
		if write == nil {
			write = writeClipboard
		}
		if err = write(ctx, m.Data); err != nil {
			return result, errors.New("cannot write clipboard. Check the desktop clipboard tool")
		}
		return result, nil
	case "open":
		u, e := url.Parse(m.Text)
		if e != nil || !clean.MatchString(m.Text) || u.User != nil || u.Hostname() == "" || strings.ContainsAny(m.Text, " \\") || (u.Scheme != "http" && u.Scheme != "https") {
			return result, errors.New("expected a web URL")
		}
		row.rule = scope{Kind: "open"}
		row.text = u.Scheme + "://" + u.Host
		if !c.approve(ctx, row.rule, "Open this URL here?\n"+m.Text+"\nRemembered choices apply to all web links from this Crowsnest.") {
			return result, errDenied
		}
		return result, openBrowser(ctx, m.Text)
	case "op":
		args := m.Args
		if len(args) == 0 && m.Text != "" {
			args = []string{"read", m.Text}
		}
		if len(args) == 0 {
			row.text = "op help"
			return link.Message{Data: []byte(opHelp)}, nil
		}
		if len(args) == 1 && args[0] == "signin" {
			row.text = "op signin"
			row.rule = scope{"signin", row.text}
			if !c.approve(ctx, row.rule, "Use the 1Password desktop app to sign in locally? Only success or failure goes back to the host.") {
				return result, errDenied
			}
			// Sign-in runs with no host-supplied options or input. Neither output
			// stream leaves the computer, even if the CLI prints a session token.
			if e := exec.CommandContext(ctx, "op", "signin").Run(); e != nil {
				return result, errors.New("sign-in failed. Enable desktop app integration and run op signin on the connected computer")
			}
			return link.Message{Data: []byte("1Password sign-in completed on the connected computer. Run op whoami to check the active account.\n")}, nil
		}
		label, e := checkOp(args)
		if e != nil {
			return result, e
		}
		row.rule = scope{"op", label}
		row.text = label
		if !c.approve(ctx, row.rule, "Return this command’s output to the host process?\n"+label+"\nRemembered permissions cover only this exact command.") {
			return result, errDenied
		}
		out, e := exec.CommandContext(ctx, "op", args...).Output() //nolint:gosec // approved, read-only arguments
		if e != nil {
			return result, opFailure(e)
		}
		if len(out) > 640<<10 {
			return result, errors.New("1Password result exceeds 640 KiB. Narrow your query")
		}
		result.Data = out
		return result, nil
	case "sign":
		return sign(ctx, m, func(target scope, question, original string) bool {
			row.text = target.Target
			row.rule = target
			// Honor explicit denials saved by pre-host-rule clients.
			if target.Kind == "ssh-host" && c.rules.get(scope{"ssh", original}) == block {
				row.rule = scope{"ssh", original}
				return false
			}
			return c.approve(ctx, target, question)
		})
	default:
		return result, errors.New("unsupported request")
	}
}

// Only OpenSSH user authentication can be requested. Never expose the local
// agent protocol or accept an arbitrary signing payload from a remote process.
func sign(ctx context.Context, m link.Message, confirm func(scope, string, string) bool) (link.Message, error) {
	var result link.Message
	conn, err := localAgent(ctx)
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
	if err != nil || ssh.Unmarshal(m.Data, &req) != nil || req.Type != 50 || len(req.Session) < 16 || req.Service != "ssh-connection" || !req.Signed || string(req.Key) != string(m.Key) || !clean.MatchString(req.User) {
		return result, errors.New("only ordinary SSH login requests are supported")
	}
	destination := "Destination unverified"
	var hostKey ssh.PublicKey
	switch req.Method {
	case "publickey":
		if len(req.Rest) != 0 {
			return result, errors.New("unexpected data in SSH login")
		}
	case "publickey-hostbound-v00@openssh.com":
		// OpenSSH appends a single host key to a host-bound login. This is
		// supplied by the requesting machine, not independent proof of its name.
		var tail struct{ HostKey []byte }
		if ssh.Unmarshal(req.Rest, &tail) != nil {
			return result, errors.New("invalid host-bound SSH login")
		}
		host, e := ssh.ParsePublicKey(tail.HostKey)
		if e != nil {
			return result, errors.New("invalid SSH host key")
		}
		hostKey = host
		destination = "Host key (name unverified) " + ssh.FingerprintSHA256(host)
	default:
		return result, errors.New("unsupported SSH login method")
	}
	question := "Allow one SSH login as " + req.User + "?\n" + destination + "\nUser key " + ssh.FingerprintSHA256(key)
	original := question
	target := scope{"ssh", question}
	if hostKey != nil {
		target = hostScope(req.User, hostKey, key)
		question = "Allow SSH login?\n" + target.Target
		if label := knownHostLabel(hostKey); label != "" {
			question += "\nLocal known_hosts match: " + label
		}
		question += "\nRemembered approvals cover this user and both keys, even if the host has other names."
	}
	if !confirm(target, question, original) {
		return result, errDenied
	}
	sig, err := a.SignWithFlags(key, m.Data, agent.SignatureFlags(m.Flags))
	if err != nil {
		return result, errors.New("local SSH agent refused signing. Check the key and unlock the agent on this computer")
	}
	result.Data = ssh.Marshal(sig)
	return result, nil
}
