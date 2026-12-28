# Changelog

## v0.7.0

- **Close or archive a project safely.** Both are in a project's menu, header and Details. The sheet first shows what stops (lead, jobs, agents, running commands) and what is not saved anywhere else (uncommitted files, commits not pushed), in every checkout. Closing keeps files, branches and commits. You can also remove finished worktrees that hold nothing. If something will not stop, the project is not archived and the sheet says what is left.
- **Every row in the project tree has a menu.** Right-click, press Shift+F10 or use the **…** button on Orchestrator, a project, a worktree or another space. Before, only a project's row had one, with no button to show it was there.
- **The terminal opens as a popup** over the view you are on, from the header icon, the palette or **g t**. **×** hides it and leaves the shell running.
- **The tree no longer hides work.** Worktrees under a space you opened yourself are listed. A worktree whose agent has finished stays in view until you look at it. An archived project stays listed while something of it is still open. A worktree with several agents says how many.
- A project whose folder is gone can be archived.

## v0.6.1

- **Resume after sleep.** Keep the computer client running and it reconnects after wake, trying to reuse the same local ports. The host can now restore the pairing across restarts.
- **Send files to your computer.** Run `crow send report.pdf` in a host terminal. Approve the download on your computer to save it in Downloads. Files can be up to 256 MiB, and existing files are kept.
- **Name a preview.** Run `crow preview 5173 --name UI` inside a project. Its page shows a button for the forwarded port, even when the local port number differs.
- **Copy text to your computer.** Pipe text to `pbcopy` or `crow copy` and approve once or for the session. The host cannot read your clipboard.

After upgrading, choose **Connect → Switch computer** and run a fresh one-time command to update the computer client.

## v0.6.0

- **Connect your computer.** Copy a one-time command to pair macOS, Linux or Windows. The server embeds clients for x86-64 and Arm64 and uses its existing HTTPS port. A new pairing replaces the previous computer. The client reconnects after a network interruption.
- **Preview development servers locally.** Connect automatically forwards the host user's local TCP listeners from port 1024 up, excluding Crowsnest and port 5432 by default. Review exclusions on the host or turn automatic forwarding off. Sandbox previews stay opt-in.
- **Approve requests on your computer.** Open web links, use supported 1Password commands and approve SSH logins. Review activity and edit rules in the client. Host-bound SSH rules match the destination key, user and signing key. Sign-in stays on the connected computer.
- **Run experimental sandboxed workers on Linux**, including x86-64. Projects opt in individually.
- **Close a terminal tab** with **×** or press **Delete** on a focused tab. Confirm the folder before closing a shell with running commands.

## v0.5.8

- **Sandboxed workers (experimental, off by default, macOS):** a project can switch on running its Claude workers and its acceptance checks inside one Docker `sbx` VM, so an agent cannot install things on your Mac. Reviewers and leads still run on the Mac. It also needs a Linux crowsnest that this release does not ship: build it with `mise run build:linux` and point `CROWSNEST_SANDBOX_BINARY` at it. See [Sandboxes](docs/manual/concepts/sandboxes.md).
- Job agents are told to run commands bare, not redirected to a log file, which avoids permission prompts.
- **Update a job's branch from main without an agent:** the Review tab has **Update from main** when the branch is behind, and leads and the orchestrator have `job_manage update_from_main`. It merges in the job's own worktree, aborts on a conflict and names the files, and never pushes. A check that passed before the merge no longer counts and runs again; a review verdict stays about the commit the reviewer saw, and the tab says so.

## v0.5.7

- **Pages is in the navigation:** an icon in the top bar, and a button in the phone's bottom bar. Before, the list was only in the command palette.
- **A pull request's worktree shows under its project.** A job working in a herdr worktree of a project's repository now counts for that project's pages and Changes, though the job itself stays where it was filed.
- **A worktree crowsnest did not make is compared with the default branch**, so its Changes show the whole branch. "since the job started" is still a choice.
- **A worktree's page lists its jobs, their changes and the pages they published.**
- Fixed: the Pages project filter was too small to tap on an iPhone.
- You can put your projects in your own order: **Arrange** beside **Projects** in the tree gives each one Move up and Move down, and with a mouse you can drag a row. The order is saved and used by every project list, including the agents' `project_list`. New projects go to the end.
- New project lists your archived projects with an Unarchive button, and offers to unarchive when the folder you choose is one of theirs. A second project on an archived project's folder is now refused (it used to be made silently). The Projects page folds its archived list, with Unarchive there too.
- Dictation now tells ElevenLabs which words to expect (agent and project names, and the unusual words in what you typed and the agent said recently, and in job titles), so "Barreleye" is less likely to be heard as "barrel eye". Those words are sent to ElevenLabs with the recording, and ElevenLabs charges 20% more for transcriptions that carry them. Tested against a fake ElevenLabs only, not the real one.
- A project's lead can start a job in that project's own worktree folder without asking you. Other directories still ask.
- Leads now do only small changes inline, and hand another project's work to the orchestrator instead of starting jobs there.
- Unsent text in a message box is kept for that conversation (chat with the orchestrator, a lead or an agent, a job's message box, a question's note), across switching views or tabs and reloading. Sending clears it; it is dropped after two weeks. Attached files are not kept.
- Spoken replies stop as soon as you start dictating and stay quiet until what you said is sent or cancelled. The line that was cut off is not repeated; lines that arrived meanwhile play afterwards unless they are more than two minutes old.

## v0.5.6

### Fixed

- Phones no longer zoom: pinch, double-tap and the jump when a text field is focused are off (desktop browser zoom still works). Checked in code only, not on a real iPhone.
- On a phone the message box is full width, with the attach, camera, mic and send buttons in a row above it.

## v0.5.5

### Fixed

- **Speak mode no longer says a project lead's news twice.** When work the orchestrator handed to
  a project finished, both the lead and the orchestrator announced it. The orchestrator's line is
  now skipped where that lead is being spoken; with the lead's Speak switch off you still hear it
  from the orchestrator.

## v0.5.4

### Fixed

- **Holding Space to talk is one press.** On systems that report a held key's auto-repeat as the
  key coming up and going down again, the recording no longer flickers off and sends itself.

## v0.5.3

### Changed

- **Project actions are easy to find.** A project's header has **Archive project** and a **...**
  menu (Edit, Archive) beside New job, on every tab, and its Details tab ends with a **Project**
  card: Edit, Archive and, for an archived project holding no work, Delete, each with a line saying
  what it does. Archive is no longer in the lead's More menu.
- **Right-click** a project in the tree, or a job's row, for its actions (a desktop shortcut;
  everything stays reachable without it).
- **A stuck or failed lead shows Restart lead** beside Chat with lead.

## v0.5.2

### Fixed

- **The Name and voice dialog and the New agent sheet are padded** instead of squashed to the edges.
- **The Send button matches the height** of the attach and microphone buttons.

## v0.5.1

### Changed

- **Permission prompts are readable.** An agent waiting at a permission dialog shows the tool, the
  command or diff, any hook warning, the question and real Yes/No buttons, with the raw screen a
  tap away.
- **The speaking indicator is a toast** floating over the page instead of a strip that shifts it.
- **The footer is the copyright and version only**, no tagline.

### Fixed

- **An allowed land no longer fails in silence.** When you allowed an agent's request to merge
  and crowsnest refused it (the branch had a commit after its check), only the job's timeline
  said so; the question looked answered and the job sat where it was. Now the job says
  **Allowed, but not merged: <reason>** on its card and its Land card, the agent that asked is
  told, and you get a notice in the Inbox. The refusal itself stays: stale evidence never lands.
- **No land question that cannot work.** An agent asking to merge or push a branch whose check is
  stale, failed or still running is told why at once instead of the request reaching you; stale
  evidence is checked again first, and the agent asks once it passes.
- **Fresh evidence by itself.** When a finished job's branch (or one held for its review) gets a
  commit after its check, crowsnest runs the check again on its own, so the evidence is current
  by the time you are asked. Projects with check `none` are never checked; each commit is checked
  once, and after the check rounds' worth of failures in a row it waits for you.
- **Merged by hand settles the land question too.** A job whose branch was merged or
  fast-forwarded outside crowsnest also withdraws a land question still waiting in the Inbox.

## v0.5.0

### Added

- **Give an agent a name (optional).** **Name** on any agent's tab gives it a name, such as "Bob".
  Its tab and chat are then called that, and ⌘K finds it by that name. Bob's spoken lines open
  with "Bob here, …". When you mention Bob to the orchestrator, it is told who Bob is; if more
  than one agent has that name, it is told to ask which one you mean. The orchestrator and the
  leads can also get their own voice there, with **Preview**, when talk mode is on. With no name
  or voice set, nothing changes.
- **Leads that start with crowsnest.** A project's lead can be set to start **With crowsnest
  (always running)**: it starts when crowsnest starts and when the project is made. It is the
  default for new projects; existing projects keep their setting (Details → Edit).

### Changed

- **A new shell: one tree, one page.** The rail of views is gone. At the left is one tree: what
  needs you (pinned), the Orchestrator, then each project with its worktrees under it (idle ones
  folded), then the herdr Spaces crowsnest did not make. A row is a mark, a name and one short fact;
  no more tab chips, counts or "ready" badges. One loud mark means you: an orange diamond, on the
  row, its project and the top bar's count.
- **A project's page** is its herdr tabs, then Jobs, Instructions, Pages, Changes and Details
  (these replace its Settings sheet). A worktree has its own page at `/jobs/<id>`.
- **Now and Chat are gone.** `/` opens the orchestrator's page (Home), whose tab chats with the
  orchestrator as Chat did; old `/chat` links land there, or on the lead's project page.
- **Tabs say what they do.** A job's tab shows its job's title (short), not `builder j_137`, with
  its role and model as small badges; the job id and herdr's own name are in the tooltip. A lead's
  tab is **Lead**, the orchestrator's **Orchestrator**. A worktree's page names its project above
  its title, and the browser's tab says the project and what it is doing.
- **⌘K jumps anywhere.** Type part of a worktree's title, id or branch to open its page; an agent
  or shell by its name, its job, role or model to open it on its tab (Chat, ⌘↵ for Screen); and
  projects, jobs and pages as before.
- **+ Agent** on a project's, worktree's or other Space's page starts another agent there (pick
  its role and engine): it works in that folder with no worktree of its own and opens as a tab
  in that Space.
- **Two lead tabs in one project** are flagged on the tree (`2 leads`) and on the project's page,
  which offers to close the extra one (after a second press). crowsnest closes only a tab it can
  prove is not the lead's own: the lead is running, the tab is named lead, does not hold the
  lead's pane, and nothing in it is working.
- **Give a job by voice** moved from Now to the New job sheet.
- **On a phone** the bottom bar is Needs you · Projects · Orchestrator.
- **Terminal fills the window.** Terminal (top bar, or ⌘K) has no tree beside it.

### Fixed

- **Finished jobs no longer pile up as tabs.** A finished job with no worktree of its own, and a
  finished reviewer, has its agent stopped and its tab closed; the conversation stays on its page.

## v0.4.7

### Added

- **Projects shows your herdr Spaces.** The list follows herdr: its Spaces in herdr's order, each
  project with its tabs and each tab's agent state, the Spaces of a project's job worktrees under
  it, and the Spaces you opened yourself under **Other spaces**.
- **A job's or project's page shows its herdr tabs.** Each tab opens as what is in it: an agent's on
  **Chat**, with **Screen** for its live terminal (the choice is remembered on each device; a
  dialog opens it on Screen); a shell's as a terminal; a split one pane at a time.
- **+ Terminal** on a project's or job's page opens a shell tab in its folder, reusing an idle one
  crowsnest opened there.
- **Home.** The orchestrator's herdr Space is now called **Home** and has a page of its own
  (`/home`): its tabs, the orchestrator's on Chat, + Terminal in your home folder, and **Jobs** for
  the jobs in no project. **More → Terminal** opens Home's `terminal` tab. "Unfiled" is now "Home"
  throughout.
- **A project's page is its Space.** It opens on the lead's tab, whose Chat is the lead's chat
  (menu, Changes, Open in Claude, voice; Start lead while it is off). The header has **Jobs** (the
  board for the project) and **Settings**, a sheet with everything the page used to list.
- **Other spaces have a page, and Make a project.** A herdr Space you opened yourself opens on its
  own page with its tabs and + Terminal; crowsnest still never renames, moves or closes it. On a
  folder, its page offers **Make a project**: New project filled in from it, and the Space becomes
  the project's. A Claude you started yourself there gets Chat when its conversation's file is
  found, Screen otherwise.

- **Closed Spaces and Reopen.** A cancelled or failed job's herdr Space is closed a minute later,
  keeping its worktree and branch. The Review tab says it is read only and offers **Reopen**, which
  opens the same worktree again by its branch. Land and Discard reopen it themselves.

- **Tidy.** The board's **Tidy** (and the palette's) lists what finished jobs left behind: **Safe**
  worktrees and records go in one press; each item that **has work** says what it would lose
  ("1 commit not merged or pushed") and offers Close space, Changes, and a Discard that asks again.
  It replaces Worktrees still around.
- **Automatic tidying.** A job that finishes with no code changes has its worktree and Space
  removed a minute later (anything left in the worktree keeps it). Every night, the Spaces of
  finished jobs left open for more than a week are closed; their worktrees and branches stay.
- **Delete a project.** An archived project that holds no work (no unfinished job, open question,
  pending approval or worktree on disk) can be deleted from its Settings, with its jobs' records,
  schedules, pages, instructions and lead state. Its folder on disk is never touched. Until it holds
  no work, Settings says what is in the way.
- **Select on the board**: checkboxes on the cards, then **Close spaces**, **Archive** or
  **Discard** for several jobs at once. A bulk Discard leaves out every job that holds work.

### Changed

- **Agents is gone from More: Projects is the session.** Old links still work: a link to an agent
  opens its Space's page on its tab (Screen for "Open terminal"), a lead's chat link opens its
  project's page, and the herdr session terminal is the palette's **Session terminal** (`g a`).
- **e2e runs no longer rewrite the tracked screenshots.** `mise run e2e` writes its photographs to
  `web/test-results/screenshots`; `CROWSNEST_SCREENSHOTS=1 mise run e2e` (and the `screenshots*`
  tasks, which set it) re-take the ones in `web/screenshots`.
- **A job's page: Changes and Details.** Review (or Land) is now **Changes** and Overview is
  **Details**, beside the job's herdr tabs. **Conversation** is now **Chat** and **Terminal** is
  **Screen**, also in Agents.
- **herdr's words for an agent's state**: working, blocked or ready. "Lead idle" is now "Lead ready".

- **crowsnest removes a worktree only with proof it is the job's own.** It now marks each
  worktree it creates, and removes one (and deletes its branch) only when the mark, herdr and git
  all agree, the folder is inside herdr's worktrees folder, and no other job claims it. A restored
  database brings no marks. Worktrees made before this version are marked once, at upgrade, if
  their Space is open; any other job says "made before marks: remove it by hand". A builder that
  renamed its branch still lands, but its worktree is then removed by hand.

### Fixed

- **One lead, one pane, after herdr restarts.** herdr resumes Claude by itself after a restart,
  without the name crowsnest gave it, sometimes in another pane. crowsnest now finds it by its
  conversation and names it again instead of starting a second Claude on the same conversation.
  (Two lead tabs left over from before are yours to close by hand.)

## v0.4.6

### Added

- **Hold Space in the message box to talk.** A tap still types a space; holding it records, and
  letting go stops.

### Changed

- **The tab title starts with the host name** (`quark · crowsnest`), so tabs from different
  machines can be told apart.

### Fixed

- **Research and design jobs are not code-reviewed or offered to land.** A job whose branch
  changes nothing (no commits, or commits that add up to nothing) is done at once with "No code
  changes": no check, no reviewer of an empty diff, no "Review and land" item. Its Review tab says
  there is nothing to land and offers Close. Jobs with code are checked and reviewed as before.
- **A held job says why and what your choices are.** The job's page opens with "Waiting for you":
  the reason, then each choice and what it does; the tray's row says the same. A job that only
  waits for you to land another job is folded into that land item, which carries its urgency and
  names it. "Not checked" now reads "not tested (the project has no check command…)".

## v0.4.5

### Fixed

- **Land follows a branch the builder renamed.** A builder may rename `job/<n>-…` to `feature/…`
  (a repository can demand it), push it and open a pull request. The Review tab now follows the
  branch the worktree has checked out, so it no longer says the branch cannot be read, and Discard
  deletes the renamed branch. A branch already pushed to its upstream no longer offers **Merge**
  (it is for its pull request, and the card says so); Discard stays open and leaves the pushed copy.
  Still to do: a per-project branch prefix, and showing the pull request on hosts other than GitHub.

## v0.4.3

### Added

- **A highlight colour per instance.** Pick one in Settings → Account (or set `--color` /
  `CROWSNEST_COLOR` to `#rrggbb`). The instance name in the header becomes a badge in that colour,
  and the tab icon gets a ring of it, so quark's tabs and bedev's tell apart at a glance.

### Fixed

- The agent panel's **Open j_N** link is a full 44 px tap target on a phone.

## v0.4.2

### Changed

- **The Jobs view's project picker is a dropdown.** With many projects the row of chips scrolled
  sideways and hid most of them. Each option still shows its live counts, and the badge for jobs
  that need you sits beside the dropdown.
- **The Projects list is quieter.** Each row has one bigger **Chat** button. Stop lead is gone from
  the list; Chat still offers Start lead when the lead is off.
- **The lead card has fewer buttons.** The main row is Chat with lead (or Start lead), Open in
  Claude, Terminal and Changes. A **More** menu holds Poke now, Restart, New conversation, Stop lead
  and **Archive project**. Unarchive stays in the project header.
- **Leads and the orchestrator work inline more readily.** Their instructions now say that a small
  or medium change, or one you ask them to make themselves, is made in their own checkout, with no
  child job or worktree. They run only the tests for what they touch, and the full suite once at the
  end. When you explicitly waive checks, tests or review for a while, they do as you say for that
  long and report once what they skipped. The absolute rules still hold.

### Added

- **Stop an agent from the Agents view.** The agent panel now names how each agent is stopped: a
  job's agent by **Cancel job**, a lead from its project, the orchestrator from Chat. Any other agent
  (one you started by hand, or one left behind) gets **End agent**, which asks it to exit and leaves
  its pane at a shell (`POST /api/v1/agents/{target}/end`). The panel's ✕ is now labelled "Close
  panel", because it only closes the panel and never stopped anything.

### Fixed

- **Deleting a page no longer fails with "Cannot read properties of null".** Any call that answers
  204 No Content broke the same way; deleting an attachment did too.

## v0.4.1

### Changed

- **Schedules your agents make run without asking you.** You answered "No approval", but v0.4.0
  held every new or changed agent schedule for your approval. Now one runs at once; crowsnest puts
  a notice in your Inbox (every field and the body, nothing to answer) and the Journal records it.
  The limits stay: at most 10 per agent, none more often than hourly, a lead only in its own
  project, an agent only touching its own. You can still switch off, edit or delete any of them,
  and an agent's edit never switches a switched-off schedule back on. A schedule still **waiting
  for your approval** from v0.4.0 stays held until you approve it in the sheet or the agent edits it.
  One you denied stays off whatever the agent does, until you approve it in the sheet.

### Fixed

- **An agent's guidance write can no longer look like yours.** Who wrote a revision is now saved
  with the text in one transaction (migration 0026 moves the 0.4.0 records over), so a failed save
  never leaves an agent's rule live as if you had written it. If crowsnest cannot post the notice
  of a write, `guidance_edit` tells the agent to tell you itself. Writes to one layer are
  serialised, so your save and an agent's edit landing together never lose either. The words an
  agent quotes as yours show literally in the notice, in a code block, so they cannot dress up as
  crowsnest's own text or an approval link.

## v0.4.0

### Added

- **A chat puts the cursor in its message box.** Opening or switching to the orchestrator's,
  a lead's or a job's chat, or an agent's Conversation in Fleet, focuses the box, so you can type
  at once, clicking its tab included. Not while you are typing in another field or a dialog is
  open, nor when you reached the tab with ← → (they keep moving between tabs), and never on a
  touch screen, where it would pop the keyboard up unasked. With the cursor in the box, keys type: plain Space types a space (talk with ⌥Space, or
  Ctrl+Space) and one-key shortcuts such as `g j` and `?` wait until you leave the box. Escape in
  an empty box leaves it.
- **Leads unstick their own jobs.** A project's lead can cancel one of its project's jobs, close
  one held after its review or check, run a review that could not run again (with another reviewer
  engine if it likes; one that objected stays yours) or run crowsnest's check again: `job_manage`, or `crowsnest job manage j_N <action>
  --reason …`. The orchestrator can do the same for any job; a job's own agent cannot. None of
  this lands anything: closing a job whose work is not merged cancels it and keeps its worktree
  and branch for you. Each action is on the job's timeline with who did it and why.
- **The orchestrator and project leads can schedule work themselves.** New MCP tools
  `schedule_list`, `schedule_create`, `schedule_update`, `schedule_disable` and `schedule_delete`
  (and `crowsnest schedule list|add|edit|off|rm`) let them add recurring or one-off work: a poke
  to themselves, or a crowsnest job. Job agents get nothing; who is calling comes from the agent's
  token, never from a parameter.
- **You approve each one.** A new or changed agent schedule does not run until you approve it,
  from the question in your Inbox (it shows every field and the body) or from the Schedule sheet.
  Deny, an approve with a note, or no answer leaves it off. The sheet shows who made each schedule
  ("by the website lead") and "waiting for your approval"; the Journal records every change.
- **Limits**: at most 10 per agent (the orchestrator is one, each lead another), none more often
  than hourly, and no "with every poke" or "when something changes". A lead schedules only for its
  own project, and its jobs run inside it. An agent changes, switches off or removes only its own
  schedules, never yours or your task files; only you switch one back on.
- **One-off schedules**: **Once, at a date and time** in the Schedule form, `every: once` with
  `at: 2026-12-24 09:00` in a task file. It runs at the first check after that time, then is spent.

### Fixed

- **Work you merged by hand is noticed.** A job whose branch is already in its base (you merged
  it yourself) stopped asking for review, a check or a land only when you discarded it; Land even
  said "nothing to merge (discard it)" beside "Review objects". Within a few minutes crowsnest now
  records it merged and tears it down, deleting the branch only as git agrees it is merged and
  never removing a worktree with uncommitted or untracked files.
- **A cancelled or failed reviewer no longer lands on you straight away.** crowsnest starts
  another reviewer once by itself; if that one is lost too, the job's lead gets it first, for 30
  minutes, without buzzing your phone (Now lists it as "With its lead until …"). Unresolved by
  then, or with no lead running, it is yours, and you are told once.
- **A brief typed but never submitted is caught.** When herdr typed the text and no turn started,
  crowsnest called it sent. Now it looks at the input box: its own text still sitting there gets
  one more Enter; if even that does not start a turn, the job's timeline says **Not submitted**
  and you are notified (for a brief, review findings and your review comments; an answer shows
  as not delivered in the Inbox).
- **Guidance for agents, and standing instructions you can give by talking.** Tell the
  orchestrator or a project's lead "from now on, …" and it saves the rule with `guidance_edit`:
  in its own **standing instructions**, which it gets at every start (they survive a restart, a
  new conversation and a compaction), or in the project's guidance. Every agent reads its
  project's guidance with `guidance_get` or `crowsnest guidance`. Job agents only read; a lead
  writes only its own rules and its own project's; global and role layers stay yours.
  crowsnest cannot verify you said it: every agent write needs your words quoted, lands in your
  inbox as a notice with the diff, is journalled (**Guidance**), and History marks who wrote
  each revision. Settings → Instructions has a new **Standing agents** group to view, edit and
  clear them.

## v0.3.4

### Added

- **Terminal, under More: a plain shell.** `g` then `t`, or More → **Terminal**, opens your login
  shell on this machine, as you, starting in your home directory. It is not an agent's pane and
  not the herdr session terminal (that stays in Agents). It lives in a herdr workspace called
  **Terminal**, so a reload or a phone dropping its connection puts you back in the same shell;
  `exit` ends it and the next open starts a fresh one. It goes through the same socket and checks
  as every other terminal (session, Origin, the cap), carries none of crowsnest's secrets or agent
  tokens, and `--demo` still runs no shell. `/terminal` used to redirect to the session terminal;
  that is `/agents?session=true`.

- **Chat with a lead from the Projects list.** Each project's row has a chat button beside Start
  or Stop lead. It opens Chat with that lead, as **Chat with lead** on the project page does, and a
  tap on it does not open the project. A lead that is off shows "<project>'s lead is off" in Chat,
  with **Start lead**. An archived project's row has no chat button, as it has no Start.
- **The ElevenLabs key can be set in Settings → Voice.** Paste it and press Test and save: crowsnest
  checks it with ElevenLabs, keeps it only if it is accepted, and talk mode is on at once, with no
  restart. Test and replace swaps it; Remove turns talk mode off. Every open browser follows.
- The key is write-only. No request returns it, the page never shows it again, and the log never
  names it. It is kept on the server in `<data-dir>/<session>.elevenlabs-key` (mode 0600), not in
  the database, so backups do not include it. Agents run as the same user and could read the file.
- A key given by `ELEVENLABS_API_KEY`, `--elevenlabs-api-key-file`, the flag or the config file
  still wins; Settings shows where it comes from, read-only. The ElevenLabs URL cannot be changed
  from the app. A `--demo` instance takes no key, except from a local fake.
- The doctor reports a key set in Settings, and `--deep` checks it.
- **The command palette opens a lead's chat directly.** Type `chat website` (or `website chat`)
  and press Enter on **Chat with Website's lead**; the row shows whether the lead is running.
  `chat` alone offers the orchestrator's Chat first. The rows appear only when you type.

### Fixed

- **The Jobs board no longer jumps while jobs work.** In progress lists the newest job first, and
  needs-you and stuck lists needs-you first, then the oldest job. Neither order follows activity,
  so a card stays put until its job changes section. Before, each tool call of any agent could
  swap the rows. A project's own board gets the same fix.
- A card's "doing now" line is always one line, cut with an ellipsis, so a line that changes length
  no longer moves the cards below it.
- "Doing now" is the progress the agent last reported. It is no longer replaced by the last tool
  call after five quiet minutes, and a job that has reported nothing yet shows its last real tool
  call, never plumbing such as `ToolSearch: select:mcp__crowsnest__…`.
- An agent started on a busy machine no longer fails because its pane's shell is slow to start.
  Until the shell draws its prompt, herdr will not type a command line over 1024 bytes ("the
  terminal is in canonical mode", `agent_start_input_failed`), and a Codex job's line is longer.
  Jobs, reviewers, leads and the orchestrator now retry that refusal for up to a minute. If the
  prompt never comes, the start fails and says so.

## v0.3.3

**Antigravity (`agy`), Google's agent, is a third engine.** Reviewed by nobody but its builder.

### Added

- A job, a reviewer, a project's default engine, a scheduled job and `--engine` can be **agy**,
  the Antigravity CLI. It replaced Gemini CLI for personal and Google AI Pro/Ultra accounts.
  `--engine auto` never picks it.
- An agy job gets crowsnest's hooks from a folder of its own, passed to agy with `--add-dir`.
  Nothing is written into the repository or `~/.gemini`. Through them it gets the stop guarantee
  (an undeclared stop is answered "continue"), the guard, and the job's context at session start.
  Its folder is trusted for that session only, and agy's feedback survey is off for it.
- An agy job reports through the `crowsnest job` commands in its shell, not MCP tools. An
  interactive agy loads MCP servers only from your global agy config, which crowsnest does not
  change. The job's hook approves exactly those commands, so reporting never waits at a prompt.
- Restart works for an agy job. agy starts again on the same conversation and is told to re-read
  its rewritten brief.
- The doctor and the System page show agy's version and whether it is signed in. The sign-in state
  comes from agy's own last log: agy has no status command, and asking a signed-out agy anything
  opens Google's sign-in.
- The engines page compares all three engines.
- `mise run test:agy`: a real-agy suite. It skips when agy is missing or not signed in.
- **agy's own permission prompt reaches you.** agy has no hook for it, so crowsnest reads an agy
  job's screen. At the prompt ("Allow creation of this file?") the job needs you, and you are told
  once each time it asks. When the prompt goes, the job is back to running. The card, and the
  decision screen, say what agy asks, about which file or command and why. They offer **allow
  once** and **deny**, each sending agy's own digit for that option.
- **The answer that widens agy's permissions stays in the terminal.** "Yes, and always allow
  non-workspace access" is never offered from the browser, and the server refuses any other key
  press to agy's prompt. A prompt crowsnest cannot read surely (no single cursor, an option it does
  not know) gets no buttons at all.
- agy's folder-trust question is recognised as one (Trust / Don't trust), should an agy started
  outside a job draw it.
- **A repository's own `.agents/` runs only once you allow it.** A crowsnest agy job trusts its
  folder for the session, so agy's own trust question never comes. The repository's `.agents/`
  would then run at once: its hooks, its plugins, and their MCP servers. An agy job therefore does
  not start in a folder whose agy configuration you have not allowed as it is now, as for Codex's
  `.codex/`. That configuration is every `.agents/` from the job's folder up to the repository
  root, with what a `plugins.json` names. Allow it on the project page (**Allow it for agy jobs**),
  or by trusting the folder while its files are listed. Any later change stops the next agy job.
  The files are listed among what runs when an agent starts, and `GEMINI.md` among the
  instructions.

### Fixed

- A job whose agent was refused at launch (the `.codex/` or `.agents/` gate) is left waiting for
  you. Before, the supervisor took the missing agent for one that had exited. It "restarted" it,
  replaced the reason with "Restarting the agent", and failed the job after three refusals.

### Not available on agy (stated in the app)

- Approvals by hook. The browser answers agy's own prompt from its screen, allow once or deny only.
- Spend, answer receipts, and usage-limit and spinning detection.
- Compact and model switch in Rescue, and a model list. An agy job runs on agy's own default model
  unless the API names one.

### Not verified

- Seen live on agy 1.5.21: done, a refused stop, restart on the same conversation, and the guard.
  Not seen: a usage limit, `/compact`, `ask --wait` held for a long answer, or an agy orchestrator.
- A protocol command with shell syntax in it (a `;` in a result, say) is left to agy's own policy,
  which may ask. That was not seen happen.
- agy's permission prompt was seen live only for a file created outside the workspace. Other
  shapes (an edit, a command agy's auto mode will not run) were not drawn: `rm` outside the
  workspace and writes under `/private/tmp` ran without asking. A differently worded prompt is
  offered no buttons unless its options read as allow once, deny or a widening answer.
- Deny from the card was seen in a private tmux, not in a job: it ends agy's turn. The job then
  sits until you message it, and is nudged once idle.
- The `.agents/` gate was seen live holding a repository hook and letting it run once allowed. A
  plugin's MCP server, `plugins.json` entries and `inherits`, and a subfolder's `.agents/` are
  covered by unit tests and seen by hand in agy, not through a crowsnest job.
- The project page's agy banner is unit-tested, not exercised in a browser end to end.

## v0.3.2

**Four faults from the first day on v0.3.1.** Reviewed by nobody but their builder.

### Fixed

- A restart could fail because Claude Code was waiting at its "Feedback drafts" dialog. crowsnest
  now answers **Not now** when its own restart or stop brought the dialog up, and carries on. It
  never sends feedback. If you exit Claude yourself, the dialog is left for you.
- An agent that will not exit now stays **Needs terminal**, with the reason. Before, it went back
  to Idle after two seconds and messages were typed into whatever it was showing. Nothing is typed
  there until Claude is back at its input box. When Claude exits, crowsnest restarts it. Restart
  no longer types `/exit` into a dialog.
- A silent or idle job sends one alert each time it goes quiet, not one every 10 seconds.
- A lead or the orchestrator is no longer compacted over and over when compacting leaves it above
  the limit. The next one waits until the context has grown by half the limit. A second
  compaction never starts while one may still be running, and that includes **Compact now**.
- A failed or cancelled job now says that its agent, worktree and branch are still there, with a
  **Review or discard** button. crowsnest still never removes unfinished work by itself.

### Not verified

- No real Claude has been seen getting past the feedback dialog. The fix is tested with a made-up
  screen in the shape of a real one.

## v0.3.1

**Pages, a tidier herdr session, and an upgrade that no longer strands running agents.**

### Upgrading

- From v0.3.0 or earlier, upgrade with no job mid-run. Agents started by the old version keep
  running, but their hooks point at a folder the upgrade deletes; restart them afterwards. From
  v0.3.1 on, this no longer happens.
- Leads and the orchestrator restart once, when idle, on the same conversation.

### Not verified

- Nothing here has been reviewed by anyone but its builder.
- No real Claude or Codex agent has published a page. Real Safari, a phone, and printing a page
  are untested.
- A sandboxed HTML page in Safari sends the session cookie with requests for its own files. The
  page cannot read it and the route ignores it. Whether a page can send its own content out over
  WebRTC is untested: do not type a secret into a page.
- The cause of the app sliding off the bottom was not reproduced; the fix covers the ways found.

### Fixed

- The whole app could slide up and leave a blank band under it. The frame now clips its own
  overflow, and with a mouse the document is put straight back if anything outside the frame
  scrolls it.
- Agents' hooks and tools pointed at crowsnest's versioned Homebrew folder, which an upgrade
  deletes, so `brew upgrade` while agents were running left their stop hook, approvals and tools
  pointing at nothing. They now use the stable path (`/opt/homebrew/bin/crowsnest`). This takes
  effect for agents started after the upgrade: **upgrade from v0.3.0 or earlier with no job
  running.**

### Changed

- The herdr session has the same shape as the app: `orchestrator`, unfiled jobs, then each project
  followed by its work. A project has one workspace with its name and its lead in the tab `lead`
  (no more `lead <slug>`). A job's workspace is named for the work instead of `job-3`, and its tabs
  for who is in them (`builder j_3`). An existing session is renamed and reordered on start without
  stopping anything. Names and places you change stay, and your own workspaces are never touched.
- Agents groups the same way, with the same names, and a project's page lists its terminals.
- crowsnest refuses API requests that the browser says come from another site.
- In a diff, the changed words in a line are easier to read in light mode.
- crowsnest refuses to load inside a frame, except for HTML pages. Before, it was hidden from a
  frame, but the request was still handled.
- An agent that attaches a named pipe is told it is not a regular file. Before, crowsnest waited
  for something to write to the pipe.

### New

- **Pages**: an agent can publish a report, a comparison, a mock-up or a patch for you to read on
  any device (`crowsnest publish`, or the `publish` tool). Markdown pages have tables, pictures,
  highlighted code, Mermaid diagrams and real diffs, and can show their job's live changes. HTML
  pages run in a sandbox with no network and no access to crowsnest. Publishing again makes a new
  version, and pages outlive the worktree. They are on the job, its project, Since you left, the
  palette and the new Pages view. Push notifications for them are off unless you turn them on.
- Agents are told to ask you questions through crowsnest only, even if their other instructions
  name another tool. Running leads and the orchestrator restart on the same conversation, when
  idle, to pick this up (as for any change to their instructions).

## v0.3.0

**The first week of real use.** Everything here came from Jeff using v0.2.0 for a day: what broke,
what was confusing, and what a tool you rely on all day needs (it starts by itself, and it updates
itself).

### Upgrading from v0.2.0

- v0.2.0 has neither the Update button nor the restart, so this one update is by hand: `brew
  update && brew upgrade --cask crowsnest`, or `crowsnest update`, then stop and start crowsnest.
  Agents keep running in herdr across it. From v0.3.0 on, the button does it.
- If you relied on `crowsnest heavy` using another `heavy` on PATH, set `CROWSNEST_HEAVY_DEFER=1`.
- Scripts that read `crowsnest update --check`: a newer release is now exit 4, not 0.

### Not verified

- **A real update from the button**, and the restart on a real installation with agents running:
  both are proven with a faked release only, since no newer release existed to update to. Do the
  first one on a machine where you can start crowsnest by hand.
- **`crowsnest service` under real launchd or systemd.** Tested with fakes; the unit files have
  not been loaded by either. On Linux, turn lingering on (`loginctl enable-linger`), or logging
  out ends herdr and every agent.
- Push to talk from any view with a real microphone and a real keyboard: another app that owns
  Option+Space system-wide would take the key first.
- None of this release's code was read by a reviewer other than its builder.

### Fixed

- A Codex approval left unanswered for about 20 seconds turned into a raw "Terminal dialog" item.
  It now stays an approval until you answer it or Codex stops waiting. Codex shows its own dialog
  only after crowsnest's hook lets go, so crowsnest no longer takes "no dialog" to mean "answered".
- Approvals rate `crowsnest heavy -- <command>` by the command it runs. Before, every wrapped build
  was elevated because crowsnest was "not on the list of harmless commands". The guard reads the
  wrapped command too.
- With crowsnest open in two tabs or windows of one browser, a spoken reply played in both,
  slightly out of sync. Now one of them speaks it. Two devices still both speak.
- Switches were close to invisible on dark themes: the knob was the colour of the track.
- Settings showed "Publish to your tailnet" twice, and the second one read Off while publishing.
  The card is the one control.
- Now no longer shows an empty "Unfiled" row; it appears when there is unfiled work today.
- Voice settings: the default voice is labelled "Instance voice", so it does not read as a second
  place to choose the orchestrator's voice.

### Changed

- `crowsnest heavy` no longer hands commands to another `heavy` it finds on PATH; it uses its own
  slots. Set `CROWSNEST_HEAVY_DEFER=1` to get the old behaviour.
- `crowsnest update --check` exits 4 when a newer release exists (it was 0); 0 means up to date.
- The command for a Homebrew install is now `brew update && brew upgrade --cask crowsnest`, because
  `brew upgrade` alone can miss a release on its first day.

### New

- **Talk to the orchestrator from any view**: hold Option+Space (Ctrl+Space off a Mac), speak, let
  go. It works while you type and in a terminal. In Chat the keys still talk to the conversation on
  screen. Needs an ElevenLabs key.
- Appearance: "Keep terminals dark, even in light mode" (per browser, off by default).
- A notice in the header when a newer crowsnest exists, and an Updates card on System. **Update and
  restart** installs the release, after verifying it, and the page reconnects to the new version.
  It needs no service manager: crowsnest starts its new version itself. A Homebrew install shows
  its command instead; containers and development builds say how they are updated. You can hide
  the notice until the next release.
- "Check now" on the card and "Check for updates" in the command palette.
- `crowsnest upgrade` is the same as `crowsnest update`. After an update it says if the running
  crowsnest is still the old version. `crowsnest doctor` shows the version and any newer release.
- `crowsnest service install` starts crowsnest at login and after a crash, as your own user
  (launchd on macOS, systemd on Linux). It copies `PATH` and a few other settings from your shell,
  never a secret. `status`, `start`, `stop`, `restart`, `logs` and `uninstall` go with it, and
  doctor and the System page show whether crowsnest runs as a service.

## v0.2.0

**Run several projects from your phone, and land the work.** v0.1 gave you jobs, a chat with the
orchestrator and a terminal. v0.2 is built around one question: what needs me?

### New

- **Now**, the new home: what waits on you, one row per project, what happened since you left, and
  a box to give a job.
- **One queue** for questions, approvals, terminal dialogs, stuck or failed jobs, and work ready to
  land, with the same labels everywhere. Snooze an item for ten minutes on every device, with Undo.
- **Decisions on one screen**: the question, what the agent wrote, what each choice does, and the
  buttons in thumb reach. It moves on by itself, and a stray second tap cannot answer the next one.
- **Approvals you can read**: the command, or the edit as a diff, with a risk level and why.
  Dangerous calls ask twice. Rules can allow routine ones for a project.
- **Projects and leads**: add a repository with a folder picker. Its standing lead plans, gives
  work to agents, and brings you what it could not settle.
- **Review and land**: a diff viewer made for a phone, line comments sent back as one message, then
  merge, open a pull request or discard. crowsnest runs the project's check itself; "Accepted"
  means it passed on that commit. A merge lands only the commit you confirmed.
- **Rescue without a terminal**: a stuck agent's last words and a reply box come first. A failed
  job can be given again.
- **Give a job from anywhere**: "+" on a phone, `@project …` in the command palette, or hold to
  talk (needs an ElevenLabs key). What you are writing is kept until you give it or close the tab.
- **Limits**: spend per job and per day, budgets and ceilings, how many agents run at once, a pause
  switch and do not disturb.
- **In the app**: Settings, first-run setup, the manual, and five themes, each light and dark.
- **Also**: attachments, scheduled jobs, layered instructions, optional Tailscale sign-in and
  publishing, `crowsnest backup`, `restore` and `doctor`, and `crowsnest --demo --no-auth`.

### Upgrading from v0.1.0

- **The database moves forward** (schema 9 to 23) at the first start. crowsnest copies it first
  (`pre-migration-….db`, the newest three are kept, without sessions or tokens). v0.1.0 cannot use
  the upgraded database: to go back, use a copy, never the live file.
- **Docker Compose:** the new `deploy/compose.yaml` has the password file commented out. If
  `crowsnest.env` sets `CROWSNEST_USERNAME`, keep your `CROWSNEST_PASSWORD_FILE` and `secrets`
  entries, the top-level one too, or crowsnest will not start.
- **No flag was removed or renamed.** Settings saved in the app override the config file;
  environment variables and flags override both. With no login set, crowsnest now starts locked
  and prints a one-time setup link instead of refusing to start.
- **Jobs finished in v0.1.0** have no recorded base branch, so Land will not merge them.
- **Restoring a backup** signs everyone out: tokens, push subscriptions and machine connections
  must be set up again.

These are **on by default** now. Each can be changed in Settings or with the flag:

| What | Default | Flag |
|---|---|---|
| An agent reviews each isolated builder job (adds cost) | on | `--review=off` |
| Check rounds that go back to the agent; check timeout | 3; 30 minutes | `--check-rounds`, `--check-timeout` |
| Jobs running at once | a quarter of the cores, at least 2 | `--max-running-jobs` |
| New starts wait while the machine is busy; heavy commands at once | load 2 per core; 2 | `--load-hold`, `--heavy-slots` |
| Settled jobs archived, then **deleted** | after 14 days, 180 days | `--archive-after-days=0`, `--delete-after-days=0` |
| Standing agents restart when their instructions change | on | `--no-instruction-restart` |
| Codex is used when Claude is not signed in | `auto` | `--engine` |
| Your Tailscale name is accepted as a host | on | `--no-tailscale-detect` |
| A browser opens at start, from a desktop terminal only | `auto` | `--open=never` |

Automatic backups are **off** (`--backup-every`). So are budgets, spending ceilings, the daily
digest, and viewing every file before landing. A terminal reaches saved SSH machines only with
`--terminal-machines`.

Scripts: running counts no longer include queued jobs, approval summaries are text for people
rather than identifiers, and job creation accepts an `Idempotency-Key`.

### Not verified

- A real phone: everything phone-sized was tested in desktop WebKit and Chromium.
- A real `tailscale serve`: only a faked one.
- Linux beyond CI.

### Known limits

- **Codex jobs** have no answer receipts, no usage-limit or spinning detection, no cost estimate
  (tokens only), and no compact or model switch. A changed instruction cannot restart one from
  crowsnest. File edits are held while the worktree is checked but not otherwise inspected. Heavy
  commands in the sandbox do not wait for a slot. The sandbox's network is off: anything that needs
  it asks you first.
- **Retries:** giving the same job twice makes one job only while crowsnest keeps running and
  remembers the request. After a restart, a retry can make a second job.
- **Chat and job messages** show no offline notice, and may send by themselves once you are back
  online. So can a change to a setting.
- **Hidden text:** crowsnest hides its own bracketed messages and reviewers' verdict lines in what
  agents write, and can hide ordinary text that looks like them. The terminal shows all of it.
- **After you allow a call**, its dialog can appear as "Blocking" for under a second.
- **If git cannot sign** a merge commit, Land says so and changes nothing. crowsnest never turns
  signing off in your repositories.
- **An agent CLI installed through mise:** if mise asks whether to trust a folder's config when
  the agent starts, crowsnest shows that the agent is waiting at a prompt and types nothing. Answer
  it once in the terminal.
- **A repository inside a folder Claude already trusts** is shown as trusted on its project page,
  though Claude still asks once for it. The trust card with its buttons appears when it does.

## v0.1.0

The first release: jobs that cannot stop silently, the orchestrator and Chat, questions, live
terminals, push notifications and talk mode.
