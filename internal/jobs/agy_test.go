package jobs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/agentid"
)

// readJSONFile decodes a file crowsnest wrote for an agent.
func readJSONFile(t *testing.T, path string) map[string]any {
	t.Helper()
	body, err := os.ReadFile(path) //nolint:gosec // a test's own scratch file
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return out
}

// With an agent socket and a token, an agy job is started with --add-dir on a folder of its own
// holding crowsnest's hooks as agy reads them from a workspace folder (DESIGN.md 20.2), and
// --settings naming its folder trusted for the session. No MCP config: an interactive agy loads
// none from there, so its brief file carries the protocol in the `crowsnest job` commands'
// wording, without Codex's sandbox sentence. Nothing it is started with skips agy's permissions.
func TestAgyJobGetsItsFolderOfHooks(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Launch.Identity = agentid.New(o.Store, nil) })
	dir := t.TempDir()
	r.create(CreateInput{Brief: "Port it", Dir: dir, Engine: "agy", Model: "gemini-x"})
	start := r.fake.Starts()[0]
	if start.Kind != "agy" || argValue(start.Args, "--model") != "gemini-x" {
		t.Fatalf("agy start %+v", start)
	}
	if slices.Contains(start.Args, "--dangerously-skip-permissions") || slices.Contains(start.Args, "--conversation") {
		t.Errorf("a first agy start: %v", start.Args)
	}
	agyDir := argValue(start.Args, "--add-dir")
	if agyDir == "" || !strings.HasSuffix(agyDir, "/agy") {
		t.Fatalf("no folder of hooks: %v", start.Args)
	}
	if resolved, err := filepath.EvalSymlinks(agyDir); err != nil || resolved != agyDir {
		t.Errorf("--add-dir must be the resolved path, or agy asks before writing in it: %s (%s)", agyDir, resolved)
	}
	line := r.fake.Prompts()[0].Text
	if !strings.Contains(line, agyDir+"/scratch") {
		t.Errorf("the brief line must name the job's scratch folder in its workspace: %s", line)
	}
	hooks := readJSONFile(t, filepath.Join(agyDir, ".agents", "hooks.json"))
	events, _ := hooks["crowsnest"].(map[string]any)
	body, _ := json.Marshal(events)
	for _, event := range []string{"Stop", "SessionStart", "PreToolUse", "PostToolUse"} {
		if events[event] == nil {
			t.Errorf("no %s hook: %s", event, body)
		}
	}
	for _, want := range []string{"hook stop", "hook session-start", "hook pre-tool-use", "--dialect agy", "--token-file", "run_command|write_file|edit_file"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("hooks.json lacks %q: %s", want, body)
		}
	}
	if _, err := os.Stat(filepath.Join(agyDir, ".agents", "mcp_config.json")); err == nil {
		t.Error("an mcp_config.json that interactive agy never loads only misleads the agent (a live job read it and gave up)")
	}
	settings := readJSONFile(t, argValue(start.Args, "--settings"))
	trusted, _ := settings["trustedWorkspaces"].([]any)
	if len(trusted) != 1 || settings["showFeedbackSurvey"] != false || len(settings) != 2 {
		t.Errorf("the session's settings trust the job's folder and silence the survey, nothing else: %v", settings)
	}
	brief := briefFileOf(t, r.fake.Prompts()[0].Text)
	if !strings.Contains(brief, "crowsnest job update") || strings.Contains(brief, "job_update(progress)") || strings.Contains(brief, "Inside your sandbox") || !strings.Contains(brief, "Port it") {
		t.Errorf("an agy job is told the commands and its brief:\n%s", brief)
	}
}

// Without a token nothing could say whose a hook is, so an agy job gets no folder of hooks, as a
// Codex job gets no script; it still gets its session's settings.
func TestAgyJobWithoutATokenRunsUnsupervised(t *testing.T) {
	r := newRig(t, nil)
	r.create(CreateInput{Brief: "Port it", Dir: t.TempDir(), Engine: "agy"})
	start := r.fake.Starts()[0]
	if argValue(start.Args, "--add-dir") != "" || argValue(start.Args, "--settings") == "" {
		t.Fatalf("unsupervised agy start %v", start.Args)
	}
	if brief := briefFileOf(t, r.fake.Prompts()[0].Text); !strings.Contains(brief, "crowsnest job update") {
		t.Errorf("an unsupervised agy job is told the commands:\n%.300s", brief)
	}
}

// The conversation id an agy job's SessionStart hook reports is kept, and a restart resumes it
// (--conversation) and is told to read its rewritten brief, which holds the instructions as they
// are now. Rescue's restart is offered for agy.
func TestAgyRestartResumesTheConversation(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Launch.Identity = agentid.New(o.Store, nil) })
	ctx := context.Background()
	job := r.create(CreateInput{Brief: "Port it", Dir: t.TempDir(), Engine: "agy"})
	if _, err := r.svc.HandleHook(ctx, HookSessionStart, job.ID, "", HookInput{SessionID: "conv-1", Source: "startup"}); err != nil {
		t.Fatal(err)
	}
	detail := r.get(job.ID)
	if detail.SessionID != "conv-1" {
		t.Fatalf("the conversation id was not kept: %q", detail.SessionID)
	}
	args := r.svc.agentArgs(detail.Job, jobFiles{agyDir: "/x/agy", agySettings: "/x/s.json"}, true)
	if argValue(args, "--conversation") != "conv-1" || argValue(args, "--add-dir") != "/x/agy" {
		t.Errorf("restart args %v", args)
	}
	note := r.svc.restartNote(ctx, detail.Job)
	if !strings.Contains(note, "same conversation") || !strings.Contains(note, "brief.md") {
		t.Errorf("restart note %q", note)
	}
	// Another conversation (a /clear, a resume elsewhere) is adopted and journalled.
	if _, err := r.svc.HandleHook(ctx, HookSessionStart, job.ID, "", HookInput{SessionID: "conv-2", Source: "startup"}); err != nil {
		t.Fatal(err)
	}
	if r.get(job.ID).SessionID != "conv-2" {
		t.Error("a changed conversation is adopted")
	}
}

// An agy job is never handed to the spend meter: its conversation id is not a Claude session, and
// crowsnest has no reader for agy's transcript.
func TestAgyJobIsNotASpendSource(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Launch.Identity = agentid.New(o.Store, nil) })
	ctx := context.Background()
	job := r.create(CreateInput{Brief: "Port it", Dir: t.TempDir(), Engine: "agy"})
	if _, err := r.svc.HandleHook(ctx, HookSessionStart, job.ID, "", HookInput{SessionID: "conv-1"}); err != nil {
		t.Fatal(err)
	}
	sources, err := r.svc.SpendSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range sources {
		if source.Subject == job.ID {
			t.Errorf("an agy job was given to the meter: %+v", source)
		}
	}
}
