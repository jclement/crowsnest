// `crowsnest hook <event> --dialect agy`: crowsnest's hooks for an Antigravity (agy) session
// (DESIGN.md 20.2). agy's hooks.json runs a command per event with a JSON object on stdin and
// reads a JSON object from stdout, in shapes of its own (agy 1.5.21, antigravity.google/docs/hooks):
// camelCase input (conversationId, transcriptPath, toolCall {name, args}, continuationActive),
// and decisions such as {"decision":"continue"} for Stop or {"decision":"deny"} for PreToolUse.
//
// This file translates. The input becomes the Claude Code shape the supervisor already reads
// (jobs.HookInput), it is sent over the agent socket exactly as a Claude hook's is, and the reply
// (Claude's shape) is turned back into agy's. The supervisor itself is the same for every engine.
//
// Every path prints one JSON object, and a failure prints the answer that changes nothing (Stop:
// let the turn end; PreToolUse: "allow", which hands the call to agy's own policy): crowsnest
// being down never wedges an agent, as for Claude.

package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/agentapi"
	"github.com/jclement/crowsnest/internal/guard"
)

// dialectAgy is --dialect's value for agy's hook JSON.
const dialectAgy = "agy"

// agyToolCall is the toolCall object of a PreToolUse or PostToolUse input.
type agyToolCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// agyHookInput is the part of agy's hook input crowsnest reads (antigravity.google/docs/hooks).
type agyHookInput struct {
	ConversationID string       `json:"conversationId"`
	TranscriptPath string       `json:"transcriptPath"`
	HookEventName  string       `json:"hookEventName"`
	Cwd            string       `json:"cwd"`
	ToolCall       *agyToolCall `json:"toolCall"`
	// Stop only: why the loop ended, whether a Stop hook already sent it back to work, and whether
	// background work (a subagent, a background command) is still running.
	TerminationReason  string `json:"terminationReason"`
	ContinuationActive bool   `json:"continuationActive"`
	FullyIdle          *bool  `json:"fullyIdle"`
}

// The answers that change nothing, printed whenever crowsnest has nothing to say or fails.
const (
	agyAllowStop = `{"decision":"stop"}`  // anything but "continue" lets the loop end
	agyPassTool  = `{"decision":"allow"}` // the next hook, then agy's own policy, decides
	agyNothing   = `{}`
)

// agyStopsNotNudged are the Stop reasons crowsnest leaves alone: the human interrupted, or agy
// failed (a nudge would only meet the same error; the backstop looks at the idle agent later).
var agyStopsNotNudged = map[string]bool{"USER_CANCELED": true, "ERROR": true}

// runAgyHook is runHook for agy: it reads agy's input, does the event's work, and prints agy's
// answer. Events: stop, session-start, pre-tool-use, post-tool-use.
func runAgyHook(ctx context.Context, stdin io.Reader, stdout io.Writer, getenv func(string) string, event string, flags hookFlags) {
	ctx, cancel := context.WithTimeout(ctx, hookTimeout)
	defer cancel()
	client := hookClient(getenv, flags)
	answer, ack := agyHookAnswer(ctx, stdin, event, flags, client)
	if _, err := io.WriteString(stdout, answer+"\n"); err != nil || ack == "" {
		return
	}
	// The reply carried something that must reach the agent: say it was written (R7-C11).
	_ = client.HookAck(ctx, ack)
}

// agyHookAnswer does one event's work and returns agy's answer and, when the answer carries
// something crowsnest must know was delivered, the ack to post once it is written.
func agyHookAnswer(ctx context.Context, stdin io.Reader, event string, flags hookFlags, client *agentapi.Client) (answer, ack string) {
	fallback := agyNothing
	switch event {
	case "stop":
		fallback = agyAllowStop
	case "pre-tool-use":
		fallback = agyPassTool
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, maxHookInput))
	if err != nil {
		return fallback, ""
	}
	var input agyHookInput
	if json.Unmarshal(raw, &input) != nil {
		return fallback, ""
	}
	if event == "pre-tool-use" {
		return agyPreToolUse(ctx, input, flags.rules, selfPath(), client), ""
	}
	if client == nil {
		return fallback, ""
	}
	if event == "stop" && (agyStopsNotNudged[input.TerminationReason] || (input.FullyIdle != nil && !*input.FullyIdle)) {
		return fallback, "" // not a turn that ended undeclared: interrupted, failed, or still working in the background
	}
	claudeInput, err := json.Marshal(agyToClaude(event, input))
	if err != nil {
		return fallback, ""
	}
	reply, err := client.HookReply(ctx, event, claudeInput)
	if err != nil {
		return fallback, ""
	}
	answer = agyAnswer(event, reply.Stdout)
	if answer == fallback {
		return answer, ""
	}
	return answer, reply.Ack
}

// claudeEventNames are Claude Code's names for the events crowsnest hooks in agy.
var claudeEventNames = map[string]string{
	"stop": "Stop", "session-start": "SessionStart", "pre-tool-use": "PreToolUse", "post-tool-use": "PostToolUse",
}

// agyToClaude is agy's input in the shape jobs.HookInput reads. The conversation id stands where
// Claude's session id does (the job keeps it to resume the conversation); a tool call's arguments
// gain the key the supervisor's summaries look for ("command", "file_path").
func agyToClaude(event string, input agyHookInput) map[string]any {
	out := map[string]any{
		"session_id": input.ConversationID, "transcript_path": input.TranscriptPath, "cwd": input.Cwd,
		"hook_event_name": claudeEventNames[event], "stop_hook_active": input.ContinuationActive,
	}
	if event == "session-start" {
		// agy names no source; every start injects the job again, as Claude's "startup" does.
		out["source"] = "startup"
	}
	if input.ToolCall != nil {
		out["tool_name"] = input.ToolCall.Name
		out["tool_input"] = agyToolInput(input.ToolCall.Args)
	}
	return out
}

// agyToolInput is a tool call's arguments with Claude's key added beside agy's: run_command's
// CommandLine as "command", the file tools' Path (seen in a live transcript on 1.5.21 for
// read_file and write_file; TargetFile and AbsolutePath are older spellings in agy's binary) as
// "file_path".
func agyToolInput(args json.RawMessage) map[string]any {
	fields := map[string]any{}
	_ = json.Unmarshal(args, &fields)
	for agyKey, claudeKey := range map[string]string{"CommandLine": "command", "Path": "file_path", "TargetFile": "file_path", "AbsolutePath": "file_path"} {
		if value, ok := fields[agyKey].(string); ok {
			if _, taken := fields[claudeKey]; !taken {
				fields[claudeKey] = value
			}
		}
	}
	return fields
}

// agyAnswer turns crowsnest's reply (what a Claude hook would print) into agy's answer.
func agyAnswer(event, claudeStdout string) string {
	switch event {
	case "stop":
		var block struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}
		if json.Unmarshal([]byte(claudeStdout), &block) != nil || block.Decision != "block" {
			return agyAllowStop
		}
		return mustJSON(map[string]string{"decision": "continue", "reason": block.Reason}, agyAllowStop)
	case "session-start":
		text := strings.TrimSpace(claudeStdout)
		if text == "" {
			return agyNothing
		}
		return mustJSON(map[string]any{"injectSteps": []any{map[string]any{"systemMessage": map[string]string{"systemMessage": text}}}}, agyNothing)
	}
	return agyNothing
}

// ---- PreToolUse: the guard and the protocol commands ----------------------------------------------

// agyGuardNotifyTimeout bounds telling crowsnest about a refusal, after the answer is decided.
const agyGuardNotifyTimeout = time.Second

// agyPreToolUse decides one agy tool call, in this order: held while crowsnest checks the
// worktree (any tool that writes, but not the protocol commands, which change no file); refused
// by the guard (run_command); approved when it is one of the job's protocol commands
// (agyProtocolCommand), so reporting never waits at agy's own prompt; else handed to agy's policy.
// self is the crowsnest binary this hook runs as.
func agyPreToolUse(ctx context.Context, input agyHookInput, rulesFile, self string, client *agentapi.Client) string {
	if input.ToolCall == nil {
		return agyPassTool
	}
	call := *input.ToolCall
	command := ""
	if call.Name == "run_command" {
		command, _ = agyToolInput(call.Args)["command"].(string)
	}
	protocol := agyProtocolCommand(command, self)
	if rulesFile != "" {
		if agyWrites(call.Name) && !protocol && guard.HeldByCheck(rulesFile, time.Now()) {
			return mustJSON(map[string]string{"decision": "deny", "reason": guard.CheckHoldReason}, agyPassTool)
		}
		if refusal := agyGuard(ctx, input, command, rulesFile, client); refusal != "" {
			return refusal
		}
	}
	if protocol {
		return mustJSON(map[string]string{"decision": "auto_approve", "reason": "crowsnest's job protocol"}, agyPassTool)
	}
	return agyPassTool
}

// agyGuard is the guard's answer to a command: a deny (and crowsnest told), or "" to go on.
func agyGuard(ctx context.Context, input agyHookInput, command, rulesFile string, client *agentapi.Client) string {
	if strings.TrimSpace(command) == "" {
		return ""
	}
	rules, err := guard.Load(rulesFile)
	if err != nil {
		return ""
	}
	verdict := guard.Check(rules, command, func(dir string) string { return currentBranch(ctx, input.Cwd, dir) })
	if !verdict.Deny {
		return ""
	}
	if client != nil {
		notifyCtx, cancel := context.WithTimeout(ctx, agyGuardNotifyTimeout)
		defer cancel()
		_ = client.GuardDenied(notifyCtx, agentapi.GuardDenial{Rule: verdict.Rule, Reason: verdict.Reason, Command: command, SessionID: input.ConversationID, Cwd: input.Cwd})
	}
	return mustJSON(map[string]string{"decision": "deny", "reason": verdict.Reason}, agyPassTool)
}

// agyProtocolSubcommands are the `crowsnest` subcommands an agy job reports through. Each only
// talks to crowsnest over the agent socket, which decides what the caller may do. `heavy` is not
// one: it runs any command it is given.
var agyProtocolSubcommands = map[string]bool{"job": true, "ask": true, "question": true, "notify": true, "say": true}

// agyShellSyntax is what makes a command line more than one plain command: a chain, a pipe, a
// redirection, a substitution or a second line. A protocol call with any of it, even inside
// quotes, is left to agy's own policy rather than approved.
const agyShellSyntax = ";&|<>`$\n\\"

// agyProtocolCommand reports whether command is one plain `crowsnest <protocol subcommand> …`
// call: the binary named as `crowsnest` or by the path this hook runs from, and no shell syntax.
func agyProtocolCommand(command, self string) bool {
	command = strings.TrimSpace(command)
	if command == "" || strings.ContainsAny(command, agyShellSyntax) {
		return false
	}
	fields := strings.Fields(command)
	if len(fields) < 2 || !agyProtocolSubcommands[fields[1]] {
		return false
	}
	binary := strings.Trim(fields[0], `'"`)
	return binary == "crowsnest" || samePath(binary, self)
}

// samePath reports whether two absolute paths name the same file once links are resolved (on
// macOS /tmp is a link to /private/tmp, and either may be typed).
func samePath(a, b string) bool {
	if a == "" || b == "" || !filepath.IsAbs(a) {
		return false
	}
	if a == b {
		return true
	}
	resolvedA, errA := filepath.EvalSymlinks(a)
	resolvedB, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && resolvedA == resolvedB
}

// agyWrites reports whether an agy tool changes files or runs commands: what is held while
// crowsnest checks a worktree (R7-C01).
func agyWrites(tool string) bool {
	switch tool {
	case "run_command", "write_file", "edit_file":
		return true
	}
	return false
}

// selfPath is the path this crowsnest binary runs from ("" when it cannot be told): an agy job
// may call the protocol by the full path of the binary on its PATH, which is this one.
func selfPath() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	return path
}

// mustJSON is value as JSON, or fallback if it cannot be encoded.
func mustJSON(value any, fallback string) string {
	body, err := json.Marshal(value)
	if err != nil {
		return fallback
	}
	return string(body)
}
