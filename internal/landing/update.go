// Update a job's branch from its base (j_260): merge the base into the branch in the job's own
// worktree, so a branch that fell behind is current without anyone typing git by hand. It never
// touches the main checkout, never fetches or pushes and forces nothing; a merge that does not
// go through is aborted, leaving the branch where it was.

package landing

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// UpdateInput is what UpdateFromBase needs.
type UpdateInput struct {
	WorkDir   string   // the job's worktree: a linked worktree, never the main checkout
	Branch    string   // the job's branch, which WorkDir must have checked out
	Base      string   // the local branch to merge in
	Message   string   // the merge commit's message
	Protected []string // branches crowsnest never commits to
}

// UpdateResult is what an update did.
type UpdateResult struct {
	Before string // the branch's commit before
	After  string // and after (== Before when it was already current)
	Base   string // the base commit that was merged
	// Commits is how many of the base's commits came in; 0 means it was already up to date.
	Commits int
	// FastForward says the branch had no commits of its own and only moved up to Base.
	FastForward bool
}

// UpdateFromBase merges in.Base into the branch checked out in in.WorkDir. It refuses (changing
// nothing) the main checkout, a protected branch, a worktree on another branch, one with
// uncommitted or untracked files or an unfinished merge, and a conflicting merge, which is
// aborted and named file by file.
func UpdateFromBase(ctx context.Context, in UpdateInput) (UpdateResult, error) {
	var result UpdateResult
	if err := checkUpdate(ctx, in); err != nil {
		return result, err
	}
	var err error
	if result.Before, err = Head(ctx, in.WorkDir); err != nil {
		return result, fmt.Errorf("reading the worktree's commit: %w", err)
	}
	if result.Base = ResolveCommit(ctx, in.WorkDir, "refs/heads/"+in.Base); result.Base == "" {
		return result, refuse("the base branch %s does not exist in this repository; nothing was changed", in.Base)
	}
	count, err := git(ctx, in.WorkDir, "rev-list", "--count", "HEAD.."+result.Base)
	if err != nil {
		return result, fmt.Errorf("counting the commits to merge: %w", err)
	}
	if result.Commits, _ = strconv.Atoi(strings.TrimSpace(count)); result.Commits == 0 {
		result.After = result.Before
		return result, nil
	}
	// The commit resolved above is merged, not the ref: what is reported is what came in.
	if _, err := git(ctx, in.WorkDir, "merge", "--ff", "--no-edit", "--no-rerere-autoupdate", "-m", in.Message, result.Base); err != nil {
		return result, updateFailed(ctx, in, err)
	}
	if result.After, err = Head(ctx, in.WorkDir); err != nil {
		return result, fmt.Errorf("reading the merged commit: %w", err)
	}
	result.FastForward = result.After == result.Base
	return result, nil
}

func checkUpdate(ctx context.Context, in UpdateInput) error {
	if in.Base == "" {
		return refuse("crowsnest does not know the branch this job started from, so there is nothing to merge")
	}
	if !IsLinkedWorktree(ctx, in.WorkDir) {
		return refuse("%s is not a worktree of its own: crowsnest never merges in the main checkout", in.WorkDir)
	}
	current, err := CurrentBranch(ctx, in.WorkDir)
	if err != nil {
		return fmt.Errorf("reading the worktree's branch: %w", err)
	}
	if current != in.Branch || current == "" {
		return refuse("the worktree is not on the job's branch %s (it is on %s); nothing was changed", in.Branch, firstNonEmpty(current, "a detached HEAD"))
	}
	if current == in.Base {
		return refuse("the worktree is on %s itself, not a branch of the job's own; nothing was changed", in.Base)
	}
	for _, protected := range in.Protected {
		if current == protected {
			return refuse("%s is a protected branch: crowsnest never commits to it", current)
		}
	}
	if _, err := git(ctx, in.WorkDir, "rev-parse", "--verify", "--quiet", "MERGE_HEAD"); err == nil {
		return refuse("the worktree has an unfinished merge; finish or abort it first")
	}
	dirty, err := trackedOrUntracked(ctx, in.WorkDir)
	if err != nil {
		return fmt.Errorf("reading the worktree's status: %w", err)
	}
	if len(dirty) > 0 {
		return refuse("the worktree has uncommitted changes (%s); commit or remove them first. Nothing was changed", listSome(dirty, 8))
	}
	return nil
}

// updateFailed turns a failed merge into a refusal, aborting what it left. The abort runs even
// when ctx is done: a worktree must not be left half merged.
func updateFailed(ctx context.Context, in UpdateInput, err error) error {
	ctx = context.WithoutCancel(ctx)
	if _, statErr := git(ctx, in.WorkDir, "rev-parse", "--verify", "--quiet", "MERGE_HEAD"); statErr == nil {
		unmerged, _ := git(ctx, in.WorkDir, "diff", "--name-only", "-z", "--diff-filter=U")
		if _, abortErr := git(ctx, in.WorkDir, "merge", "--abort"); abortErr != nil {
			return refuse("merging %s failed and could not be aborted (%v): look at %s by hand", in.Base, abortErr, in.WorkDir)
		}
		if files := strings.FieldsFunc(unmerged, func(r rune) bool { return r == 0 }); len(files) > 0 {
			return &Refusal{Code: CodeConflict, Message: fmt.Sprintf("merging %s into %s conflicts in %s; the merge was aborted and the branch is unchanged. "+
				"Have its agent merge %s and resolve the conflicts", in.Base, in.Branch, listSome(files, 30), in.Base)}
		}
	}
	if signingRefused(ctx, in.WorkDir, err) {
		return refuse("git could not sign the merge commit: your signing agent refused, or crowsnest cannot reach it. The branch is unchanged; unlock it and try again")
	}
	return refuse("git refused the merge: %v; the branch is unchanged", err)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
