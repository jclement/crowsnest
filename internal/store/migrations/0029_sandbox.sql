-- 0029: sandboxed workers, phase 1 (DESIGN.md 25). A project can run its workers in Docker
-- Sandboxes (sbx): off by default. A job records at creation whether it is sandboxed, like its
-- engine, and the sandbox crowsnest made for it.
ALTER TABLE projects ADD COLUMN sandbox INTEGER NOT NULL DEFAULT 0;
-- Hosts a sandboxed worker may reach without a card, one per line, on top of sbx's own policy.
ALTER TABLE projects ADD COLUMN sandbox_hosts TEXT NOT NULL DEFAULT '';
-- Caps: 0 / '' are crowsnest's defaults (a third of the cores, 8g).
ALTER TABLE projects ADD COLUMN sandbox_cpus INTEGER NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN sandbox_memory TEXT NOT NULL DEFAULT '';
-- The script that prepares the project's toolchain template ('' for none).
ALTER TABLE projects ADD COLUMN sandbox_prepare TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN sandbox INTEGER NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN sandbox_name TEXT NOT NULL DEFAULT '';
