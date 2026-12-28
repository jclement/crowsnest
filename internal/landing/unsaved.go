// What a repository's checkouts hold that exists nowhere else: uncommitted files and commits no
// remote has. Close project (DESIGN.md 21.1.1) shows it before anything stops. It only reads.

package landing

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// checkoutReads bounds how many checkouts git reads at once.
const checkoutReads = 6

// Checkout is one checkout of a repository and what only it holds.
type Checkout struct {
	Path      string `json:"path"`
	Branch    string `json:"branch"` // "" when detached
	Main      bool   `json:"main"`   // the repository's own checkout, not an added worktree
	Changed   int    `json:"changed"`
	Untracked int    `json:"untracked"`
	// Unpushed counts HEAD's commits that no remote-tracking branch has; 0 with NoRemote.
	Unpushed int  `json:"unpushed"`
	NoRemote bool `json:"no_remote"` // the repository has no remote, so nothing in it is pushed
	// Unreadable: git could not read the checkout, so what it holds is unknown.
	Unreadable bool `json:"unreadable"`
}

// Any reports whether the checkout holds anything that exists nowhere else, or could not be read.
func (c Checkout) Any() bool {
	return c.Changed+c.Untracked+c.Unpushed > 0 || c.Unreadable
}

// Words says what the checkout holds: "2 changed files, 3 commits not pushed".
func (c Checkout) Words() string {
	if c.Unreadable {
		return "git could not read it"
	}
	var parts []string
	add := func(n int, one, many string) {
		if n == 1 {
			parts = append(parts, "1 "+one)
		} else if n > 1 {
			parts = append(parts, strconv.Itoa(n)+" "+many)
		}
	}
	add(c.Changed, "changed file", "changed files")
	add(c.Untracked, "untracked file", "untracked files")
	add(c.Unpushed, "commit not pushed", "commits not pushed")
	return strings.Join(parts, ", ")
}

// Checkouts reads the checkouts of the repository dir is in, its own first, at most limit; more is
// how many were left out. A directory in no repository has none.
func Checkouts(ctx context.Context, dir string, limit int) (list []Checkout, more int, err error) {
	if !inRepository(dir) {
		return []Checkout{}, 0, nil
	}
	out, err := git(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, 0, err
	}
	list = parseWorktrees(out)
	if len(list) > limit {
		list, more = list[:limit], len(list)-limit
	}
	var wait sync.WaitGroup
	slots := make(chan struct{}, checkoutReads)
	for i := range list {
		wait.Add(1)
		go func(checkout *Checkout) {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			checkout.read(ctx)
		}(&list[i])
	}
	wait.Wait()
	return list, more, nil
}

// ReadCheckout reads the one checkout at path; ok is false when there is none.
func ReadCheckout(ctx context.Context, path string) (checkout Checkout, ok bool) {
	if !inRepository(path) {
		return Checkout{}, false
	}
	checkout.Path = path
	checkout.Branch, _ = CurrentBranch(ctx, path)
	checkout.read(ctx)
	return checkout, true
}

// inRepository looks for .git in dir and above it, without git: git failing to answer must read as
// "could not be read", never as "nothing here".
func inRepository(dir string) bool {
	if _, err := os.Stat(dir); err != nil {
		return false
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// parseWorktrees reads `git worktree list --porcelain`: the main checkout comes first. A bare
// repository and a worktree whose folder is gone hold no files.
func parseWorktrees(out string) []Checkout {
	list := []Checkout{}
	for i, block := range strings.Split(strings.TrimSpace(out), "\n\n") {
		checkout, skip := Checkout{Main: i == 0}, false
		for _, line := range strings.Split(block, "\n") {
			key, value, _ := strings.Cut(line, " ")
			switch key {
			case "worktree":
				checkout.Path = value
			case "branch":
				checkout.Branch = strings.TrimPrefix(value, "refs/heads/")
			case "bare", "prunable":
				skip = true
			}
		}
		if checkout.Path != "" && !skip {
			list = append(list, checkout)
		}
	}
	return list
}

func (c *Checkout) read(ctx context.Context) {
	// Every untracked file, whatever the repository's own status settings say.
	status, err := git(ctx, c.Path, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		c.Unreadable = true
		return
	}
	for _, line := range strings.Split(status, "\n") {
		switch {
		case line == "":
		case strings.HasPrefix(line, "??"):
			c.Untracked++
		default:
			c.Changed++
		}
	}
	remotes, err := git(ctx, c.Path, "remote")
	if err != nil {
		c.Unreadable = true
		return
	}
	if strings.TrimSpace(remotes) == "" {
		c.NoRemote = true
		return
	}
	count, err := git(ctx, c.Path, "rev-list", "--count", "HEAD", "--not", "--remotes")
	if err != nil {
		if _, unborn := git(ctx, c.Path, "symbolic-ref", "-q", "HEAD"); unborn == nil {
			if _, head := git(ctx, c.Path, "rev-parse", "-q", "--verify", "HEAD"); head != nil && ctx.Err() == nil {
				return // no commit yet
			}
		}
		c.Unreadable = true
		return
	}
	c.Unpushed, _ = strconv.Atoi(strings.TrimSpace(count))
}
