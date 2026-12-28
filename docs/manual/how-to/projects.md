# Create a project and tune its lead

A project gives a repository its own standing lead, its own instructions, defaults for its jobs,
a check command, budgets and approval rules. Concepts: [Projects, leads and the
orchestrator](../concepts/projects-and-leads.md).

## Create one

1. Open **Projects** ([Open Projects](app:/projects)) and press **New project**.
2. **Directory (where its jobs run)**: the repository's main checkout. Press **Browse…** to pick
   it ([Choosing the folder](#choosing-the-folder), below), or type a path (`~` works), or pick
   one of the **Remembered directories** (places you have given jobs before).
3. Once the directory is known, crowsnest reads it and fills in what it can: the **Name** (from the
   folder's name, until you type over it) and the **Check command (how crowsnest checks a job's
   finished work)** (`mise run check` when the repository has a mise `check` task). It also says
   what Land can do with the repository's remote, for example "GitHub: Land can open pull
   requests here." or "Azure DevOps: Land will not open pull requests here; it merges locally."
4. **Short name** (optional) is used in links and in the lead's name, `lead-<short name>`; it never
   changes afterwards. **Description**: what it is, in a line. The lead reads it.
5. Open **Defaults for its jobs and lead** if you want to change them (below).
6. Press **Create project**. A check command you changed from the detected one is saved with it.

The palette's **New project in…** opens New project with the folder picker already up.

**From a Space you opened yourself**: open it under **Other spaces** in Projects and press **Make
a project**. New project opens with its folder and name filled in; when the project is made, that
Space becomes the project's own (renamed for it) instead of crowsnest opening another.

## Choosing the folder

**Browse…** opens **Choose the project's folder**:

![The folder picker: places on the left, the folder's contents, its facts and Select this folder at the bottom](../img/picker-1440.jpg)

1. **Places** (on the left; chips on a phone): your home, `~/Developer` and `~/Work` when they
   exist, your projects and their parents, the directories you gave jobs in, and this browser's
   **Recent** choices.
2. The list shows the current folder's folders first. Git repositories are marked **git** and come
   first. One tap or click opens a folder (or Enter or → on the highlighted one; ↑ and ↓ move the
   highlight). **Up one folder** (or Backspace in an empty box, or ←) goes back.
3. The box at the top (**Filter, or paste a path (/… or ~/…)**) filters the list as you type, or
   jumps to a path you paste. **Hidden** and **Files** show hidden entries and files (files are
   greyed: for orientation only, never opened).
4. The bar at the bottom, always in view, shows the facts of the folder you are in (or the
   highlighted one) in a line (git repo,
   its host and branch, a check task, `AGENTS.md` or `CLAUDE.md`), what Land can do with its
   remote, and warnings: not a git repository (jobs there cannot get worktrees), inside a
   repository but not its top folder, inside or around an existing project, your home folder (too
   wide).
5. **Select this folder** (`⌘ Enter`, `Ctrl Enter` elsewhere), or **Cancel**. For a project, a
   warning in red (`/`, your home folder, an overlap) is a refusal: Select stays off, and so it
   does after a pasted path is refused. Escape closes the
   picker alone and leaves the form as it was.

The job box's **Where** has the same picker (the **Browse…** button, "Browse for a folder"); there
a folder inside a project is information, not a refusal.

**What it can see.** The picker only lists folders under your home directory, the directories
your projects and remembered jobs use, and any `--browse-root` you add (`/` only if you name it).
A link that leads outside those is marked **outside** and not followed; a folder you cannot read
is marked **no access**. It only reads: it never creates, renames or deletes anything, and never
opens a file. A slow or dead network mount answers within a few seconds rather than hanging.

## Defaults for its jobs and lead

On **New project**, or **Edit** on the project's page:

| Field | What it sets |
|---|---|
| **Role** | The role a job in this project gets when you do not choose one. |
| **Engine** | Claude or Codex for its jobs. Choosing Codex says what its jobs run without; [what each engine gets](../reference/engines.md). |
| **Model** | The model for its job agents (empty: crowsnest's default). |
| **Own worktree** | **Yes, a worktree per job**, or **No, work in the directory**. |
| **Permission mode** | The lead's Claude Code permission mode. |
| **Start the lead** | **Only when I start it**, **When I open the project (or give it a job)**, or **When the project is given a job for its lead**. |

## Shortcuts in Projects

Right-click a row, press **Shift+F10** on its link, or tap **…**. The menu offers actions
for that row. For a project you can start a job, see changes, manage the lead, edit, close or archive.
An open Space also offers **Open terminal** in its folder and lists the shells you can close.
For a finished job, **Archive job** and, when available, **Close space** apply to that job.
Press **Esc** to dismiss the menu.

## Close or archive a project

**Close project** and **Archive project** are in the project's menu, its header and its
**Details**. Both show the same list before anything happens:

- **Stops**: the lead, jobs that are not finished (they are cancelled), and each open Space with
  its tabs, agents and running commands.
- **Not saved anywhere else**: uncommitted files and commits that are not pushed, in the project's
  folder and every worktree of its repository. They stay on disk.

**Close** leaves the project in the tree as `closed`. Its schedules still run, and its lead starts
again as **Start the lead** says. **Archive** also takes it out of the tree; it takes no work until
you unarchive it. Neither deletes files, worktrees, branches or commits, and Spaces you opened
yourself are left alone. To remove finished worktrees, use **Tidy**.

If the project changed while you were reading, nothing is closed and you are asked to look again.
While crowsnest is running a job's acceptance check, wait for it to finish first.
If something will not stop, the sheet lists it and the project is not archived.

Archived projects are listed on **Projects** (**N archived** under the tree) with **Unarchive**.
To rename a project, use **Edit project**.

## The project page

Open a project from **Projects** or a row on **Now**. The page is the project's herdr Space:

- **The header**: the lead's state, **Jobs** (the Jobs board, filtered to the project) and
  **Settings** (everything else, below).
- **Its Space's tabs**, as herdr has them (`lead`, `terminal`, a job's tab), and **+ Terminal**.
  The page opens on the lead's tab: its **Chat** is the lead's conversation, with its menu
  (thinking, Restart, New conversation, Instructions), **Changes**, **Open in Claude** and, with
  talk mode on, its voice; **Screen** is its live terminal. A shell's tab is a terminal. While the
  lead is off, the page says so and offers **Start lead**. The **Chat** button on a project's row
  in Projects, and old links to a lead's chat, open this page.

**Settings** holds what the page used to list, top to bottom:

- **Edit**, **Close** and **Archive** ([above](#close-or-archive-a-project)), the description and
  the defaults.
- **The lead**: its state, then **Start lead** / **Stop lead**, **Chat with lead**, **Terminal**
  (its tab on Screen), **Poke now**, **Restart** (same conversation), **New conversation**, and
  **Open in Claude** when its Remote Control link is known.
- **Changes** (the lead's main checkout) and **Pages** published for the project.
- **Jobs**: the project's jobs, with **Board** (the Jobs board filtered to it) and **New job**.
- **Schedules**: its scheduled tasks with **Run now**, and **Manage** (the Schedule sheet).
- **Approval rules** (below).
- **Acceptance and budget**: the check command and per-job budgets (below).
- **Project instructions**: the project's instruction layer, edited in place.
- **Instructions**: what its lead started with, with **Restart with new instructions** when that
  changed.

![A project's page: the lead's controls, its jobs, schedules, approval rules (taken before they moved into Settings)](../img/project-1440.jpg)

From anywhere, the command palette (`⌘K`, `Ctrl K` elsewhere) opens a lead's chat in one step:
type `chat website` (or `website chat`) and press Enter on **Chat with Website's lead**. The row
shows whether the lead is running. `chat` alone puts the orchestrator's **Chat** first; add a
project's name to reach its lead. These rows appear only when you type; once used, one is under
**Recent** in the empty palette.

## Reorder projects

Press **Arrange** beside **Projects** in the tree (on a phone, the Projects tab), move a project
with its up and down arrows (with a mouse you can also drag its row), then press **Done**.
Each move is saved. The order is the same in every list of projects, and in what agents see from
`project_list`; a new project goes to the end.

## Tune the lead

- **What it should know**: write the project's instructions (its gate command, where things live,
  what not to touch) in **Project instructions** and **Save**. The lead and every job agent in the
  project get it. A running lead restarts by itself on the same conversation to
  pick it up at its next idle moment; **Restart with new instructions** on its Instructions card
  does it now. See [Instruction layers](../concepts/instruction-layers.md).
- **Its model**: leads run on the orchestrator's model (Settings → Agents → **Orchestrator
  model**). The job agents use the project's **Model** default.
- **Its voice** (with talk mode on): account menu → **Settings** → **Voice**, where each standing agent has its
  own voice and Speak switch, so you can tell two leads apart by ear. See [Talk and listen](voice.md).
- **When it runs**: **Start the lead** (above). **Stop lead** keeps it stopped until you start it.

## The check command

On the **Acceptance and budget** card, **Check command**:

- leave it **empty** for automatic: `mise run check` when the repository's mise config has a
  `check` task, else nothing;
- type a command (`make test`, `go test ./...`) to run that, with `sh -c`, in each job's worktree;
- type `none` for no check (jobs finish **Not checked**).

The card says what runs now. Press **Save**. What it means: [Acceptance](../concepts/acceptance.md).

**Budget per job ($)** and **Budget per job (minutes)** on the same card bound each job in the
project ([Budgets](../concepts/budgets-limits-pause.md#budgets)).

## Approval rules

So your phone is not a tap per test run, crowsnest keeps approval rules of its own, per project.
A call a rule matches is allowed at once by the hook, without asking you, and journalled on the
job's timeline. Rules live in crowsnest, not in the agents' settings.

1. On the project page, in **Approval rules**, choose the **Kind**: **Bash command**, **File
   edits**, or **Tool**.
2. **Pattern**: a whole command with `*` for anything (`go test *`), a path (`internal/`), or a
   tool name (`WebSearch`). Every part of a `&&` or `|` chain must match a rule.
3. **Also when elevated**: off by default. Elevated calls push, install, reach the network or
   write outside the job; turn it on only for a pattern you trust that far.
4. **Note (optional)**: why this is safe.
5. Before saving, the card shows what the rule would have matched recently. **Add rule**.

A **dangerous** call is never allowed by a rule. **Remove** deletes one. On an approval card,
**Allow and remember for this job** makes a narrower rule that ends with the job.

## What can go wrong

- **"overlaps project …"**: one live project's directory may not contain another's. The picker
  warns about this before you choose.
- **The folder you want is not in the picker**: it is outside your home and every project. Start
  crowsnest with `--browse-root <dir>`, or type the path.
- **The lead does not start**: its folder may be waiting at the trust question; press **Trust this
  folder** on its card, or on the project's page (which then covers its jobs too).
- **Jobs do not join the project**: a job joins only if its directory is inside the project's.
  Give it **For** the project in the job box.
