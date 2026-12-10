# Worktrees and landing

## Worktrees

A builder job in a git repository runs in its own **worktree**: herdr makes a new workspace, named
for the work, with a fresh checkout on a new branch (`job/<n>-<words from the title>`), beside the main checkout, and
the agent works there. So several agents can change the same repository at once without stepping
on each other, and your main checkout is never touched while they work.

Whether a job gets a worktree:

- a **builder** with a directory in a git repository: yes, by default;
- other roles, or a project whose **Own worktree** default is **No, work in the directory**: no,
  the agent works in the directory itself;
- a job with no directory: there is nothing to isolate; the orchestrator or a lead holds it.

At launch crowsnest records the job's **base**: the branch the main checkout was on, and the
worktree's first commit. Everything below compares against that.

It also records the worktree's **mark**: the folder and branch herdr made. Only a worktree with a
mark is ever removed by crowsnest, and only when herdr and git still agree it is that job's (the
folder is a worktree of the job's repository, inside herdr's worktrees folder, on the marked
branch `job/<n>-…`, and no other job claims it). If anything does not match, crowsnest removes
nothing, deletes no branch, and the job says what did not match and "remove it by hand". A
restored backup brings no marks, and worktrees from before marks existed have one only if their
herdr Space was open when you upgraded.

### Closed Spaces

When a job is cancelled or fails, crowsnest closes its herdr Space a minute later. The worktree
and the branch are kept. Its **Changes** then says **Read only** with a **Reopen** button, which
opens the Space again on the same worktree (found by its branch, not by the job's record). Land
and Discard reopen it themselves when they need it. A job without a mark cannot be reopened: its
changes stay readable, and you remove its worktree by hand.

### Automatic tidying

- A job you **land** is torn down, as always.
- A job that is **cancelled or fails** has its Space closed a minute later; its worktree and branch
  are kept.
- A job that finishes **done with no code changes** (no commits, no changed or untracked files)
  has its worktree and Space removed a minute later. Anything in the worktree keeps it.
- A **done job with work** stays open until you land it or tidy it.
- **Every night** (the 03:00 clean-up), the Spaces of finished jobs left open for more than a week
  are closed. That never removes a worktree: the work stays, and Reopen opens it again.

## Landing

When a builder says done in its worktree, its branch and worktree are still there. **Landing** is
the last step, and it is always yours:

- **Merge** merges the branch into the base in the main checkout, as a merge commit
  `Merge job j_N: <title>` (or fast-forward only, with the `--merge ff` setting).
- **Push and open PR** pushes the branch and, when the remote is on GitHub and `gh` is signed in,
  opens a pull request with the walkthrough as its body (no reviewers or assignees are set). Other
  hosts are pushed, and the result says to open the request there.
- **Discard** throws the branch away.

Each asks first, in words that say exactly what will happen, naming the commit you reviewed:
"Commit 9eb9effd67, as reviewed: Merge job/91-… into main with a merge commit, in the main
checkout …". If the branch moved past that commit since you looked, nothing is landed.

After a merge or discard, crowsnest **tears down** in one step, each step on the job's timeline:
stops the agent, removes the worktree (refused if it has uncommitted work), closes the workspace,
deletes the branch (`-d` after a merge, so git confirms it is merged; kept for a pull request),
and removes the job's files. If a step fails, the job is landed but not torn down and says why;
**Tear down again** retries.

## What Land refuses

Land changes nothing and says why when:

- the base branch is **protected** (`--protected-branch`): use **Push and open PR** instead;
- the main checkout is on another branch, or has uncommitted changes to tracked files;
- the job's worktree has uncommitted work (it would be lost);
- there is nothing to merge;
- the merge conflicts (it is aborted and the conflicting files named);
- crowsnest's **evidence** does not support this revision: the check failed, is missing, is still
  running, is stale (a commit came after it), or the base moved on (**Needs rebase**). You can
  override this explicitly with a ticked box in the confirmation; it is journalled as "Landed
  over crowsnest's evidence". **Ask an agent to rebase** starts a job that merges the base in,
  resolves, checks and commits.

**Update from main** (the Review tab, when the branch is behind; leads use `job_manage
update_from_main`) merges the base into the job's branch with no agent, in the job's own worktree.
It is refused when the tree has uncommitted files, an agent is mid-turn there, or the job is in
review. A conflict is aborted and the files named. Nothing is pushed and your main checkout is not
touched. The merge is a new commit: an earlier passing check goes stale and runs again for a
finished job, and a review verdict stays about the commit the reviewer saw (the tab says so).

No repository hook runs when crowsnest lands (pre-merge and post-merge hooks included), and its
own git calls ignore the repository's pager, fsmonitor and external diff settings.

## An agent never lands

An agent can only **ask** to land (`job_land`, or `crowsnest job land`): that becomes a question to
you, pinned to the commit it was asked at, and only your plain **Allow** lands it. A note on the
Allow is a condition crowsnest cannot follow, so it drops the request instead. Such questions are
never answerable from a notification.

## Merged by hand

If you merge a job's branch yourself (a `git merge` in the main checkout, a fast-forward, a pull
request merged and pulled), crowsnest notices within a few minutes: the branch's tip is new work
that is already in its base. The job stops asking for review, a check or a land; it is recorded
**merged** ("merged outside crowsnest", with the commit) and torn down. Nothing is lost: the
branch is deleted with `git branch -d`, which git refuses unless it sees it merged, and a worktree
with uncommitted or untracked files is not removed; the job says so, and **Tear down again**
finishes once it is clean. A squash or rebase merge rewrites the commits and is not recognised:
discard such a job yourself.

## Tidy

Finished jobs leave worktrees, Spaces and records behind. The board's **Tidy** button (it says
**Tidy · N to land** when some wait), and **Tidy** in the palette, list them in two groups:

- **Safe**: worktrees with nothing to lose (no commits waiting, no changed files, no open
  questions) and finished jobs' records. **Tidy N safe items** removes those worktrees and
  archives those records in one press.
- **Has work**: each says what it would lose, such as "1 commit not merged or pushed, 2 changed
  files". **Close space** keeps everything. **Changes** opens it to land or push. **Discard** asks
  again, repeating what would be lost. A worktree with uncommitted or untracked files has no
  Discard: crowsnest never forces one, so **Open Terminal** and clean it first.

On the board, **Select** puts a checkbox on each card: **Close spaces**, **Archive** (off the
board; nothing on disk changes) or **Discard**. A bulk Discard leaves out every job that holds
work and says why.

## Seeing the changes

The diff viewer shows a job's changes live while it works and before you land it: syntax
highlighted, split or unified, with **Viewed** marks tied to each file's content, so a file the
agent changes after you read it comes back. It also shows a lead's uncommitted edits in a
project's main checkout. See [Review changes with the diff viewer](../how-to/review-changes.md).

## What can go wrong

- **"Needs rebase"**: someone merged into the base after the branch started. **Update from main**
  on the Review tab merges it in; if that conflicts, **Ask an agent to rebase**.
- **The worktree has uncommitted work**: open the job's terminal, commit or stash, then land.
- **The main checkout is dirty or on another branch**: that is your working copy; crowsnest will
  not touch it. Clean it up and land again.
- **"Remove it by hand"**: crowsnest could not prove the worktree is the job's own (see
  Worktrees above), so it left the worktree and branch alone. Check them and remove them yourself
  (`git worktree remove <path>`, `git branch -D <branch>`). A builder that renamed its branch
  (`feature/…`) lands normally, but this is how its worktree is cleaned up.
- **A lead working in the main checkout** has no worktree and no Changes: its commits are already
  in your checkout.

Step by step: [Review and land a job](../how-to/review-and-land.md).
