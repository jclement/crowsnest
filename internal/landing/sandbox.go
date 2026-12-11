// A sandboxed job's git (DESIGN.md 25.4): its own clone, and the bundle that brings its commits
// back.
//
// A sandboxed worker never shares a .git with the host. crowsnest makes it a `--shared` clone of
// the main repository (the clone reads the main objects through alternates; the sandbox mounts
// those read-only), and the worker owns the whole clone, its .git included. Its commits come back
// as a bundle file it writes inside the VM; on the host crowsnest reads that file only:
//
//  1. `git bundle list-heads`: anything but the job's own branch is refused before a byte is
//     fetched (a refspec alone keeps other refs safe, but still imports their objects, spike S2).
//  2. `git bundle verify`, then a fetch of exactly that ref into a staging ref.
//  3. The job's host worktree (herdr's, on the job branch, which the worker never sees) is moved
//     to the fetched commit. A history the worker rewrote (amend, rebase) is taken, since the
//     branch is the worker's own, and reported as forced so the card can say so.
//
// Every host git call here goes through the protective configuration of git.go, and none runs in
// the worker's clone after the worker has had it.

package landing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// cloneTimeout bounds making a job's clone (it copies no objects: --shared).
const cloneTimeout = 2 * time.Minute

// MakeClone makes clone, a new `--shared` clone of the repository repoDir is in, checked out on
// branch at commit, with an identity copied from the host (commits stay unsigned: land signs its
// merge, DESIGN.md 25.6) and an origin nothing can be pushed to. clone must not exist yet. It
// returns the main repository's objects directory, which the sandbox mounts read-only.
func MakeClone(ctx context.Context, repoDir, clone, branch, commit string) (string, error) {
	if !isObjectID(commit) {
		return "", fmt.Errorf("not a commit id: %q", commit)
	}
	if !ValidRef(branch) {
		return "", fmt.Errorf("not a branch name crowsnest uses: %q", branch)
	}
	repo, err := Root(ctx, repoDir)
	if err != nil {
		return "", fmt.Errorf("finding the repository of %s: %w", repoDir, err)
	}
	if repo == "" {
		return "", fmt.Errorf("%s is not in a git repository", repoDir)
	}
	common, err := CommonDir(ctx, repo)
	if err != nil {
		return "", fmt.Errorf("finding the git directory of %s: %w", repo, err)
	}
	objects := filepath.Join(common, "objects")
	if _, err := os.Stat(clone); err == nil {
		return "", fmt.Errorf("the clone directory %s already exists", clone)
	}
	if err := os.MkdirAll(filepath.Dir(clone), 0o700); err != nil {
		return "", fmt.Errorf("making the clone's parent directory: %w", err)
	}
	if _, err := gitTimed(ctx, cloneTimeout, filepath.Dir(clone), "clone", "--quiet", "--shared", "--no-checkout", "--", repo, clone); err != nil {
		return "", fmt.Errorf("cloning %s: %w", repo, err)
	}
	name, _ := git(ctx, repo, "config", "user.name")
	email, _ := git(ctx, repo, "config", "user.email")
	settings := [][]string{
		{"config", "commit.gpgsign", "false"}, {"config", "tag.gpgsign", "false"},
		{"remote", "set-url", "origin", "/nonexistent-crowsnest-no-push"},
		{"remote", "set-url", "--push", "origin", "/nonexistent-crowsnest-no-push"},
	}
	if name = strings.TrimSpace(name); name != "" {
		settings = append(settings, []string{"config", "user.name", name})
	}
	if email = strings.TrimSpace(email); email != "" {
		settings = append(settings, []string{"config", "user.email", email})
	}
	settings = append(settings, []string{"checkout", "--quiet", "-B", branch, commit})
	for _, args := range settings {
		if _, err := gitTimed(ctx, cloneTimeout, clone, args...); err != nil {
			return "", fmt.Errorf("preparing the clone: %w", err)
		}
	}
	return objects, nil
}

// BundleHead is one ref a bundle carries.
type BundleHead struct{ Commit, Ref string }

// ParseBundleHeads reads `git bundle list-heads`: "<id> <ref>" per line.
func ParseBundleHeads(out string) ([]BundleHead, error) {
	var heads []BundleHead
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		commit, ref, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || !isObjectID(commit) {
			return nil, fmt.Errorf("an unreadable line in the bundle's heads: %q", firstLine(line))
		}
		heads = append(heads, BundleHead{Commit: commit, Ref: strings.TrimSpace(ref)})
	}
	return heads, nil
}

// ErrForeignRef refuses a bundle that carries a ref other than the job's own branch.
var ErrForeignRef = errors.New("the bundle carries a ref other than the job's branch")

// CheckBundleHeads accepts heads only when they are exactly one ref, refs/heads/<branch>, and
// returns its commit.
func CheckBundleHeads(heads []BundleHead, branch string) (string, error) {
	want := "refs/heads/" + branch
	if len(heads) != 1 || heads[0].Ref != want {
		refs := make([]string, 0, len(heads))
		for _, h := range heads {
			refs = append(refs, h.Ref)
		}
		return "", fmt.Errorf("%w: it lists %s, only %s is taken; nothing was fetched", ErrForeignRef, strings.Join(refs, ", "), want)
	}
	return heads[0].Commit, nil
}

// Synced is what one bundle sync did.
type Synced struct {
	Previous, Head string
	Changed        bool
	// Forced is true when the new head does not contain the previous one (the worker amended or
	// rebased its own branch).
	Forced bool
}

// SyncBundle brings the commits in bundle into worktree, the job's host worktree on branch (see
// the file comment). Nothing is fetched from a bundle that carries any other ref.
func SyncBundle(ctx context.Context, worktree, bundle, branch string) (Synced, error) {
	if !ValidRef(branch) {
		return Synced{}, fmt.Errorf("not a branch name crowsnest uses: %q", branch)
	}
	if info, err := os.Lstat(bundle); err != nil || !info.Mode().IsRegular() {
		return Synced{}, fmt.Errorf("the bundle %s is not a regular file", bundle)
	}
	current, err := CurrentBranch(ctx, worktree)
	if err != nil {
		return Synced{}, fmt.Errorf("reading the job worktree's branch: %w", err)
	}
	if current != branch {
		return Synced{}, refuse("the job's worktree is on %q, not %s; its commits were not brought in", current, branch)
	}
	// The worktree is moved with reset --hard: never over edits someone made there by hand.
	if dirty, err := git(ctx, worktree, "status", "--porcelain", "--untracked-files=no"); err != nil {
		return Synced{}, fmt.Errorf("reading the job's worktree: %w", err)
	} else if strings.TrimSpace(dirty) != "" {
		return Synced{}, refuse("the job's worktree on the Mac has uncommitted changes (%s); the worker's commits were not brought in over them. Commit or remove them there", firstLine(dirty))
	}
	listing, err := git(ctx, worktree, "bundle", "list-heads", bundle)
	if err != nil {
		return Synced{}, fmt.Errorf("reading the bundle's refs: %w", err)
	}
	heads, err := ParseBundleHeads(listing)
	if err != nil {
		return Synced{}, err
	}
	commit, err := CheckBundleHeads(heads, branch)
	if err != nil {
		return Synced{}, err
	}
	if _, err := git(ctx, worktree, "bundle", "verify", "--quiet", bundle); err != nil {
		return Synced{}, fmt.Errorf("the bundle did not verify: %w", err)
	}
	staging := "refs/crowsnest/sandbox/" + strings.ReplaceAll(branch, "/", "-")
	refspec := "+refs/heads/" + branch + ":" + staging
	if _, err := git(ctx, worktree, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", bundle, refspec); err != nil {
		return Synced{}, fmt.Errorf("fetching from the bundle: %w", err)
	}
	defer func() { _, _ = git(context.WithoutCancel(ctx), worktree, "update-ref", "-d", staging) }()
	fetched, err := git(ctx, worktree, "rev-parse", "--verify", staging+"^{commit}")
	if err != nil || strings.TrimSpace(fetched) != commit {
		return Synced{}, fmt.Errorf("the fetched commit is not the one the bundle named")
	}
	previous, err := Head(ctx, worktree)
	if err != nil {
		return Synced{}, err
	}
	result := Synced{Previous: previous, Head: commit}
	if previous == commit {
		return result, nil
	}
	_, ancestorErr := git(ctx, worktree, "merge-base", "--is-ancestor", previous, commit)
	result.Forced = ancestorErr != nil
	if _, err := git(ctx, worktree, "reset", "--quiet", "--hard", commit); err != nil {
		return Synced{}, fmt.Errorf("moving the job's worktree to %s: %w", shortID(commit), err)
	}
	result.Changed = true
	return result, nil
}

// VerifyCopy checks that copyDir holds exactly commit's tracked tree, as VerifyCheckout does, but
// asks git in repo, never in the copy, and reads the copy's files through an os.Root, so a link a
// sandboxed check planted cannot lead a read out of it (DESIGN.md 25.5).
func VerifyCopy(ctx context.Context, repo string, copyRoot *os.Root, commit string) (string, error) {
	if !isObjectID(commit) {
		return "", fmt.Errorf("not a commit id: %q", commit)
	}
	tree, err := gitCall{dir: repo, args: []string{"rev-parse", commit + "^{tree}"}, env: []string{noReplace}}.run(ctx)
	if err != nil {
		return "", fmt.Errorf("reading %s's tree: %w", shortID(commit), err)
	}
	newHash, err := objectHasher(ctx, repo)
	if err != nil {
		return "", err
	}
	listing, err := gitCall{dir: repo, args: []string{"ls-tree", "-r", "-z", "--full-tree", commit}, env: []string{noReplace}}.run(ctx)
	if err != nil {
		return "", fmt.Errorf("listing %s's tree: %w", shortID(commit), err)
	}
	differ, err := compareTree(ctx, copyRoot, listing, newHash)
	if err != nil {
		return "", err
	}
	if len(differ) > 0 {
		return "", fmt.Errorf("%w: %s", ErrNotTheCommit, strings.Join(differ, "; "))
	}
	return strings.TrimSpace(tree), nil
}
