# Projects, leads and the orchestrator

## Projects

A **project** is a directory (usually a git repository's main checkout) with a name, a short name
(its slug, used in links and in the lead's name `lead-<slug>`), a description, and defaults for
its jobs: role, engine, model, whether each job gets its own worktree, and the lead's permission
mode. A directory belongs to at most one live project: crowsnest refuses one inside another, and
refuses `/`, your home directory and anything above it.

A job joins a project by itself when it runs in a directory inside the project. Jobs in no project
are **Unfiled**. A project you are done with is **archived**: its lead and jobs stop, its Spaces
close and it takes no new jobs. Unarchive brings it back. **Close** does the same but leaves it in
the tree. Neither deletes files; see [Close or archive a
project](../how-to/projects.md#close-or-archive-a-project).

An archived project that holds no work can be **deleted** from its **Settings**: no unfinished job,
open question or pending approval, and no worktree left on disk (use **Tidy** first). Until then
Settings says what is in the way. Delete asks once more, listing what goes: the project, its jobs'
records, its schedules, pages and instructions, and its lead's state. **Its folder on disk is never
touched.**

## Leads

A **lead** is a standing Claude for one project: the project's own orchestrator. It runs in the
project's directory, in the tab `lead` of the project's herdr workspace. It is the same kind of agent as the orchestrator: same
instructions template (saying "you are the lead of project X"), same hooks and tools, same
recovery, its own Remote Control session named "`<instance> <project>`".

A lead:

- holds jobs given **to the lead** (the default when you give a project a job with no directory);
  it may do them itself or delegate them to job agents inside the project's directory, without
  asking you;
- **owns every job in its project**: it is poked when one finishes, gets stuck or asks, and when a
  question one of them asked is answered;
- gets the project's scheduled tasks;
- needs your approval for anything wider than its project (another directory, another engine);
- **unsticks its own project's jobs** before they reach you (`job_manage`): it can cancel a job,
  close one held after its review or check, run a review that could not run again (with another
  reviewer engine if it likes; a review that objected stays yours to overrule), run crowsnest's
  check again, or bring a branch that is behind up to date (`update_from_main`). It cannot land anything: closing a job whose work is
  not merged cancels it and keeps its worktree and branch for you, and nothing it does waves an
  objecting review or a failing check through. Each action is on the job's timeline with the
  lead's name and its reason. The orchestrator can do the same for any job.

If a job's reviewer fails or is lost, crowsnest starts another one by itself, once (not when you
or its lead cancelled the reviewer on purpose). If that
one is lost too, the job goes to its lead first: **Now** lists it as can-wait, "With its lead
until 10:30", and your phone is not buzzed. If the lead has not resolved it by then (or no lead
is running), it is yours, and you are notified once.

When a lead starts is the project's **Start the lead** setting: **Only when I start it** (the
**Start lead** button), **When I open the project (or give it a job)** (the default), or **When
the project is given a job for its lead**. A lead you stop stays stopped across crowsnest
restarts.

When herdr itself restarts, it resumes each Claude on its own, unnamed. crowsnest recognises its
lead (or the orchestrator) by the conversation it was in and gives it its name back, so a
restart never leaves two copies of the same lead.

## The orchestrator

The **orchestrator** is the front door: one standing Claude in the `orchestrator` tab of **Home**,
its herdr Space, working in crowsnest's own directory (`--dir`). It:

- holds and runs **Home**'s work (jobs given with no project and no directory; the board calls
  them Home);
- hands work to projects (it can list projects and create a job for one);
- hears about a project's jobs only as **outcomes of work it handed over** and as
  **escalations**: a project with no lead running, a job stuck or needing you for 30 minutes with
  no change, a lead that failed.

## How it looks in herdr

The herdr session has the same shape as the app's [Projects](../how-to/terminals.md) list:

```
Home                                  the orchestrator's (tab "orchestrator"), and your terminals
Tidy the downloads folder             a job in no project
Tallyho                               a project: its lead is in the tab "lead"
Tallyho: Build Tally Ho, an iPhone…   its work, one workspace per worktree
Tokengesture
Tokengesture: Fix the menu bar…
```

- **Home** was called `orchestrator` before; crowsnest renames it once. It finds it by the
  orchestrator's own pane, not by its name, so a name you give it stays. **+ Terminal** there opens
  a shell in your home folder.
- Each project has one workspace with its name, opened when its lead or a job first needs it. Jobs
  that work in the project's folder, without a worktree, are tabs in it.
- Each job with a worktree has its own workspace, named for the work and placed after its
  project's. Its tabs say who is in them: `builder j_3`, `reviewer j_5`, and `terminal`, a shell
  for you. Crowsnest's own check is not a tab: its output is on the job's page.
- A session from an older crowsnest is renamed and reordered when crowsnest starts. No agent
  stops. If a project had two workspaces, both stay. Crowsnest names the second for its work, or
  leaves it alone when it cannot tell that it opened it. One named after the folder with only a
  shell in it is usually such a leftover: close it if you do not use it.
- **Projects shows the same Spaces**, in herdr's order: each project with its tabs, the Spaces of its
  jobs' worktrees under it as herdr groups them, and the Spaces you opened yourself under **Other
  spaces**. One of yours opens on a page of its own, with its tabs and **+ Terminal**; crowsnest
  never renames, moves or closes it. On a folder, its page offers **Make a project**: New project,
  filled in with the folder and the Space's name, and the Space becomes the project's own. A Claude
  you started yourself has **Chat** when its conversation is found on disk, else **Screen** only. An agent's state is herdr's: working, blocked, or ready (herdr's idle and done).
- **Your names and order stay.** Crowsnest puts a workspace in its place once; move it and it stays
  where you put it. Rename a workspace or a tab and it keeps your name. A workspace crowsnest did
  not open is never renamed, moved or closed.

## Who gets poked for what

The escalation ladder is: job agent → its lead → the orchestrator → you.

| Something happens | The project's lead (if running) | The orchestrator |
|---|---|---|
| An Unfiled job settles, gets stuck, or its question is answered | (none) | told |
| A project job settles, gets stuck, or its question is answered | told | not told |
| A project job the orchestrator handed over settles | told | told the outcome |
| A project job event while the project has no lead running | (none) | told, "project X has no lead running" |
| A project job stuck or needing you for 30 minutes with no change | already knew | one escalation |
| A lead fails or needs its terminal | (none) | told |

Every row on Now ends with the sentence saying which of these applies, for example "Owns every job
in its project: told when one finishes, gets stuck or asks; the orchestrator hears only what the
lead could not resolve", or "No lead is running: the orchestrator hears about this project's jobs
until one is started".

A **poke** is how a standing agent is told: crowsnest types `[crowsnest poke <time>]` and one line
per reason into its pane, only when it is idle with an empty input box. See [Schedules and
pokes](schedules-and-pokes.md).

## When to use which

- Talk to **the orchestrator** (Chat) for work across projects, for quick one-off jobs with no
  repository, and for "what is going on?".
- Talk to **a project's lead** (Chat with the lead selected, or **Chat with lead** on the project
  page or the chat button on its row in **Projects**) when the work is in that project: it knows the project's instructions and its jobs.
- **Give a job** directly ("As a job") when you know exactly what one agent should do in that
  directory and do not need the lead to plan it.

## What can go wrong

- **A lead is off.** A job given to it stays queued until the lead runs (with **When the project
  is given a job for its lead** it starts the lead), and the orchestrator hears this project's
  events instead. Press **Start lead**.
- **A lead hit its usage limit or crashed.** It is restarted with `--resume` up to three times an
  hour; after that it shows as failed and the orchestrator is told.
- **Overlapping directories.** Making a project inside another project's directory is refused;
  choose the outer one, or archive it first.

How to make and tune one: [Create a project and tune its lead](../how-to/projects.md).
