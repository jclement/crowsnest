//go:build integration

// The migration against a real herdr (`mise run test:integration`): a throwaway session in the
// shape older versions left is arranged, and every pane keeps its id and its shell's process.
//
// The session helper enforces DESIGN.md section 15: the name must match ^crowsnest-test-, every
// herdr child gets an environment without HERDR_*, and teardown stops and deletes only the session
// it created.

package layout

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/scratchgit"
	"github.com/jclement/crowsnest/internal/store"
)

var integrationSession = regexp.MustCompile(`^crowsnest-test-[a-z0-9]+$`)

func startSession(t *testing.T) *herdr.Session {
	t.Helper()
	if _, err := exec.LookPath("herdr"); err != nil {
		t.Skip("herdr is not installed; skipping the real-herdr layout test")
	}
	suffix := make([]byte, 5)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	name := "crowsnest-test-" + hex.EncodeToString(suffix)
	if !integrationSession.MatchString(name) {
		t.Fatalf("refusing session %q", name)
	}
	session, err := herdr.EnsureSession(t.Context(), herdr.SessionOptions{Name: name, LogDir: t.TempDir(), StartTimeout: 20 * time.Second})
	t.Cleanup(func() {
		for _, verb := range []string{"stop", "delete"} {
			cmd := exec.Command("herdr", "session", verb, name, "--json") //nolint:gosec // the name is checked above
			cmd.Env = herdr.ScrubEnv(os.Environ())
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("herdr session %s: %v: %s", verb, err, out)
			}
		}
	})
	if err != nil || !session.Started {
		t.Fatalf("starting %s: %+v %v", name, session, err)
	}
	return session
}

func TestIntegrationArrangeAnOldSession(t *testing.T) {
	r := newRig(t)
	client := startSession(t).Client
	r.keeper = New(Options{Herdr: client, Store: r.db, OrchestratorDir: r.dir("orchestrator")})
	tallyho, gesture := r.project("Tallyho", "tallyho"), r.project("Tokengesture", "tokengesture")
	gitInit(t, r.dir("tallyho"))
	gitInit(t, r.dir("tokengesture"))
	// Standing agents that are stopped: each is known by the pane it last ran in.
	open := func(label, dir, kv string) {
		t.Helper()
		created, err := client.WorkspaceCreate(r.ctx, herdr.WorkspaceCreateParams{Label: label, Cwd: dir})
		if err != nil {
			t.Fatal(err)
		}
		if kv != "" {
			if err := r.db.SetKV(r.ctx, kv, created.RootPane.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	job := func(project int64, slug, title string) {
		t.Helper()
		id := r.job(store.JobRecord{Title: title, ProjectID: project, Dir: r.dir(slug)})
		name := oldTabLabel(id)
		created, err := client.WorktreeCreate(r.ctx, herdr.WorktreeCreateParams{Cwd: r.dir(slug), Branch: "job/" + name, Path: r.root + "/trees-" + name, Label: name})
		if err != nil {
			t.Fatal(err)
		}
		tab, err := client.TabCreate(r.ctx, herdr.TabCreateParams{WorkspaceID: created.Workspace.ID, Label: name, Cwd: created.Worktree.Path})
		if err != nil {
			t.Fatal(err)
		}
		r.update(id, func(j *store.JobRecord) {
			j.PaneID, j.WorkspaceID, j.WorkDir, j.AgentName = tab.RootPane.ID, created.Workspace.ID, created.Worktree.Path, name
		})
	}
	open("my notes", r.root, "")
	open("orchestrator", r.dir("orchestrator"), "orchestrator.pane_id")
	job(tallyho, "tallyho", "Build Tally Ho, an iPhone card-game scorekeeper")
	open("lead tokengesture", r.dir("tokengesture"), "lead.tokengesture.pane_id")
	open("lead tallyho", r.dir("tallyho"), "lead.tallyho.pane_id")
	job(gesture, "tokengesture", "Fix the menu bar redraw loop")

	listing := func() ([]string, map[string]int) {
		t.Helper()
		snapshot, err := client.Snapshot(r.ctx)
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, ws := range snapshot.Workspaces {
			var tabs []string
			for _, tab := range snapshot.Tabs {
				if tab.WorkspaceID == ws.ID {
					tabs = append(tabs, tab.Label)
				}
			}
			lines = append(lines, ws.Label+" ["+strings.Join(tabs, ", ")+"]")
		}
		shells := map[string]int{}
		for _, pane := range snapshot.Panes {
			info, err := client.PaneProcessInfo(r.ctx, pane.ID)
			if err != nil || info.ShellPID == 0 {
				t.Fatalf("pane %s: %+v %v", pane.ID, info, err)
			}
			shells[pane.ID] = info.ShellPID
		}
		return lines, shells
	}
	before, shells := listing()
	t.Logf("before:\n  %s", strings.Join(before, "\n  "))
	r.arrange()
	after, same := listing()
	t.Logf("after:\n  %s", strings.Join(after, "\n  "))
	want := []string{
		"Home [orchestrator]",
		"my notes [1]",
		// Opened by herdr itself, for the worktree of a repository with nothing open on it. Nothing
		// in it says so, and the human may have opened it, so it is left alone.
		"tallyho [1]",
		"Tokengesture [lead]",
		"Tokengesture: Fix the menu bar redraw loop [terminal, builder j_2]",
		"Tallyho [lead]",
		"Tallyho: Build Tally Ho, an iPhone card-game… [terminal, builder j_1]",
	}
	if !slices.Equal(after, want) {
		t.Fatalf("got\n  %s\nwant\n  %s", strings.Join(after, "\n  "), strings.Join(want, "\n  "))
	}
	if len(same) != len(shells) {
		t.Errorf("panes before %v, after %v", shells, same)
	}
	for pane, pid := range shells {
		if same[pane] != pid {
			t.Errorf("pane %s: shell %d before, %d after", pane, pid, same[pane])
		}
	}
	r.arrange()
	if again, _ := listing(); !slices.Equal(again, want) {
		t.Errorf("a second run gives\n  %s", strings.Join(again, "\n  "))
	}

	// Opening for real: a lead joins its project's workspace.
	pane, err := r.keeper.LeadPane(tallyho)(r.ctx, r.dir("tallyho"), map[string]string{"CROWSNEST": "1"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.PaneGet(r.ctx, pane)
	home, homeErr := client.PaneGet(r.ctx, mustKV(t, r, "lead.tallyho.pane_id"))
	if err != nil || homeErr != nil || got.WorkspaceID != home.WorkspaceID {
		t.Errorf("the lead's pane is in %s, its project in %s (%v, %v)", got.WorkspaceID, home.WorkspaceID, err, homeErr)
	}
}

// TestIntegrationAFirstWorktreeOpensOneProjectWorkspace: no second workspace for the repository.
func TestIntegrationAFirstWorktreeOpensOneProjectWorkspace(t *testing.T) {
	r := newRig(t)
	client := startSession(t).Client
	r.keeper = New(Options{Herdr: client, Store: r.db})
	alpha := r.project("Alpha Project", "alpha")
	gitInit(t, r.dir("alpha"))
	if _, err := r.keeper.OpenWorktree(r.ctx, herdr.WorktreeCreateParams{Cwd: r.dir("alpha"), Branch: "job/1", Path: r.root + "/tree"}, alpha, 1, "One"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.keeper.LeadPane(alpha)(r.ctx, r.dir("alpha"), nil); err != nil {
		t.Fatal(err)
	}
	list, err := client.WorkspaceList(r.ctx)
	if err != nil || len(list) != 2 || list[0].Label != "Alpha Project" || list[0].TabCount != 2 || list[1].Label != "Alpha Project: One" {
		t.Fatalf("workspaces %+v, %v", list, err)
	}
}

func gitInit(t *testing.T, dir string) {
	t.Helper()
	if err := scratchgit.Init(dir); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "commit", "-q", "--allow-empty", "-m", "start").CombinedOutput(); err != nil { //nolint:gosec // fixed arguments
		t.Fatalf("git commit: %v %s", err, out)
	}
}

func mustKV(t *testing.T, r *rig, key string) string {
	t.Helper()
	value, err := r.db.GetKV(r.ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestIntegrationCloseTerminal(t *testing.T) {
	r := newRig(t)
	client := startSession(t).Client
	keeper := New(Options{Herdr: client, Store: r.db})
	ws, err := client.WorkspaceCreate(r.ctx, herdr.WorkspaceCreateParams{Label: "tab test", Cwd: r.root})
	if err != nil {
		t.Fatal(err)
	}
	opened, err := keeper.OpenTerminal(r.ctx, ws.Workspace.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = client.PaneRun(r.ctx, opened.PaneID, "sleep 20"); err != nil {
		t.Fatal(err)
	}
	closed, err := keeper.CloseTerminal(r.ctx, opened.TabID, opened.PaneID, nil)
	if err != nil || !closed {
		t.Fatalf("failed to close terminal: %t %v", closed, err)
	}
	tabs, err := client.TabList(r.ctx, ws.Workspace.ID)
	if err != nil || len(tabs) != 1 || tabs[0].ID != ws.Tab.ID {
		t.Fatalf("expected only original tab: %+v %v", tabs, err)
	}
}

// TestIntegrationCloseProjectSpaces: against a real herdr, a close names the command running in a
// Space, closes the project's and its job's Spaces only, and leaves the job's worktree on disk.
func TestIntegrationCloseProjectSpaces(t *testing.T) {
	r := newRig(t)
	client := startSession(t).Client
	r.keeper = New(Options{Herdr: client, Store: r.db})
	alpha := r.project("Alpha", "alpha")
	gitInit(t, r.dir("alpha"))
	tree := r.root + "/tree"
	job := r.job(store.JobRecord{Title: "One", ProjectID: alpha})
	if _, err := r.keeper.OpenWorktree(r.ctx, herdr.WorktreeCreateParams{Cwd: r.dir("alpha"), Branch: "job/1", Path: tree}, alpha, job, "One"); err != nil {
		t.Fatal(err)
	}
	pane, err := r.keeper.LeadPane(alpha)(r.ctx, r.dir("alpha"), nil)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := client.WorkspaceCreate(r.ctx, herdr.WorkspaceCreateParams{Label: "by hand", Cwd: r.dir("alpha")})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.PaneRun(r.ctx, pane, "sleep 300"); err != nil {
		t.Fatal(err)
	}
	var spaces []ProjectSpace
	running := func() bool {
		if spaces, err = r.keeper.ProjectSpaces(r.ctx, alpha); err != nil {
			t.Fatal(err)
		}
		for _, space := range spaces {
			for _, p := range space.Panes {
				if p.ID == pane && slices.Contains(p.Running, "sleep") {
					return true
				}
			}
		}
		return false
	}
	for deadline := time.Now().Add(15 * time.Second); !running(); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the running command is not shown: %+v", spaces)
		}
	}
	seen := map[string]bool{}
	for _, space := range spaces {
		for _, p := range space.Panes {
			seen[p.ID] = true
		}
	}
	closed, err := r.keeper.CloseProjectSpaces(r.ctx, alpha, seen)
	if err != nil || len(closed) != 2 || closed[0].Err != nil || closed[1].Err != nil {
		t.Fatalf("closed %+v %v", closed, err)
	}
	left, err := client.WorkspaceList(r.ctx)
	if err != nil || len(left) != 1 || left[0].ID != mine.Workspace.ID {
		t.Fatalf("left open: %+v %v", left, err)
	}
	if _, err := os.Stat(tree + "/.git"); err != nil {
		t.Fatalf("the job's worktree went: %v", err)
	}
}
