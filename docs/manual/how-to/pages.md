# Read what agents publish

A **page** is something an agent made for you to read or try: a report, a comparison of two
designs, a mock-up to look at on your phone, a diff with the reasons around it. It stays readable
after the agent's worktree is gone.

## Get one

Agents are told to publish what is worth reading at length instead of pasting it into a reply. You
can also ask in a job's brief: "publish a comparison of the two layouts, with a diagram". A lead
and the orchestrator can publish too; their pages belong to the project, or to no project.

## Where to find them

- **Pages**: every page, newest first, with a **Project** filter ([Open Pages](app:/pages)). It is
  in the top bar, and in the bottom bar on a phone.
- **A worktree's page**: **This worktree** lists the pages of the jobs that work there.
- **A job**: its **Pages** card, and "Published: …" under its result when it is done.
- **A project**: the **Pages** card on its page, with its jobs' pages too, and those of jobs that
  work in one of its repository's herdr worktrees (a pull request's, say).
- **Now**: **Since you left** lists pages published since you were last here that you have not
  marked viewed.
- **The palette**: type a page's title, or `pages`.
- **A notification**, if you turn **Pages** on ([Open Notifications](app:/settings#notifications)).
  It is off at first: a page asks nothing of you.

## Read one

A page opens full screen; **Back** or Esc returns to where you were.

1. **Version**: publishing a page again makes a new version. When there is more than one, pick one
   here; an older one says which is the newest.
2. **Viewed** marks the version on screen as read. When a new version arrives, the lists say **new
   version** until you mark that one.
3. **Contents** lists the headings of a long document.
4. **Copy a link** copies the address of this version. It opens only for someone signed in to this
   crowsnest.
5. **Print** prints the whole page in the light theme, without the controls.
6. **Delete this page** deletes it and every version, after asking.

Tap a picture or a diagram to open it larger. On a phone, wide tables, diagrams and diffs scroll
sideways inside themselves.

Diffs in a page look as they do in the [diff viewer](review-changes.md), including the warning
about hidden characters. A page can also show **its job's changes as they are now**; that part
follows the agent's work, and goes once the job's worktree does. **Review and comment** opens the
real diff.

## Interactive pages

An HTML page runs in a sandbox. Its buttons and scripts work, but it can load only the files
published with it: it has no network, cannot see your session, crowsnest or other pages, and
cannot open windows or take you elsewhere. It keeps nothing between visits. **Reload** starts it
again. See [Safety](../safety.md#pages).

## How long they are kept

A job's pages are kept as long as the job's record: when [clean-up](backup-restore-upgrade.md)
deletes an old job, its pages go with it. Pages of a project, or of no project, stay until you
delete them. Backups include pages. Together they may use 2 GB; past that, publishing is refused
until some are deleted. The System page's **Storage** card shows what they use.

## Known limits

- You cannot comment on a page in a way that reaches the agent. Message the job, or comment on its
  diff.
- A page cannot be shared outside crowsnest: only someone who can sign in to this one can open it.
- Maths notation is shown as it was written.
- Raw HTML inside a Markdown page is left out. An agent that needs HTML publishes an HTML page.
- If you open crowsnest at an IPv6 address such as `http://[::1]:2769`, interactive pages show
  without their images and other files. Use a host name.
