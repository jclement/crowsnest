# Use the terminal views

Most of the time you will not need a terminal: answers, rescue and landing all have buttons. When
you do, there are three kinds, and all are real: what you type reaches the agent, or your shell.

## The three terminals

| | What it is | Where |
|---|---|---|
| **Terminal** | A shell tab in **Home**, as you, starting in your home directory: for anything that is not an agent's | Header terminal icon, **Terminal** in the command palette, `g` then `t`, or **+ Terminal** on Home |
| **Session terminal** | herdr's own TUI for the whole session: every workspace, tab and pane, exactly as `herdr --session crowsnest` shows it | The palette's **Session terminal**; `g` then `a`; [open it](app:/agents?session=true) |
| **A pane's terminal** | One pane only (an agent's, or a plain shell), sized to fit your screen | A Space's agent tab (Home, a project's, a job's) → **Screen**, or a shell's tab; **Open terminal** on a stuck card |

Closing a browser tab only closes that client: never the herdr server, never an agent.

## When you use which

- **Terminal**: when you just want a shell: look at a file, run `git status`, restart something,
  start a program by hand. It is the shell you would get from your own terminal app.
- **A pane's terminal**: to answer something only the screen shows (a login, a form), to look at
  a stuck agent, to type a slash command, or to clear a half-typed draft in its input box.
- **The session terminal**: to work with herdr itself: move between workspaces, open a new tab,
  start a shell, see everything at once. It is the same TUI you use on your desktop.

## How

1. Open the job, press its agent's tab and then **Screen** (or **Open terminal** / **Open the terminal**).
2. Click or tap into it and type. The status line says **connected**, **reconnecting** (with a
   countdown and **Retry now**), or **Ended** with the reason and **Reconnect**.
3. On a phone or touch screen, the key bar under it supplies what the on-screen keyboard lacks: on
   a narrow screen two rows, **Esc**, **Tab**, a sticky **Ctrl** (the next character is sent as
   its control code), arrows and **Enter**; then **^C**, **Paste**, **Copy** (the selection, or the
   visible screen when nothing is selected), and **A−** / **A+** for the font size (remembered).

**Projects** is the session as crowsnest shows it: Home, each project's Space with its jobs'
Spaces, and Other spaces, each with its tabs. Open a Space for its tabs: an agent's on **Chat** or
**Screen**. (The Agents view is gone: its links open the agent's Space page.) A project's page shows its herdr tabs at the top: an agent's opens on Chat, a shell's as
a terminal. **+ Terminal** at the end of the tabs opens a shell tab in that folder (a job's
worktree, or the project's folder); an idle one crowsnest opened before is reused, so pressing it
twice does not pile up tabs. If something is running in it, the next is `terminal 2`. `/` filters it. Plain
shell panes can be opened too. (It was two views, Fleet and Terminal; their old links land here.)

## Close a terminal tab

Click **×** beside a tab opened with **+ Terminal**, or focus its tab and press **Delete**.
You can also right-click the space in Projects or tap **…** and choose **Close terminal**.
Check the folder and confirm **Close terminal**. This closes the shell for everyone in that
Space. Running commands may stop, including a development server. **Cancel** keeps it running.

Closing the selected tab moves you to the next tab, or the previous one at the end of the row.
Closing a background tab leaves your selection alone. The button is hidden for agent tabs,
split tabs, tabs opened outside Crowsnest, and the last tab in a Space.

## Keys to know

- `⌘K` opens the command palette even inside a terminal. `Ctrl K` does not: it belongs to the
  shell (kill-line).
- The `g` shortcuts and `?` do nothing while a terminal has focus.
- A right click stays in the terminal (for the shell's own menu or selection), not the page menu.

## The shell in Home keeps going

The terminal icon opens a popup over your current page. Click the icon again, use **×** in
the popup header, or go Back to return to the same page. The Crowsnest logo takes you Home.
While typing in the terminal, **Esc** goes to the shell, so it still works in terminal editors.

Hiding the popup leaves the shell running. Reopen the popup to continue in the same shell,
even while a command is running. The shell also appears as a tab in **Home**, the orchestrator's
Space. To end it, close that tab or type `exit`.

With the orchestrator off there is no Home: Terminal is then a shell in a herdr workspace of its
own, called **Terminal**, as before.

It gets your own shell with the environment of the herdr session, which crowsnest strips of its
own secrets (the password, the ElevenLabs key, the notify URL) when it starts herdr, and no agent
token. A herdr session you started yourself keeps whatever its shell had. In `--demo` there is no
shell at all: Terminal opens the same toy as every demo terminal.

## One browser at a time

One browser controls a pane at a time. Opening it elsewhere takes it over; the first browser says
so ("Ended: terminal attach taken over") and offers **Reconnect**.

## What can go wrong

- **Paste does nothing**: the clipboard needs a secure context (HTTPS or localhost); otherwise a
  toast says to long-press and paste.
- **Characters look wrong**: the terminals use the JetBrains Mono Nerd Font if installed, else
  bundled fonts that load as glyphs appear; give them a second.
- **The session terminal shows machines you did not expect**: herdr's TUI shows every machine your
  herdr config names. crowsnest starts it with its own state directory unless
  `--terminal-machines` is set.
- **A 44-column phone terminal is cramped**: rotate to landscape (one row of keys), or use the
  Rescue buttons instead ([Rescue a stuck agent](rescue.md)).

[Open Terminal](app:/terminal) · [Open the session terminal](app:/agents?session=true).
