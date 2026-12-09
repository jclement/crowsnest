// Tests for fresh land evidence (landfresh.go, j_147): a request Land would refuse is not asked,
// an allowed land that did not happen is told to everyone, and a branch that moved past its check
// is checked again by crowsnest alone.

package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/questions"
)

// newFreshRig is a land-request rig (a real questions service) with acceptance on: check is the
// check command, and crowsnest's CancelQuestion withdraws through the questions service.
func newFreshRig(t *testing.T, check string, landingOpts LandingOptions) *landRequestRig {
	t.Helper()
	l := &landRequestRig{}
	l.rig = newLandRig(t, landingOpts, func(o *Options) {
		o.Accept = AcceptOptions{Enabled: true, DefaultCommand: check, MaxRounds: 2}
		o.AskHuman = func(ctx context.Context, input questions.AskInput, caller questions.Caller) (questions.Question, error) {
			return l.questions.Ask(ctx, input, caller)
		}
		o.CancelQuestion = func(ctx context.Context, id, reason string) { _, _ = l.questions.CancelWithReason(ctx, id, reason) }
	})
	l.questions = questions.New(questions.Options{Store: l.db})
	return l
}

// asked is every question in the inbox whose title contains text.
func (l *landRequestRig) asked(text string) []questions.Question {
	l.t.Helper()
	var found []questions.Question
	for _, status := range []string{"open", "answered", "cancelled", "expired"} {
		list, err := l.questions.List(context.Background(), status)
		if err != nil {
			l.t.Fatal(err)
		}
		for _, q := range list {
			if strings.Contains(q.Title, text) {
				found = append(found, q)
			}
		}
	}
	return found
}

// checkedAt is the commit job's latest check ran against.
func (l *landRequestRig) checkedAt(id string) string {
	l.t.Helper()
	check, err := l.db.LatestCheck(context.Background(), mustParse(id))
	if err != nil {
		l.t.Fatal(err)
	}
	return check.Commit
}

// TestLandRequestOnStaleEvidenceIsNotAsked is step 1: an agent's request on a branch that moved
// past its check is not put to the human (Land would refuse the Allow); crowsnest checks the
// branch again, and once that passes the request is asked as usual.
func TestLandRequestOnStaleEvidenceIsNotAsked(t *testing.T) {
	l := newFreshRig(t, "true", LandingOptions{MergeMode: "merge"})
	ctx := context.Background()
	job := landedJob(t, l.rig, landRepo(t))
	if job.AcceptState != AcceptAccepted {
		t.Fatalf("setup: %s (%s)", job.AcceptState, job.AcceptDetail)
	}
	commitIn(t, job.WorkDir, "later.go", "package widget\n")
	head := gitIn(t, job.WorkDir, "rev-parse", "HEAD")

	caller := questions.Caller{PaneID: job.PaneID, JobID: job.ID}
	_, err := l.svc.RequestLand(ctx, job.ID, LandMerge, caller, "tests pass")
	if err == nil || !strings.Contains(err.Error(), "stale") || !strings.Contains(err.Error(), "running the check again") {
		t.Fatalf("a stale request was not refused with the reason: %v", err)
	}
	told := false
	for _, prompt := range l.fake.Prompts() {
		told = told || (strings.HasPrefix(prompt.Text, "[crowsnest land "+job.ID+"] The check you were waiting for") && strings.Contains(prompt.Text, "passed") && strings.Contains(prompt.Text, "ask to land it again"))
	}
	if !told {
		t.Fatalf("the agent was not told the re-check passed: %+v", l.fake.Prompts())
	}
	if got := l.asked("Land job"); len(got) != 0 {
		t.Fatalf("a question that could not work was asked: %+v", got)
	}
	d := l.get(job.ID)
	if d.LandRequest != "" || d.AcceptState != AcceptAccepted || l.checkedAt(job.ID) != head {
		t.Fatalf("after the refusal: request %q accept %s (%s), checked at %s, head %s", d.LandRequest, d.AcceptState, d.AcceptDetail, l.checkedAt(job.ID), head)
	}
	if !hasEvent(d, EventAccept, "The branch moved past the check") || !hasEvent(d, EventLand, "was not asked") {
		t.Fatalf("timeline %+v", d.Timeline)
	}
	question, err := l.svc.RequestLand(ctx, job.ID, LandMerge, own(job), "tests pass")
	if err != nil {
		t.Fatalf("fresh evidence, asked again: %v", err)
	}
	l.svc.LandRequestSettled(ctx, job.ID, l.answer(question.ID, "allow", ""))
	if d := l.get(job.ID); d.LandState != LandedMerged {
		t.Fatalf("the allowed land on fresh evidence did not merge: %+v", d.Job)
	}
}

// TestLandRequestOnFailedEvidenceIsNotAsked: a failed check also refuses the request at ask
// time, with the reason; no automatic re-check of the same commit.
func TestLandRequestOnFailedEvidenceIsNotAsked(t *testing.T) {
	l := newFreshRig(t, "test ! -f bad.go", LandingOptions{MergeMode: "merge"})
	ctx := context.Background()
	job := landedJob(t, l.rig, landRepo(t))
	commitIn(t, job.WorkDir, "bad.go", "package widget\n")
	if _, err := l.svc.Recheck(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if d := l.get(job.ID); d.AcceptState != AcceptFailed {
		t.Fatalf("setup: %s", d.AcceptState)
	}
	_, err := l.svc.RequestLand(ctx, job.ID, LandMerge, own(job), "")
	if err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("a request on failed evidence: %v", err)
	}
	if got := l.asked("Land job"); len(got) != 0 {
		t.Fatalf("asked anyway: %+v", got)
	}
	// Discard is not about evidence: it is asked.
	if _, err := l.svc.RequestLand(ctx, job.ID, LandDiscard, own(job), ""); err != nil {
		t.Fatalf("discard: %v", err)
	}
}

// TestAllowedLandRefusedTellsEveryone is step 2: the human allows a request, a commit came after
// it, and Land refuses (the safety rule stays). The job says "Allowed, but not merged" with the
// reason, the agent that asked gets a typed line, the human a notice, and crowsnest checks the new
// head; a new request clears the refusal.
func TestAllowedLandRefusedTellsEveryone(t *testing.T) {
	l := newFreshRig(t, "true", LandingOptions{MergeMode: "merge"})
	ctx := context.Background()
	repo := landRepo(t)
	job := landedJob(t, l.rig, repo)
	caller := questions.Caller{PaneID: job.PaneID, JobID: job.ID}
	question, err := l.svc.RequestLand(ctx, job.ID, LandMerge, caller, "")
	if err != nil {
		t.Fatal(err)
	}
	commitIn(t, job.WorkDir, "later.go", "package widget\n") // the j_142 case: a commit after the request
	head := gitIn(t, job.WorkDir, "rev-parse", "HEAD")
	l.svc.LandRequestSettled(ctx, job.ID, l.answer(question.ID, "allow", ""))

	d := l.get(job.ID)
	if d.LandState != "" || d.LandRequest != "" {
		t.Fatalf("landed over a moved branch, or kept the request: %+v", d.Job)
	}
	if !strings.HasPrefix(d.LandRefused, "Allowed, but not merged: ") || !strings.Contains(d.LandRefused, "a commit came after the review") {
		t.Fatalf("land_refused %q", d.LandRefused)
	}
	if d.HeldForYou == nil || !strings.Contains(d.HeldForYou.Why, "Allowed, but not merged") {
		t.Fatalf("the held card does not say it: %+v", d.HeldForYou)
	}
	if !hasEvent(d, EventLand, "The land you allowed ("+question.ID+") was not done") {
		t.Fatalf("timeline %+v", d.Timeline)
	}
	typed := ""
	for _, prompt := range l.fake.Prompts() {
		if strings.HasPrefix(prompt.Text, "[crowsnest land "+job.ID+"]") {
			typed = prompt.Text
		}
	}
	if typed == "" || !strings.Contains(typed, "did not do it") || !strings.Contains(typed, "Nothing was landed") {
		t.Fatalf("the agent that asked was not told: %q (prompts %+v)", typed, l.fake.Prompts())
	}
	notices := l.asked("Allowed, but not merged: job " + job.ID)
	if len(notices) != 1 || notices[0].Kind != questions.KindNotice || !strings.Contains(notices[0].BodyMD, "commit came after the review") {
		t.Fatalf("the human's notice: %+v", notices)
	}
	found := false
	for _, notice := range l.Notices() {
		found = found || strings.Contains(notice, "allowed, but not merged")
	}
	if !found {
		t.Fatalf("no push notice: %v", l.Notices())
	}
	// crowsnest checked the new head, so a new request can work.
	if l.checkedAt(job.ID) != head || d.AcceptState != AcceptAccepted {
		t.Fatalf("not re-checked: at %s, head %s, accept %s", l.checkedAt(job.ID), head, d.AcceptState)
	}
	if !strings.Contains(typed, "running the check again") {
		t.Fatalf("the agent was not told about the re-check: %q", typed)
	}
	if _, err := l.svc.RequestLand(ctx, job.ID, LandMerge, caller, ""); err != nil {
		t.Fatal(err)
	}
	if d := l.get(job.ID); d.LandRefused != "" {
		t.Fatalf("a new request kept the old refusal: %q", d.LandRefused)
	}
}

// TestBranchMoveRechecksAutomatically is step 3: the supervisor checks a finished job again when
// its branch moves past the evidence, once per head, at most MaxRounds times without a pass; a
// job whose project has no check is left alone.
func TestBranchMoveRechecksAutomatically(t *testing.T) {
	l := newFreshRig(t, "test ! -f bad.go", LandingOptions{MergeMode: "merge"})
	ctx := context.Background()
	job := landedJob(t, l.rig, landRepo(t))
	scan := func() {
		l.clock.Advance(mergedScanEvery + time.Second)
		l.svc.scanMerged(ctx)
	}
	checks := func() int {
		list, err := l.db.ListChecks(ctx, mustParse(job.ID), 100)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}

	commitIn(t, job.WorkDir, "later.go", "package widget\n")
	scan()
	head := gitIn(t, job.WorkDir, "rev-parse", "HEAD")
	if d := l.get(job.ID); d.AcceptState != AcceptAccepted || l.checkedAt(job.ID) != head || !hasEvent(d, EventAccept, "The branch moved past the check") {
		t.Fatalf("after a commit: %s at %s (head %s)", d.AcceptState, l.checkedAt(job.ID), head)
	}
	before := checks()
	scan()
	if checks() != before {
		t.Fatal("a branch that did not move was checked again")
	}

	// Rounds: two automatic re-checks that fail, then crowsnest stops.
	for i, name := range []string{"bad.go", "worse.go"} {
		commitIn(t, job.WorkDir, name, "package widget\n")
		scan()
		if d := l.get(job.ID); d.AcceptState != AcceptFailed {
			t.Fatalf("round %d: %s", i+1, d.AcceptState)
		}
	}
	before = checks()
	commitIn(t, job.WorkDir, "worst.go", "package widget\n")
	scan()
	if checks() != before {
		t.Fatal("re-checked past the rounds")
	}
	// A dirty tree is not checked either.
	writeIn(t, job.WorkDir, "loose.txt", "x\n")
	if started, why := l.svc.recheckMoved(ctx, job.ID, "test"); started || !strings.Contains(why, "uncommitted") {
		t.Fatalf("a dirty tree: started %v, why %q", started, why)
	}

	t.Run("no check", func(t *testing.T) {
		l := newFreshRig(t, "true", LandingOptions{MergeMode: "merge"})
		job := landedJob(t, l.rig, landRepo(t))
		next := l.svc.accept()
		next.DefaultCommand = "" // as a project with check "none": no command
		l.svc.liveAccept.Store(&next)
		commitIn(t, job.WorkDir, "later.go", "package widget\n")
		l.clock.Advance(mergedScanEvery + time.Second)
		l.svc.scanMerged(ctx)
		if d := l.get(job.ID); d.AcceptState == AcceptChecking || l.checkedAt(job.ID) == gitIn(t, job.WorkDir, "rev-parse", "HEAD") {
			t.Fatalf("a job with no check command was checked: %s", d.AcceptState)
		}
	})
}

// TestBranchMoveRechecksAJobHeldForReview: the j_142 shape. A job waiting on the human because its
// review objects gets a commit; crowsnest checks it again and it stays held (evidence only).
func TestBranchMoveRechecksAJobHeldForReview(t *testing.T) {
	l := newFreshRig(t, "true", LandingOptions{ReviewDefault: ReviewDefaultSame, MergeMode: "merge"})
	ctx := context.Background()
	job := l.create(CreateInput{Brief: "Add a widget", Dir: landRepo(t)})
	commitIn(t, job.WorkDir, "widget.go", "package widget\n")
	if _, err := l.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	l.svc.reviewNeedsHuman(ctx, job.ID, "The reviewer still objects after 2 rounds", "- widget.go:1 nit")
	if d := l.get(job.ID); d.State != StateNeedsYou || d.Cause != CauseReview || d.AcceptState != AcceptAccepted {
		t.Fatalf("setup: %s %s %s", d.State, d.Cause, d.AcceptState)
	}
	commitIn(t, job.WorkDir, "fix.go", "package widget\n")
	l.svc.scanMerged(ctx)
	d := l.get(job.ID)
	if d.State != StateNeedsYou || d.Cause != CauseReview || d.AcceptState != AcceptAccepted || l.checkedAt(job.ID) != gitIn(t, job.WorkDir, "rev-parse", "HEAD") {
		t.Fatalf("after the commit: %s %s %s (%s)", d.State, d.Cause, d.AcceptState, d.AcceptDetail)
	}
}

// TestFastForwardByHandClearsALandRequest: a finished job with a land question waiting is merged
// by a fast-forward outside crowsnest; it settles as merged and its land question is withdrawn.
func TestFastForwardByHandClearsALandRequest(t *testing.T) {
	l := newFreshRig(t, "true", LandingOptions{MergeMode: "merge"})
	ctx := context.Background()
	repo := landRepo(t)
	job := landedJob(t, l.rig, repo)
	question, err := l.svc.RequestLand(ctx, job.ID, LandMerge, own(job), "")
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "merge", "-q", "--ff-only", job.WorktreeBranch)
	l.svc.scanMerged(ctx)
	d := l.get(job.ID)
	if d.LandState != LandedMerged || d.LandRequest != "" || d.HeldForYou != nil {
		t.Fatalf("after the fast-forward: land %q request %q held %+v", d.LandState, d.LandRequest, d.HeldForYou)
	}
	q, err := l.questions.Get(ctx, question.ID)
	if err != nil || q.Status != questions.StatusCancelled || !strings.Contains(q.AnswerNote, "already merged") {
		t.Fatalf("the land question: %+v %v", q, err)
	}
	// An Allow arriving late does nothing.
	late := withAnswer(question, "allow")
	l.svc.LandRequestSettled(ctx, job.ID, late)
	if d := l.get(job.ID); d.LandRefused != "" {
		t.Fatalf("a late allow on a merged job: %q", d.LandRefused)
	}
}

// TestReviewHeldJobCanBeRecheckedByHand (review round 1, finding 1): when crowsnest cannot re-check
// a job held for its review by itself (here, a dirty tree), the human's Run the check again works
// on it, as evidence only: the job stays held for its review, and its held card offers it.
func TestReviewHeldJobCanBeRecheckedByHand(t *testing.T) {
	l := newFreshRig(t, "true", LandingOptions{ReviewDefault: ReviewDefaultSame, MergeMode: "merge"})
	ctx := context.Background()
	job := l.create(CreateInput{Brief: "Add a widget", Dir: landRepo(t)})
	commitIn(t, job.WorkDir, "widget.go", "package widget\n")
	if _, err := l.svc.Done(ctx, job.ID, done); err != nil {
		t.Fatal(err)
	}
	l.svc.reviewNeedsHuman(ctx, job.ID, "The reviewer still objects after 2 rounds", "- widget.go:1 nit")
	commitIn(t, job.WorkDir, "fix.go", "package widget\n")
	writeIn(t, job.WorkDir, "loose.txt", "stray\n")
	l.svc.scanMerged(ctx)
	d := l.get(job.ID)
	if d.AcceptState != AcceptStale {
		t.Fatalf("a dirty tree was checked automatically, or not marked stale: %s", d.AcceptState)
	}
	offered := false
	for _, choice := range d.HeldForYou.Choices {
		offered = offered || choice.Label == "Run the check again"
	}
	if !offered {
		t.Fatalf("the held card does not offer the check: %+v", d.HeldForYou)
	}
	if _, err := l.svc.Recheck(ctx, job.ID); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("a dirty tree must still be refused: %v", err)
	}
	gitIn(t, job.WorkDir, "clean", "-fq")
	if _, err := l.svc.Recheck(ctx, job.ID); err != nil {
		t.Fatalf("Run the check again on a review-held job: %v", err)
	}
	d = l.get(job.ID)
	if d.State != StateNeedsYou || d.Cause != CauseReview || d.AcceptState != AcceptAccepted || l.checkedAt(job.ID) != gitIn(t, job.WorkDir, "rev-parse", "HEAD") {
		t.Fatalf("after the re-check: %s %s %s (%s)", d.State, d.Cause, d.AcceptState, d.AcceptDetail)
	}
}
