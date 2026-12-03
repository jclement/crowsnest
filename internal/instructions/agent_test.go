// Tests for guidance (DESIGN.md 21.3.1): who the caller is, the write policy, agent edits with
// their authors, journal entries and notices, and that standing instructions reach a standing
// agent at every start, across a restart of crowsnest itself.

package instructions

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/store"
)

// guidanceFixture is a fixture with standing agents named by pane: "orch-pane" is the
// orchestrator's, "lead-pane" the Crowsnest lead's; writes are collected.
type guidanceFixture struct {
	*fixture
	project int64
	other   int64
	writes  []AgentWrite
	journal *journal.Journal
	hookErr error // what the notice hook returns
}

func newGuidanceFixture(t *testing.T) *guidanceFixture {
	t.Helper()
	f := &guidanceFixture{fixture: newFixture(t, 0)}
	f.journal = journal.New(f.db, nil, nil, nil)
	f.service.opts.Journal = f.journal
	f.project = f.fixture.project(t, "Crowsnest")
	f.other = f.fixture.project(t, "Quire")
	f.service.SetStandingOf(func(_ context.Context, pane string) string {
		switch pane {
		case "orch-pane":
			return KindOrchestrator
		case "lead-pane":
			return "lead:crowsnest"
		}
		return ""
	})
	f.service.SetAgentWriteHook(func(_ context.Context, write AgentWrite) error { f.writes = append(f.writes, write); return f.hookErr })
	return f
}

func (f *guidanceFixture) orchestrator() Agent {
	return f.service.Identify(context.Background(), Caller{PaneID: "orch-pane"})
}

func (f *guidanceFixture) lead() Agent {
	return f.service.Identify(context.Background(), Caller{PaneID: "lead-pane"})
}

func (f *guidanceFixture) job() Agent {
	return f.service.Identify(context.Background(), Caller{PaneID: "job-pane", JobID: "j_7", JobProjectID: f.project})
}

func TestIdentify(t *testing.T) {
	f := newGuidanceFixture(t)
	if got := f.orchestrator(); got.Kind != KindOrchestrator || got.Subject != "orchestrator" {
		t.Fatalf("orchestrator: %+v", got)
	}
	if got := f.lead(); got.Kind != KindLead || got.Subject != "lead:crowsnest" || got.ProjectID != f.project {
		t.Fatalf("lead: %+v", got)
	}
	if got := f.job(); got.Kind != KindJob || got.Subject != "j_7" || got.ProjectID != f.project {
		t.Fatalf("job: %+v", got)
	}
	// A pane token naming no job is not the orchestrator unless its pane is the orchestrator's.
	if got := f.service.Identify(context.Background(), Caller{PaneID: "terminal-pane"}); got.Kind != "" {
		t.Fatalf("an unknown pane: %+v", got)
	}
	if got := f.service.Identify(context.Background(), Caller{}); got.Kind != "" {
		t.Fatalf("unidentified: %+v", got)
	}
	// Nothing wired: nobody is a standing agent.
	bare := newFixture(t, 0)
	if got := bare.service.Identify(context.Background(), Caller{PaneID: "orch-pane"}); got.Kind != "" {
		t.Fatalf("unwired: %+v", got)
	}
}

func TestWritePolicy(t *testing.T) {
	f := newGuidanceFixture(t)
	project, other := itoa(f.project), itoa(f.other)
	cases := []struct {
		name       string
		agent      Agent
		scope, key string
		ok         bool
	}{
		{"orchestrator its own", f.orchestrator(), ScopeStanding, "orchestrator", true},
		{"orchestrator a lead's", f.orchestrator(), ScopeStanding, "lead:crowsnest", false},
		{"orchestrator any project", f.orchestrator(), ScopeProject, other, true},
		{"lead its own", f.lead(), ScopeStanding, "lead:crowsnest", true},
		{"lead the orchestrator's", f.lead(), ScopeStanding, "orchestrator", false},
		{"lead another lead's", f.lead(), ScopeStanding, "lead:quire", false},
		{"lead its project", f.lead(), ScopeProject, project, true},
		{"lead another project", f.lead(), ScopeProject, other, false},
		{"job its project", f.job(), ScopeProject, project, false},
		{"job standing", f.job(), ScopeStanding, "j_7", false},
		{"unidentified", Agent{}, ScopeProject, project, false},
		{"orchestrator global", f.orchestrator(), ScopeGlobal, "", false},
		{"orchestrator a role", f.orchestrator(), ScopeRole, "builder", false},
	}
	for _, c := range cases {
		err := mayWrite(c.agent, c.scope, c.key)
		if c.ok != (err == nil) || (err != nil && !errors.Is(err, ErrForbidden)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestAgentEditsRecordAuthorJournalAndNotice(t *testing.T) {
	f := newGuidanceFixture(t)
	ctx := context.Background()
	lead := f.lead()
	said := "remember: PRs here are titled '<area>: <summary>'"
	result, err := f.service.AgentWrite(ctx, lead, AgentEdit{Layer: ScopeProject, Op: OpAdd, Text: "PR titles are `<area>: <summary>`.", HumanSaid: said})
	if err != nil {
		t.Fatal(err)
	}
	if result.Revision != 1 || result.Text != "- PR titles are `<area>: <summary>`.\n" || result.Key != itoa(f.project) {
		t.Fatalf("result %+v", result)
	}
	// A second rule joins the list; replace and remove work on exact text.
	if _, err := f.service.AgentWrite(ctx, lead, AgentEdit{Layer: ScopeProject, Op: OpAdd, Text: "Never touch vendor/.", HumanSaid: "and never touch vendor"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.AgentWrite(ctx, lead, AgentEdit{Layer: ScopeProject, Op: OpReplace, OldText: "vendor/", Text: "vendor/ or third_party/", BaseRevision: 2, HumanSaid: "third_party too"}); err != nil {
		t.Fatal(err)
	}
	result, err = f.service.AgentWrite(ctx, lead, AgentEdit{Layer: ScopeProject, Op: OpRemove, OldText: "- PR titles are `<area>: <summary>`.", HumanSaid: "drop the PR rule"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "- Never touch vendor/ or third_party/.\n" || result.Revision != 4 {
		t.Fatalf("after remove: %+v", result)
	}

	// Who wrote each revision is shown with the layer and its history; the human's save is not an agent's.
	mustSave(t, f.service, ScopeProject, itoa(f.project), "- Human's own rule.\n")
	detail, err := f.service.Get(ctx, ScopeProject, itoa(f.project))
	if err != nil {
		t.Fatal(err)
	}
	if detail.Layer.Author != nil || len(detail.Revisions) != 5 {
		t.Fatalf("layer author %+v, %d revisions", detail.Layer.Author, len(detail.Revisions))
	}
	first := detail.Revisions[len(detail.Revisions)-1]
	if first.Author == nil || first.Author.By != "lead:crowsnest" || first.Author.HumanSaid != said {
		t.Fatalf("first revision's author %+v", first.Author)
	}

	// Every write was journalled with its text and shown as a notice with the diff.
	if len(f.writes) != 4 || f.writes[0].Before != "" || f.writes[0].After == "" || f.writes[0].Agent.Subject != "lead:crowsnest" {
		t.Fatalf("writes %+v", f.writes)
	}
	page, err := f.journal.List(ctx, journal.Query{Kinds: []journal.Kind{journal.KindInstructions}})
	if err != nil || len(page.Entries) != 4 {
		t.Fatalf("journal %+v %v", page, err)
	}
	oldest := page.Entries[len(page.Entries)-1]
	if oldest.Detail["human_said"] != said || oldest.Detail["by"] != "lead:crowsnest" || !strings.Contains(oldest.Detail["text"].(string), "PR titles") ||
		!strings.Contains(oldest.Summary, "lead of crowsnest") {
		t.Fatalf("journal entry %+v", oldest)
	}
}

func TestAgentEditRefusals(t *testing.T) {
	f := newGuidanceFixture(t)
	ctx := context.Background()
	orch := f.orchestrator()
	cases := []struct {
		name  string
		agent Agent
		edit  AgentEdit
		kind  error
	}{
		{"no human words", orch, AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "x"}, ErrInvalid},
		{"job writes", f.job(), AgentEdit{Layer: ScopeProject, Op: OpAdd, Text: "x", HumanSaid: "y"}, ErrForbidden},
		{"job writes standing", f.job(), AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "x", HumanSaid: "y"}, ErrForbidden},
		{"unidentified", Agent{}, AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "x", HumanSaid: "y"}, ErrForbidden},
		{"lead another project", f.lead(), AgentEdit{Layer: ScopeProject, Project: "quire", Op: OpAdd, Text: "x", HumanSaid: "y"}, ErrForbidden},
		{"orchestrator no project", orch, AgentEdit{Layer: ScopeProject, Op: OpAdd, Text: "x", HumanSaid: "y"}, ErrInvalid},
		{"unknown project", orch, AgentEdit{Layer: ScopeProject, Project: "nope", Op: OpAdd, Text: "x", HumanSaid: "y"}, ErrNotFound},
		{"bad layer", orch, AgentEdit{Layer: "global", Op: OpAdd, Text: "x", HumanSaid: "y"}, ErrInvalid},
		{"bad op", orch, AgentEdit{Layer: ScopeStanding, Op: "append", Text: "x", HumanSaid: "y"}, ErrInvalid},
		{"replace missing", orch, AgentEdit{Layer: ScopeStanding, Op: OpReplace, OldText: "nothing", Text: "x", HumanSaid: "y"}, ErrInvalid},
		{"remove empty", orch, AgentEdit{Layer: ScopeStanding, Op: OpRemove, OldText: "", HumanSaid: "y"}, ErrInvalid},
		{"huge rule", orch, AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: strings.Repeat("x", MaxRuleBytes+1), HumanSaid: "y"}, ErrInvalid},
	}
	for _, c := range cases {
		if _, err := f.service.AgentWrite(ctx, c.agent, c.edit); !errors.Is(err, c.kind) {
			t.Errorf("%s: %v, want %v", c.name, err, c.kind)
		}
	}
	if len(f.writes) != 0 {
		t.Fatalf("a refused write was shown: %+v", f.writes)
	}

	// An edit against an older revision is refused.
	if _, err := f.service.AgentWrite(ctx, orch, AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "One.", HumanSaid: "y"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.AgentWrite(ctx, orch, AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "Two.", BaseRevision: 5, HumanSaid: "y"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale base: %v", err)
	}
	// A layer a backup restored waits for the human; an agent cannot settle it by writing.
	if err := f.db.SetKV(ctx, store.RestoredLayerKey(ScopeStanding, "orchestrator"), store.LayerTextHash("- One.\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.AgentWrite(ctx, orch, AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "Two.", HumanSaid: "y"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("restored layer: %v", err)
	}
	// No notice wired: no agent may write.
	bare := newFixture(t, 0)
	if _, err := bare.service.AgentWrite(ctx, orch, AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "x", HumanSaid: "y"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unwired: %v", err)
	}
}

// TestStandingInstructionsReachEveryStart: a standing agent's own rules are in what it is
// started with (a restart, a new conversation), its record shows the change (so crowsnest
// restarts it for new instructions), and they outlive crowsnest's own restart.
func TestStandingInstructionsReachEveryStart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "crowsnest.db")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	project, err := db.InsertProject(ctx, store.ProjectRecord{Slug: "crowsnest", Name: "Crowsnest", Dir: "/src/c", RootDir: "/src/c", LeadStart: "manual", DefaultIsolate: -1, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	service := New(Options{Store: db, RolesDir: t.TempDir()})
	service.SetStandingOf(func(context.Context, string) string { return "lead:crowsnest" })
	service.SetAgentWriteHook(func(context.Context, AgentWrite) error { return nil })
	if _, _, err := service.ForStandingAgent(ctx, "lead:crowsnest", project, ""); err != nil {
		t.Fatal(err)
	}
	lead := service.Identify(ctx, Caller{PaneID: "p"})
	if _, err := service.AgentWrite(ctx, lead, AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "Answer in one line.", HumanSaid: "keep answers to one line"}); err != nil {
		t.Fatal(err)
	}
	if changed, changes, err := service.Changed(ctx, "lead:crowsnest"); err != nil || !changed || changes[0].Scope != ScopeStanding {
		t.Fatalf("changed %v %+v %v", changed, changes, err)
	}
	// The orchestrator's composition never carries a lead's rules.
	if text, _ := service.StandingAgentText(ctx, "orchestrator", 0, ""); strings.Contains(text, "one line") {
		t.Fatalf("orchestrator got a lead's rule:\n%s", text)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// crowsnest restarts: a new store and service over the same file.
	db, err = store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	service = New(Options{Store: db, RolesDir: t.TempDir()})
	text, manifest, err := service.ForStandingAgent(ctx, "lead:crowsnest", project, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "## Your standing instructions\n\n"+standingPreamble+"\n\n- Answer in one line.") {
		t.Fatalf("composed:\n%s", text)
	}
	last := manifest.Layers[len(manifest.Layers)-1]
	if last.Scope != ScopeStanding || last.Key != "lead:crowsnest" || last.Revision != 1 {
		t.Fatalf("manifest %+v", manifest.Layers)
	}
	// A job agent in the project gets the project layer only, never a lead's standing rules.
	jobText, _, err := service.Compose(ctx, Subject{Kind: KindJob, Subject: "j_1", ProjectID: project})
	if err != nil || strings.Contains(jobText, "one line") {
		t.Fatalf("job text %q %v", jobText, err)
	}
}

func TestAgentRead(t *testing.T) {
	f := newGuidanceFixture(t)
	ctx := context.Background()
	mustSave(t, f.service, ScopeProject, itoa(f.project), "PRs are named area: summary.")
	mustSave(t, f.service, ScopeStanding, "lead:crowsnest", "- Be brief.")
	mustSave(t, f.service, ScopeStanding, "orchestrator", "- Orchestrator rule.")

	text, err := f.service.AgentRead(ctx, f.job(), "")
	if err != nil || !strings.Contains(text, "PRs are named area: summary.") || strings.Contains(text, "Be brief") || strings.Contains(text, "standing") {
		t.Fatalf("job reads:\n%s %v", text, err)
	}
	text, err = f.service.AgentRead(ctx, f.lead(), "")
	if err != nil || !strings.Contains(text, "PRs are named") || !strings.Contains(text, "- Be brief.") || strings.Contains(text, "Orchestrator rule") {
		t.Fatalf("lead reads:\n%s %v", text, err)
	}
	text, err = f.service.AgentRead(ctx, f.orchestrator(), "crowsnest")
	if err != nil || !strings.Contains(text, "PRs are named") || !strings.Contains(text, "Orchestrator rule") || strings.Contains(text, "Be brief") {
		t.Fatalf("orchestrator reads:\n%s %v", text, err)
	}
	text, err = f.service.AgentRead(ctx, f.orchestrator(), "")
	if err != nil || strings.Contains(text, "PRs are named") || !strings.Contains(text, "Orchestrator rule") {
		t.Fatalf("orchestrator, no project:\n%s %v", text, err)
	}
	text, err = f.service.AgentRead(ctx, Agent{}, "quire")
	if err != nil || !strings.Contains(text, "No guidance is saved") {
		t.Fatalf("unidentified, named project:\n%s %v", text, err)
	}
	if _, err := f.service.AgentRead(ctx, f.job(), "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown project: %v", err)
	}
}

func TestListShowsStandingLayers(t *testing.T) {
	f := newGuidanceFixture(t)
	ctx := context.Background()
	if _, err := f.service.AgentWrite(ctx, f.lead(), AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "Rule.", HumanSaid: "keep this"}); err != nil {
		t.Fatal(err)
	}
	listing, err := f.service.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, layer := range listing.Standing {
		names = append(names, layer.Name)
	}
	if strings.Join(names, ",") != "Orchestrator,Lead of Crowsnest,Lead of Quire" {
		t.Fatalf("standing %v", names)
	}
	lead := listing.Standing[1]
	if lead.Key != "lead:crowsnest" || lead.EffectiveMD != "- Rule.\n" || lead.Author == nil || lead.Author.By != "lead:crowsnest" {
		t.Fatalf("lead layer %+v", lead)
	}
	// The human edits and clears standing instructions like any layer.
	mustSave(t, f.service, ScopeStanding, "lead:crowsnest", "")
	if err := f.service.Save(ctx, ScopeStanding, "lead:nope", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown lead: %v", err)
	}
	if err := f.service.Save(ctx, ScopeStanding, "j_4", "x"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a job's standing layer: %v", err)
	}
}

func TestApplyEdit(t *testing.T) {
	cases := []struct {
		name, body string
		edit       AgentEdit
		want       string
	}{
		{"add to empty", "", AgentEdit{Op: OpAdd, Text: "Rule."}, "- Rule.\n"},
		{"add to a list", "- One.\n", AgentEdit{Op: OpAdd, Text: "Two."}, "- One.\n- Two.\n"},
		{"add after prose", "Intro text.", AgentEdit{Op: OpAdd, Text: "Rule."}, "Intro text.\n\n- Rule.\n"},
		{"add keeps a list marker", "- One.\n", AgentEdit{Op: OpAdd, Text: "* Two."}, "- One.\n* Two.\n"},
		{"add several lines", "- One.\n", AgentEdit{Op: OpAdd, Text: "## PRs\n\nTitle them well."}, "- One.\n\n## PRs\n\nTitle them well.\n"},
		{"replace", "- One.\n- Two.\n", AgentEdit{Op: OpReplace, OldText: "Two", Text: "Three"}, "- One.\n- Three.\n"},
		{"remove a line", "- One.\n- Two.\n- Three.\n", AgentEdit{Op: OpRemove, OldText: "- Two."}, "- One.\n- Three.\n"},
		{"remove the first line", "- One.\n- Two.\n", AgentEdit{Op: OpRemove, OldText: "- One."}, "- Two.\n"},
		{"remove inside a line", "- One, two.\n", AgentEdit{Op: OpRemove, OldText: ", two"}, "- One.\n"},
	}
	for _, c := range cases {
		got, err := applyEdit(c.body, c.edit)
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, err, c.want)
		}
	}
	if _, err := applyEdit("- a\n- a\n", AgentEdit{Op: OpRemove, OldText: "- a"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ambiguous old_text: %v", err)
	}
}

// An agent's write keeps its author on the revision row, which the store writes in the same
// transaction as the text (review of j_77, finding 2; the rollback is tested in the store).
func TestAgentWriteIsAtomicWithItsAuthor(t *testing.T) {
	f := newGuidanceFixture(t)
	ctx := context.Background()
	result, err := f.service.AgentWrite(ctx, f.lead(), AgentEdit{Layer: ScopeProject, Op: OpAdd, Text: "One.", HumanSaid: "add one"})
	if err != nil {
		t.Fatal(err)
	}
	// The author lives on the revision row itself, not in a separate record.
	revision, err := f.db.GetInstructionRevision(ctx, ScopeProject, result.Key, result.Revision)
	if err != nil || !strings.Contains(revision.AuthorJSON, `"by":"lead:crowsnest"`) || !strings.Contains(revision.AuthorJSON, "add one") {
		t.Fatalf("revision author %q %v", revision.AuthorJSON, err)
	}
	if _, err := f.db.GetKV(ctx, "instructions.authors."+ScopeProject+"/"+result.Key); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a separate author record was written: %v", err)
	}
	// The human's save after it is the human's.
	mustSave(t, f.service, ScopeProject, result.Key, "Mine.")
	detail, err := f.service.Get(ctx, ScopeProject, result.Key)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Layer.Author != nil || len(detail.Revisions) != 2 || detail.Revisions[1].Author == nil || detail.Revisions[1].Author.By != "lead:crowsnest" {
		t.Fatalf("authors %+v", detail)
	}
}

// A notice that cannot be posted is reported to the agent, which must tell the human itself;
// the write stands and is journalled (finding 3).
func TestAgentWriteReportsAFailedNotice(t *testing.T) {
	f := newGuidanceFixture(t)
	ctx := context.Background()
	f.hookErr = errors.New("inbox unavailable")
	result, err := f.service.AgentWrite(ctx, f.orchestrator(), AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "Rule.", HumanSaid: "keep this"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Warning, "could not post the notice") || !strings.Contains(result.Warning, "Tell the human") {
		t.Fatalf("warning %q", result.Warning)
	}
	if result.Revision != 1 || result.Text != "- Rule.\n" {
		t.Fatalf("result %+v", result)
	}
	f.hookErr = nil
	result, err = f.service.AgentWrite(ctx, f.orchestrator(), AgentEdit{Layer: ScopeStanding, Op: OpAdd, Text: "Two.", HumanSaid: "and this"})
	if err != nil || result.Warning != "" {
		t.Fatalf("a posted notice warns: %+v %v", result, err)
	}
}

// Concurrent edits of one layer are serialised: none is lost to another landing between its
// read and its save (finding 4).
func TestConcurrentAgentWritesAreNotLost(t *testing.T) {
	f := newGuidanceFixture(t)
	ctx := context.Background()
	var mu sync.Mutex
	f.service.SetAgentWriteHook(func(context.Context, AgentWrite) error { mu.Lock(); defer mu.Unlock(); return nil })
	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n*2)
	for i := range n {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := f.service.AgentWrite(ctx, f.lead(), AgentEdit{Layer: ScopeProject, Op: OpAdd, Text: "Lead rule " + string(rune('A'+i)) + ".", HumanSaid: "y"})
			errs <- err
		}()
		go func() {
			defer wg.Done()
			_, err := f.service.AgentWrite(ctx, f.orchestrator(), AgentEdit{Layer: ScopeProject, Project: "crowsnest", Op: OpAdd, Text: "Orch rule " + string(rune('A'+i)) + ".", HumanSaid: "y"})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	detail, err := f.service.Get(ctx, ScopeProject, strconv.FormatInt(f.project, 10))
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		for _, who := range []string{"Lead", "Orch"} {
			if rule := who + " rule " + string(rune('A'+i)) + "."; !strings.Contains(detail.Layer.SavedMD, rule) {
				t.Fatalf("lost %q; layer at revision %d:\n%s", rule, detail.Layer.Revision, detail.Layer.SavedMD)
			}
		}
	}
	if detail.Layer.Revision != 2*n {
		t.Fatalf("revision %d, want %d", detail.Layer.Revision, 2*n)
	}
}
