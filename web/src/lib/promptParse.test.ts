import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { cleanOptionLabel, parsePrompt, safeYesIndex } from "./promptParse";

/** A screen the Go dialog parser is tested on (vitest runs in web/). */
const screenFixture = (name: string) => resolve(process.cwd(), "../internal/fleet/testdata/screens", name);

const rule = "─".repeat(110);

// Jeff's screenshot, 2026-12-09: a Bash permission prompt between dash rules.
const jeffSample = `⏺ Bash(mise tasks)
  ⎿  Running…

${rule}
 Bash command

   mise tasks
   Run shell command

 Do you want to proceed?
 ❯ 1. Yes
   2. No

 Tab to amend · ctrl+x r to report unwanted prompt · Esc to cancel
`;

const editSample = `⏺ Update(internal/fleet/cache.go)

╭──────────────────────────────────────────────────────────────────────────────╮
│ Edit file                                                                    │
│ ╭──────────────────────────────────────────────────────────────────────────╮ │
│ │ internal/fleet/cache.go                                                  │ │
│ │                                                                          │ │
│ │  41    const debounce = 150 * time.Millisecond                           │ │
│ │  42 -  const poll = 5 * time.Second                                      │ │
│ │  42 +  const poll = 3 * time.Second                                      │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│ Do you want to make this edit to cache.go?                                   │
│ ❯ 1. Yes                                                                     │
│   2. Yes, allow all edits during this session (shift+tab)                    │
│   3. No, and tell Claude what to do differently (esc)                        │
╰──────────────────────────────────────────────────────────────────────────────╯
  Enter to confirm · Esc to cancel`;

const pushSample = `● Bash(git push -u origin feature/head-loss)

╭──────────────────────────────────────────────────────────────╮
│ Bash command                                                 │
│                                                              │
│   git push -u origin feature/head-loss                       │
│   Push the head-loss branch for review                       │
│                                                              │
│ Do you want to proceed?                                      │
│ ❯ 1. Yes                                                     │
│   2. Yes, and don't ask again for git push commands in       │
│      /Users/jsc/Developer/pumpcurves                         │
│   3. No, and tell Claude what to do differently (esc)        │
│                                                              │
╰──────────────────────────────────────────────────────────────╯
 Enter to confirm · Esc to cancel`;

const hookSample = `${rule}
 Bash command

   git push --force origin main

 Hook PreToolUse:Bash requires confirmation for this command:
 crowsnest guard: force-push to a protected branch

 Do you want to proceed?
 ❯ 1. Yes
   2. No, and tell Claude what to do differently (esc)

 Esc to cancel · Tab to amend`;

describe("parsePrompt", () => {
  it("reads Jeff's sample: tool, command, description, question; no rules or key hints", () => {
    const parsed = parsePrompt(jeffSample, 2);
    expect(parsed).toEqual({
      tool: "Bash",
      heading: "Bash command",
      file: "",
      code: "mise tasks",
      codeKind: "command",
      description: "Run shell command",
      notes: [],
      question: "Do you want to proceed?",
    });
  });

  it("reads a boxed Edit with its file and line-numbered diff", () => {
    const parsed = parsePrompt(editSample, 3)!;
    expect(parsed.tool).toBe("Edit");
    expect(parsed.file).toBe("internal/fleet/cache.go");
    expect(parsed.codeKind).toBe("diff");
    expect(parsed.code.split("\n")).toEqual([
      "41    const debounce = 150 * time.Millisecond",
      "42 -  const poll = 5 * time.Second",
      "42 +  const poll = 3 * time.Second",
    ]);
    expect(parsed.question).toBe("Do you want to make this edit to cache.go?");
    expect(parsed.code).not.toMatch(/[│╭╰]/);
  });

  it("reads a boxed three-option Bash prompt", () => {
    const parsed = parsePrompt(pushSample, 3)!;
    expect(parsed.tool).toBe("Bash");
    expect(parsed.code).toBe("git push -u origin feature/head-loss");
    expect(parsed.description).toBe("Push the head-loss branch for review");
    expect(parsed.question).toBe("Do you want to proceed?");
  });

  it("keeps a multi-line command whole", () => {
    const text = `${rule}\n Bash command\n\n   cd web &&\n     npm run build\n   Build the web app\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n`;
    const parsed = parsePrompt(text, 2)!;
    expect(parsed.code).toBe("cd web &&\n  npm run build");
    expect(parsed.description).toBe("Build the web app");
  });

  // Review round 1: the structured view must never drop or move a line of the call.
  const bash = (...call: string[]) => `${rule}\n Bash command\n\n${call.map((line) => `   ${line}`).join("\n")}\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel · Tab to amend\n`;

  it("keeps command lines that look like key hints", () => {
    expect(parsePrompt(bash('echo "press enter to continue" &&', "rm -rf build"), 2)!.code).toBe('echo "press enter to continue" &&\nrm -rf build');
    expect(parsePrompt(bash("tmux send-keys ctrl+c &&", "make deploy"), 2)!.code).toBe("tmux send-keys ctrl+c &&\nmake deploy");
    expect(parsePrompt(bash("fzf  # Enter to select, Esc to cancel"), 2)!.code).toBe("fzf  # Enter to select, Esc to cancel");
  });

  it("keeps command lines that start like a hook or guard message", () => {
    const parsed = parsePrompt(bash("cd web &&", "crowsnest heavy -- npx vitest run"), 2)!;
    expect(parsed.code).toBe("cd web &&\ncrowsnest heavy -- npx vitest run");
    expect(parsed.notes).toEqual([]);
    expect(parsePrompt(bash("guard check --all", "Hook the thing"), 2)!.code).toMatch(/^guard check --all/);
  });

  it("never takes a heredoc's terminator, or a continued line, as the description", () => {
    const heredoc = parsePrompt(bash("cat > notes.txt <<EOF", "Hello world", "EOF"), 2)!;
    expect(heredoc.code).toBe("cat > notes.txt <<EOF\nHello world\nEOF");
    expect(heredoc.description).toBe("");
    const heredocProse = parsePrompt(bash("cat > notes.txt <<EOF", "Hello there world"), 2)!;
    expect(heredocProse.code).toBe("cat > notes.txt <<EOF\nHello there world");
    const continued = parsePrompt(bash("git commit -m msg &&", "Push now please"), 2)!;
    expect(continued.code).toBe("git commit -m msg &&\nPush now please");
    expect(parsePrompt(bash("make build", "DEPLOY"), 2)!.code).toBe("make build\nDEPLOY");
  });

  it("keeps the closing line of a multi-line quoted string in the command", () => {
    const commit = parsePrompt(bash("git commit -m 'Fix parser", "", "Explain the change.'"), 2)!;
    expect(commit.code).toBe("git commit -m 'Fix parser\n\nExplain the change.'");
    expect(commit.description).toBe("");
    const echo = parsePrompt(bash("echo 'Line one", "Second line here'"), 2)!;
    expect(echo.code).toBe("echo 'Line one\nSecond line here'");
    expect(echo.description).toBe("");
  });

  it("keeps blank lines inside a command", () => {
    const parsed = parsePrompt(bash("cat > a.txt <<EOF", "one", "", "two", "EOF"), 2)!;
    expect(parsed.code).toBe("cat > a.txt <<EOF\none\n\ntwo\nEOF");
    expect(parsed.description).toBe("");
  });

  it("does not raise a note for ordinary prose that mentions a rule", () => {
    const text = `${rule}\n Bash command\n\n   npm run lint -- --fix\n   Fix the lint findings\n\n Update the lint rule afterwards\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n`;
    const parsed = parsePrompt(text, 2)!;
    expect(parsed.notes).toEqual([]);
    expect(parsed.description).toBe("Fix the lint findings Update the lint rule afterwards");
  });

  it("puts a hook or guard message in notes", () => {
    const parsed = parsePrompt(hookSample, 2)!;
    expect(parsed.code).toBe("git push --force origin main");
    expect(parsed.notes).toEqual(["Hook PreToolUse:Bash requires confirmation for this command: crowsnest guard: force-push to a protected branch"]);
  });

  it("reads the real Bash fixture", () => {
    const text = readFileSync(screenFixture("claude_permission_bash.txt"), "utf8");
    const parsed = parsePrompt(text, 3)!;
    expect(parsed.code).toBe("rm -rf node_modules && npm ci");
    expect(parsed.description).toBe("Reinstall dependencies from the lockfile");
  });

  it("reads Codex's approval: reason as the description, the $ line as the command", () => {
    const text = `• Running echo held > /tmp/x
    + Show details


  Would you like to run the following command?

  Environment: local

  Reason: May I run the exact command specified by the crowsnest job brief to write the required file outside the
  workspace?

  $ echo held >
  /tmp/outside/held.txt


› 1. Yes, proceed (y)
  2. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel`;
    const parsed = parsePrompt(text, 2)!;
    expect(parsed.tool).toBe("Command");
    expect(parsed.question).toBe("Would you like to run the following command?");
    expect(parsed.code).toBe("echo held >\n/tmp/outside/held.txt");
    expect(parsed.description).toMatch(/^May I run the exact command .* outside the workspace\?$/);
  });

  it("gives up (null) when it cannot read the screen surely", () => {
    expect(parsePrompt("just some output\n> ", 0)).toBeNull();
    expect(parsePrompt("", undefined)).toBeNull();
    // Options with no question above them.
    expect(parsePrompt(`${rule}\n ❯ 1. Yes\n   2. No\n`, 2)).toBeNull();
    // The server found more options than the screen shows.
    expect(parsePrompt(jeffSample, 3)).toBeNull();
    // A form question with no call in it reads as heading-less text, never as a Bash command.
    const form = readFileSync(screenFixture("claude_question_single.txt"), "utf8");
    const parsed = parsePrompt(form, 3);
    expect(parsed?.codeKind ?? "text").not.toBe("command");
  });
});

describe("option helpers", () => {
  it("drops the key hint after a label", () => {
    expect(cleanOptionLabel("No, and tell Claude what to do differently (esc)")).toBe("No, and tell Claude what to do differently");
    expect(cleanOptionLabel("Yes, allow all edits during this session (shift+tab)")).toBe("Yes, allow all edits during this session");
    expect(cleanOptionLabel("Yes, proceed (y)")).toBe("Yes, proceed");
    expect(cleanOptionLabel("Yes")).toBe("Yes");
  });

  it("finds the plain this-once yes", () => {
    const never = () => false;
    expect(safeYesIndex(["Yes", "Yes, and don't ask again for git push", "No"], never)).toBe(0);
    expect(safeYesIndex(["Yes, allow all edits during this session", "Yes", "No"], never)).toBe(1);
    expect(safeYesIndex(["No", "Maybe"], never)).toBe(-1);
  });
});
