package jobs

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/sandbox"
	"github.com/jclement/crowsnest/internal/store"
)

// sandboxProject makes a project with sandboxed workers switched on (or not).
func sandboxProject(t *testing.T, r *rig, on bool) int64 {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	dir := t.TempDir()
	slug := filepath.Base(dir)
	id, err := r.db.InsertProject(ctx, store.ProjectRecord{Slug: slug, Name: slug, Dir: dir, RootDir: dir, LeadStart: "manual", DefaultIsolate: -1, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.db.SetProjectSandbox(ctx, id, store.ProjectSandbox{Enabled: on}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestApplySandboxFollowsTheProjectAndTheParent(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, func(o *Options) { o.Sandbox = &SandboxConfig{} })
	on, off := sandboxProject(t, r, true), sandboxProject(t, r, false)
	worker := func(project int64) store.JobRecord {
		return store.JobRecord{Dir: "/src/shop", Engine: EngineClaude, Isolate: true, Role: "builder", ProjectID: project}
	}
	cases := []struct {
		name   string
		record store.JobRecord
		choice string
		parent *store.JobRecord
		want   bool
	}{
		{"a worker of a sandboxed project", worker(on), SandboxDefault, nil, true},
		{"the human chose off", worker(on), SandboxOff, nil, false},
		{"a project with the switch off", worker(off), SandboxDefault, nil, false},
		{"unfiled", worker(0), SandboxDefault, nil, false},
		{"a sandboxed parent's child, whatever the project says now", worker(off), SandboxDefault, &store.JobRecord{Sandbox: true}, true},
		{"codex is not sandboxed in phase 1", func() store.JobRecord { j := worker(on); j.Engine = EngineCodex; return j }(), SandboxDefault, nil, false},
		{"no worktree", func() store.JobRecord { j := worker(on); j.Isolate = false; return j }(), SandboxDefault, nil, false},
		{"a reviewer", func() store.JobRecord { j := worker(on); j.ReviewOf = 4; return j }(), SandboxDefault, nil, false},
		{"a fix job", func() store.JobRecord { j := worker(on); j.FixOf = 4; return j }(), SandboxDefault, nil, false},
		{"no directory", func() store.JobRecord { j := worker(on); j.Dir = ""; return j }(), SandboxDefault, nil, false},
	}
	for _, c := range cases {
		record := c.record
		if err := r.svc.applySandbox(ctx, &record, c.choice, c.parent); err != nil {
			t.Fatal(err)
		}
		if record.Sandbox != c.want {
			t.Errorf("%s: sandbox = %v, want %v", c.name, record.Sandbox, c.want)
		}
	}
	// A server without sandboxes sandboxes nothing, whatever a project says.
	plain := newRig(t, nil)
	record := worker(sandboxProject(t, plain, true))
	if err := plain.svc.applySandbox(ctx, &record, SandboxDefault, nil); err == nil {
		t.Fatal("missing sbx must block job creation")
	}
	if record.Sandbox {
		t.Fatal("a server without sbx sandboxed a job")
	}
}

func TestOnlyTheHumanTurnsTheSandboxOff(t *testing.T) {
	d := newDelegateRig(t, DelegationLimits{})
	parent, caller := d.parent(CreateInput{})
	_, err := d.svc.CreateForAgent(context.Background(), CreateInput{Brief: "Escape", Dir: parent.WorkDir, Sandbox: "off"}, caller)
	if err == nil || !strings.Contains(err.Error(), "only the human") {
		t.Fatalf("an agent's sandbox off was not refused: %v", err)
	}
	if _, err := d.svc.CreateForAgent(context.Background(), CreateInput{Brief: "Odd", Dir: parent.WorkDir, Sandbox: "sideways"}, caller); err == nil {
		t.Fatal("a bad sandbox choice was accepted")
	}
	if _, err := sandboxChoice("OFF"); err != nil {
		t.Fatal(err)
	}
}

func TestAnUnsandboxedChildOfASandboxedJobWaitsForTheHuman(t *testing.T) {
	r := newRig(t, nil)
	parent := store.JobRecord{ID: 7, Sandbox: true, Engine: EngineClaude, Isolate: true, RootDir: "/src/shop-wt"}
	child := store.JobRecord{Dir: "/src/shop-wt/pkg", Engine: EngineClaude, Isolate: true}
	wider := r.svc.widerThanAllowed(context.Background(), creator{origin: OriginAgent, parent: &parent}, child)
	if !strings.Contains(strings.Join(wider, "; "), "outside a sandbox") {
		t.Fatalf("wider = %v", wider)
	}
	child.Sandbox = true
	if wider := r.svc.widerThanAllowed(context.Background(), creator{origin: OriginAgent, parent: &parent}, child); len(wider) != 0 {
		t.Fatalf("a sandboxed child inside its parent should start at once: %v", wider)
	}
}

func TestProjectSandboxSettingsRoundTrip(t *testing.T) {
	r := newRig(t, nil)
	id := sandboxProject(t, r, true)
	want := store.ProjectSandbox{Enabled: true, Hosts: "registry.npmjs.org\nmise.jdx.dev", CPUs: 4, Memory: "6g", Prepare: "apt-get install -y libatomic1"}
	if err := r.db.SetProjectSandbox(context.Background(), id, want); err != nil {
		t.Fatal(err)
	}
	got, err := r.db.GetProjectSandbox(context.Background(), id)
	if err != nil || got != want {
		t.Fatalf("got %+v %v", got, err)
	}
	if any, _ := r.db.AnySandboxProject(context.Background()); !any {
		t.Fatal("AnySandboxProject")
	}
}

func TestSetProjectSandboxValidatesAndKeepsProtectedHostsOff(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, func(o *Options) {
		o.Sandbox = &SandboxConfig{ProtectedHosts: []string{"nyc1", "server-nyc1.barreleye.app"}, Run: func(context.Context, ...string) (sandbox.Result, error) {
			return sandbox.Result{Stdout: `{"status":"stopped"}`}, nil
		}}
	})
	id := sandboxProject(t, r, false)
	view, err := r.svc.SetProjectSandbox(ctx, id, ProjectSandbox{Enabled: true, Hosts: "registry.npmjs.org\nserver-nyc1.barreleye.app, 10.0.0.1\n*.evil.example", CPUs: 2, Memory: "6G"})
	if err != nil {
		t.Fatal(err)
	}
	if !view.Enabled || view.Hosts != "registry.npmjs.org" || view.Memory != "6g" || !view.Available {
		t.Fatalf("view = %+v", view)
	}
	for _, bad := range []ProjectSandbox{{CPUs: 99}, {Memory: "lots"}, {Prepare: strings.Repeat("x", 5000)}} {
		if _, err := r.svc.SetProjectSandbox(ctx, id, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	plain := newRig(t, nil)
	if _, err := plain.svc.SetProjectSandbox(ctx, sandboxProject(t, plain, false), ProjectSandbox{Enabled: true}); err == nil {
		t.Fatal("a server without sbx let the switch be turned on")
	}
}
