// Package landing is the last mile of a job that ran in a git worktree (DESIGN.md 6.11): what it
// produced (commits ahead of its base, files changed, whether the tree is clean and the branch
// pushed), the diff a reviewer reads, in the order the change is best understood, and the three
// ways it can land: merged into the base branch locally, pushed with a pull request, or
// discarded. It only runs git and gh; it never forces anything. A dirty main checkout, a
// conflict, a branch that is not a fast-forward under --merge ff, a protected base branch or a
// failing push is a refusal with a sentence that says what to do, and leaves every tree as it
// was.
//
// internal/jobs decides when to call it and records the outcome on the job; this package knows
// nothing of jobs.
package landing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	// gitTimeout bounds one git command; a merge or a status on a large repository is seconds.
	gitTimeout = 60 * time.Second
	// pushTimeout bounds a push or a pull request, which go over the network.
	pushTimeout = 3 * time.Minute
	// maxFileDiffBytes caps one file's diff as served; past it the diff is cut and says so.
	maxFileDiffBytes = 512 << 10
	// maxCommits and maxFiles bound what Inspect lists.
	maxCommits = 200
	maxFiles   = 2000
)

// Refusal is a land action crowsnest would not take, worded for the human: nothing was changed.
type Refusal struct {
	Message string
	Code    string // "", CodeHeadMoved or CodeConflict
}

func (r *Refusal) Error() string { return r.Message }

// CodeHeadMoved marks a refusal because the branch moved past the reviewed commit (R5-S4).
const CodeHeadMoved = "head_moved"

// CodeConflict marks a merge that was aborted because files conflict (UpdateFromBase).
const CodeConflict = "conflict"

// IsRefusal reports whether err is a Refusal.
func IsRefusal(err error) bool {
	var refusal *Refusal
	return errors.As(err, &refusal)
}

func refuse(format string, args ...any) error { return &Refusal{Message: fmt.Sprintf(format, args...)} }

// git runs git in dir with a quiet, non-interactive environment and returns its stdout.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	return gitTimed(ctx, gitTimeout, dir, args...)
}

func gitTimed(ctx context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", protectedArgs(dir, args)...) //nolint:gosec // fixed git subcommands; paths and refs are arguments
	cmd.Env = gitEnv()
	stdout, stderr := newCapped(maxGitOutput, cancel), newCapped(maxGitStderr, nil)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil || stdout.over {
		if stdout.over {
			return "", fmt.Errorf("git %s: %w", args[0], ErrOutputCut)
		}
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = strings.TrimSpace(stdout.String())
		}
		return stdout.String(), &gitError{err: fmt.Errorf("git %s: %w: %s", args[0], err, firstLine(message)), output: message}
	}
	return stdout.String(), nil
}

// gitError is a failed git command: its message is git's first line, and output is all it said
// (capped), for telling one failure from another.
type gitError struct {
	err    error
	output string
}

func (e *gitError) Error() string { return e.err.Error() }
func (e *gitError) Unwrap() error { return e.err }

// signingRefused reports whether git failed because it could not sign a commit. git names the
// signature for gpg, but for an SSH key sometimes only says that the commit was not written; that
// counts when the repository signs its commits (the same words also mean a full disk).
func signingRefused(ctx context.Context, dir string, err error) bool {
	var failed *gitError
	if !errors.As(err, &failed) {
		return false
	}
	if strings.Contains(failed.output, "failed to sign") {
		return true
	}
	if !strings.Contains(failed.output, "failed to write commit object") {
		return false
	}
	signs, configErr := git(ctx, dir, "config", "--type=bool", "--get", "commit.gpgsign")
	return configErr == nil && strings.TrimSpace(signs) == "true"
}

// protectiveConfig keeps the repository from choosing commands that crowsnest's own git calls run
// (R5-S5). A job's agent can write its repository's configuration and hooks, and these calls run
// when the human opens Review or clicks Land, as the user and outside any approval:
//
//   - core.hooksPath=/dev/null: no hook runs (post-merge, pre-merge-commit, commit-msg,
//     reference-transaction, pre-push, post-checkout, …). A project that relies on hooks gets
//     none on a crowsnest Land; DESIGN.md 6.11 says so.
//   - core.fsmonitor=false: no fsmonitor command on status or diff.
//   - diff.external= and --no-ext-diff --no-textconv (on diff, log and show): no external diff
//     or textconv program from the configuration or a committed .gitattributes.
//   - protocol.ext.allow=never: no ext:: remote, which is a command line.
//   - core.pager=cat: no pager (GIT_PAGER as well).
//   - core.alternateRefsCommand=: no command to list an alternate's refs on push.
//
// What still runs, because git has no switch to turn it off without breaking the operation:
// a merge driver or clean/smudge filter the repository configures and its .gitattributes names,
// core.sshCommand and credential helpers on push, and gpg.program when commits are signed.
var protectiveConfig = []string{
	"core.hooksPath=/dev/null", "core.fsmonitor=false", "diff.external=", "protocol.ext.allow=never",
	"core.pager=cat", "core.alternateRefsCommand=",
}

// diffish are the subcommands that can run an external diff or a textconv filter.
var diffish = map[string]bool{"diff": true, "log": true, "show": true}

// protectedArgs is git's command line for args in dir: the protective configuration, -C dir, the
// subcommand, and for a diff-like one --no-ext-diff --no-textconv before its own arguments.
func protectedArgs(dir string, args []string) []string {
	out := make([]string, 0, len(args)+2*len(protectiveConfig)+4)
	for _, config := range protectiveConfig {
		out = append(out, "-c", config)
	}
	out = append(out, "-C", dir)
	if len(args) > 0 && diffish[args[0]] {
		out = append(out, args[0], "--no-ext-diff", "--no-textconv")
		return append(out, args[1:]...)
	}
	return append(out, args...)
}

// ---- Bounded output (R7-C09, R7-S7) -----------------------------------------------------------

const (
	// maxGitOutput bounds what any one git command may print before it is stopped: the agent
	// controls the repository, so a multi-gigabyte file must not become gigabytes in memory.
	maxGitOutput = 64 << 20
	// maxGitStderr bounds a git command's error output (only its first line is ever shown).
	maxGitStderr = 64 << 10
)

// ErrOutputCut means a git command printed more than its limit and was stopped there.
var ErrOutputCut = errors.New("its output was larger than crowsnest reads, so it was stopped")

// capped is an output buffer that keeps at most limit bytes. Past the limit it stops keeping,
// marks itself over and calls stop (which kills the command), so the bound is on the reading,
// not a cut made after everything was buffered.
type capped struct {
	buf   bytes.Buffer
	limit int
	over  bool
	stop  func()
}

func newCapped(limit int, stop func()) *capped { return &capped{limit: limit, stop: stop} }

func (c *capped) Write(p []byte) (int, error) {
	room := c.limit - c.buf.Len()
	if len(p) > room {
		if room > 0 {
			c.buf.Write(p[:room])
		}
		if !c.over && c.stop != nil {
			c.stop()
		}
		c.over = true
		return len(p), nil // swallowed: the command is being stopped
	}
	return c.buf.Write(p)
}

func (c *capped) String() string { return c.buf.String() }

// gitEnv is the environment git runs with: never a prompt, never a pager, plain English output,
// and pathspecs read literally (R7-S7): a file named `*.go` or `:(glob)**` names only itself.
func gitEnv() []string {
	env := []string{}
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GIT_DIR=") || strings.HasPrefix(entry, "GIT_WORK_TREE=") || strings.HasPrefix(entry, "GIT_INDEX_FILE=") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat", "LC_ALL=C", "GIT_EDITOR=true", "GIT_MERGE_AUTOEDIT=no", "GIT_LITERAL_PATHSPECS=1")
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(line)
}

// CurrentBranch is the branch checked out in dir ("" on a detached HEAD).
func CurrentBranch(ctx context.Context, dir string) (string, error) {
	out, err := git(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		if _, headErr := git(ctx, dir, "rev-parse", "--verify", "HEAD"); headErr == nil {
			return "", nil // detached
		}
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// CommonDir is the repository's common git directory for dir, absolute: the same for the main
// checkout and every linked worktree of one repository (herdr's repo_key).
func CommonDir(ctx context.Context, dir string) (string, error) {
	out, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return strings.TrimSpace(out), err
}

// Head is dir's HEAD commit.
func Head(ctx context.Context, dir string) (string, error) {
	out, err := git(ctx, dir, "rev-parse", "HEAD")
	return strings.TrimSpace(out), err
}

// IsRepo reports whether dir is inside a git work tree.
func IsRepo(ctx context.Context, dir string) bool {
	out, err := git(ctx, dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

// ---- What a job produced -------------------------------------------------------------------

// Commit is one commit on the job's branch.
type Commit struct {
	Hash    string    `json:"hash"`
	Subject string    `json:"subject"`
	Author  string    `json:"author"`
	At      time.Time `json:"at"`
}

// FileChange is one file the branch changed.
type FileChange struct {
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"` // a rename's or copy's source
	Status  string `json:"status"`             // added | modified | deleted | renamed | copied | type
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Binary  bool   `json:"binary"`
	// Group is where the file falls in the reading order (schema, server, api, client, ui,
	// tests, docs, config, churn), and Churn marks a file best shown as one collapsed row
	// (lockfiles, generated code, snapshots).
	Group string `json:"group"`
	Churn bool   `json:"churn"`
}

// Produced is what a job's branch holds against its base.
type Produced struct {
	Branch      string       `json:"branch"`
	Base        string       `json:"base"`      // the base branch ("" when unknown)
	DiffBase    string       `json:"diff_base"` // the commit the diff is taken from (the merge base)
	Head        string       `json:"head"`      // the branch's commit
	Ahead       int          `json:"ahead"`     // commits on the branch that the base lacks
	Behind      int          `json:"behind"`    // commits on the base the branch lacks
	Commits     []Commit     `json:"commits"`
	Files       []FileChange `json:"files"`
	Added       int          `json:"added"`
	Deleted     int          `json:"deleted"`
	Clean       bool         `json:"clean"`
	Dirty       []string     `json:"dirty"` // `git status --porcelain` lines, capped
	Upstream    string       `json:"upstream,omitempty"`
	Pushed      bool         `json:"pushed"` // the upstream holds this exact commit
	InspectedAt time.Time    `json:"inspected_at"`
}

// Inspect reads what the branch checked out in workDir holds against base (a branch name; when
// it does not resolve, baseCommit, the commit the worktree started from).
func Inspect(ctx context.Context, workDir, base, baseCommit string) (Produced, error) {
	produced := Produced{Base: base, Commits: []Commit{}, Files: []FileChange{}, Dirty: []string{}, InspectedAt: time.Now().UTC()}
	branch, err := CurrentBranch(ctx, workDir)
	if err != nil {
		return produced, fmt.Errorf("reading the worktree's branch: %w", err)
	}
	produced.Branch = branch
	if produced.Head, err = Head(ctx, workDir); err != nil {
		return produced, fmt.Errorf("reading the worktree's commit: %w", err)
	}
	produced.DiffBase = diffBase(ctx, workDir, base, baseCommit)
	if produced.DiffBase == "" {
		return produced, fmt.Errorf("neither the base branch %q nor the starting commit can be found in the worktree", base)
	}
	if err := readCounts(ctx, workDir, base, &produced); err != nil {
		return produced, err
	}
	if produced.Commits, err = commits(ctx, workDir, produced.DiffBase); err != nil {
		return produced, err
	}
	if produced.Files, err = changedFiles(ctx, workDir, produced.DiffBase); err != nil {
		return produced, err
	}
	for _, file := range produced.Files {
		produced.Added += file.Added
		produced.Deleted += file.Deleted
	}
	if err := readStatus(ctx, workDir, &produced); err != nil {
		return produced, err
	}
	readUpstream(ctx, workDir, &produced)
	return produced, nil
}

// diffBase is the merge base of HEAD and base, else baseCommit when it exists.
func diffBase(ctx context.Context, dir, base, baseCommit string) string {
	if base != "" {
		if out, err := git(ctx, dir, "merge-base", "HEAD", "refs/heads/"+base); err == nil {
			return strings.TrimSpace(out)
		}
	}
	if baseCommit != "" {
		if _, err := git(ctx, dir, "cat-file", "-e", baseCommit+"^{commit}"); err == nil {
			return baseCommit
		}
	}
	return ""
}

func readCounts(ctx context.Context, dir, base string, produced *Produced) error {
	against := produced.DiffBase
	if base != "" {
		if _, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+base); err == nil {
			against = "refs/heads/" + base
		}
	}
	out, err := git(ctx, dir, "rev-list", "--left-right", "--count", against+"...HEAD")
	if err != nil {
		return fmt.Errorf("counting commits ahead of %s: %w", base, err)
	}
	fields := strings.Fields(out)
	if len(fields) == 2 {
		produced.Behind, _ = strconv.Atoi(fields[0])
		produced.Ahead, _ = strconv.Atoi(fields[1])
	}
	return nil
}

func commits(ctx context.Context, dir, from string) ([]Commit, error) {
	out, err := git(ctx, dir, "log", "--no-color", "--max-count="+strconv.Itoa(maxCommits), "--format=%H%x1f%s%x1f%an%x1f%ct", from+"..HEAD")
	if err != nil {
		return nil, fmt.Errorf("listing the branch's commits: %w", err)
	}
	list := []Commit{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		parts := strings.Split(line, "\x1f")
		if len(parts) != 4 {
			continue
		}
		seconds, _ := strconv.ParseInt(parts[3], 10, 64)
		list = append(list, Commit{Hash: parts[0], Subject: parts[1], Author: parts[2], At: time.Unix(seconds, 0).UTC()})
	}
	return list, nil
}

// changedFiles reads the name-status and numstat of from..HEAD (committed work only: the
// uncommitted part is reported as the dirty list, not as the change).
func changedFiles(ctx context.Context, dir, from string) ([]FileChange, error) {
	statusOut, err := git(ctx, dir, "diff", "--no-color", "--name-status", "-M", "-z", from, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("listing changed files: %w", err)
	}
	numOut, err := git(ctx, dir, "diff", "--no-color", "--numstat", "-M", "-z", from, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("counting changed lines: %w", err)
	}
	files := parseNameStatus(statusOut)
	counts := parseNumstat(numOut)
	for i := range files {
		if count, ok := counts[files[i].Path]; ok {
			files[i].Added, files[i].Deleted, files[i].Binary = count.added, count.deleted, count.binary
		}
		files[i].Group, files[i].Churn = Classify(files[i].Path)
	}
	if len(files) > maxFiles {
		files = files[:maxFiles]
	}
	return files, nil
}

// parseNameStatus reads `git diff --name-status -z`: a status field then one path (two for a
// rename or copy), each NUL-terminated.
func parseNameStatus(out string) []FileChange {
	fields := strings.Split(strings.TrimRight(out, "\x00"), "\x00")
	files := []FileChange{}
	for i := 0; i < len(fields); i++ {
		code := fields[i]
		if code == "" {
			continue
		}
		file := FileChange{Status: statusWord(code[0])}
		if code[0] == 'R' || code[0] == 'C' {
			if i+2 >= len(fields) {
				break
			}
			file.OldPath, file.Path = fields[i+1], fields[i+2]
			i += 2
		} else {
			if i+1 >= len(fields) {
				break
			}
			file.Path = fields[i+1]
			i++
		}
		files = append(files, file)
	}
	return files
}

func statusWord(code byte) string {
	switch code {
	case 'A':
		return "added"
	case 'D':
		return "deleted"
	case 'R':
		return "renamed"
	case 'C':
		return "copied"
	case 'T':
		return "type"
	default:
		return "modified"
	}
}

type lineCount struct {
	added, deleted int
	binary         bool
}

// parseNumstat reads `git diff --numstat -z`: "added\tdeleted\tpath\0", or for a rename
// "added\tdeleted\t\0old\0new\0". Binary files count "-\t-".
func parseNumstat(out string) map[string]lineCount {
	counts := map[string]lineCount{}
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		parts := strings.SplitN(fields[i], "\t", 3)
		if len(parts) != 3 {
			continue
		}
		count := lineCount{binary: parts[0] == "-" && parts[1] == "-"}
		count.added, _ = strconv.Atoi(parts[0])
		count.deleted, _ = strconv.Atoi(parts[1])
		path := parts[2]
		if path == "" && i+2 < len(fields) { // a rename: the new path is the second name
			path = fields[i+2]
			i += 2
		}
		counts[path] = count
	}
	return counts
}

func readStatus(ctx context.Context, dir string, produced *Produced) error {
	out, err := git(ctx, dir, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return fmt.Errorf("reading the worktree's status: %w", err)
	}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(produced.Dirty) < 50 {
			produced.Dirty = append(produced.Dirty, line)
		}
	}
	produced.Clean = len(produced.Dirty) == 0
	return nil
}

func readUpstream(ctx context.Context, dir string, produced *Produced) {
	out, err := git(ctx, dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if err != nil {
		return
	}
	produced.Upstream = strings.TrimSpace(out)
	remoteHead, err := git(ctx, dir, "rev-parse", "@{upstream}")
	produced.Pushed = err == nil && strings.TrimSpace(remoteHead) == produced.Head
}

// PushedTo reports the upstream the checked-out branch tracks and whether it holds exactly the
// branch's commit ("" and false when it has no upstream or the commit is not there).
func PushedTo(ctx context.Context, dir string) (string, bool) {
	var produced Produced
	head, err := Head(ctx, dir)
	if err != nil {
		return "", false
	}
	produced.Head = head
	readUpstream(ctx, dir, &produced)
	return produced.Upstream, produced.Pushed
}

// FileDiff is one file's diff from..HEAD as unified text, cut at maxFileDiffBytes (cut says so).
// A binary file returns "" with binary true. oldPath is a rename's source, so the diff shows the
// rename rather than an added file.
func FileDiff(ctx context.Context, workDir, from, path, oldPath string) (diff string, binary, cut bool, err error) {
	args := []string{"diff", "--no-color", "--no-ext-diff", "-M", from, "HEAD", "--", path}
	if oldPath != "" && oldPath != path {
		args = append(args, oldPath)
	}
	out, err := git(ctx, workDir, args...)
	if err != nil {
		return "", false, false, fmt.Errorf("reading the diff of %s: %w", path, err)
	}
	if strings.Contains(out, "\nBinary files ") || strings.HasPrefix(out, "Binary files ") || strings.Contains(out, "GIT binary patch") {
		return "", true, false, nil
	}
	if len(out) > maxFileDiffBytes {
		return out[:maxFileDiffBytes], false, true, nil
	}
	return out, false, false, nil
}

// ---- What acceptance reads (DESIGN.md 6.15) ------------------------------------------------

// Snapshot is the part of a worktree acceptance needs: its commit, whether the tree is clean,
// and how far it is ahead of and behind its base.
type Snapshot struct {
	Head   string
	Clean  bool
	Dirty  []string // `git status --porcelain` lines, capped
	Ahead  int
	Behind int
	// Based says whether the base could be found (Ahead and Behind mean nothing otherwise).
	Based bool
	// Unchanged says, when Based, that the branch's committed tree is its base's: no commits
	// ahead, or commits that add up to nothing. There is nothing to check, review or land.
	Unchanged bool
}

// Snap reads a Snapshot of workDir. base and baseCommit are as for Inspect; both empty skips
// the counts (a job that did not run in a worktree of its own).
func Snap(ctx context.Context, workDir, base, baseCommit string) (Snapshot, error) {
	snapshot := Snapshot{Dirty: []string{}}
	var err error
	if snapshot.Head, err = Head(ctx, workDir); err != nil {
		return snapshot, fmt.Errorf("reading the worktree's commit: %w", err)
	}
	produced := Produced{Dirty: []string{}}
	if err := readStatus(ctx, workDir, &produced); err != nil {
		return snapshot, err
	}
	snapshot.Clean, snapshot.Dirty = produced.Clean, produced.Dirty
	if base == "" && baseCommit == "" {
		return snapshot, nil
	}
	produced.DiffBase = diffBase(ctx, workDir, base, baseCommit)
	if produced.DiffBase == "" {
		return snapshot, nil
	}
	if err := readCounts(ctx, workDir, base, &produced); err != nil {
		return snapshot, err
	}
	snapshot.Ahead, snapshot.Behind, snapshot.Based = produced.Ahead, produced.Behind, true
	snapshot.Unchanged = snapshot.Ahead == 0 || sameTree(ctx, workDir, produced.DiffBase, "HEAD")
	return snapshot, nil
}

// sameTree reports whether two commits hold the same tree (false when either cannot be read).
func sameTree(ctx context.Context, dir, a, b string) bool {
	left, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", a+"^{tree}")
	if err != nil {
		return false
	}
	right, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", b+"^{tree}")
	return err == nil && strings.TrimSpace(left) != "" && strings.TrimSpace(left) == strings.TrimSpace(right)
}

// checkDefinitionFiles are paths (exact, or a directory prefix ending in /) that define a
// project's check: what `mise run check`, make or npm run, and CI read (R6-S4).
var checkDefinitionFiles = []string{
	"mise.toml", ".mise.toml", "mise.local.toml", ".mise.local.toml", "mise/", ".mise/", "mise-tasks/", ".mise-tasks/",
	".config/mise.toml", ".config/mise/", ".tool-versions", "Makefile", "makefile", "GNUmakefile", "justfile", "Justfile",
	"package.json", "Taskfile.yml", "Taskfile.yaml", ".github/workflows/", ".gitlab-ci.yml", ".circleci/", "Jenkinsfile",
	"azure-pipelines.yml", ".buildkite/",
}

// CheckDefinitionChanges lists the files the branch's committed diff (its base to HEAD) changed
// that define its check, plus any of extra (paths the check command names, relative to the
// checkout). Empty when nothing did or the base is unknown.
func CheckDefinitionChanges(ctx context.Context, workDir, base, baseCommit string, extra []string) []string {
	from := diffBase(ctx, workDir, base, baseCommit)
	if from == "" {
		return nil
	}
	out, err := git(ctx, workDir, "diff", "--no-color", "--name-only", "-z", from, "HEAD")
	if err != nil {
		return nil
	}
	var changed []string
	for _, path := range strings.Split(strings.TrimRight(out, "\x00"), "\x00") {
		if path == "" {
			continue
		}
		for _, def := range append(append([]string{}, checkDefinitionFiles...), extra...) {
			if path == def || (strings.HasSuffix(def, "/") && strings.HasPrefix(path, def)) {
				changed = append(changed, path)
				break
			}
		}
	}
	return changed
}

// ContainsCommit reports whether branch (a local branch of the checkout at dir) already contains
// commit: how crowsnest verifies, after a restart, that an approved merge happened (R6-C10).
func ContainsCommit(ctx context.Context, dir, branch, commit string) bool {
	if branch == "" || commit == "" {
		return false
	}
	_, err := git(ctx, dir, "merge-base", "--is-ancestor", commit, "refs/heads/"+branch)
	return err == nil
}

// MergedByHand reports whether the branch checked out in workDir has already reached base by
// some other way than Land (a merge or fast-forward done by hand, j_66 item 2): its tip is an
// ancestor of refs/heads/<base>, and the tip is new work, not baseCommit (where the job started)
// or older. It returns the tip it judged. Without a base or a recorded start it answers false:
// a branch with no commits of its own is also "an ancestor of base", and must not read as merged.
// A squash or rebase merge rewrites the commits and is not recognised.
func MergedByHand(ctx context.Context, workDir, base, baseCommit string) (bool, string) {
	if base == "" || baseCommit == "" {
		return false, ""
	}
	head, err := Head(ctx, workDir)
	if err != nil || head == "" {
		return false, ""
	}
	if _, err := git(ctx, workDir, "merge-base", "--is-ancestor", head, baseCommit); err == nil {
		return false, head // nothing of its own: "nothing to merge", not "merged"
	}
	return ContainsCommit(ctx, workDir, base, head), head
}
