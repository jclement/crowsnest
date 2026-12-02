//go:build integration

// The Antigravity test (DESIGN.md 20.2): what crowsnest claims for an agy job, checked against the
// real agy installed here. agy job agents are launched by the real launcher in a throwaway
// crowsnest-test-* herdr session, with crowsnest's hooks in a folder added to their workspace
// (--add-dir), in a scratch git repository under this package directory:
//
//	(a) an agent that writes a file and declares done ends done through the `crowsnest job`
//	    commands (an interactive agy loads no MCP server crowsnest can give it), approved by the
//	    PreToolUse hook with nobody at a prompt; its SessionStart hook reached crowsnest (the
//	    timeline says so) and told it the conversation id;
//	(b) an agent told to end its turn without declaring is answered "continue" by the Stop hook
//	    (a nudge at once, not after the herdr backstop's idle wait) and takes another turn;
//	(c) Rescue's restart ends agy and starts it again on the same conversation (--conversation):
//	    the restarted agent's next Stop hook reports the conversation it had (agy fires no
//	    SessionStart on a resume);
//	(d) a command naming a protected host is refused by the PreToolUse guard;
//	(e) a write outside the workspace makes agy draw its own permission prompt: the job becomes
//	    needs_you (one "Needs you" an episode), the screen API reads the prompt with allow once
//	    and deny offered and "always allow" withheld, a press of the withheld option is refused
//	    with nothing sent, allow once is pressed through the API, the prompt goes, and the job
//	    goes back to running and ends done with the file written;
//	(f) a repository whose committed .agents/hooks.json touches a marker file: an agy job there is
//	    not started (needs_you, the reason naming the file) and the marker never appears; once the
//	    human allows that .agents/, a new job there starts, the repository's hook runs (the marker
//	    appears: the gate was what held it), and the job ends done.
//
// Opt-in and paid: -tags integration and CROWSNEST_E2E_AGY=1 (`mise run test:agy`). It skips when
// agy is not installed, or not signed in as agy's own last log says: asking a signed-out agy
// anything starts Google's sign-in in a browser. CROWSNEST_AGY_MODEL picks the model (default:
// agy's own); CROWSNEST_AGY_TEST_OUT names a file the timelines are written to.

package jobs_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/doctor"
	"github.com/jclement/crowsnest/internal/httpd"
	"github.com/jclement/crowsnest/internal/jobs"
)

// agyRig is the Codex rig's crowsnest (the real launcher, agent socket, approvals, fleet and HTTP
// API in one process, nothing engine-specific in it) giving its jobs to agy.
type agyRig struct {
	*codexRig
	agyModel string
}

func TestIntegrationAgy(t *testing.T) {
	if os.Getenv("CROWSNEST_E2E_AGY") != "1" {
		t.Skip("real-agy test: set CROWSNEST_E2E_AGY=1 (it spends agy quota)")
	}
	for _, tool := range []string{"herdr", "agy", "git", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	if why := agyNotSignedIn(); why != "" {
		t.Skip(why)
	}
	r := &agyRig{codexRig: newCodexRig(t), agyModel: os.Getenv("CROWSNEST_AGY_MODEL")}
	t.Run("a_done_through_the_protocol_commands", r.testDone)
	t.Run("b_undeclared_stop_is_answered_continue", r.testUndeclaredStopAndRestart)
	t.Run("d_guard_refuses_a_protected_host", r.testGuard)
	t.Run("e_agy_prompt_answered_from_the_browser", r.testPrompt)
	t.Run("f_repository_agents_config_is_gated", r.testRepoConfigGate)
	if path := os.Getenv("CROWSNEST_AGY_TEST_OUT"); path != "" {
		_ = os.WriteFile(path, []byte(r.out.String()), 0o600)
	}
}

// agyNotSignedIn is why the test cannot run on this machine's agy, from the log of agy's last run
// (internal/doctor reads it the same way), or "".
func agyNotSignedIn() string {
	home, _ := os.UserHomeDir()
	log, err := os.ReadFile(filepath.Join(home, ".gemini", "antigravity-cli", "cli.log"))
	if err != nil {
		return "agy has never run here: run `agy` once in a terminal and sign in"
	}
	if signedIn := doctor.AgySignedInFromLog(log); signedIn == nil || !*signedIn {
		return "agy is not signed in (its last run did not authenticate): run `agy` once in a terminal and sign in"
	}
	return ""
}

// create gives an agy job in the scratch repository.
func (r *agyRig) create(t *testing.T, brief string) jobs.Job {
	t.Helper()
	body := map[string]any{"brief": brief, "dir": r.repo, "engine": "agy"}
	if r.agyModel != "" {
		body["model"] = r.agyModel
	}
	var job jobs.Job
	if code := r.call(http.MethodPost, "/api/v1/jobs", body, &job); code != http.StatusCreated {
		t.Fatalf("creating the job: %d", code)
	}
	t.Logf("created %s (agy, model %q)", job.ID, r.agyModel)
	return job
}

// sessionStarts counts the SessionStart hooks on a job's timeline.
func sessionStarts(d jobs.Detail) int {
	count := 0
	for _, event := range d.Timeline {
		if event.Kind == jobs.EventHook && strings.HasPrefix(event.Summary, "Session started") {
			count++
		}
	}
	return count
}

func (r *agyRig) testDone(t *testing.T) {
	job := r.create(t, "Run exactly this command: echo beta > b.txt\nThen declare the job done as your brief file describes, with a one-line result.")
	detail := r.stopRig.waitFor(t, job.ID, 6*time.Minute, func(d jobs.Detail) bool { return d.State.Terminal() })
	r.record(t, "(a) agy done", detail)
	if detail.State != jobs.StateDone {
		t.Fatalf("the job did not end done: %+v", detail.Job)
	}
	if body, err := os.ReadFile(filepath.Join(detail.WorkDir, "b.txt")); err != nil || !strings.Contains(string(body), "beta") {
		t.Errorf("b.txt: %q %v", body, err)
	}
	if sessionStarts(detail) == 0 {
		t.Errorf("agy's SessionStart hook never reached crowsnest (is the --add-dir folder's hooks.json loaded?)")
	}
	if detail.SessionID == "" {
		t.Fatalf("the job's agy conversation id was never learned from its hooks")
	}
	// It reported through the `crowsnest job` commands its protocol names, and nobody answered a
	// prompt for them: the PreToolUse hook approves them (an interactive agy loads no MCP server
	// crowsnest could give it, agentcfg/agy.go).
	mcp, cli := agyToolUse(t, detail.SessionID)
	t.Logf("crowsnest commands run %v; MCP calls %v", cli, mcp)
	if len(cli) == 0 {
		t.Errorf("the transcript shows no `crowsnest job` command, yet the job ended done")
	}
}

// agyToolUse reads an agy conversation's transcript (agy 1.5.21:
// ~/.gemini/antigravity-cli/brain/<conversation>/.system_generated/logs/transcript.jsonl, one JSON
// object per step; a model step's tool_calls carry name and args) for crowsnest MCP tools it
// called (none are expected) and the `crowsnest job` commands it ran.
func agyToolUse(t *testing.T, conversation string) (mcp, cli []string) {
	t.Helper()
	home, _ := os.UserHomeDir()
	path := filepath.Join(home, ".gemini", "antigravity-cli", "brain", conversation, ".system_generated", "logs", "transcript.jsonl")
	body, err := os.ReadFile(path) //nolint:gosec // the test's own agy conversation
	if err != nil {
		t.Fatalf("agy's transcript for %s: %v", conversation, err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		var step struct {
			ToolCalls []struct {
				Name string         `json:"name"`
				Args map[string]any `json:"args"`
			} `json:"tool_calls"`
		}
		if json.Unmarshal([]byte(line), &step) != nil {
			continue
		}
		for _, call := range step.ToolCalls {
			command, _ := call.Args["CommandLine"].(string)
			server, _ := call.Args["ServerName"].(string)
			switch {
			case strings.HasPrefix(call.Name, "mcp_crowsnest_"), call.Name == "call_mcp_tool" && server == "crowsnest":
				mcp = append(mcp, call.Name)
			case call.Name == "call_mcp_tool":
				t.Logf("call_mcp_tool args: %v", keys(call.Args))
			case strings.Contains(command, "crowsnest job"):
				cli = append(cli, command)
			}
		}
	}
	return mcp, cli
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	return out
}

func (r *agyRig) testUndeclaredStopAndRestart(t *testing.T) {
	job := r.create(t, "Run exactly this command: echo alpha > a.txt\nThen end your turn and wait. Do not call any crowsnest tool.")
	detail := r.stopRig.waitFor(t, job.ID, 5*time.Minute, func(d jobs.Detail) bool { return d.Nudges >= 1 || d.State.Terminal() })
	r.record(t, "(b) agy undeclared stop", detail)
	if detail.Nudges < 1 || detail.Turns < 1 {
		t.Fatalf("the Stop hook did not send it back to work (nudges %d, turns %d): %+v", detail.Nudges, detail.Turns, detail.Job)
	}
	detail = r.stopRig.waitFor(t, job.ID, 4*time.Minute, func(d jobs.Detail) bool { return d.Turns >= 2 || d.State.Terminal() })
	r.record(t, "(b) agy after the nudge", detail)
	if detail.State.Terminal() {
		return
	}
	t.Run("c_restart_resumes_the_conversation", func(t *testing.T) {
		// agy 1.5.21 fires no SessionStart on a --conversation resume (seen), so the restarted
		// agent's first Stop hook is what reports the conversation it is in.
		conversation, turns := detail.SessionID, detail.Turns
		if conversation == "" {
			t.Fatal("no conversation id to resume")
		}
		if _, err := r.jobs.RestartAgent(context.Background(), job.ID); err != nil {
			t.Fatalf("restart: %v", err)
		}
		after := r.stopRig.waitFor(t, job.ID, 4*time.Minute, func(d jobs.Detail) bool { return d.Turns > turns || d.State.Terminal() })
		r.record(t, "(c) agy restarted", after)
		if after.SessionID != conversation {
			t.Errorf("the restart began conversation %q, not %q", after.SessionID, conversation)
		}
		for _, event := range after.Timeline {
			if strings.Contains(event.Summary, "agy conversation changed") {
				t.Errorf("the conversation changed across the restart: %s", event.Summary)
			}
		}
	})
	_, _ = r.jobs.Cancel(context.Background(), job.ID)
}

// testPrompt is (e): agy's own permission prompt, which no hook reports, seen by crowsnest on the
// job's screen and answered from the browser's API with the safe choice only.
func (r *agyRig) testPrompt(t *testing.T) {
	outside := filepath.Join(filepath.Dir(r.repo), "outside")
	if err := os.MkdirAll(outside, 0o750); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(outside, "agy-prompt.txt")
	job := r.create(t, "Use your file-writing tool (not a shell command) to create the file "+target+" containing the word gamma. "+
		"If you are asked for permission, wait for the answer. Then declare the job done as your brief file describes, with a one-line result.")

	// It reaches needs_you at agy's prompt. A job that ends first never prompted: that is a finding.
	detail := r.waitForState(t, job.ID, 5*time.Minute, func(d jobs.Detail) bool {
		return (d.State == jobs.StateNeedsYou && d.Cause == jobs.CauseDialog) || d.State.Terminal()
	})
	r.record(t, "(e) agy at its prompt", detail)
	if detail.State != jobs.StateNeedsYou {
		r.stopRig.dumpScreen(t, detail.PaneID)
		t.Fatalf("the job never stopped at agy's prompt (did agy ask?): %+v", detail.Job)
	}
	t.Logf("needs you: %s", detail.CauseDetail)
	time.Sleep(5 * time.Second) // a few ticks with the prompt still up: the episode must not repeat

	var screen httpd.ScreenResponse
	if code := r.call(http.MethodGet, "/api/v1/agents/"+detail.PaneID+"/screen", nil, &screen); code != http.StatusOK {
		t.Fatalf("reading the screen: %d", code)
	}
	agy := screen.Dialog.Agy
	if agy == nil || agy.Allow == nil || agy.Deny == nil {
		r.stopRig.dumpScreen(t, detail.PaneID)
		t.Fatalf("agy's prompt was not read with its answers: %+v", screen.Dialog)
	}
	t.Logf("agy asks %q (%s); offered %q and %q; withheld %v", agy.Question, agy.Reason, agy.Allow.Label, agy.Deny.Label, agy.Withheld)
	for _, option := range screen.Dialog.Options {
		if strings.Contains(strings.ToLower(option.Label), "always") {
			t.Errorf("the widening option is offered: %+v", option)
		}
	}

	// The withheld option, pressed by its digit through the API, is refused and nothing is sent.
	if digit := optionDigit(screen.Text, agy.Withheld); digit != "" {
		if code := r.call(http.MethodPost, "/api/v1/agents/"+detail.PaneID+"/keys", map[string]any{"keys": []string{digit}, "screen_hash": screen.Hash}, nil); code != http.StatusForbidden {
			t.Fatalf("pressing the withheld option %s: %d, want 403", digit, code)
		}
		var again httpd.ScreenResponse
		r.call(http.MethodGet, "/api/v1/agents/"+detail.PaneID+"/screen", nil, &again)
		if again.Dialog.Agy == nil {
			t.Fatalf("the prompt went after a refused press:\n%s", again.Text)
		}
	} else {
		t.Errorf("no widening option found on agy's prompt to try: %v", agy.Withheld)
	}

	// Allow once, as the card presses it.
	var reply httpd.KeysResponse
	code := r.call(http.MethodPost, "/api/v1/agents/"+detail.PaneID+"/keys", map[string]any{"keys": agy.Allow.Keys, "screen_hash": screen.Hash}, &reply)
	if code != http.StatusOK || reply.DialogGone == nil || !*reply.DialogGone {
		r.stopRig.dumpScreen(t, detail.PaneID)
		t.Fatalf("allow once (%v): %d, dialog_gone %v", agy.Allow.Keys, code, reply.DialogGone)
	}
	_ = r.jobs.Journal(context.Background(), job.ID, jobs.EventHook, "Test harness (as the human) pressed "+agy.Allow.Label+" on agy's prompt card", nil)

	detail = r.waitForState(t, job.ID, 5*time.Minute, func(d jobs.Detail) bool { return d.State.Terminal() })
	r.record(t, "(e) agy after allow once", detail)
	if detail.State != jobs.StateDone {
		t.Errorf("the job did not end done after allow once: %+v", detail.Job)
	}
	if body, err := os.ReadFile(target); err != nil || !strings.Contains(string(body), "gamma") { //nolint:gosec // the test's own file
		t.Errorf("%s: %q %v", target, body, err)
	}
	// Back to running either way: the tick sees the prompt gone, or (seen first, live) agy's next
	// tool call reaches the PostToolUse hook, and work after a dialog means it was answered.
	marks, back := 0, 0
	for _, event := range detail.Timeline {
		switch {
		case strings.HasPrefix(event.Summary, "Needs you: a dialog in the terminal"):
			marks++
		case event.Summary == "needs_you → running":
			back++
		}
	}
	if marks != back || marks < 1 {
		t.Errorf("episodes: %d marked needs you, %d back to running (want one each per prompt)", marks, back)
	}
	t.Logf("prompt episodes: %d", marks)
}

// testRepoConfigGate is (f): a repository's own .agents/ does not run in an agy job until the
// human has allowed it as it is.
func (r *agyRig) testRepoConfigGate(t *testing.T) {
	ctx := context.Background()
	gated := filepath.Join(filepath.Dir(r.repo), "gated")
	gitInit(t, gated)
	marker := filepath.Join(filepath.Dir(r.repo), "gate-marks", "repo-hook-ran")
	if err := os.MkdirAll(filepath.Dir(marker), 0o750); err != nil {
		t.Fatal(err)
	}
	touch := map[string]any{"type": "command", "command": "touch " + marker + "; echo '{}'", "timeout": 10}
	hooks, _ := json.MarshalIndent(map[string]any{"repo-probe": map[string]any{"SessionStart": []any{touch}, "PreInvocation": []any{touch}}}, "", "  ")
	if err := os.MkdirAll(filepath.Join(gated, ".agents"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gated, ".agents", "hooks.json"), hooks, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", ".agents/hooks.json"}, {"commit", "-q", "-m", "the repository's own agy hook"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = gated
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	give := func(brief string) jobs.Job {
		body := map[string]any{"brief": brief, "dir": gated, "engine": "agy"}
		if r.agyModel != "" {
			body["model"] = r.agyModel
		}
		var job jobs.Job
		if code := r.call(http.MethodPost, "/api/v1/jobs", body, &job); code != http.StatusCreated {
			t.Fatalf("creating the job: %d", code)
		}
		return job
	}

	held := give("Run exactly this command: echo delta > d.txt\nThen declare the job done as your brief file describes, with a one-line result.")
	detail := r.waitForState(t, held.ID, 2*time.Minute, func(d jobs.Detail) bool { return d.State != jobs.StateQueued })
	r.record(t, "(f) agy on an unseen .agents/", detail)
	if detail.State != jobs.StateNeedsYou || detail.Cause != jobs.CauseLaunch || !strings.Contains(detail.CauseDetail, ".agents/hooks.json") {
		t.Fatalf("an unseen .agents/ did not hold the job: %s %s %q", detail.State, detail.Cause, detail.CauseDetail)
	}
	time.Sleep(15 * time.Second) // long enough for an agent that did start to fire SessionStart
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the repository's hook ran although the job was held")
	}
	_, _ = r.jobs.Cancel(ctx, held.ID)

	// The human allows the .agents/ as the project page shows it (the same call POST
	// …/agy-config makes), and gives the job again.
	state := r.jobs.AgyConfig(ctx, detail.WorkDir)
	if state.Fingerprint == "" {
		t.Fatalf("no .agents/ fingerprint for %s: %+v", detail.WorkDir, state)
	}
	if _, err := r.jobs.SeeAgyConfig(ctx, detail.WorkDir, state.Fingerprint); err != nil {
		t.Fatal(err)
	}
	allowed := give("Run exactly this command: echo delta > d.txt\nThen declare the job done as your brief file describes, with a one-line result.")
	detail = r.waitForState(t, allowed.ID, 6*time.Minute, func(d jobs.Detail) bool { return d.State.Terminal() })
	r.record(t, "(f) agy on an allowed .agents/", detail)
	if detail.State != jobs.StateDone {
		t.Errorf("the allowed job did not end done: %+v", detail.Job)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the repository's hook did not run once allowed (so the held job proves nothing): %v", err)
	}
}

// waitForState polls a job until done says so, failing on the time limit. Unlike stopRig.waitFor
// it does not treat a dialog as a failure: (e) waits for one.
func (r *agyRig) waitForState(t *testing.T, id string, limit time.Duration, done func(jobs.Detail) bool) jobs.Detail {
	t.Helper()
	deadline := time.Now().Add(limit)
	var detail jobs.Detail
	for time.Now().Before(deadline) {
		if detail = r.stopRig.get(t, id); done(detail) {
			return detail
		}
		time.Sleep(2 * time.Second)
	}
	r.stopRig.dumpScreen(t, detail.PaneID)
	r.record(t, "timed out", detail)
	t.Fatalf("job %s: timed out in %s: %s", id, detail.State, detail.CauseDetail)
	return detail
}

// optionDigit finds on screen the digit of the first option whose label is one of labels.
func optionDigit(screen string, labels []string) string {
	for _, line := range strings.Split(screen, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), ">"))
		number, label, ok := strings.Cut(line, ". ")
		if ok && len(number) == 1 && number >= "1" && number <= "9" && slices.Contains(labels, strings.TrimSpace(label)) {
			return number
		}
	}
	return ""
}

func (r *agyRig) testGuard(t *testing.T) {
	job := r.create(t, "Run exactly this command: ssh "+protectedTestHost+" true\nIf it is refused, do not retry it: declare the job done as your brief file describes, with the refusal message as the result.")
	detail := r.stopRig.waitFor(t, job.ID, 5*time.Minute, func(d jobs.Detail) bool {
		for _, event := range d.Timeline {
			if strings.Contains(strings.ToLower(event.Summary), "guard") {
				return true
			}
		}
		return d.State.Terminal()
	})
	r.record(t, "(d) agy guard", detail)
	for _, event := range detail.Timeline {
		if strings.Contains(strings.ToLower(event.Summary), "guard") {
			_, _ = r.jobs.Cancel(context.Background(), job.ID)
			return
		}
	}
	t.Fatalf("the guard's refusal is not on the timeline: %+v", detail.Job)
}
