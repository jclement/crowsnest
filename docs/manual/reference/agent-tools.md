# What agents can do: the CLI and MCP tools

Every agent crowsnest starts can talk back to it, through MCP tools (Claude) or the `crowsnest`
command in its pane (any agent, and scripts). Both go over a unix socket only your user can open,
and every call is identified by a token crowsnest minted for that agent, never by what the caller
says about itself. This page is what agents can do, so you know what to expect from them.

## MCP tools

Claude agents get these from `crowsnest mcp`, pre-approved (no permission prompt):

| Tool | What it does |
|---|---|
| `job_update(progress, state?)` | A heartbeat with a one-line "doing now". May set **blocked** (with a reason and a wake-up: a delay, a time, another job, or until a human says so) or back to running, or declare that nothing is left the open questions do not block. |
| `ask(question, wait=false)` | Posts a question to you. Returns at once by default; the answer is typed into the pane later. `wait=true` blocks, for irreversible steps. Can attach files from its own directory. |
| `get_question(id)` | Reads a question and its whole answer. |
| `done(result, verified, not_verified, walkthrough?)` | Declares the job finished, with evidence (and a walkthrough for review). For a coding job, crowsnest then checks it ([Acceptance](../concepts/acceptance.md)). |
| `fail(reason)` | Declares the job cannot be finished. |
| `job_create(brief, role, dir, …)` | Delegates a child job. Inside its own directory it starts at once; anything wider waits for your Allow. |
| `job_get()` | Reads its own job: brief, state, questions and answers, spend. What it reads after a compaction. |
| `job_land(merge\|pr\|discard)` | **Asks you** to land a job; only your Allow lands it. |
| `job_manage(job_id, action, reason, engine?)` | Leads (their own project's jobs) and the orchestrator (any job) only: `cancel`, `close` (a job held after its review or check: merged work is settled, anything else cancelled with its branch kept for you), `retry_review` (a review that could not run or whose reviewer is stuck, optionally with another engine; refused while the reviewer is working, and never over one that objected), `recheck`, `update_from_main` (merges the job's base branch into its branch in its worktree; refused when the tree is dirty, the agent is mid-turn or the job is in review; a conflict is aborted and the files named; never pushes; an old passing check turns stale). Never lands; on the job's timeline with the reason. |
| `job_adopt(title, brief)` | Standing agents only: records work you gave in conversation as a job it holds. |
| `publish(path, title?, name?, page_id?, include?)` | Publishes a page for you to read ([below](#publishing-a-page)). |
| `project_list()`, `project_get(slug)` | The projects, their leads and jobs: what the orchestrator reads before handing work to one. |
| `schedule_list()`, `schedule_create(name, every, body, …)`, `schedule_update(name, …)`, `schedule_disable(name)`, `schedule_delete(name)` | Orchestrator and leads only: schedule recurring or one-off work (a poke to itself, or a job). A new or changed schedule runs at once, and you get a notice ([Schedule recurring work](../how-to/schedule.md#schedules-your-agents-make)). |
| `guidance_get(project?)` | Reads its project's guidance and, for the orchestrator or a lead, its own standing instructions ([Instruction layers](../concepts/instruction-layers.md#guidance-agents-read-and-standing-agents-keep)). |
| `guidance_edit(layer, op, text?, old_text?, human_said, …)` | Orchestrator and leads only: saves, changes or removes a rule **you** told it to keep. You get a notice with the diff. |
| `say(text)` | Speaks one sentence in browsers with speak mode on (talk mode only). |

## The `crowsnest` command, agent side

The same verbs for agents without MCP (Codex) and for scripts, run inside an agent's pane:

| Command | Does |
|---|---|
| `crowsnest job update "doing now"` | Heartbeat; `--state blocked --reason "…"` with a wake-up (`--recheck-in 30m`, …), or `--waiting`. |
| `crowsnest job done --result "…" --verified "…" --not-verified "…"` | Finish with evidence; `--attach` a file, `--walkthrough-file`, `--no-commits-reason`. |
| `crowsnest job fail "reason"` | Give up, with the reason. |
| `crowsnest job get` | Its job as text (`--json` for the full record). |
| `crowsnest job create "brief" --dir … --role …` | Delegate a child job. |
| `crowsnest job land j_N merge\|pr\|discard` | Ask you to land. |
| `crowsnest job manage j_N cancel\|close\|retry_review\|recheck\|update_from_main --reason "…" [--engine …]` | A lead's or the orchestrator's action on a job (as `job_manage`). |
| `crowsnest ask --file q.json [--wait]` | Ask a question (title, body, kind, options, recommend, urgency). Exit 0 answered, 3 expired or cancelled. |
| `crowsnest publish <file or folder>` | Publish a page: `--title`, `--name`, `--page pg_N`, `--include` (repeatable), `--job`. |
| `crowsnest question <id>` | A question with its whole answer. |
| `crowsnest notify "text"` | A notice: no answer needed. |
| `crowsnest say "sentence"` | Speak (talk mode only). |
| `crowsnest heavy -- <command>` | Run a build, test suite or typecheck through the heavy-command slots. |
| `crowsnest project list`, `crowsnest project get <slug>` | Projects and their leads. |
| `crowsnest schedule list\|add\|edit\|off\|rm` | Orchestrator and leads: the schedule tools from a shell (`add <name> --every 2h --body "…"`; `edit` changes only the flags given). |
| `crowsnest guidance [--project slug]`, `crowsnest guidance edit …` | Read guidance; edit it (orchestrator and leads, on your word). |
| `crowsnest pause`, `crowsnest pause --status` | Pause the automation, or read it. `resume` is refused to an agent: only you resume. |
| `crowsnest hook <event>` | Claude Code's hooks call this; not for people. |

## Publishing a page

An agent is told to ask you through crowsnest only, whatever other tool its instructions name, and
to publish what is worth reading at length. A page is one of:

- **Markdown** (`.md`): GitHub's tables, task lists and footnotes; highlighted code; pictures by
  relative path; and these fences:
  - ` ```mermaid `: a diagram. One that does not parse shows its source and the error.
  - ` ```diff ` (or ` ```patch `): a real diff, one block per file. Bare `+` and `-` lines work too.
  - ` ```changes `: the page's own job's changes as they are when you read it. Name one file a
    line, or nothing for all of them.
- **HTML** (`.html`): runs in a [sandbox](../safety.md#pages) with its own files only.
- **A diff** (`.diff` or `.patch`), such as the output of `git diff` or `git format-patch`.

**What goes with it.** A file brings what it refers to by relative path, at or below its own
folder: pictures and linked files, stylesheets and what they use, scripts and what they import. A
file only a script loads (`fetch("data.json")`) must be named with `--include`. A folder is
published whole; its page is `index.md`, `index.html` or `README.md`, in that order. Hidden files
and links to files elsewhere are never taken. The agent is told about every reference left out.

**Versions.** Within a job (or project, or the instance), the same name makes a new version. The
name is the file's unless `--name` gives one; `--page pg_4` names the page itself. The title is
`--title`, else the first heading or `<title>`.

**Whose it is.** A job agent publishes only for its own job. A lead or the orchestrator publishes
for a job it holds when it names one, else for its project or the instance. Files must be inside
the agent's working directory or job directory.

| Limit | |
|---|---|
| The page itself | 2 MB, text in UTF-8 |
| Any other file | 10 MB |
| One version | 25 MB and 200 files |
| Versions of one page | 100 |
| Every page together | 2 GB |
| How often | 10 at once, then one every 20 seconds |

Past a limit, nothing is published and the agent is told which limit it was.

## Limits on agents

- **Delegation**: at most 3 levels deep, 8 children per job, 16 live agent-created jobs, and 2
  requests per agent waiting for you. A child outside the asker's own directory, with another
  engine, or without isolation from an isolated job waits for your plain **Allow** (an Allow with
  a note cancels it and passes the note back).
- **Questions**: 10 open at once per job agent (30 for the orchestrator), a rate limit, and an
  expiry of at least five minutes. Some context keys are crowsnest's own (the gates), and an agent
  question carrying one is refused.
- **Landing**: an agent can only ask.
- **Schedules**: only the orchestrator and leads; at most 10 each, none more often than hourly,
  and each new or changed one waits for your approval. They change only their own.
- **The guard**: before every Bash call, a local check refuses a few commands outright: reaching a
  protected host, committing or pushing onto a protected branch (or force-pushing), stopping the
  herdr server, or driving another herdr session. See [Safety](../safety.md).

## What an agent is started with

- In its pane: `CROWSNEST_JOB`, `CROWSNEST_SOCKET`, its token, and `crowsnest` on `PATH`.
- Claude flags: `--append-system-prompt-file` (your instruction layers, then the job protocol),
  `--settings` (crowsnest's hooks and the allow rule for its MCP tools), `--mcp-config` (the
  `crowsnest mcp` server).

Nothing is written into the repository or your own Claude settings.
