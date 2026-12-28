package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/store"
)

// TestStopJobsEndsAgentsAndKeepsWork: each job is cancelled and its agent exits; the worktree with
// its uncommitted file and its branch stay, and are listed as work.
func TestStopJobsEndsAgentsAndKeepsWork(t *testing.T) {
	ctx := context.Background()
	r := slowTidyRig(t)
	repo := landRepo(t)
	project, err := r.db.InsertProject(ctx, store.ProjectRecord{Name: "Alpha", Slug: "alpha", Dir: repo, RootDir: repo, LeadStart: "manual", DefaultIsolate: -1})
	if err != nil {
		t.Fatal(err)
	}
	job := r.create(CreateInput{Brief: "Add a widget", Dir: repo})
	record := r.record(job.ID)
	record.ProjectID = project
	if err := r.db.UpdateJob(ctx, record); err != nil {
		t.Fatal(err)
	}
	writeIn(t, job.WorkDir, "widget.go", "package widget\n")

	live, err := r.svc.ProjectLive(ctx, project)
	if err != nil || len(live) != 1 || live[0].ID != job.ID {
		t.Fatalf("live %+v %v", live, err)
	}
	items, err := r.svc.ProjectWorktrees(ctx, project)
	if err != nil || len(items) != 1 || items[0].WorkDir != job.WorkDir {
		t.Fatalf("worktrees %+v %v", items, err)
	}
	// A reviewer in that worktree is filed under no project, and is still the project's.
	reviewer, err := r.db.InsertJob(ctx, store.JobRecord{Title: "Review", State: "queued", ReviewOf: record.ID, Engine: "claude", Role: "reviewer", VerifiedJSON: "[]", NotVerifiedJSON: "[]"})
	if err != nil {
		t.Fatal(err)
	}
	if live, err := r.svc.ProjectLive(ctx, project); err != nil || len(live) != 2 || live[0].ID != FormatID(reviewer) {
		t.Fatalf("with a reviewer: %+v %v", live, err)
	}
	stopped := r.svc.StopJobs(ctx, []string{job.ID})
	if len(stopped) != 1 || stopped[0].Err != nil || stopped[0].AgentErr != nil {
		t.Fatalf("stopped %+v", stopped)
	}
	if agent, err := r.fake.AgentGet(ctx, job.PaneID); err == nil {
		t.Fatalf("the agent is still there: %+v", agent)
	}
	for _, keys := range r.fake.SentKeys() {
		if strings.Contains(strings.Join(keys.Keys, " "), "esc") {
			t.Fatalf("Esc was sent: %+v", keys)
		}
	}
	if state := r.get(job.ID).State; state != StateCancelled {
		t.Fatalf("state %s", state)
	}
	if !exists(job.WorkDir+"/widget.go") || !branchExists(t, repo, job.WorktreeBranch) || len(r.fake.Removed()) != 0 {
		t.Fatal("stopping took the work")
	}
	// Again: it is over, which is what was asked.
	if again := r.svc.StopJobs(ctx, []string{job.ID}); again[0].Err != nil {
		t.Fatalf("again: %+v", again)
	}
}

// TestStopJobsTypesNothingUnlessThePaneIsTheJobs: neither a pane herdr cannot name nor one another
// agent took gets any input.
func TestStopJobsTypesNothingUnlessThePaneIsTheJobs(t *testing.T) {
	ctx := context.Background()
	r := slowTidyRig(t)
	job := r.create(CreateInput{Brief: "Add a widget", Dir: landRepo(t)})
	prompts, keys := len(r.fake.Prompts()), len(r.fake.SentKeys())
	r.fake.FailNext("agent.get", errors.New("timed out"))
	if stopped := r.svc.StopJobs(ctx, []string{job.ID}); stopped[0].Err != nil || stopped[0].AgentErr == nil {
		t.Fatalf("herdr did not answer: %+v", stopped)
	}
	if len(r.fake.Prompts()) != prompts || len(r.fake.SentKeys()) != keys {
		t.Fatalf("typed into the pane: %+v %+v", r.fake.Prompts()[prompts:], r.fake.SentKeys()[keys:])
	}
}
