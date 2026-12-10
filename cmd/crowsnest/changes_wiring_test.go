package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/store"
)

// A project's Changes lists each herdr worktree of its repository that a job works in, once,
// whether or not the job was filed under the project.
func TestProjectJobsIncludeItsWorktrees(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	home := t.TempDir()
	worktrees := filepath.Join(home, "worktrees")
	repo, checkout := filepath.Join(home, "be"), filepath.Join(worktrees, "be", "feature-1")
	for _, dir := range []string{repo, checkout} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	projectService := projects.New(projects.Options{Store: db, Home: home, WorktreesDir: worktrees, Roles: func(string) bool { return true }})
	name := "Barreleye"
	project, err := projectService.Create(ctx, projects.Input{Name: &name, Dir: &repo})
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range []store.JobRecord{
		{Title: "test the PR", Dir: checkout, WorkDir: checkout},
		{Title: "lead for the PR", Dir: checkout, WorkDir: checkout},
		{Title: "reviewer", Dir: checkout, WorkDir: checkout, ReviewOf: 1},
		{Title: "in the main checkout", Dir: repo, WorkDir: repo, ProjectID: project.ID},
		{Title: "gone", Dir: filepath.Join(worktrees, "be", "removed")},
	} {
		record.BriefMD, record.Role, record.Engine, record.State, record.CreatedAt = "b", "builder", "claude", "done", time.Now()
		if _, err := db.InsertJob(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	resolver := changesResolver{db: db, jobs: jobs.New(jobs.Options{Store: db}), projects: projectService}
	targets, err := resolver.ProjectJobs(ctx, project.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].JobID != "j_2" || targets[0].Root != checkout {
		t.Fatalf("want the worktree once, as its latest job: %+v", targets)
	}
}
