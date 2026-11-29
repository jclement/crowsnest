// The browser rigs' scratch repositories: the only place under web/e2e that runs "git init"
// (internal/scratchgit's test checks). The twin of internal/scratchgit, which says why: a scratch
// repository never signs, by its own configuration, so agents committing in it or in a worktree
// of it do not either.
import { execFileSync } from "node:child_process";

const SETTINGS = [
  ["commit.gpgsign", "false"],
  ["tag.gpgsign", "false"],
  ["user.name", "Crowsnest Scratch"],
  ["user.email", "scratch@example.invalid"],
] as const;

/** Makes an empty repository on main in `dir`, which must exist. */
export function initRepo(dir: string, env: NodeJS.ProcessEnv = process.env): void {
  const run = (...args: string[]) => execFileSync("git", ["-C", dir, ...args], { env: { ...env, GIT_CONFIG_GLOBAL: "/dev/null", GIT_CONFIG_NOSYSTEM: "1" } });
  run("init", "-q", "-b", "main");
  for (const [key, value] of SETTINGS) run("config", "--local", key, value);
}
