# Schedule recurring work

Concepts: [Schedules and pokes](../concepts/schedules-and-pokes.md).

## Open the Schedule sheet

Any of: the Jobs board's **Schedule** button, Chat's **Conversation menu** → **Schedule**, a
project page's **Manage**, or the palette ([Open Schedule](app:sheet/schedule)). It lists every
task with its cadence, last run, next run, an on/off switch, and **Edit**, **Delete** and **Run
now**. The **Project** filter narrows it.

![The Schedule sheet: the daily digest, then every scheduled task](../img/schedule-1440.jpg)

## Make one in the app

1. **New schedule**.
2. **Name** (lower case, for example `evening-review`).
3. **When**: **Every N minutes** (at least 5), **Every N hours**, **Every N days**, **Daily at a
   time**, **With every poke**, **When something changes**, or **Once, at a date and time** (it
   runs at the first check after that time, then is spent).
4. **Who**: **The orchestrator**, **A project's lead** (choose the **Project**), or **A job**
   (choose where it runs, its role and engine).
5. **Body**: what to do, in markdown, as you would brief a colleague. **Preview** shows it.
6. **Create schedule**. It runs at its next due time; **Run now** runs it at once.

A poke schedule becomes one line of the target's next poke ("scheduled task evening-review is due
… read <file> and do what it says"); a job schedule starts a supervised job with the body as its
brief.

## Or keep it in a file

Put a markdown file in `~/.config/crowsnest/tasks/` (or the orchestrator directory's `tasks/`):

```markdown
---
every: 1d          # 15m, 60m, 4h, 1d, 3d, poke, change, or once (with at: 2026-12-24 09:00)
after: 17:00       # optional: not before this local time
as: job            # optional: start a job instead of telling the orchestrator
dir: ~/Work/site   # as: job only: where the job runs
role: builder      # as: job only
project: website   # optional: poke that project's lead, or file the job under it
---
# Link check

Run the site's link check and fix what is broken.
```

Files are re-read at every check: no restart. They show "from file" and read-only in the sheet;
the on/off switch still works. A file with the same name as an app schedule wins.

**A file that starts a job (`as: job`) or pokes a lead (`project:`) waits for you**: the sheet
shows it as **new or changed: review** with its text. Read it, then **Approve as it reads now**.
Any later edit asks again. This is because agents can write files, and a task file is a way to
start work unattended.

## Schedules your agents make

The orchestrator and project leads can schedule work themselves (a nightly check they offered, a
reminder for later), with the `schedule_*` tools or `crowsnest schedule`. Job agents cannot.

- **They run without asking you.** A new or changed agent schedule runs at once. crowsnest puts
  a notice in your Inbox ("the website lead made scheduled task …") showing every field and the
  body; there is nothing to answer. To stop one, switch it off, edit it or delete it in the sheet.
  (A schedule an agent made under v0.4.0 that still shows **waiting for your approval** stays
  held until you press **Approve as it reads now** or the agent edits it. One you denied, shown
  **not approved**, stays off whatever the agent does, until you approve it.)
- **Each row says who made it**: "by the orchestrator", "by the website lead".
- **Limits**: at most 10 per agent (the orchestrator is one, each lead another), none more often
  than hourly, no "with every poke" or "when something changes". A lead's schedules are its own
  project's, and its jobs run inside the project.
- **An agent touches only its own**: it may change (you get a notice), switch off or remove the
  schedules it made, never yours or your task files. Only you switch one back on: an agent's edit
  leaves a switched-off schedule off.
- **You may do anything to them**: switch off, edit or delete. The Journal records every agent's
  change.

## The daily digest

At the top of the sheet: switch **Daily digest** on and set its time. The orchestrator writes the
day's digest into the Inbox; **Past digests** lists earlier ones.

## What can go wrong

- **It never ran**: switched off? paused? awaiting review (a task file, or an agent's schedule from v0.4.0)? a one-off already
  spent? shadowed by a file of the same name? The row says.
- **It ran twice**: it cannot on one calendar day; a "with every poke" task rides on every poke by
  design.
- **The file is listed as a problem**: bad frontmatter, an unknown key, `every: 1w`, or an unknown
  project. The Journal has the reason.
