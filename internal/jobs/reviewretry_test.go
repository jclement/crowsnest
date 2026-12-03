package jobs

import (
	"context"
	"strings"
	"testing"
)

// doneForReview makes alpha's job with a commit, calls done, and returns it in review with the
// id of its round's reviewer.
func (m *manageRig) doneForReview(t *testing.T) (Detail, string) {
	t.Helper()
	ctx := context.Background()
	job := m.create(CreateInput{Brief: "Add a widget", Dir: m.repo})
	writeIn(t, job.WorkDir, "widget.go", "package widget // "+job.ID+"\n")
	gitIn(t, job.WorkDir, "add", ".")
	gitIn(t, job.WorkDir, "commit", "-q", "-m", "widget "+job.ID)
	if _, err := m.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	return m.get(job.ID), m.latestReviewer(t, job.ID)
}

func (m *manageRig) latestReviewer(t *testing.T, id string) string {
	t.Helper()
	reviewers, err := m.db.ListReviewJobs(context.Background(), mustParse(id))
	if err != nil || len(reviewers) == 0 {
		t.Fatalf("no reviewer for %s: %v", id, err)
	}
	return FormatID(reviewers[len(reviewers)-1].ID)
}

// TestLostReviewerRetriesOnceThenItsLead is j_66 item 3: a cancelled reviewer is replaced once,
// without asking anyone; a second loss holds the job for its project's lead, with no push to the
// human; the lead's time running out hands it to the human, notified once.
func TestLostReviewerRetriesOnceThenItsLead(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job, first := m.doneForReview(t)
	if _, err := m.svc.Cancel(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := m.latestReviewer(t, job.ID)
	if d := m.get(job.ID); d.State != StateInReview || second == first || !hasEvent(d, EventReview, "starts another, once") {
		t.Fatalf("after the first loss: %s, reviewer %s → %s", d.State, first, second)
	}
	notices := len(m.Notices())
	if _, err := m.svc.Cancel(ctx, second); err != nil {
		t.Fatal(err)
	}
	d := m.get(job.ID)
	lead, until, ok := LeadFirst(d.Job, m.clock.Now())
	if d.State != StateNeedsYou || d.Cause != CauseReview || !ok || lead != "lead-alpha" || !until.After(m.clock.Now()) {
		t.Fatalf("after the second loss: %s %s lead %q until %v", d.State, d.Cause, lead, until)
	}
	if m.latestReviewer(t, job.ID) != second {
		t.Fatal("a third reviewer was started by itself")
	}
	if len(m.Notices()) != notices {
		t.Fatalf("the human was notified while it is the lead's: %v", m.Notices()[notices:])
	}
	m.svc.tickLeadHolds(ctx)
	if len(m.Notices()) != notices {
		t.Fatal("handed to the human before the lead's time was up")
	}
	m.clock.Advance(leadFirstFor + 1)
	m.svc.tickLeadHolds(ctx)
	m.svc.tickLeadHolds(ctx)
	got := m.Notices()[notices:]
	if len(got) != 1 || !strings.Contains(got[0], "did not resolve it") {
		t.Fatalf("notices %v", got)
	}
	if _, _, ok := LeadFirst(m.get(job.ID).Job, m.clock.Now()); ok {
		t.Fatal("still the lead's after its time")
	}
}

// TestLostReviewerWithNoLeadGoesToTheHuman: a job outside any project (no lead) goes to the
// human after the one retry, as before, and the human is notified at once.
func TestLostReviewerWithNoLeadGoesToTheHuman(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	m.svc.opts.Projects = nil
	job, first := m.doneForReview(t)
	_, _ = m.svc.Cancel(ctx, first)
	_, _ = m.svc.Cancel(ctx, m.latestReviewer(t, job.ID))
	d := m.get(job.ID)
	if _, _, ok := LeadFirst(d.Job, m.clock.Now()); ok || d.State != StateNeedsYou || d.Cause != CauseReview {
		t.Fatalf("no lead: %s %s", d.State, d.Cause)
	}
	if n := m.Notices(); len(n) == 0 || !strings.Contains(n[len(n)-1], "needs you after its review") {
		t.Fatalf("notices %v", n)
	}
}

// TestLeadResolvesALostReview: the lead's retry_review lifts the lead-first hold and the job is
// in review again; the human is never told.
func TestLeadResolvesALostReview(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job, first := m.doneForReview(t)
	_, _ = m.svc.Cancel(ctx, first)
	_, _ = m.svc.Cancel(ctx, m.latestReviewer(t, job.ID))
	notices := len(m.Notices())
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageRetryReview, Reason: "two reviewers lost to a restart", Engine: EngineClaude}); err != nil {
		t.Fatal(err)
	}
	m.clock.Advance(leadFirstFor + 1)
	m.svc.tickLeadHolds(ctx)
	if d := m.get(job.ID); d.State != StateInReview || len(m.Notices()) != notices {
		t.Fatalf("after the lead's retry: %s, notices %v", d.State, m.Notices()[notices:])
	}
}
