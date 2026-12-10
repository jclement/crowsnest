// Package sandbox drives Docker Sandboxes (`sbx`) for crowsnest's sandboxed workers (DESIGN.md
// 25): the command line crowsnest runs, the names it gives sandboxes, the read-only probes the
// System page shows, and the parsing of what sbx prints.
//
// Everything here builds argv and parses output; nothing here decides policy. internal/jobs owns
// when a sandbox is made, what it may reach and when it goes.
//
// Rules this package keeps for every caller:
//
//   - sbx runs with SSH_AUTH_SOCK, DOCKER_HOST and DOCKER_CONTEXT removed from its environment
//     (Env). Without SSH_AUTH_SOCK, `sbx create` gives the sandbox no SSH agent, and it keeps
//     none after a stop and start (spike S4); DOCKER_HOST once made sbx pick up Colima's engine
//     (sbx issue #250). crowsnest's own variables (its token, its socket) are removed as well.
//   - A probe never starts anything: `sbx ls` starts a stopped daemon and `sbx exec` a stopped
//     VM, so detection asks `sbx version` and `sbx daemon status` only (Probe).
//   - Names crowsnest makes carry its prefix, and only those names are ever removed (Owns).
package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Binary is the sbx executable's name, looked up on PATH.
const Binary = "sbx"

// strippedEnv are removed from sbx's environment on every call (see the package comment).
var strippedEnv = map[string]bool{
	"SSH_AUTH_SOCK": true, "DOCKER_HOST": true, "DOCKER_CONTEXT": true,
}

// Env is the environment sbx runs with: base without SSH_AUTH_SOCK, DOCKER_HOST, DOCKER_CONTEXT
// and any CROWSNEST_ variable.
func Env(base []string) []string {
	out := make([]string, 0, len(base))
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		if strippedEnv[name] || strings.HasPrefix(name, "CROWSNEST_") {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// UnsetPrefix is the shell words that clear the same variables before a typed command, for the
// launch line typed into a herdr pane (whose shell has the user's SSH agent).
func UnsetPrefix() []string {
	return []string{"env", "-u", "SSH_AUTH_SOCK", "-u", "DOCKER_HOST", "-u", "DOCKER_CONTEXT", "-u", "CROWSNEST_TOKEN"}
}

// Result is what one sbx command printed and how it ended.
type Result struct {
	Stdout, Stderr string
	Exit           int
}

// Runner runs sbx with args. A non-zero exit is returned as a *CommandError with the Result.
type Runner func(ctx context.Context, args ...string) (Result, error)

// CommandError is an sbx command that ran and failed (or could not run).
type CommandError struct {
	Args   []string
	Result Result
	Err    error
}

func (e *CommandError) Error() string {
	what := strings.TrimSpace(e.Result.Stderr)
	if what == "" {
		what = strings.TrimSpace(e.Result.Stdout)
	}
	verb := "sbx"
	if len(e.Args) > 0 {
		verb += " " + e.Args[0]
		if len(e.Args) > 1 && !strings.HasPrefix(e.Args[1], "-") {
			verb += " " + e.Args[1]
		}
	}
	if what == "" && e.Err != nil {
		what = e.Err.Error()
	}
	return fmt.Sprintf("%s failed (exit %d): %s", verb, e.Result.Exit, firstLine(what, 300))
}

func (e *CommandError) Unwrap() error { return e.Err }

// maxOutput bounds what crowsnest reads from one sbx command.
const maxOutput = 4 << 20

// ExecRunner runs the sbx found at path (Binary on PATH when empty) with Env(os.Environ()).
func ExecRunner(path string) Runner {
	return func(ctx context.Context, args ...string) (Result, error) {
		bin := path
		if bin == "" {
			bin = Binary
		}
		cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // argv built by this package, never a shell
		cmd.Env = Env(os.Environ())
		cmd.WaitDelay = 5 * time.Second
		var stdout, stderr limitedBuffer
		stdout.limit, stderr.limit = maxOutput, 64<<10
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		result := Result{Stdout: stdout.String(), Stderr: stderr.String()}
		if err == nil {
			return result, nil
		}
		result.Exit = -1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.Exit = exitErr.ExitCode()
		}
		return result, &CommandError{Args: args, Result: result, Err: err}
	}
}

// limitedBuffer keeps the first limit bytes written to it and drops the rest.
type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); room > 0 {
		if len(p) > room {
			b.Buffer.Write(p[:room])
		} else {
			b.Buffer.Write(p)
		}
	}
	return len(p), nil
}

// ---- Names ---------------------------------------------------------------------------------

// sbx names: 2–63 ASCII letters, digits, hyphens or periods; each dot-separated part starts and
// ends with a letter or digit. crowsnest's names use no periods.
var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,61}[a-z0-9]$`)

// ValidName reports whether name is a name crowsnest may give a sandbox.
func ValidName(name string) bool { return validName.MatchString(name) }

var prefixUnsafe = regexp.MustCompile(`[^a-z0-9]+`)

// DefaultPrefix is the prefix of every sandbox an instance makes: cn-<session>-, so two
// crowsnest instances on one machine (a dev one beside the real one) never sweep each other's.
func DefaultPrefix(session string) string {
	slug := strings.Trim(prefixUnsafe.ReplaceAllString(strings.ToLower(session), "-"), "-")
	if len(slug) > 24 {
		slug = strings.Trim(slug[:24], "-")
	}
	if slug == "" {
		return "cn-"
	}
	return "cn-" + slug + "-"
}

// CleanPrefix normalises a prefix given by configuration: lower case, safe characters, ending in
// a hyphen. "" when nothing usable is left.
func CleanPrefix(prefix string) string {
	slug := strings.Trim(prefixUnsafe.ReplaceAllString(strings.ToLower(prefix), "-"), "-")
	if slug == "" || len(slug) > 32 {
		return ""
	}
	return slug + "-"
}

// Names makes and recognises the names of one instance's sandboxes.
type Names struct{ Prefix string }

// Job is the name of job number n's sandbox: <prefix>j-<n>.
func (n Names) Job(number int64) string { return n.Prefix + "j-" + strconv.FormatInt(number, 10) }

// Check is the name of check k of job number n: <prefix>j-<n>-chk-<k>.
func (n Names) Check(number, check int64) string {
	return n.Job(number) + "-chk-" + strconv.FormatInt(check, 10)
}

// Template is the name of the sandbox a project's template is prepared in.
func (n Names) Template(projectID int64) string {
	return n.Prefix + "tpl-p" + strconv.FormatInt(projectID, 10)
}

// TemplateTag is the image tag of project projectID's prepared template for a prepare script
// whose hash starts with hash.
func (n Names) TemplateTag(projectID int64, hash string) string {
	if len(hash) > 12 {
		hash = hash[:12]
	}
	return n.Prefix + "tpl-p" + strconv.FormatInt(projectID, 10) + ":" + hash
}

var ownedName = regexp.MustCompile(`^j-([0-9]+)(-chk-[0-9]+)?$|^tpl-p[0-9]+$`)

// Owns reports whether name is one this instance made, and the job number it belongs to (0 for
// a template's). Nothing else is ever removed by crowsnest (DESIGN.md 25.8).
func (n Names) Owns(name string) (int64, bool) {
	if n.Prefix == "" || !strings.HasPrefix(name, n.Prefix) {
		return 0, false
	}
	m := ownedName.FindStringSubmatch(strings.TrimPrefix(name, n.Prefix))
	if m == nil {
		return 0, false
	}
	if m[1] == "" {
		return 0, true
	}
	number, err := strconv.ParseInt(m[1], 10, 64)
	return number, err == nil
}

// ---- Argv ----------------------------------------------------------------------------------

// Mount is one extra directory a sandbox sees. Guest "" mounts it at the same path inside.
type Mount struct {
	Host, Guest string
	ReadOnly    bool
}

func (m Mount) arg() (string, error) {
	if m.Host == "" || !strings.HasPrefix(m.Host, "/") {
		return "", fmt.Errorf("mount %q is not an absolute host path", m.Host)
	}
	if strings.ContainsAny(m.Host+m.Guest, ":\n") {
		return "", fmt.Errorf("mount %q contains a colon or a line break", m.Host)
	}
	switch {
	case m.Guest != "" && m.ReadOnly:
		return "", fmt.Errorf("mount %s: a read-only mount at another path is not supported", m.Host)
	case m.Guest != "":
		return m.Host + ":" + m.Guest, nil
	case m.ReadOnly:
		return m.Host + ":ro", nil
	}
	return m.Host, nil
}

// CreateSpec is one `sbx create`.
type CreateSpec struct {
	Name string
	// Agent is the sbx agent kit: "claude" for a worker, "shell" for a check.
	Agent string
	// Workspace is the primary mount, read-write (sbx refuses a read-only one, spike S5).
	Workspace string
	Mounts    []Mount
	CPUs      int
	Memory    string // e.g. 8g
	// Deny are hosts given a sandbox-scoped deny rule at creation: an explicit deny is a plain
	// 403 and never becomes an approval (pg_24 §5).
	Deny []string
	// Template is a prepared template image to start from ("" for the agent's own image).
	Template string
}

var memoryPattern = regexp.MustCompile(`^[1-9][0-9]{0,5}[mg]$`)

// CreateArgs is the argv of spec's `sbx create`. It refuses a spec that would make a sandbox
// crowsnest does not mean to make: a bad name, an unbounded CPU or memory size, a relative path.
func CreateArgs(spec CreateSpec) ([]string, error) {
	if !ValidName(spec.Name) {
		return nil, fmt.Errorf("sandbox name %q is not valid", spec.Name)
	}
	if spec.Agent != "claude" && spec.Agent != "shell" {
		return nil, fmt.Errorf("sandbox agent %q is not one crowsnest uses", spec.Agent)
	}
	if !strings.HasPrefix(spec.Workspace, "/") || strings.ContainsAny(spec.Workspace, ":\n") {
		return nil, fmt.Errorf("sandbox workspace %q is not an absolute path", spec.Workspace)
	}
	if spec.CPUs <= 0 || spec.CPUs > 64 {
		return nil, fmt.Errorf("sandbox CPU cap %d is out of range (1-64)", spec.CPUs)
	}
	if !memoryPattern.MatchString(spec.Memory) {
		return nil, fmt.Errorf("sandbox memory cap %q is not like 8g or 4096m", spec.Memory)
	}
	args := []string{"create", "--no-input", "--no-progress", "--name", spec.Name,
		"--cpus", strconv.Itoa(spec.CPUs), "--memory", spec.Memory}
	for _, host := range spec.Deny {
		if host = strings.TrimSpace(host); host != "" {
			args = append(args, "--deny-network", host)
		}
	}
	if spec.Template != "" {
		args = append(args, "--template", spec.Template, "--pull", "never")
	}
	args = append(args, spec.Agent, spec.Workspace)
	for _, mount := range spec.Mounts {
		arg, err := mount.arg()
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
	}
	return args, nil
}

// ExecArgs is `sbx exec [-it] -w workdir name argv...`.
func ExecArgs(name, workdir string, interactive bool, argv ...string) []string {
	args := []string{"exec"}
	if interactive {
		args = append(args, "-it")
	}
	if workdir != "" {
		args = append(args, "-w", workdir)
	}
	return append(append(args, name), argv...)
}

// RemoveArgs is `sbx rm --force name`: it also removes the sandbox's scoped rules, secrets and
// ports (pg_24).
func RemoveArgs(name string) []string { return []string{"rm", "--force", name} }

// AllowArgs is a sandbox-scoped allow rule for host (never a global one).
func AllowArgs(name, host string) []string {
	return []string{"policy", "allow", "network", host, "--sandbox", name}
}

// ApprovalsArgs lists pending approvals.
func ApprovalsArgs() []string { return []string{"policy", "approval", "ls", "--json"} }

// RespondArgs answers approval id with option (allow or dismiss).
func RespondArgs(id, option string) []string {
	return []string{"policy", "approval", "respond", id, "--option", option}
}

// ListArgs lists sandboxes. It starts a stopped daemon: call it only once DaemonStatus says the
// daemon runs, or when a sandboxed job needs it.
func ListArgs() []string { return []string{"ls", "--json"} }

// TemplateSaveArgs saves sandbox name as template tag.
func TemplateSaveArgs(name, tag string) []string { return []string{"template", "save", name, tag} }

// TemplateListArgs lists template images.
func TemplateListArgs() []string { return []string{"template", "ls", "--json"} }

// ---- Parsing -------------------------------------------------------------------------------

// Sandbox is one entry of `sbx ls --json`.
type Sandbox struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// ParseList reads `sbx ls --json`: a list of sandboxes, or an object holding one.
func ParseList(out string) ([]Sandbox, error) {
	out = strings.TrimSpace(out)
	if out == "" || out == "null" {
		return nil, nil
	}
	var list []Sandbox
	if err := json.Unmarshal([]byte(out), &list); err == nil {
		return named(list)
	}
	var wrapped map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &wrapped); err != nil {
		return nil, fmt.Errorf("sbx ls --json printed something that is not JSON: %w", err)
	}
	for _, key := range []string{"sandboxes", "items", "data"} {
		if raw, ok := wrapped[key]; ok {
			if err := json.Unmarshal(raw, &list); err != nil {
				return nil, fmt.Errorf("sbx ls --json: %q is not a list: %w", key, err)
			}
			return named(list)
		}
	}
	return nil, fmt.Errorf("sbx ls --json printed a shape crowsnest does not understand")
}

func named(list []Sandbox) ([]Sandbox, error) {
	for _, sb := range list {
		if sb.Name == "" {
			return nil, fmt.Errorf("sbx ls --json listed a sandbox without a name")
		}
	}
	return list, nil
}

// Approval is one pending approval from `sbx policy approval ls --json`.
type Approval struct {
	ID      string `json:"id"`
	Sandbox string `json:"sandbox_name"`
	Title   string `json:"title"` // host:port
	Detail  string `json:"detail"`
	Options []struct {
		ID string `json:"id"`
	} `json:"options"`
}

// Offers reports whether the approval offers option.
func (a Approval) Offers(option string) bool {
	for _, o := range a.Options {
		if o.ID == option {
			return true
		}
	}
	return false
}

// HostPort splits the approval's title into host and port ("" when there is none).
func (a Approval) HostPort() (string, string) {
	title := strings.TrimSpace(a.Title)
	if i := strings.LastIndex(title, ":"); i > 0 && !strings.Contains(title[i+1:], "]") {
		return strings.Trim(title[:i], "[]"), title[i+1:]
	}
	return strings.Trim(title, "[]"), ""
}

// BootNoise reports whether the approval is the DNS SRV lookup every sandbox raises at boot,
// which crowsnest drops silently (pg_24 §5).
func (a Approval) BootNoise() bool {
	host, _ := a.HostPort()
	return strings.HasPrefix(host, "_http._tcp.gateway.docker.internal") || strings.HasPrefix(host, "_") && strings.HasSuffix(host, ".docker.internal")
}

// ParseApprovals reads `sbx policy approval ls --json`: a list, or an object holding one.
func ParseApprovals(out string) ([]Approval, error) {
	out = strings.TrimSpace(out)
	if out == "" || out == "null" {
		return nil, nil
	}
	var list []Approval
	if err := json.Unmarshal([]byte(out), &list); err == nil {
		return list, nil
	}
	var wrapped map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &wrapped); err != nil {
		return nil, fmt.Errorf("sbx policy approval ls --json printed something that is not JSON: %w", err)
	}
	for _, key := range []string{"approvals", "items", "data"} {
		if raw, ok := wrapped[key]; ok {
			if err := json.Unmarshal(raw, &list); err != nil {
				return nil, fmt.Errorf("sbx policy approval ls --json: %q is not a list: %w", key, err)
			}
			return list, nil
		}
	}
	return nil, fmt.Errorf("sbx policy approval ls --json printed a shape crowsnest does not understand")
}

func firstLine(text string, limit int) string {
	text, _, _ = strings.Cut(strings.TrimSpace(text), "\n")
	if len(text) > limit {
		text = text[:limit] + "…"
	}
	return text
}
