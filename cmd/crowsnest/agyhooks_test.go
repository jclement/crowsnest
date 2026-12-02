package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/guard"
)

// agyRun runs one agy hook against the rig and returns what it printed, decoded.
func agyRun(t *testing.T, env func(string) string, event, input string, flags hookFlags) map[string]any {
	t.Helper()
	var stdout bytes.Buffer
	runAgyHook(context.Background(), strings.NewReader(input), &stdout, env, event, flags)
	var out map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("%s printed %q, not one JSON object: %v", event, stdout.String(), err)
	}
	return out
}

// An undeclared stop is sent back to work in agy's words: {"decision":"continue","reason":…},
// carrying the supervisor's nudge. agy's own ends (the human interrupted, an error, background
// work still running) are let through without asking crowsnest.
func TestAgyStopHook(t *testing.T) {
	rig := newApprovalRig(t, 0)
	out := agyRun(t, rig.env, "stop", `{"conversationId":"c1","hookEventName":"Stop","terminationReason":"NO_TOOL_CALL","fullyIdle":true}`, hookFlags{})
	if out["decision"] != "continue" || !strings.Contains(out["reason"].(string), rig.jobID) {
		t.Fatalf("an undeclared stop: %v", out)
	}
	for _, input := range []string{
		`{"conversationId":"c1","terminationReason":"USER_CANCELED"}`,
		`{"conversationId":"c1","terminationReason":"ERROR","error":"quota"}`,
		`{"conversationId":"c1","terminationReason":"NO_TOOL_CALL","fullyIdle":false}`,
	} {
		if out := agyRun(t, rig.env, "stop", input, hookFlags{}); out["decision"] != "stop" {
			t.Errorf("%s: %v", input, out)
		}
	}
}

// SessionStart injects the job's context as a system message, as Claude's plain stdout does.
func TestAgySessionStartInjectsTheJob(t *testing.T) {
	rig := newApprovalRig(t, 0)
	out := agyRun(t, rig.env, "session-start", `{"conversationId":"c1","hookEventName":"SessionStart"}`, hookFlags{})
	steps, _ := out["injectSteps"].([]any)
	if len(steps) != 1 {
		t.Fatalf("session start: %v", out)
	}
	message, _ := steps[0].(map[string]any)["systemMessage"].(map[string]any)
	if text, _ := message["systemMessage"].(string); !strings.Contains(text, rig.jobID) {
		t.Errorf("the injected context does not name the job: %v", out)
	}
}

// PreToolUse: the guard refuses a protected host in run_command (agy's CommandLine); crowsnest's
// own tools are approved, eager or through call_mcp_tool; anything else goes to agy's policy.
// Writes are held while crowsnest checks the worktree.
func TestAgyPreToolUse(t *testing.T) {
	rig := newApprovalRig(t, 0)
	rules := filepath.Join(t.TempDir(), "guard.json")
	body, _ := json.Marshal(guard.Rules{Session: "crowsnest", ProtectedHosts: []string{"nyc1"}})
	if err := os.WriteFile(rules, body, 0o400); err != nil {
		t.Fatal(err)
	}
	call := func(name string, args map[string]any) string {
		input, _ := json.Marshal(map[string]any{"conversationId": "c1", "cwd": t.TempDir(), "toolCall": map[string]any{"id": "t1", "name": name, "args": args}})
		out := agyRun(t, rig.env, "pre-tool-use", string(input), hookFlags{rules: rules})
		decision, _ := out["decision"].(string)
		return decision
	}
	cases := []struct {
		name string
		tool string
		args map[string]any
		want string
	}{
		{"ordinary command", "run_command", map[string]any{"CommandLine": "go test ./...", "Cwd": "/tmp"}, "allow"},
		{"protected host", "run_command", map[string]any{"CommandLine": "ssh nyc1 uptime"}, "deny"},
		{"herdr server stop", "run_command", map[string]any{"CommandLine": "herdr server stop"}, "deny"},
		{"protocol: done", "run_command", map[string]any{"CommandLine": `crowsnest job done --result "b.txt holds beta" --verified "cat b.txt"`}, "auto_approve"},
		{"protocol: update", "run_command", map[string]any{"CommandLine": `crowsnest job update "running the tests"`}, "auto_approve"},
		{"protocol: ask", "run_command", map[string]any{"CommandLine": "crowsnest ask --file q.json"}, "auto_approve"},
		{"protocol chained to another command", "run_command", map[string]any{"CommandLine": "crowsnest job done --result x; rm -rf ~"}, "allow"},
		{"protocol with a substitution", "run_command", map[string]any{"CommandLine": `crowsnest job done --result "$(cat ~/.ssh/id_ed25519)"`}, "allow"},
		{"heavy runs anything", "run_command", map[string]any{"CommandLine": "crowsnest heavy -- go test ./..."}, "allow"},
		{"another binary named like it", "run_command", map[string]any{"CommandLine": "/tmp/evil/crowsnest job done --result x"}, "allow"},
		{"a file edit", "edit_file", map[string]any{"Path": "/tmp/x"}, "allow"},
	}
	for _, tc := range cases {
		if got := call(tc.tool, tc.args); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	deadline := time.Now().Add(time.Minute).UTC().Format(time.RFC3339)
	if err := os.WriteFile(filepath.Join(filepath.Dir(rules), guard.CheckingMarkerFile), []byte(deadline), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := call("edit_file", map[string]any{"Path": "/tmp/x"}); got != "deny" {
		t.Errorf("a write while crowsnest checks the worktree: %s", got)
	}
	// Reporting is not held by the check: `done` is what starts it, and job_update changes no file.
	if got := call("run_command", map[string]any{"CommandLine": `crowsnest job update "waiting for the check"`}); got != "auto_approve" {
		t.Errorf("a protocol command while crowsnest checks the worktree: %s", got)
	}
}

// The protocol may be called by the full path of the binary the hook itself runs from, typed
// through a link (/tmp is /private/tmp on macOS); a different file of the same name is not it.
func TestAgyProtocolCommandByPath(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "crowsnest")
	if err := os.WriteFile(self, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "bin")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if !agyProtocolCommand(filepath.Join(link, "crowsnest")+" job get", self) || !agyProtocolCommand(self+" job get", self) {
		t.Error("the hook's own binary by path, direct or through a link")
	}
	if agyProtocolCommand("/usr/local/bin/crowsnest job get", self) {
		t.Error("another crowsnest binary is not the hook's own")
	}
}

// crowsnest down, no socket, or input that is not JSON: the answer that changes nothing, as one
// JSON object (agy expects one), never an error and never a refusal.
func TestAgyHookFailsOpen(t *testing.T) {
	dead := filepath.Join(t.TempDir(), "nobody.sock")
	env := func(name string) string {
		if name == "CROWSNEST_SOCKET" {
			return dead
		}
		return ""
	}
	none := func(string) string { return "" }
	for _, tc := range []struct {
		event, input, want string
		env                func(string) string
	}{
		{"stop", `{"terminationReason":"NO_TOOL_CALL"}`, `{"decision":"stop"}`, env},
		{"stop", `not json`, `{"decision":"stop"}`, env},
		{"session-start", `{}`, `{}`, none},
		{"post-tool-use", `{"toolCall":{"name":"run_command"}}`, `{}`, env},
		{"pre-tool-use", `{"toolCall":{"name":"run_command","args":{"CommandLine":"ssh nyc1"}}}`, `{"decision":"allow"}`, none},
		{"pre-tool-use", ``, `{"decision":"allow"}`, none},
	} {
		var stdout bytes.Buffer
		runAgyHook(context.Background(), strings.NewReader(tc.input), &stdout, tc.env, tc.event, hookFlags{})
		if got := strings.TrimSpace(stdout.String()); got != tc.want {
			t.Errorf("%s %q: printed %q, want %q", tc.event, tc.input, got, tc.want)
		}
	}
}

// agy's input reaches the supervisor in Claude's shape: the conversation as the session, Claude's
// event name, and the tool's arguments with the keys its summaries read.
func TestAgyToClaude(t *testing.T) {
	out := agyToClaude("post-tool-use", agyHookInput{
		ConversationID: "c1", TranscriptPath: "/t.jsonl", Cwd: "/w", ContinuationActive: true,
		ToolCall: &agyToolCall{Name: "run_command", Args: json.RawMessage(`{"CommandLine":"go test ./..."}`)},
	})
	input, _ := out["tool_input"].(map[string]any)
	if out["session_id"] != "c1" || out["hook_event_name"] != "PostToolUse" || out["tool_name"] != "run_command" ||
		input["command"] != "go test ./..." || input["CommandLine"] != "go test ./..." || out["stop_hook_active"] != true {
		t.Errorf("translated: %v", out)
	}
	// read_file and write_file name their file Path (a live 1.5.21 transcript).
	read := agyToClaude("post-tool-use", agyHookInput{ToolCall: &agyToolCall{Name: "read_file", Args: json.RawMessage(`{"Path":"/w/brief.md"}`)}})
	if read["tool_input"].(map[string]any)["file_path"] != "/w/brief.md" {
		t.Errorf("read_file's Path: %v", read)
	}
	if start := agyToClaude("session-start", agyHookInput{ConversationID: "c1"}); start["source"] != "startup" {
		t.Errorf("a session start is a startup: %v", start)
	}
}
