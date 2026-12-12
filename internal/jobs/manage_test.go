package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/questions"
)

// manageRig is a project "alpha" over a real repository, with alpha's and beta's leads and the
// orchestrator in their own panes, and a review gate.
type manageRig struct {
	*rig
	repo                    string
	alpha, beta, orchestrat questions.Caller
}

func newManageRig(t *testing.T) *manageRig {
	t.Helper()
	m := &manageRig{rig: newLandRig(t, LandingOptions{ReviewDefault: ReviewDefaultSame}, nil)}
	repo, err := filepath.EvalSymlinks(landRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	m.repo = repo
	sandboxProject(t, m.rig, false) // project 1 has persisted sandbox settings
	other, _ := filepath.EvalSymlinks(t.TempDir())
	m.svc.opts.Projects = &fakeProjects{
		projects: []ProjectInfo{{ID: 1, Slug: "alpha", Name: "Alpha", Dir: repo, RootDir: repo}, {ID: 2, Slug: "beta", Name: "Beta", Dir: other, RootDir: other}},
		leads:    []StandingAgent{{Name: "lead-alpha", PaneID: "lead:a", ProjectID: 1, RootDir: repo}, {Name: "lead-beta", PaneID: "lead:b", ProjectID: 2, RootDir: other}},
	}
	m.orch = OrchestratorInfo{PaneID: "orch:1", Ready: true}
	m.alpha, m.beta, m.orchestrat = questions.Caller{PaneID: "lead:a"}, questions.Caller{PaneID: "lead:b"}, questions.Caller{PaneID: "orch:1"}
	return m
}

// heldForReview makes a job in alpha whose review could not run: needs_you, cause review.
func (m *manageRig) heldForReview(t *testing.T) Detail {
	t.Helper()
	ctx := context.Background()
	job := m.create(CreateInput{Brief: "Add a widget", Dir: m.repo})
	writeIn(t, job.WorkDir, "widget.go", "package widget // "+job.ID+"\n")
	gitIn(t, job.WorkDir, "add", ".")
	gitIn(t, job.WorkDir, "commit", "-q", "-m", "widget "+job.ID)
	if _, err := m.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	m.svc.reviewNeedsHuman(ctx, job.ID, "The reviewer was cancelled.", "The reviewer was cancelled.")
	d := m.get(job.ID)
	if d.State != StateNeedsYou || d.Cause != CauseReview || d.ProjectID != 1 {
		t.Fatalf("setup: %s %s project %d", d.State, d.Cause, d.ProjectID)
	}
	return d
}

// TestManageWhoMay: the caller's token decides, never a parameter: alpha's lead and the
// orchestrator may act on alpha's job; beta's lead, a job's own agent and a caller with no token
// may not; a reason is required.
func TestManageWhoMay(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job := m.create(CreateInput{Brief: "Add a widget", Dir: m.repo})
	cancel := ManageInput{Action: ManageCancel, Reason: "superseded by j_9"}
	for name, caller := range map[string]questions.Caller{
		"no token":      {},
		"another lead":  m.beta,
		"a job's agent": {PaneID: job.PaneID, JobID: job.ID},
		"unknown pane":  {PaneID: "w9:p9"},
	} {
		if _, err := m.svc.Manage(ctx, job.ID, caller, cancel); err == nil || !IsValidation(err) {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
	}
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageCancel}); err == nil {
		t.Error("no reason, yet allowed")
	}
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: "land", Reason: "x"}); err == nil {
		t.Error("an unknown action was accepted")
	}
	if d := m.get(job.ID); d.State != StateRunning {
		t.Fatalf("a refused call changed the job: %s", d.State)
	}
	result, err := m.svc.Manage(ctx, job.ID, m.alpha, cancel)
	if err != nil || result.Job.State != StateCancelled {
		t.Fatalf("lead: %+v %v", result, err)
	}
	d := m.get(job.ID)
	if !hasEvent(d, EventManage, "Cancelled by lead-alpha (why: superseded by j_9)") {
		t.Fatalf("timeline %+v", d.Timeline)
	}
	if _, err := os.Stat(d.WorkDir); err != nil {
		t.Fatalf("the worktree went with the cancel: %v", err)
	}
	other := m.create(CreateInput{Brief: "Add a gadget", Dir: m.repo})
	if result, err := m.svc.Manage(ctx, other.ID, m.orchestrat, cancel); err != nil || result.Job.State != StateCancelled {
		t.Fatalf("orchestrator: %+v %v", result, err)
	}
}

// TestManageRetryReview: a job held because its reviewer was cancelled gets a new reviewer, with
// the engine the lead chose, and is in review again; a stuck live reviewer is replaced.
func TestManageRetryReview(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job := m.heldForReview(t)
	before, _ := m.db.ListReviewJobs(ctx, mustParse(job.ID))
	result, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageRetryReview, Reason: "the reviewer was cancelled by a restart", Engine: EngineClaude})
	if err != nil {
		t.Fatal(err)
	}
	d := m.get(job.ID)
	after, _ := m.db.ListReviewJobs(ctx, mustParse(job.ID))
	if d.State != StateInReview || len(after) != len(before)+1 || after[len(after)-1].Engine != EngineClaude || d.Reviewer != EngineClaude {
		t.Fatalf("after retry: %s, reviewers %d → %d, %q", d.State, len(before), len(after), result.Did)
	}
	if !hasEvent(d, EventManage, "Review retried by lead-alpha") {
		t.Fatalf("timeline %+v", d.Timeline)
	}
	// Retried again while the new reviewer runs: refused while it is working, then, once it has
	// gone quiet past the grace, it is cancelled and replaced.
	stuck := FormatID(after[len(after)-1].ID)
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageRetryReview, Reason: "x"}); err == nil {
		t.Fatal("a working reviewer was replaced")
	}
	m.clock.Advance(reviewerStuckAfter + time.Second)
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageRetryReview, Reason: "its reviewer is silent"}); err != nil {
		t.Fatal(err)
	}
	if s := m.get(stuck); s.State != StateCancelled {
		t.Fatalf("the stuck reviewer is %s", s.State)
	}
	if d := m.get(job.ID); d.State != StateInReview {
		t.Fatalf("cancelling the stuck reviewer moved the job to %s", d.State)
	}
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageRetryReview, Reason: "x", Engine: "gpt"}); err == nil {
		t.Fatal("an unknown engine was accepted")
	}
}

// TestManageCloseKeepsUnmergedWork: closing a held job whose branch is not merged cancels it and
// keeps the worktree and branch for the human; a finished unmerged job is refused; a merged one
// is settled.
func TestManageCloseKeepsUnmergedWork(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job := m.heldForReview(t)
	result, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageClose, Reason: "superseded"})
	if err != nil || result.Job.State != StateCancelled || !strings.Contains(result.Did, "kept") {
		t.Fatalf("close: %+v %v", result, err)
	}
	d := m.get(job.ID)
	if d.LandState != "" || d.TornDownAt != nil || gitIn(t, m.repo, "branch", "--list", d.WorktreeBranch) == "" {
		t.Fatalf("unmerged work was not kept: land %q torn %v", d.LandState, d.TornDownAt)
	}
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageClose, Reason: "again"}); err == nil {
		t.Fatal("a finished unmerged job was closed: only the human discards it")
	}
	running := m.create(CreateInput{Brief: "Add a gizmo", Dir: m.repo})
	if _, err := m.svc.Manage(ctx, running.ID, m.alpha, ManageInput{Action: ManageClose, Reason: "x"}); err == nil {
		t.Fatal("close on a running job: want 'use cancel'")
	}
	merged := m.heldForReview(t)
	gitIn(t, m.repo, "merge", "-q", "--no-ff", "-m", "by hand", merged.WorktreeBranch)
	result, err = m.svc.Manage(ctx, merged.ID, m.alpha, ManageInput{Action: ManageClose, Reason: "Jeff merged it by hand"})
	if err != nil || result.Job.LandState != LandedMerged || result.Job.TornDownAt == nil {
		t.Fatalf("close merged: %+v %v", result.Job, err)
	}
}

// TestManageRecheckNeedsACheck: recheck goes through the human's Recheck rules (here: no check
// is configured, so it is refused and nothing changes).
func TestManageRecheckNeedsACheck(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job := m.heldForReview(t)
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageRecheck, Reason: "flaky"}); err == nil {
		t.Fatal("recheck without acceptance was accepted")
	}
	if d := m.get(job.ID); d.State != StateNeedsYou {
		t.Fatalf("a refused recheck changed the job: %s", d.State)
	}
}

// TestLeadMayReplaceOnlyAStuckReviewer (review j_69 round 2): a lead cannot discard a review that
// is running fine, by retry_review or by cancelling the reviewer job; it may once the reviewer is
// flagged stuck or has gone quiet past the grace. The human's Cancel is not restricted.
func TestLeadMayReplaceOnlyAStuckReviewer(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job := m.create(CreateInput{Brief: "Add a widget", Dir: m.repo})
	writeIn(t, job.WorkDir, "widget.go", "package widget\n")
	gitIn(t, job.WorkDir, "add", ".")
	gitIn(t, job.WorkDir, "commit", "-q", "-m", "widget")
	if _, err := m.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	reviewers, _ := m.db.ListReviewJobs(ctx, mustParse(job.ID))
	reviewer := FormatID(reviewers[len(reviewers)-1].ID)
	// Healthy and recently active: both routes are refused, and nothing changes.
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageRetryReview, Reason: "try another engine"}); err == nil || !strings.Contains(err.Error(), "is working") {
		t.Fatalf("retry_review on a working reviewer: %v", err)
	}
	if _, err := m.svc.Manage(ctx, reviewer, m.alpha, ManageInput{Action: ManageCancel, Reason: "I do not like where it is going"}); err == nil || !strings.Contains(err.Error(), "is working") {
		t.Fatalf("a lead's cancel of a working reviewer: %v", err)
	}
	if _, err := m.svc.Manage(ctx, reviewer, m.orchestrat, ManageInput{Action: ManageCancel, Reason: "x"}); err == nil {
		t.Fatal("the orchestrator cancelled a working reviewer")
	}
	if r := m.get(reviewer); r.State.Terminal() {
		t.Fatalf("the reviewer is %s", r.State)
	}
	if after, _ := m.db.ListReviewJobs(ctx, mustParse(job.ID)); len(after) != len(reviewers) {
		t.Fatal("a refused retry started a reviewer")
	}
	// Flagged stuck by the supervisor: the lead may cancel it.
	record, _ := m.db.GetJob(ctx, mustParse(reviewer))
	record.Stuck, record.Cause = true, string(CauseSilent)
	if err := m.db.UpdateJob(ctx, record); err != nil {
		t.Fatal(err)
	}
	if _, err := m.svc.Manage(ctx, reviewer, m.beta, ManageInput{Action: ManageCancel, Reason: "x"}); err == nil || !strings.Contains(err.Error(), "not in your project") {
		t.Fatalf("another project's lead on a stuck reviewer: %v", err)
	}
	if _, err := m.svc.Manage(ctx, reviewer, m.alpha, ManageInput{Action: ManageCancel, Reason: "silent for 20 minutes"}); err != nil {
		t.Fatalf("a lead's cancel of a stuck reviewer: %v", err)
	}
}

// TestHumanCancelsAWorkingReviewer: the human's Cancel on a reviewer is never restricted.
func TestHumanCancelsAWorkingReviewer(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job := m.create(CreateInput{Brief: "Add a widget", Dir: m.repo})
	writeIn(t, job.WorkDir, "widget.go", "package widget\n")
	gitIn(t, job.WorkDir, "add", ".")
	gitIn(t, job.WorkDir, "commit", "-q", "-m", "widget")
	if _, err := m.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	reviewers, _ := m.db.ListReviewJobs(ctx, mustParse(job.ID))
	if _, err := m.svc.Cancel(ctx, FormatID(reviewers[len(reviewers)-1].ID)); err != nil {
		t.Fatalf("the human's cancel: %v", err)
	}
}
