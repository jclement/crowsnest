package engines

import (
	"fmt"
	"strings"
)

// ManualMarkdown is docs/manual/reference/engines.md, generated from the table so the manual
// says exactly what the code gives (`UPDATE_MANUAL=1 go test ./internal/engines -run Manual`).
// Models are left out: they come from the installed CLIs and change without a crowsnest release.
func ManualMarkdown() string {
	table := Table()
	claude := table[0]
	var b strings.Builder
	b.WriteString("# Claude, Codex and Antigravity: what each engine gets\n\n")
	b.WriteString("<!-- Generated from internal/engines. Do not edit by hand: run `UPDATE_MANUAL=1 go test ./internal/engines -run Manual`. -->\n\n")
	b.WriteString("A job runs on Claude Code, on Codex or on Antigravity (`agy`, Google's agent CLI). Crowsnest supervises all three, but not equally: some of its guarantees depend on what each CLI lets it see and hold. ")
	b.WriteString("The job form, a project's default engine, a job's card and Rescue all read this same table from the server (`GET /api/v1/engines`).\n\n")
	for _, engine := range table {
		b.WriteString("**" + engine.Name + ":** " + engine.Summary + "\n\n")
	}
	header := "|---|"
	names := ""
	for _, engine := range table {
		names += " " + engine.Name + " |"
		header += "---|"
	}
	b.WriteString("## Guarantees\n\n| Guarantee |" + names + "\n" + header + "\n")
	for i, c := range claude.Capabilities {
		fmt.Fprintf(&b, "| %s |", c.Label)
		for _, engine := range table {
			fmt.Fprintf(&b, " %s |", cell(engine.Capabilities[i]))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n## Rescue actions\n\n| Action |" + names + "\n" + header + "\n")
	for i, r := range claude.Rescue {
		fmt.Fprintf(&b, "| %s |", rescueLabels[r.ID])
		for _, engine := range table {
			x := engine.Rescue[i]
			if x.Available {
				b.WriteString(" yes |")
			} else {
				b.WriteString(" no: " + x.Refusal + " |")
			}
		}
		b.WriteString("\n")
	}
	b.WriteString("\n## Models\n\n")
	b.WriteString("Claude jobs offer Claude Code's aliases (" + modelList(claude.Models) + "), which follow the newest model of each family. ")
	b.WriteString("Codex jobs offer the models the installed Codex lists in its own picker (`codex debug models`, those marked to be listed), read when the form opens. ")
	b.WriteString("Antigravity jobs run on agy's own default model (its `/model` choice, saved in agy's settings): crowsnest does not list agy's models yet. `agy models` lists them, one id and label per line, but only when signed in, and a signed-out agy answers by starting Google's sign-in.\n\n")
	b.WriteString("## How Codex is supervised\n\n")
	b.WriteString("A Codex job starts with `--ask-for-approval on-request --sandbox workspace-write` and the sandbox's network off (`-c sandbox_workspace_write.network_access=false`, said explicitly so your own `~/.codex/config.toml` cannot turn it on for a job): a command that needs the internet escalates, and the escalation reaches you as an approval, rated by risk. ")
	b.WriteString("The job reports to crowsnest through crowsnest's MCP server (`-c mcp_servers.crowsnest=…`, its tools pre-approved), and crowsnest's own hooks (Stop, SessionStart, PreToolUse, PostToolUse and PermissionRequest) are handed to that one session with `-c hooks.…` and `--dangerously-bypass-hook-trust`, which runs them without Codex's per-hook review. Codex runs both outside its sandbox, which is how they reach crowsnest's socket with the network off; the sandboxed shell cannot. ")
	b.WriteString("That flag would also run, without review, whatever the repository itself declares in `.codex/` (hooks, and MCP servers, which also start outside the sandbox). The agent cannot write the workspace's `.codex/` from inside its sandbox (checked with `codex sandbox`), but a clone or a pull can bring one, so a Codex job does not start in a folder whose `.codex/` you have not allowed as it is now: trusting the folder while its files are listed allows them, or **Allow it for Codex jobs** on the project page; any later change stops the next Codex job until you look again. ")
	b.WriteString("Codex keeps `.git` read-only inside its sandbox (`writable_roots` does not lift it; checked with `codex sandbox`), so each `git commit` is an escalation, which reaches you as an approval: a project approval rule for `git commit` answers them. `crowsnest heavy` cannot take a slot inside the sandbox, so there it runs the command at once at low priority. Nothing is written into `~/.codex/config.toml` for any of this. ")
	b.WriteString("Run `mise run test:codex` to check these against the Codex installed here.\n\n")
	b.WriteString("## How Antigravity is supervised\n\n")
	b.WriteString("agy reads hooks (`.agents/hooks.json`) from each folder of its workspace, and `--add-dir` adds a folder to it. ")
	b.WriteString("So each agy job gets a folder of its own under crowsnest's state directory, holding crowsnest's hooks (Stop, SessionStart, PreToolUse, PostToolUse), and is started with `--add-dir` on it. Nothing is written into the repository or into `~/.gemini`. ")
	b.WriteString("The hooks run `crowsnest hook … --dialect agy`, which translates between agy's hook JSON and the shape crowsnest's supervisor reads: an undeclared stop is answered `continue` with the reason, the job's context is injected at session start, and a refused command is answered `deny`. ")
	b.WriteString("An agy job has no MCP tools. An interactive agy loads MCP servers only from your global `~/.gemini/config/mcp_config.json` and from plugins, and crowsnest changes neither. So the job reports through the `crowsnest job` commands in its shell, which reach crowsnest because agy runs no sandbox here. ")
	b.WriteString("The PreToolUse hook approves exactly those commands, after the guard: one plain `crowsnest job`, `ask`, `question`, `notify` or `say` line, with no chain, pipe, redirection, substitution or second line. Anything else, `crowsnest heavy` included, goes to agy's own policy. ")
	b.WriteString("The job's folder is named in `trustedWorkspaces` for that session only (`--settings`, which agy never saves), and agy's feedback survey is turned off for the session. ")
	b.WriteString("agy has no permission-request hook, so its own permission prompts stay in its terminal: herdr marks the pane blocked and the job shows as needing you there. agy runs without a sandbox here, under your own agy permission settings, which crowsnest does not change. ")
	b.WriteString("Your own global agy hooks (`~/.gemini/config/hooks.json`, where herdr installs its own) and any `.agents/` folder the repository carries run as well: agy loads every hooks file it finds. ")
	b.WriteString("Restart ends agy and starts it again on the same conversation (`--conversation <id>`, the id agy's hooks report) and tells it to re-read its rewritten brief: agy fires no SessionStart on a resume. Run `mise run test:agy` to check these against the agy installed here; it skips itself when agy is missing or not signed in.\n")
	return b.String()
}

var rescueLabels = map[string]string{
	RescueInterrupt: "Interrupt (Esc)", RescueContinue: "Continue", RescueNudge: "Nudge", RescueUnstick: "Get it moving",
	RescueRestart: "Restart (same conversation)", RescueCompact: "Compact now", RescueModel: "Switch model",
}

func cell(c Capability) string {
	switch {
	case c.Available && c.Partial:
		return "partly: " + c.Note
	case c.Available:
		return "yes: " + c.Note
	default:
		return "**no**: " + c.Note
	}
}

func modelList(models []Model) string {
	ids := make([]string, len(models))
	for i, m := range models {
		ids[i] = "`" + m.ID + "`"
	}
	return strings.Join(ids, ", ")
}
