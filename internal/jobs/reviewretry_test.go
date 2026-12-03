package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/herdr/fake"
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

// TestLostReviewerRetriesOnceThenItsLead is j_66 item 3: a failed reviewer is replaced once,
// without asking anyone; a second loss holds the job for its project's lead, with no push to the
// human; the lead's time running out hands it to the human, notified once.
func TestLostReviewerRetriesOnceThenItsLead(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job, first := m.doneForReview(t)
	if _, err := m.svc.Fail(ctx, first, "the reviewer's agent crashed"); err != nil {
		t.Fatal(err)
	}
	second := m.latestReviewer(t, job.ID)
	if d := m.get(job.ID); d.State != StateInReview || second == first || !hasEvent(d, EventReview, "starts another, once") {
		t.Fatalf("after the first loss: %s, reviewer %s → %s", d.State, first, second)
	}
	notices := len(m.Notices())
	if _, err := m.svc.Fail(ctx, second, "the reviewer's agent crashed again"); err != nil {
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
	_, _ = m.svc.Fail(ctx, first, "crashed")
	_, _ = m.svc.Fail(ctx, m.latestReviewer(t, job.ID), "crashed")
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
	_, _ = m.svc.Fail(ctx, first, "crashed")
	_, _ = m.svc.Fail(ctx, m.latestReviewer(t, job.ID), "crashed")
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

// TestReviewerCancelledOnPurposeIsNotReplaced (review j_69, smaller points): the human's Cancel on
// a reviewer means stop reviewing: the job is theirs at once, no replacement started.
func TestReviewerCancelledOnPurposeIsNotReplaced(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job, first := m.doneForReview(t)
	if _, err := m.svc.Cancel(ctx, first); err != nil {
		t.Fatal(err)
	}
	d := m.get(job.ID)
	if m.latestReviewer(t, job.ID) != first || d.State != StateNeedsYou || !strings.Contains(d.CauseDetail, "cancelled by you") {
		t.Fatalf("after the human's cancel: %s %q", d.State, d.CauseDetail)
	}
	if _, _, ok := LeadFirst(d.Job, m.clock.Now()); ok {
		t.Fatal("the human's own cancel went to the lead")
	}
}

// TestRetryReviewRefusesAnObjectingReview (review j_69 finding 1): a review that objected is the
// human's to overrule; a lead cannot retry until some reviewer approves.
func TestRetryReviewRefusesAnObjectingReview(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job, _ := m.doneForReview(t)
	m.svc.reviewNeedsHuman(ctx, job.ID, "The reviewer still objects after 2 rounds", "- widget.go:1 wrong")
	if d := m.get(job.ID); d.ReviewVerdict != VerdictChanges || d.State != StateNeedsYou {
		t.Fatalf("setup: %s %s", d.State, d.ReviewVerdict)
	}
	before, _ := m.db.ListReviewJobs(ctx, mustParse(job.ID))
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageRetryReview, Reason: "try a kinder reviewer", Engine: EngineClaude}); err == nil || !strings.Contains(err.Error(), "objected") {
		t.Fatalf("retry over an objection: %v", err)
	}
	after, _ := m.db.ListReviewJobs(ctx, mustParse(job.ID))
	if d := m.get(job.ID); d.State != StateNeedsYou || len(after) != len(before) {
		t.Fatalf("a refused retry changed the job: %s, reviewers %d → %d", d.State, len(before), len(after))
	}
}

// TestRetryReviewStartsOneReviewer (review j_69 finding 2): replacing a stuck reviewer starts
// exactly one, even when the supervisor reconciles the job in the middle of the swap (here: as
// the new reviewer's brief is typed); the round's newest reviewer is the new one.
func TestRetryReviewStartsOneReviewer(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job, stuck := m.doneForReview(t)
	m.fake.OnPrompt(func(_ *fake.Fake, _, text string) {
		if strings.HasPrefix(text, "[crowsnest job") {
			if record, err := m.db.GetJob(ctx, mustParse(job.ID)); err == nil {
				m.svc.reconcileReview(ctx, record) // a tick in the window
			}
		}
	})
	before, _ := m.db.ListReviewJobs(ctx, mustParse(job.ID))
	m.clock.Advance(reviewerStuckAfter + time.Second) // the reviewer has gone quiet: stuck
	if _, err := m.svc.Manage(ctx, job.ID, m.alpha, ManageInput{Action: ManageRetryReview, Reason: "its reviewer is silent"}); err != nil {
		t.Fatal(err)
	}
	m.fake.OnPrompt(nil)
	record, _ := m.db.GetJob(ctx, mustParse(job.ID))
	m.svc.reconcileReview(ctx, record) // and one after
	after, _ := m.db.ListReviewJobs(ctx, mustParse(job.ID))
	live := 0
	for _, r := range after {
		if !State(r.State).Terminal() {
			live++
		}
	}
	if len(after) != len(before)+1 || live != 1 || m.get(stuck).State != StateCancelled || m.get(job.ID).State != StateInReview {
		t.Fatalf("reviewers %d → %d, live %d, stuck %s, job %s", len(before), len(after), live, m.get(stuck).State, m.get(job.ID).State)
	}
}

// TestReconcileLeavesARetryAlone: while a retry owns a job, neither the reconciler nor a late
// settle starts a reviewer for it.
func TestReconcileLeavesARetryAlone(t *testing.T) {
	m := newManageRig(t)
	ctx := context.Background()
	job, first := m.doneForReview(t)
	release, ok := m.svc.takeInflight(job.ID)
	if !ok {
		t.Fatal("could not take the job")
	}
	_, _ = m.svc.Fail(ctx, first, "crashed")
	record, _ := m.db.GetJob(ctx, mustParse(job.ID))
	m.svc.reconcileReview(ctx, record)
	if m.latestReviewer(t, job.ID) != first {
		t.Fatal("a reviewer was started while a retry owned the job")
	}
	release()
	record, _ = m.db.GetJob(ctx, mustParse(job.ID))
	m.svc.reconcileReview(ctx, record)
	if m.latestReviewer(t, job.ID) == first {
		t.Fatal("the reconciler did not apply the lost reviewer once the retry let go")
	}
}
