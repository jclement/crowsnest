// What an Antigravity (agy) agent crowsnest starts is given (DESIGN.md 20.2).
//
// agy 1.5.21 takes no hooks or MCP servers on its command line, and its --settings ignores hooks
// (antigravity.google/docs/hooks: "Hooks in ~/.gemini/antigravity-cli/settings.json aren't
// loaded"). It does read `.agents/hooks.json` and `.agents/mcp_config.json` from every folder of
// its workspace, and --add-dir adds a folder to the workspace: seen on 1.5.21, whose log counted
// "2 named hooks from 2 hooks.json file(s)" for a working directory and an added one. So each agy
// job gets a folder of its own (AgyDir) holding those two files, and is started with --add-dir on
// it. Nothing is written into the repository or into ~/.gemini.
package agentcfg

import "path/filepath"

// AgyHooksName names crowsnest's entry in the job's hooks.json (agy keys hooks by name).
const AgyHooksName = "crowsnest"

// AgyMCPTimeout is the per-call timeout, in seconds, of crowsnest's MCP server in an agy session:
// `ask` with `wait: true` holds until the human answers, so agy's default (180 s) would cut it
// off. The same outer fence as the PermissionRequest hook's.
const AgyMCPTimeout = PermissionRequestTimeout

// agyEagerTools are crowsnest's MCP tools agy loads up front, as mcp_crowsnest_<tool>, so the job
// protocol's tools are there from the first turn and the PreToolUse hook can tell them by name.
// The others stay lazy, reached through agy's call_mcp_tool.
var agyEagerTools = []string{"ask", "get_question", "job_update", "done", "fail", "job_get", "job_create", "job_land", "say"}

// agyHooks are the agy events crowsnest hooks: agy 1.5.21 fires SessionStart, PreToolUse,
// PostToolUse, PreInvocation, PostInvocation and Stop, and has no permission-request,
// notification or session-end event.
var agyHooks = []struct {
	Event, Command, Matcher string
	Timeout                 int
}{
	{"Stop", "stop", "", 30},
	{"SessionStart", "session-start", "", 30},
	{"PostToolUse", "post-tool-use", "", 30},
	// PreToolUse is the guard and approves crowsnest's own tools. Writes are held while crowsnest
	// checks the worktree, commands are checked, and crowsnest's tools are let through.
	{"PreToolUse", "pre-tool-use", "run_command|write_file|edit_file|call_mcp_tool|mcp_crowsnest_.*", 10},
}

// AgyDir is the folder an agy job is started with --add-dir on, under the job's own directory.
func AgyDir(jobDir string) string { return filepath.Join(jobDir, "agy") }

// AgyHooksPath and AgyMCPPath are where agy reads hooks and MCP servers within AgyDir.
func AgyHooksPath(agyDir string) string { return filepath.Join(agyDir, ".agents", "hooks.json") }

// AgyMCPPath is the MCP config agy reads within AgyDir.
func AgyMCPPath(agyDir string) string { return filepath.Join(agyDir, ".agents", "mcp_config.json") }

// AgyHooks is the job's hooks.json: crowsnest's hooks under one name, each running
// `crowsnest hook <event> --dialect agy` with the job's socket, id and token file. guardRules ""
// leaves the guard out (PreToolUse then only approves crowsnest's tools).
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

// AgyMCPConfig is the job's mcp_config.json: one stdio server, `<executable> mcp`, with the job's
// socket, id and token (as MCPConfig gives Claude), its job tools loaded eagerly, and a timeout
// that lets `ask` wait for the human.
func AgyMCPConfig(executable, socket, jobID, token string) map[string]any {
	env := map[string]string{"CROWSNEST_SOCKET": socket}
	if jobID != "" {
		env["CROWSNEST_JOB"] = jobID
	}
	if token != "" {
		env["CROWSNEST_TOKEN"] = token
	}
	tools := map[string]any{}
	for _, tool := range agyEagerTools {
		tools[tool] = map[string]any{"eager": true}
	}
	return map[string]any{"mcpServers": map[string]any{
		"crowsnest": map[string]any{"command": executable, "args": []string{"mcp"}, "env": env, "timeoutSeconds": AgyMCPTimeout, "tools": tools},
	}}
}

// AgySettings is the job's --settings file: settings for that session only, never saved (agy
// --help). The job's folder is trusted for the session, so a job does not stop at agy's
// folder-trust prompt, and agy's feedback survey ("How's the CLI experience so far? [1] Good …",
// drawn above the input box of a live test:agy job on 1.5.21) is off, so nothing crowsnest types
// lands in it. Nothing else is set: the human's own agy permissions stay as they are.
func AgySettings(workDir string) map[string]any {
	return map[string]any{"trustedWorkspaces": []string{workDir}, "showFeedbackSurvey": false}
}

// AgyArgs is an agy job's command line: the folder holding crowsnest's hooks and MCP server, the
// session's settings, a model when the job names one, and the conversation to resume on a
// restart. Never --dangerously-skip-permissions.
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
