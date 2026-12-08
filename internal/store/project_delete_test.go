// DeleteProject (j_125 plan, step 10): an archived project goes with its jobs' records,
// schedules, guidance and lead state, in one transaction; a live job stops it.

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDeleteProjectTakesItsRowsAndNothingElse(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	now := time.Unix(1_800_000_000, 0)
	id, err := db.InsertProject(ctx, ProjectRecord{Slug: "old", Name: "Old", Dir: "/w/old", RootDir: "/w/old", LeadStart: "manual", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	other, _ := db.InsertProject(ctx, ProjectRecord{Slug: "keep", Name: "Keep", Dir: "/w/keep", RootDir: "/w/keep", LeadStart: "manual", CreatedAt: now, UpdatedAt: now})
	settled, _ := db.InsertJob(ctx, JobRecord{Title: "done", State: "done", ProjectID: id, CreatedAt: now, SettledAt: now})
	live, _ := db.InsertJob(ctx, JobRecord{Title: "live", State: "running", ProjectID: id, CreatedAt: now})
	kept, _ := db.InsertJob(ctx, JobRecord{Title: "other", State: "done", ProjectID: other, CreatedAt: now, SettledAt: now})
	_, _ = db.InsertSchedule(ctx, ScheduleRecord{Name: "nightly-old", Every: "1d", RunAs: "poke", ProjectID: id, BodyMD: "x", CreatedAt: now, UpdatedAt: now})
	_, _ = db.InsertSchedule(ctx, ScheduleRecord{Name: "nightly-keep", Every: "1d", RunAs: "poke", ProjectID: other, BodyMD: "x", CreatedAt: now, UpdatedAt: now})
	if _, err := db.SaveInstructionLayer(ctx, "project", "1", "be careful", false, now, 5); err != nil {
		t.Fatal(err)
	}
	_ = db.SetKV(ctx, "lead.old.running", "1")
	_ = db.SetKV(ctx, "lead.oldest.running", "1") // another slug that only starts the same

	if _, err := db.DeleteProject(ctx, id, "old"); err == nil {
		t.Fatal("deleted a project that is not archived")
	}
	project, _ := db.GetProject(ctx, id)
	project.ArchivedAt = now
	if err := db.UpdateProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	holdings, err := db.ProjectHoldingsOf(ctx, id)
	if err != nil || holdings.Jobs != 2 || holdings.Live != 1 || holdings.Schedules != 1 {
		t.Fatalf("holdings %+v %v", holdings, err)
	}
	if _, err := db.DeleteProject(ctx, id, "old"); err == nil {
		t.Fatal("deleted a project with a live job")
	}
	if _, err := db.GetJob(ctx, settled); err != nil {
		t.Fatal("a refused delete still deleted a job")
	}
	record, _ := db.GetJob(ctx, live)
	record.State = "cancelled"
	record.SettledAt = now
	if err := db.UpdateJob(ctx, record); err != nil {
		t.Fatal(err)
	}
	deleted, err := db.DeleteProject(ctx, id, "old")
	if err != nil || deleted.Jobs != 2 || deleted.Schedules != 1 {
		t.Fatalf("delete %+v %v", deleted, err)
	}
	if _, err := db.GetProject(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the project is still there: %v", err)
	}
	if _, err := db.GetJob(ctx, settled); !errors.Is(err, ErrNotFound) {
		t.Fatal("its job is still there")
	}
	if _, err := db.GetInstructionLayer(ctx, "project", "1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("its guidance is still there")
	}
	if _, err := db.GetKV(ctx, "lead.old.running"); !errors.Is(err, ErrNotFound) {
		t.Fatal("its lead state is still there")
	}
	if _, err := db.GetKV(ctx, "lead.oldest.running"); err != nil {
		t.Fatal("another lead's state went with it")
	}
	if _, err := db.GetJob(ctx, kept); err != nil {
		t.Fatal("another project's job went with it")
	}
	if _, err := db.GetProject(ctx, other); err != nil {
		t.Fatal("another project went with it")
	}
}
