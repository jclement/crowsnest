// What an Antigravity (agy) agent crowsnest starts is given (DESIGN.md 20.2).
//
// agy 1.5.21 takes no hooks on its command line, and its --settings ignores hooks
// (antigravity.google/docs/hooks: "Hooks in ~/.gemini/antigravity-cli/settings.json aren't
// loaded"). It does read `.agents/hooks.json` from every folder of its workspace, and --add-dir
// adds a folder to the workspace: seen on 1.5.21, whose log counted "2 named hooks from 2
// hooks.json file(s)" for a working directory and an added one, and whose hooks then ran in live
// test:agy jobs. So each agy job gets a folder of its own (AgyDir) holding crowsnest's hooks, and
// is started with --add-dir on it. Nothing is written into the repository or into ~/.gemini.
//
// No MCP server: an interactive agy session loads MCP servers only from the global
// ~/.gemini/config/mcp_config.json and from plugins (seen on 1.5.21: neither an added folder's nor
// the working directory's .agents/mcp_config.json gave the agent the tools, though a `-p` session
// loads them; --settings refuses "mcpServers"; `agy mcp add` has no scope but the global file).
// Both would change the human's own agy config, so an agy job reports through the `crowsnest job`
// commands in its shell instead, which reach the agent socket because agy runs no sandbox here.
package agentcfg

import "path/filepath"

// AgyHooksName names crowsnest's entry in the job's hooks.json (agy keys hooks by name).
const AgyHooksName = "crowsnest"

// agyHooks are the agy events crowsnest hooks: agy 1.5.21 fires SessionStart, PreToolUse,
// PostToolUse, PreInvocation, PostInvocation and Stop, and has no permission-request,
// notification or session-end event. (SessionStart does not fire on a --conversation resume.)
var agyHooks = []struct {
	Event, Command, Matcher string
	Timeout                 int
}{
	{"Stop", "stop", "", 30},
	{"SessionStart", "session-start", "", 30},
	{"PostToolUse", "post-tool-use", "", 30},
	// PreToolUse is the guard, and approves the job's own protocol commands. Writes are held
	// while crowsnest checks the worktree.
	{"PreToolUse", "pre-tool-use", "run_command|write_file|edit_file", 10},
}

// AgyDir is the folder an agy job is started with --add-dir on, under the job's own directory.
func AgyDir(jobDir string) string { return filepath.Join(jobDir, "agy") }

// AgyScratchDir is the folder within AgyDir where an agy job writes files that are not part of
// its work (a walkthrough for `crowsnest job done --walkthrough-file`, a question's JSON). It is in
// the session's workspace, so agy writes there without asking; the worktree would be dirtied, and
// anywhere else agy asks "Allow creation of this file? Reason: outside workspace" (seen live).
func AgyScratchDir(agyDir string) string { return filepath.Join(agyDir, "scratch") }

// AgyHooksPath is where agy reads hooks within AgyDir.
func AgyHooksPath(agyDir string) string { return filepath.Join(agyDir, ".agents", "hooks.json") }

// AgyHooks is the job's hooks.json: crowsnest's hooks under one name, each running
// `crowsnest hook <event> --dialect agy` with the job's socket, id and token file. guardRules ""
// leaves the guard out (PreToolUse then only approves the protocol commands).
func AgyHooks(executable, socket, jobID, tokenFile, guardRules string) map[string]any {
	events := map[string]any{}
	for _, hook := range agyHooks {
		command := HookCommand(executable, socket, hook.Command, jobID, tokenFile) + " --dialect agy"
		if hook.Command == "pre-tool-use" && guardRules != "" {
			command += " --rules " + quote(guardRules)
		}
		handler := map[string]any{"type": "command", "command": command, "timeout": hook.Timeout}
		if hook.Event == "PreToolUse" || hook.Event == "PostToolUse" {
			// Tool events take matcher groups; the others take their handlers directly.
			events[hook.Event] = []map[string]any{{"matcher": hook.Matcher, "hooks": []map[string]any{handler}}}
			continue
		}
		events[hook.Event] = []map[string]any{handler}
	}
	return map[string]any{AgyHooksName: events}
}

// AgySettings is the job's --settings file: settings for that session only, never saved (agy
// --help). The job's folder is trusted for the session (seen: test:agy jobs start without agy's
// "Do you trust the contents of this project?" prompt, which a session without it draws), and
// agy's feedback survey ("How's the CLI experience so far? [1] Good …", drawn above the input box
// of a live test:agy job) is off, so nothing crowsnest types lands in it. Nothing else is set:
// the human's own agy permissions stay as they are.
func AgySettings(workDir string) map[string]any {
	return map[string]any{"trustedWorkspaces": []string{workDir}, "showFeedbackSurvey": false}
}

// AgyArgs is an agy job's command line: the folder holding crowsnest's hooks, the session's
// settings, a model when the job names one, and the conversation to resume on a restart. Never
// --dangerously-skip-permissions.
func AgyArgs(agyDir, settings, model, conversation string) []string {
	var args []string
	if agyDir != "" {
		args = append(args, "--add-dir", agyDir)
	}
	if settings != "" {
		args = append(args, "--settings", settings)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if conversation != "" {
		args = append(args, "--conversation", conversation)
	}
	return args
}
