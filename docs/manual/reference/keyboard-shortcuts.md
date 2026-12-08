# Keyboard shortcuts

<!-- Generated from web/src/lib/shortcuts.ts, the table the app's own shortcuts sheet shows. Do not edit by hand: run `UPDATE_MANUAL=1 npx vitest run src/manual`. -->

Press `?` anywhere in the app (outside a text field or terminal) for this list as a sheet: [Open the shortcuts sheet](app:sheet/shortcuts). Two keys written "`g` then `j`" are a sequence: press `g`, then the second key within a second and a half.

The `g` sequences and `?` do nothing while you type in a field or a terminal, so they never steal a letter from a shell or a message.

## Anywhere

| On a Mac | Elsewhere | What it does |
|---|---|---|
| `⌘ K` | `Ctrl K` | Command palette (also from inside a terminal) (elsewhere: Command palette (not inside a terminal, where Ctrl K is the shell's)) |
| `⌥ Space` | `Ctrl Space` | Hold to talk to the orchestrator, let go to send (also while typing or in a terminal; in Chat, to the conversation on screen). Needs voice |
| `?` | `?` | Keyboard shortcuts (this sheet), with the way into the manual |
| `T` | `T` | Next theme (Settings → Appearance has them all) |
| `g` then `h` | `g` then `h` | Go to Now |
| `g` then `j` | `g` then `j` | Go to Jobs |
| `g` then `p` | `g` then `p` | Go to Projects |
| `g` then `c` | `g` then `c` | Go to Chat |
| `g` then `i` | `g` then `i` | Go to Inbox |
| `g` then `r` | `g` then `r` | Go to Pages |
| `g` then `a` | `g` then `a` | Go to Session terminal |
| `g` then `t` | `g` then `t` | Go to Terminal |
| `g` then `m` | `g` then `m` | Go to Help |
| `g` then `s` | `g` then `s` | Go to Settings |
| `g` then `n` | `g` then `n` | Focus the needs-you tray (then y or n answers the approval you open) |

## In the palette

| On a Mac | Elsewhere | What it does |
|---|---|---|
| `↑` / `↓` | `↑` / `↓` | Move (also Ctrl N, Ctrl P) |
| `↵` | `↵` | Run the highlighted item |
| `⌘ ↵` | `Ctrl ↵` | Its second action: the full job form, send and open Chat, the other view; else its actions |
| `→` | `→` | Its actions (also Tab) |
| `esc` | `esc` | Back a level, then close (focus returns where it was) |
| `>` | `>` | At the start: give what follows as a job (so does “job …”) |

## Views

| On a Mac | Elsewhere | What it does |
|---|---|---|
| `⌘ ↵` | `Ctrl ↵` | Jobs: give the job in the text box |
| `↵` | `↵` | Chat: send (Shift ↵ for a new line), from a wide screen |
| `/` | `/` | Fleet: filter the agents |
| `Space` | `Space` | Chat: hold to talk, let go to send (a quick tap does nothing; in the message box it types a space) |
| `⌥ Space` | `Ctrl Space` | Chat, in the message box: hold to talk at once |
| `esc` | `esc` | A chat's message box, when empty: leave it, so the one-key shortcuts work (opening a chat puts the cursor there) |
| `esc` | `esc` | Close a sheet or menu; cancel a recording |
| `←` / `→` | `←` / `→` | Move between tabs |
| `j` / `k` | `j` / `k` | Jobs and the Inbox: next and previous row (↵ opens it) |
| `j` / `k` | `j` / `k` | Changes: next and previous file |
| `n` / `p` | `n` / `p` | Changes: next and previous change |
| `v` | `v` | Changes: mark the current file viewed (again to unmark) |
| `c` | `c` | Changes: comment on the selected lines (or the focused line, else the whole file) |
| `f` | `f` | Changes: full screen (esc leaves it) |
| `1` / `…` / `9` | `1` / `…` / `9` | A decision: press its choices in order (a granting one still asks again) |
| `esc` | `esc` | A decision: go back where you came from |
