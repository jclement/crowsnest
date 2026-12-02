# agy 1.5.21 screens (2026-12-02)

Screens agy drew, captured from live runs and a private tmux, with their paths, account and file
contents replaced by invented ones. No account, email or real path is in them. `internal/fleet/agy.go`
and its tests read them (DESIGN.md 20.2).

- `real_agy_1.5.21_permission.txt`: agy's own permission prompt, seen in a `test:agy` job that
  wrote a file outside its workspace. A numbered list, the cursor `>` on option 1, with
  "Yes, and always allow non-workspace access" as option 2.
- `real_agy_1.5.21_permission_cursor3.txt`: the same prompt with the cursor moved to option 3 (the
  arrows move it, and wrap from the last option to the first).
- `real_agy_1.5.21_declined.txt`: the screen after "3" (deny) was pressed: agy's turn is
  interrupted and its input box is back. Not a dialog.
- `real_agy_1.5.21_idle.txt`: agy idle at its input box. The numbered plan in the reply is
  invented, to check that an agent's numbered list is not read as a dialog.
- `real_agy_1.5.21_trust.txt`: the folder-trust prompt of an interactive session started without
  `trustedWorkspaces` for its folder. A job never sees it: its `--settings` names the folder.
