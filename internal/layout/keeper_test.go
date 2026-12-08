package layout

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/herdr/fake"
	"github.com/jclement/crowsnest/internal/store"
)

// rig is a keeper over a fake herdr and a real store.
type rig struct {
	t      *testing.T
	ctx    context.Context
	fake   *fake.Fake
	db     *store.Store
	keeper *Keeper
	root   string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "layout.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	r := &rig{t: t, ctx: ctx, fake: fake.New(), db: db, root: t.TempDir()}
	r.keeper = New(Options{Herdr: r.fake, Store: db, OrchestratorDir: r.dir("orchestrator")})
	return r
}

func (r *rig) dir(name string) string {
	r.t.Helper()
	dir := filepath.Join(r.root, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		r.t.Fatal(err)
	}
	return dir
}

func (r *rig) project(name, slug string) int64 {
	r.t.Helper()
	dir := r.dir(slug)
	id, err := r.db.InsertProject(r.ctx, store.ProjectRecord{Name: name, Slug: slug, Dir: dir, RootDir: dir, LeadStart: "manual", DefaultIsolate: -1})
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *rig) job(record store.JobRecord) int64 {
	r.t.Helper()
	if record.State == "" {
		record.State = "running"
	}
	if record.Role == "" {
		record.Role = "builder"
	}
	record.Engine, record.VerifiedJSON, record.NotVerifiedJSON = "claude", "[]", "[]"
	id, err := r.db.InsertJob(r.ctx, record)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *rig) update(id int64, change func(*store.JobRecord)) {
	r.t.Helper()
	record, err := r.db.GetJob(r.ctx, id)
	if err != nil {
		r.t.Fatal(err)
	}
	change(&record)
	if err := r.db.UpdateJob(r.ctx, record); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) agent(pane, name string) {
	r.t.Helper()
	if err := r.fake.AddAgent(pane, name, "claude", herdr.StatusWorking, "session-"+name); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) arrange() {
	r.t.Helper()
	if err := r.keeper.Arrange(r.ctx); err != nil {
		r.t.Fatal(err)
	}
}

// listing is the session as "label [tab, tab]" per workspace.
func (r *rig) listing() []string {
	r.t.Helper()
	snapshot, err := r.fake.Snapshot(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, ws := range snapshot.Workspaces {
		var tabs []string
		for _, tab := range snapshot.Tabs {
			if tab.WorkspaceID == ws.ID {
				tabs = append(tabs, tab.Label)
			}
		}
		out = append(out, ws.Label+" ["+strings.Join(tabs, ", ")+"]")
	}
	return out
}

func (r *rig) want(want ...string) {
	r.t.Helper()
	if got := r.listing(); !slices.Equal(got, want) {
		r.t.Fatalf("the session is\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// panes is every pane and agent as JSON, without the parts a rename may change (none).
func (r *rig) panes() string {
	r.t.Helper()
	snapshot, err := r.fake.Snapshot(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	slices.SortFunc(snapshot.Panes, func(a, b herdr.Pane) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(snapshot.Agents, func(a, b herdr.Agent) int { return strings.Compare(a.PaneID, b.PaneID) })
	raw, err := json.Marshal([]any{snapshot.Panes, snapshot.Agents})
	if err != nil {
		r.t.Fatal(err)
	}
	return string(raw)
}

// oldWorktree is a job's worktree workspace as crowsnest used to leave it.
func (r *rig) oldWorktree(project int64, projectDir, title string) int64 {
	r.t.Helper()
	id := r.job(store.JobRecord{Title: title, ProjectID: project, Dir: projectDir})
	path := r.dir("worktrees/" + oldTabLabel(id))
	created, err := r.fake.WorktreeCreate(r.ctx, herdr.WorktreeCreateParams{Cwd: projectDir, Branch: "job/x", Path: path, Label: oldTabLabel(id)})
	if err != nil {
		r.t.Fatal(err)
	}
	_, pane := r.fake.AddTab(created.Workspace.ID, oldTabLabel(id), path)
	r.agent(pane, oldTabLabel(id))
	r.update(id, func(j *store.JobRecord) {
		j.PaneID, j.WorkspaceID, j.WorkDir, j.AgentName = pane, created.Workspace.ID, path, oldTabLabel(id)
	})
	return id
}

// TestArrangeBringsAnOldSessionIntoShape is the session Jeff described, as the old version left it.
func TestArrangeBringsAnOldSessionIntoShape(t *testing.T) {
	r := newRig(t)
	hereish, tallyho, gesture := r.project("Hereish", "hereish"), r.project("Tallyho", "tallyho"), r.project("Tokengesture", "tokengesture")
	lead := func(slug string) {
		_, _, pane := r.fake.AddWorkspace("lead "+slug, r.dir(slug))
		r.agent(pane, "lead-"+slug)
	}
	_, _, orchPane := r.fake.AddWorkspace("orchestrator", r.dir("orchestrator"))
	r.agent(orchPane, "orchestrator")
	lead("hereish")
	// The repository's workspace, opened by a job with no worktree.
	plain := r.job(store.JobRecord{Title: "Look into the crash", ProjectID: tallyho, Dir: r.dir("tallyho"), WorkDir: r.dir("tallyho"), Role: "tester"})
	_, _, plainPane := r.fake.AddWorkspace("tallyho", r.dir("tallyho"))
	r.agent(plainPane, oldTabLabel(plain))
	r.update(plain, func(j *store.JobRecord) { j.PaneID, j.AgentName = plainPane, oldTabLabel(plain) })
	build := r.oldWorktree(tallyho, r.dir("tallyho"), "Build Tally Ho, an iPhone card-game scorekeeper")
	// Its reviewer, in a tab beside it.
	built, _ := r.db.GetJob(r.ctx, build)
	review := r.job(store.JobRecord{Title: "Review j_2", ProjectID: tallyho, Dir: built.WorkDir, WorkDir: built.WorkDir, Role: "reviewer", ReviewOf: build})
	_, reviewPane := r.fake.AddTab(built.WorkspaceID, oldTabLabel(review), built.WorkDir)
	r.agent(reviewPane, oldTabLabel(review))
	r.update(review, func(j *store.JobRecord) { j.PaneID, j.AgentName = reviewPane, oldTabLabel(review) })
	// Jeff's own: one with a name crowsnest might have used, one in a project's directory.
	r.fake.AddWorkspace("job-9", r.dir("mine"))
	_, _, shell := r.fake.AddWorkspace("tokengesture", r.dir("tokengesture"))
	lead("tallyho")
	lead("tokengesture")
	r.oldWorktree(gesture, r.dir("tokengesture"), "Fix the menu bar redraw loop")
	_ = hereish
	before := r.panes()

	r.arrange()
	want := []string{
		"Home [orchestrator]",
		"Hereish [lead]",
		"job-9 [1]",
		"tokengesture [1]",
		"Tallyho [lead]",
		"Tallyho: Look into the crash [tester j_1]",
		"Tallyho: Build Tally Ho, an iPhone card-game… [terminal, builder j_2, reviewer j_3]",
		"Tokengesture [lead]",
		"Tokengesture: Fix the menu bar redraw loop [terminal, builder j_4]",
	}
	r.want(want...)
	if after := r.panes(); after != before {
		t.Errorf("arranging changed a pane or an agent:\n%s\n%s", before, after)
	}
	if len(r.fake.Closed())+len(r.fake.Removed())+len(r.fake.Starts())+len(r.fake.SentKeys())+len(r.fake.Prompts())+len(r.fake.Runs()) != 0 {
		t.Error("arranging closed, started or typed something")
	}
	shellPane, _ := r.fake.PaneGet(r.ctx, shell)
	for _, step := range r.fake.Arranged() {
		if strings.HasPrefix(step, "rename "+shellPane.WorkspaceID+" ") || strings.HasPrefix(step, "move "+shellPane.WorkspaceID+" ") {
			t.Errorf("touched a foreign workspace: %s", step)
		}
	}

	// Again, by the same keeper and by a new one (a restart): nothing changes.
	steps := len(r.fake.Arranged())
	r.arrange()
	r.keeper = New(r.keeper.opts)
	r.arrange()
	r.want(want...)
	if again := r.fake.Arranged()[steps:]; len(again) != 0 {
		t.Errorf("a second run did %v", again)
	}
}

func TestArrangeLeavesWhatItCannotProveItMade(t *testing.T) {
	r := newRig(t)
	project := r.project("Alpha", "alpha")
	// Every name crowsnest used, none of them holding what would prove it.
	r.fake.AddWorkspace("x", "/x")
	_, _, pane := r.fake.AddWorkspace("orchestrator", "/somewhere/else")
	r.agent(pane, "orchestrator") // adopted from a workspace the human made, elsewhere
	r.fake.AddWorkspace("lead alpha", r.dir("alpha"))
	r.fake.AddWorkspace("Alpha", r.dir("alpha"))
	r.fake.AddWorkspace("job-1", r.dir("alpha"))
	// A job that joined a workspace the human opened: its tab was named.
	mine, _, _ := r.fake.AddWorkspace("alpha", r.dir("alpha"))
	id := r.job(store.JobRecord{Title: "T", ProjectID: project, Dir: r.dir("alpha"), WorkDir: r.dir("alpha")})
	_, jobPane := r.fake.AddTab(mine, oldTabLabel(id), r.dir("alpha"))
	r.agent(jobPane, oldTabLabel(id))
	r.update(id, func(j *store.JobRecord) { j.PaneID, j.AgentName = jobPane, oldTabLabel(id) })
	// A record that names a workspace it does not match (another session's, say).
	r.update(id, func(j *store.JobRecord) { j.WorkspaceID = mine })
	if err := r.db.SetKV(r.ctx, kvSpaces, `[{"id":"w1","kind":"project","project_id":1,"label":"Alpha"}]`); err != nil {
		t.Fatal(err)
	}
	r.arrange()
	if steps := r.fake.Arranged(); len(steps) != 0 {
		t.Fatalf("touched workspaces crowsnest did not make: %v", steps)
	}
}

func TestTheHumansNamesAndOrderStay(t *testing.T) {
	r := newRig(t)
	alpha := r.project("Alpha", "alpha")
	pane, err := r.keeper.LeadPane(alpha)(r.ctx, r.dir("alpha"), nil)
	if err != nil {
		t.Fatal(err)
	}
	r.agent(pane, "lead-alpha")
	r.oldWorktree(alpha, r.dir("alpha"), "One")
	r.arrange()
	r.want("Alpha [lead]", "Alpha: One [terminal, builder j_1]")

	// A renamed project renames its workspaces.
	project, _ := r.db.GetProject(r.ctx, alpha)
	project.Name = "Alpha Two"
	if err := r.db.UpdateProject(r.ctx, project); err != nil {
		t.Fatal(err)
	}
	r.arrange()
	r.want("Alpha Two [lead]", "Alpha Two: One [terminal, builder j_1]")

	// The human's own name, tab name and order stay, through a restart, and the project's
	// workspace is still the one its jobs use.
	home, _ := r.fake.PaneGet(r.ctx, pane)
	_ = r.fake.WorkspaceRename(r.ctx, home.WorkspaceID, "my alpha")
	_ = r.fake.TabRename(r.ctx, home.TabID, "boss")
	_ = r.fake.WorkspaceMove(r.ctx, home.WorkspaceID, "")
	r.keeper = New(r.keeper.opts)
	r.arrange()
	r.want("Alpha Two: One [terminal, builder j_1]", "my alpha [boss]")
	if _, err := r.keeper.OpenTab(r.ctx, TabRequest{ProjectID: alpha, JobID: 9, Title: "T", Dir: r.dir("alpha"), Label: "tester j_9"}); err != nil {
		t.Fatal(err)
	}
	r.want("Alpha Two: One [terminal, builder j_1]", "my alpha [boss, tester j_9]")
}

func TestOpenTab(t *testing.T) {
	r := newRig(t)
	alpha := r.project("Alpha", "alpha")
	r.fake.AddWorkspace("mine", r.dir("alpha")) // a shell in the project's directory is not its workspace
	open := func(req TabRequest) herdr.Pane {
		t.Helper()
		pane, err := r.keeper.OpenTab(r.ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return pane
	}
	// A job in a directory inside the project opens the project's workspace in the project's own.
	sub := open(TabRequest{ProjectID: alpha, JobID: 1, Title: "Sub", Dir: r.dir("alpha/sub"), Label: "tester j_1", Env: map[string]string{"CROWSNEST_JOB": "j_1"}})
	r.want("mine [1]", "Alpha [terminal, tester j_1]")
	if sub.Cwd != r.dir("alpha/sub") || r.fake.PaneEnv(sub.ID)["CROWSNEST_JOB"] != "j_1" {
		t.Errorf("the job's pane is %+v", sub)
	}
	// The lead joins it, in a tab of its own with its own environment.
	lead, err := r.keeper.LeadPane(alpha)(r.ctx, r.dir("alpha"), map[string]string{"CROWSNEST_TOKEN": "lead"})
	if err != nil || r.fake.PaneEnv(lead)["CROWSNEST_JOB"] != "" || r.fake.PaneEnv(lead)["CROWSNEST_TOKEN"] != "lead" {
		t.Errorf("the lead's pane %s: %v %v", lead, r.fake.PaneEnv(lead), err)
	}
	r.want("mine [1]", "Alpha [terminal, tester j_1, lead]")

	// A worktree goes after the project; its reviewer opens beside the builder.
	path := r.dir("worktrees/j_2")
	if _, err := r.keeper.OpenWorktree(r.ctx, herdr.WorktreeCreateParams{Cwd: r.dir("alpha"), Branch: "job/2", Path: path}, alpha, 2, "Add a thing"); err != nil {
		t.Fatal(err)
	}
	open(TabRequest{ProjectID: alpha, JobID: 3, Title: "Review j_2", Dir: path, Label: "reviewer j_3"})

	// Unfiled jobs: the first opens a workspace named for it, at the top; the next in the same
	// directory joins.
	open(TabRequest{JobID: 4, Title: "Tidy up", Dir: r.dir("loose"), Label: "builder j_4"})
	open(TabRequest{JobID: 5, Title: "Tidy more", Dir: r.dir("loose"), Label: "builder j_5"})
	r.want("Tidy up [builder j_4, builder j_5]", "mine [1]", "Alpha [terminal, tester j_1, lead]", "Alpha: Add a thing [terminal, reviewer j_3]")
}

// TestAFirstWorktreeOpensTheProjectsWorkspace: herdr would open one of its own on the repository.
func TestAFirstWorktreeOpensTheProjectsWorkspace(t *testing.T) {
	r := newRig(t)
	r.fake.OpensRepoWorkspaces()
	alpha := r.project("Alpha", "alpha")
	if _, err := r.keeper.OpenWorktree(r.ctx, herdr.WorktreeCreateParams{Cwd: r.dir("alpha"), Branch: "job/1", Path: r.dir("tree")}, alpha, 1, "One"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.keeper.LeadPane(alpha)(r.ctx, r.dir("alpha"), nil); err != nil {
		t.Fatal(err)
	}
	r.want("Alpha [terminal, lead]", "Alpha: One [terminal]")
}

func TestLeadAndJobTogetherOpenOneWorkspace(t *testing.T) {
	r := newRig(t)
	alpha := r.project("Alpha", "alpha")
	dir := r.dir("alpha")
	errs := make(chan error, 8)
	for i := range cap(errs) {
		go func() {
			_, err := r.keeper.OpenTab(r.ctx, TabRequest{ProjectID: alpha, JobID: int64(i), Dir: dir, Label: "x"})
			errs <- err
		}()
	}
	for range cap(errs) {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if got := r.listing(); len(got) != 1 {
		t.Fatalf("workspaces: %v", got)
	}
}

func TestAFailedMoveIsTriedAgain(t *testing.T) {
	r := newRig(t)
	alpha := r.project("Alpha", "alpha")
	r.oldWorktree(alpha, r.dir("alpha"), "One")
	r.fake.AddWorkspace("mine", "/mine")
	_, _, pane := r.fake.AddWorkspace("lead alpha", r.dir("alpha"))
	r.agent(pane, "lead-alpha")
	r.fake.FailNext("workspace.move_block", errors.New("busy"))
	if err := r.keeper.Arrange(r.ctx); err == nil {
		t.Fatal("the failure was not reported")
	}
	r.want("Alpha: One [terminal, builder j_1]", "mine [1]", "Alpha [lead]")
	r.arrange()
	r.want("mine [1]", "Alpha [lead]", "Alpha: One [terminal, builder j_1]")
}

// TestOpenSpacesSaysWhatEachWorkspaceIsFor: the Space tree reads what the last pass found.
func TestOpenSpacesSaysWhatEachWorkspaceIsFor(t *testing.T) {
	r := newRig(t)
	if got := r.keeper.OpenSpaces(); got != nil {
		t.Fatalf("before any pass: %+v", got)
	}
	alpha := r.project("Alpha", "alpha")
	mine, _, _ := r.fake.AddWorkspace("mine", r.dir("elsewhere"))
	if _, err := r.keeper.OpenWorktree(r.ctx, herdr.WorktreeCreateParams{Cwd: r.dir("alpha"), Branch: "job/2-a-thing", Path: r.dir("worktrees/j_2")}, alpha, 2, "Add a thing"); err != nil {
		t.Fatal(err)
	}
	kinds := map[Kind][]int64{}
	for _, space := range r.keeper.OpenSpaces() {
		if space.ID == mine {
			t.Errorf("the human's workspace is listed as crowsnest's: %+v", space)
		}
		kinds[space.Kind] = append(kinds[space.Kind], space.ProjectID*100+space.JobID)
	}
	if !slices.Equal(kinds[KindProject], []int64{alpha * 100}) || !slices.Equal(kinds[KindJob], []int64{alpha*100 + 2}) {
		t.Errorf("open spaces by kind: %v", kinds)
	}
}

// TestHomeIsTheOrchestratorsSpace: the orchestrator opens its pane through the keeper, in a Space
// called Home; a second start opens a tab there; Home is found by the orchestrator's pane, also
// when the human renamed it, whose name then stays.
func TestHomeIsTheOrchestratorsSpace(t *testing.T) {
	r := newRig(t)
	open := r.keeper.HomePane()
	first, err := open(r.ctx, r.dir("orchestrator"), map[string]string{"CROWSNEST": "1"})
	if err != nil {
		t.Fatal(err)
	}
	r.want("Home [orchestrator]")
	if spaces := r.keeper.OpenSpaces(); len(spaces) != 1 || spaces[0].Kind != KindOrchestrator {
		t.Fatalf("open spaces %+v, want Home as the orchestrator's", spaces)
	}
	r.agent(first, "orchestrator")
	if err := r.db.SetKV(r.ctx, "orchestrator.pane_id", first); err != nil {
		t.Fatal(err)
	}
	second, err := open(r.ctx, r.dir("orchestrator"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatal("a second open gave the same pane")
	}
	r.want("Home [orchestrator, orchestrator]")

	// The human renames Home: it stays Home in crowsnest's record, under the human's name.
	pane, _ := r.fake.PaneGet(r.ctx, first)
	if err := r.fake.WorkspaceRename(r.ctx, pane.WorkspaceID, "My desk"); err != nil {
		t.Fatal(err)
	}
	r.arrange()
	r.want("My desk [orchestrator, orchestrator]")
	if spaces := r.keeper.OpenSpaces(); len(spaces) != 1 || spaces[0].Kind != KindOrchestrator {
		t.Fatalf("open spaces %+v after a rename, want Home still", spaces)
	}
}

// TestTheOldOrchestratorSpaceBecomesHome: "orchestrator", crowsnest's name before Home, is
// renamed; a workspace named "orchestrator" with no orchestrator in it is not Home.
func TestTheOldOrchestratorSpaceBecomesHome(t *testing.T) {
	r := newRig(t)
	r.fake.AddWorkspace("orchestrator", r.dir("orchestrator")) // the human's: nothing of crowsnest's in it
	_, _, pane := r.fake.AddWorkspace("orchestrator", r.dir("orchestrator"))
	r.agent(pane, "orchestrator")
	r.arrange()
	r.want("Home [orchestrator]", "orchestrator [1]")
}

// TestATerminalInHomeStartsInTheHomeDirectory: Home is the Space "on ~".
func TestATerminalInHomeStartsInTheHomeDirectory(t *testing.T) {
	r := newRig(t)
	home := r.dir("home")
	r.keeper = New(Options{Herdr: r.fake, Store: r.db, OrchestratorDir: r.dir("orchestrator"), HomeDir: home})
	paneID, err := r.keeper.HomePane()(r.ctx, r.dir("orchestrator"), nil)
	if err != nil {
		t.Fatal(err)
	}
	pane, _ := r.fake.PaneGet(r.ctx, paneID)
	opened, err := r.keeper.OpenTerminal(r.ctx, pane.WorkspaceID, nil)
	if err != nil {
		t.Fatal(err)
	}
	shell, _ := r.fake.PaneGet(r.ctx, opened.PaneID)
	if !sameDir(shell.Cwd, home) {
		t.Fatalf("Home's terminal opened in %s, want %s", shell.Cwd, home)
	}
}

// TestMakeAProjectAdoptsItsSpace: a Space the human opened on a folder becomes the new project's,
// named for it; one elsewhere, one crowsnest's already, or a second for the same project is not.
func TestMakeAProjectAdoptsItsSpace(t *testing.T) {
	r := newRig(t)
	alpha := r.project("Alpha", "alpha")
	beta := r.project("Beta", "beta")
	mine, _, _ := r.fake.AddWorkspace("my alpha", r.dir("alpha"))
	elsewhere, _, _ := r.fake.AddWorkspace("notes", r.dir("notes"))
	if err := r.keeper.AdoptSpace(r.ctx, elsewhere, beta); !errors.Is(err, ErrSpaceElsewhere) {
		t.Fatalf("a Space on another folder: %v, want ErrSpaceElsewhere", err)
	}
	if err := r.keeper.AdoptSpace(r.ctx, "w99", alpha); !errors.Is(err, ErrNoSpace) {
		t.Fatalf("a closed Space: %v, want ErrNoSpace", err)
	}
	if err := r.keeper.AdoptSpace(r.ctx, mine, alpha); err != nil {
		t.Fatal(err)
	}
	r.want("Alpha [1]", "notes [1]")
	if spaces := r.keeper.OpenSpaces(); len(spaces) != 1 || spaces[0].Kind != KindProject || spaces[0].ProjectID != alpha {
		t.Fatalf("open spaces %+v, want the Space as Alpha's", spaces)
	}
	if err := r.keeper.AdoptSpace(r.ctx, mine, beta); !errors.Is(err, ErrSpaceTaken) {
		t.Fatalf("adopting crowsnest's own Space: %v, want ErrSpaceTaken", err)
	}
	again, _, _ := r.fake.AddWorkspace("alpha again", r.dir("alpha"))
	if err := r.keeper.AdoptSpace(r.ctx, again, alpha); !errors.Is(err, ErrProjectHasSpace) {
		t.Fatalf("a second Space for Alpha: %v, want ErrProjectHasSpace", err)
	}
	// A lead starting now joins it rather than opening another.
	if _, err := r.keeper.LeadPane(alpha)(r.ctx, r.dir("alpha"), nil); err != nil {
		t.Fatal(err)
	}
	r.want("Alpha [1, lead]", "notes [1]", "alpha again [1]")
}
