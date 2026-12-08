# Review and land a job

When a builder finishes in its worktree, its branch is still there. Landing (merge, pull request
or discard) is always your step. Concepts: [Worktrees and landing](../concepts/worktrees-and-landing.md)
and [Acceptance](../concepts/acceptance.md).

## When it is ready

A finished worktree job is **Ready to land** in your queue (can wait), the board's **Tidy · N to land**
button counts it, and its Details says, for example, "Finished in its worktree, review approved:
merge it, open a pull request, or discard it" with **Review and land**.

Before you look at the diff, check two things in Details (the card's one chip says **Ready to
land** when both are fine):

- crowsnest's check, beside the state: **Accepted** (crowsnest's check passed at this commit), **Not checked** (no
  check command), or a problem (**Check failed**, **Evidence stale**, **Needs rebase**);
- the result's **Not verified (reported by the agent)**: what the agent says it did not test.

## Review it

1. Open the job and press **Review and land**, or **Changes** in its header (one name whatever the state;
   "Review · 2" when two line comments wait to be sent). While the job is still working, Land is
   one line at the top, "Lands when it finishes".
2. **What it produced**: the branch and base ("job/91-retry-with-back-off → main"), commits ahead,
   files and lines changed, whether the tree is clean and whether it is pushed; then the
   **Commits**.
3. The **Walkthrough** (chunk by chunk: why each exists, what was tested, the risk), folded to a
   line above the diff: open it to read the guide before the code.
4. **The changes**, in the [diff viewer](review-changes.md): every changed file, highlighted, with
   a **Viewed** box each. Read them and tick them off; **Full screen (f)** gives the diff the whole
   window.
5. Beside it, **The agent's account**: the **Review** rounds (each reviewer's verdict and
   findings) and the **Result** with Verified and Not verified.

The diff is the [diff viewer](review-changes.md): syntax-highlighted, split or unified, live as
the agent works, with a **Viewed** box per file. Tick files as you read them; the Land
confirmation then says how many of the files it would merge you have not viewed.

## Land it

1. Under **Land** (the reviewer's verdict, crowsnest's check and how many committed files you have
   not viewed, in one line; what Accepted proves is behind its **?**), press one:
   - **Merge**: into the base, in your main checkout, as a merge commit (or fast-forward only with
     the **Land merges with** setting);
   - **Push and open PR**: push the branch; on GitHub with `gh` signed in, open a pull request with
     the walkthrough as its body;
   - **Discard** (quiet, apart at the right): throw the branch away.
2. Read the confirmation, which opens where the buttons were: two or three lines ("Merges
   job/91-retry-with-back-off into main. Removes its worktree and deletes the branch. Refused, with
   nothing changed, if the main checkout has uncommitted changes or the merge conflicts.").
   **Exactly what happens** has the full text, naming the commit you reviewed; if the branch has
   moved past that commit, nothing is landed.
3. **Yes, merge** (or the action's own words), or **Not now**.
4. crowsnest merges (or pushes), then tears down: stops the agent, removes the worktree, closes the
   workspace, deletes the branch (kept for a pull request). Each step lands on the timeline.
   A refused land stays in the card with the reason, **Try again**, and, when the main checkout
   has uncommitted changes, a link to them on the project page.

![Changes: Land, what it produced, the changes, the agent's account](../img/land-1440.jpg)

## When not to push or merge

- **The check failed, is missing, or is stale.** Land refuses, and says why. Fix it first: **Run
  the check again**, or message the agent. You *can* override with the ticked box in the
  confirmation; it is journalled as "Landed over crowsnest's evidence". Do that only when you have
  checked yourself.
- **Needs rebase.** The base moved on. **Ask an agent to rebase** starts a job that merges the base
  in, resolves conflicts, runs the check and commits; then land.
- **The base branch is protected** (`--protected-branch`): Merge is refused; use **Push and open
  PR**. crowsnest never pushes onto a protected branch.
- **On a shared remote**, prefer **Push and open PR** so others can review.
- **Not verified says something important** ("did not run against the real service"): check it
  yourself, or send it back with a message.

## Sending it back

To point at code, comment in the diff on Changes: select a line number (or a range), press
`c`, write what to change; then **Send N comments to the agent** sends them all as one message, with
the quoted code ([Review changes: Comments](review-changes.md#comments)). For a job that is already
done, that starts a fix job in its worktree, and the job is checked again when it finishes.

A done job you sent back is **not ready to land** until you say so: its chip reads **Changes
requested** while the fix job works, and the **Changes requested** card names that fix job. Land
refuses it meanwhile, even if the job was accepted before. When the fix job is done the chip reads
**Review the changes**: look at the diff, then press **Accept the changes**. If the fix job failed
or you cancelled it, the chip reads **Fix failed**: send the comments again, or press **Set the
request aside** to land the job as it was. Only one change works on a finished job's branch at a
time: while a fix job, a rebase or a check is running, the others wait.

For anything else, write in the job's message box (**Message to job-N**) what to change and
**Send**. The agent picks it up on its next turn; when it says done again, it is checked again.
After a failed final review the agent's done is refused until you land, discard, or send it back.

## Clearing old worktrees

The board's **Tidy** (or **Tidy** in the palette) lists what finished jobs left behind. **Tidy N
safe items** clears everything that holds no work in one press. Each item that holds work says
what it would lose; **Discard** asks again before losing it. A worktree with uncommitted work is
never forced: open its Terminal and clean it first. **Select** on the board closes Spaces,
archives or discards several jobs at once.

[Open Jobs](app:/jobs) to find what is ready.

## What can go wrong

- **"the main checkout has uncommitted changes"** or is on another branch: that is your working
  copy; crowsnest will not touch it. Commit or stash, switch back, land again.
- **A conflict**: the merge is aborted and the files named. **Ask an agent to rebase**.
- **"Landed, not torn down"**: a teardown step failed (often uncommitted files in the worktree).
  Fix it and press **Tear down again**.
- **A failed or cancelled job's agent and worktree are still there**: crowsnest never removes
  unfinished work by itself. Press **Review or discard** on the job, look at what it did, then
  **Discard**. That deletes the branch and its commits; uncommitted changes are refused.
- **The pull request was not opened**: the remote is not on GitHub, or `gh` is not signed in. The
  branch was pushed; open the request on your host.
