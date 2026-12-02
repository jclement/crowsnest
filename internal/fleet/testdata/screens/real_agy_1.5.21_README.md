# agy 1.5.21 screens (2026-12-02)

Two screens agy drew, captured from live runs, with their paths and file contents replaced by
invented ones. No account, email or real path is in them. Nothing parses them yet: they are kept
so a dialog card for agy (DESIGN.md 20.2) can be built and tested against the real shapes.

- `real_agy_1.5.21_permission.txt`: agy's own permission prompt, seen in a `test:agy` job that
  wrote a file outside its workspace. A numbered list, the cursor `>` on option 1, with
  "Yes, and always allow non-workspace access" as option 2.
- `real_agy_1.5.21_trust.txt`: the folder-trust prompt of an interactive session started without
  `trustedWorkspaces` for its folder. A job never sees it: its `--settings` names the folder.
