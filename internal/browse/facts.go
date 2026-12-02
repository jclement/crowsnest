// The facts about one chosen folder, in one call, so the picker can say "git repo on GitHub,
// branch main, has a check task, AGENTS.md present" before the choice is made. Git's state is
// read from its metadata files (HEAD, config, the origin's HEAD), not by running git: it is
// cheaper, cannot be steered by a repository's own config (no hooks, no fsmonitor, no aliases
// run), and stays inside the deadline like every other read.

package browse

import (
	"bufio"
	"bytes"
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/agenttrust"
)

// Remote hosts a repository's origin can be on.
const (
	HostGitHub    = "github"
	HostAzure     = "azure"
	HostGitLab    = "gitlab"
	HostBitbucket = "bitbucket"
	HostOther     = "other"
)

// metadataLimit caps a git metadata file read for facts. HEAD is one line and a config a few
// hundred bytes; anything bigger is not worth parsing.
const metadataLimit = 64 << 10

// Facts describe a folder for the picker.
type Facts struct {
	Path     string `json:"path"`
	Resolved string `json:"resolved"`
	Label    string `json:"label"`
	// Name is the folder's base name: the picker's project name suggestion starts from it.
	Name string `json:"name"`
	// Git is set when the folder holds a .git; Worktree when that .git is a linked worktree's
	// file. GitTop is the nearest enclosing repository when the folder is inside one but not its
	// top ("" otherwise).
	Git      bool   `json:"git"`
	Worktree bool   `json:"worktree"`
	GitTop   string `json:"git_top,omitempty"`
	// Branch is the checked-out branch ("" when detached); DefaultBranch the base branch guess
	// (the origin's HEAD, else main or master when it exists).
	Branch        string `json:"branch,omitempty"`
	Detached      bool   `json:"detached,omitempty"`
	DefaultBranch string `json:"default_branch,omitempty"`
	// Remote is the origin's URL with any credentials removed; Host classifies it.
	Remote string `json:"remote,omitempty"`
	Host   string `json:"host,omitempty"`
	// CheckCommand is what crowsnest would run to check work here ("" for none).
	CheckCommand string `json:"check_command,omitempty"`
	AgentsMD     bool   `json:"agents_md"`
	ClaudeMD     bool   `json:"claude_md"`
	// AgentStart lists what the folder carries that an agent runs or reads the moment it starts
	// there (R9-S4). The project form leaves its trust box unticked when any of it runs.
	AgentStart []agenttrust.Finding `json:"agent_start"`
	// CodexFingerprint is the folder's .codex/ as listed in AgentStart ("" for none): New project
	// sends it back with the trust box, so a change in between is caught (R10 S5a).
	CodexFingerprint string `json:"codex_fingerprint,omitempty"`
	// AgyFingerprint is the same for the agy configuration (.agents/) a session there loads.
	AgyFingerprint string `json:"agy_fingerprint,omitempty"`
	// ClaudeTrusted is nil when it could not be told.
	ClaudeTrusted *bool `json:"claude_trusted,omitempty"`
	// IsHome is set for the home directory, IsFilesystemRoot for /: both refused as projects.
	IsHome           bool `json:"is_home"`
	IsFilesystemRoot bool `json:"is_filesystem_root"`
}

// Facts describes the folder at path, which must be a browsable directory.
func (s *Service) Facts(ctx context.Context, path string) (Facts, error) {
	return bounded(ctx, s, func(time.Time) (Facts, error) {
		cleaned, resolved, holder, err := s.admit(ctx, path)
		if err != nil {
			return Facts{}, err
		}
		info, err := s.opts.FS.Stat(resolved)
		if err != nil {
			return Facts{}, classify(err)
		}
		if !info.IsDir() {
			return Facts{}, ErrNotDir
		}
		facts := Facts{Path: cleaned, Resolved: resolved, Label: s.label(cleaned), Name: filepath.Base(cleaned)}
		facts.IsFilesystemRoot = resolved == "/"
		if s.opts.Home != "" {
			homeResolved, homeErr := s.opts.FS.EvalSymlinks(s.opts.Home)
			facts.IsHome = cleaned == s.opts.Home || (homeErr == nil && resolved == homeResolved)
		}
		roots := s.roots(ctx)
		inRoots := func(path string) bool {
			resolved, err := s.opts.FS.EvalSymlinks(path)
			if err != nil {
				return false
			}
			_, ok := rootOf(roots, resolved)
			return ok
		}
		s.gitFacts(resolved, holder.resolved, inRoots, &facts)
		facts.AgentsMD = s.isFile(filepath.Join(resolved, "AGENTS.md"))
		facts.ClaudeMD = s.isFile(filepath.Join(resolved, "CLAUDE.md")) || s.isFile(filepath.Join(resolved, ".claude", "CLAUDE.md"))
		facts.AgentStart = s.agentStart(resolved)
		facts.CodexFingerprint = s.codexFingerprint(resolved)
		facts.AgyFingerprint = s.agyFingerprint(resolved)
		if s.opts.CheckCommand != nil {
			facts.CheckCommand = s.opts.CheckCommand(resolved)
		}
		if s.opts.Trusted != nil {
			if trusted, ok := s.opts.Trusted(resolved); ok {
				facts.ClaudeTrusted = &trusted
			}
		}
		return facts, nil
	})
}

// agentStart is agenttrust.Inspect on the real disk; a test's fake filesystem has nothing there.
func (s *Service) agentStart(dir string) []agenttrust.Finding {
	if _, real := s.opts.FS.(OS); !real {
		return []agenttrust.Finding{}
	}
	found := agenttrust.Inspect(dir)
	if found == nil {
		found = []agenttrust.Finding{}
	}
	return found
}

// codexFingerprint is dir's .codex/ fingerprint ("" for none, or none readable): a real disk only,
// as agentStart.
func (s *Service) codexFingerprint(dir string) string {
	if _, real := s.opts.FS.(OS); !real {
		return ""
	}
	config, _ := agenttrust.CodexConfigOf(dir)
	return config.Fingerprint
}

// agyFingerprint is dir's agy configuration fingerprint, as codexFingerprint.
func (s *Service) agyFingerprint(dir string) string {
	if _, real := s.opts.FS.(OS); !real {
		return ""
	}
	config, _ := agenttrust.AgyConfigOf(dir)
	return config.Fingerprint
}

func (s *Service) isFile(path string) bool {
	info, err := s.opts.FS.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// gitFacts fills the repository facts of dir, or GitTop when dir is inside a repository below
// its root (nothing above the root is looked at). A worktree's .git file may name a git directory
// anywhere; one outside the roots is not read (the folder is still a repository, of unknown
// branch and remote), so a planted .git file cannot make the picker read outside them.
func (s *Service) gitFacts(dir, rootDir string, inRoots func(string) bool, facts *Facts) {
	gitDir, worktree, ok := s.gitDir(dir)
	if !ok {
		for current := dir; current != rootDir && within(current, rootDir); {
			current = filepath.Dir(current)
			if s.isGit(current) {
				facts.GitTop = current
				return
			}
		}
		return
	}
	facts.Git, facts.Worktree = true, worktree
	if !inRoots(gitDir) {
		return
	}
	commonDir := gitDir
	if body, err := s.opts.FS.ReadFile(filepath.Join(gitDir, "commondir"), metadataLimit); err == nil {
		commonDir = joinIfRelative(gitDir, strings.TrimSpace(string(body)))
	}
	if !inRoots(commonDir) {
		commonDir = gitDir
	}
	if body, err := s.opts.FS.ReadFile(filepath.Join(gitDir, "HEAD"), metadataLimit); err == nil {
		head := strings.TrimSpace(string(body))
		head, _, _ = strings.Cut(head, "\n") // one line, whatever the file holds (R7-S10)
		if ref, isRef := strings.CutPrefix(head, "ref: "); isRef {
			facts.Branch = strings.TrimSpace(strings.TrimPrefix(ref, "refs/heads/"))
		} else if head != "" {
			facts.Detached = true
		}
	}
	facts.DefaultBranch = s.defaultBranch(commonDir, facts.Branch)
	if body, err := s.opts.FS.ReadFile(filepath.Join(commonDir, "config"), metadataLimit); err == nil {
		facts.Remote = cleanRemote(originURL(body))
		facts.Host = HostOf(facts.Remote)
	}
}

// gitDir finds dir's git directory: dir/.git itself, or the directory a worktree's .git file
// names ("gitdir: …").
func (s *Service) gitDir(dir string) (gitDir string, worktree, ok bool) {
	dotGit := filepath.Join(dir, ".git")
	info, err := s.opts.FS.Stat(dotGit)
	if err != nil {
		return "", false, false
	}
	if info.IsDir() {
		return dotGit, false, true
	}
	body, err := s.opts.FS.ReadFile(dotGit, metadataLimit)
	if err != nil {
		return "", false, false
	}
	target, found := strings.CutPrefix(strings.TrimSpace(string(body)), "gitdir:")
	if !found {
		return "", false, false
	}
	return joinIfRelative(dir, strings.TrimSpace(target)), true, true
}

// defaultBranch guesses the base branch: the origin's HEAD, else main, else master, else the
// current branch.
func (s *Service) defaultBranch(commonDir, current string) string {
	if body, err := s.opts.FS.ReadFile(filepath.Join(commonDir, "refs", "remotes", "origin", "HEAD"), metadataLimit); err == nil {
		if ref, ok := strings.CutPrefix(strings.TrimSpace(string(body)), "ref: refs/remotes/origin/"); ok && ref != "" {
			return ref
		}
	}
	packed, _ := s.opts.FS.ReadFile(filepath.Join(commonDir, "packed-refs"), metadataLimit)
	for _, name := range []string{"main", "master"} {
		if _, err := s.opts.FS.Stat(filepath.Join(commonDir, "refs", "heads", name)); err == nil {
			return name
		}
		if bytes.Contains(packed, []byte(" refs/heads/"+name+"\n")) {
			return name
		}
	}
	return current
}

// originURL reads the origin's url from a git config, else the first remote's.
func originURL(config []byte) string {
	var section, first, origin string
	scanner := bufio.NewScanner(bytes.NewReader(config))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(strings.Join(strings.Fields(strings.Trim(line, "[]")), " "))
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found || !strings.HasPrefix(section, "remote ") || strings.ToLower(strings.TrimSpace(key)) != "url" {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		if first == "" {
			first = value
		}
		if section == `remote "origin"` {
			origin = value
		}
	}
	if origin != "" {
		return origin
	}
	return first
}

// cleanRemote removes credentials from a remote URL: the userinfo of https://user:token@host/…,
// a query (?token=…) and a fragment (R7-S12), and the password of an scp-like
// user:token@host:path (the user, as in git@, is kept: it is how the host is told).
func cleanRemote(remote string) string {
	if !strings.Contains(remote, "://") {
		at := strings.LastIndex(remote, "@")
		if at < 0 {
			return remote
		}
		user := remote[:at]
		if colon := strings.Index(user, ":"); colon >= 0 {
			user = user[:colon]
		}
		return user + remote[at:]
	}
	parsed, err := url.Parse(remote)
	if err != nil {
		return ""
	}
	parsed.User, parsed.RawQuery, parsed.Fragment, parsed.RawFragment = nil, "", "", ""
	parsed.ForceQuery = false
	return parsed.String()
}

// HostOf classifies a remote URL's host: github, azure (Azure DevOps), gitlab, bitbucket,
// other, or "" for none.
func HostOf(remote string) string {
	if remote == "" {
		return ""
	}
	host := remote
	if parsed, err := url.Parse(remote); err == nil && parsed.Host != "" {
		host = parsed.Hostname()
	} else if at := strings.Index(remote, "@"); at >= 0 {
		// scp-like: git@github.com:org/repo.git
		host = remote[at+1:]
		if colon := strings.Index(host, ":"); colon >= 0 {
			host = host[:colon]
		}
	}
	host = strings.ToLower(host)
	switch {
	case host == "github.com" || strings.HasSuffix(host, ".github.com"):
		return HostGitHub
	case host == "dev.azure.com" || host == "ssh.dev.azure.com" || strings.HasSuffix(host, ".visualstudio.com"):
		return HostAzure
	case host == "gitlab.com":
		return HostGitLab
	case host == "bitbucket.org":
		return HostBitbucket
	}
	return HostOther
}

func joinIfRelative(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
}
