// Tests for schedules agents make: who may do what (scope and ownership), the limits, the
// default (no approval: it runs at once, and the human gets a notice), and the approval policy
// (pending until a plain Approve of the content shown; anything else is not consent).

package schedule

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/store"
)

// fakeQuestions records what was asked and lets a test settle it.
type fakeQuestions struct {
	asked   []questions.AskInput
	callers []questions.Caller
	byID    map[string]questions.Question
}

func (f *fakeQuestions) Ask(_ context.Context, input questions.AskInput, caller questions.Caller) (questions.Question, error) {
	if f.byID == nil {
		f.byID = map[string]questions.Question{}
	}
	f.asked, f.callers = append(f.asked, input), append(f.callers, caller)
	q := questions.Question{ID: fmt.Sprintf("q_%d", len(f.asked)), Title: input.Title, Context: input.Context, Status: questions.StatusOpen}
	f.byID[q.ID] = q
	return q, nil
}

func (f *fakeQuestions) Get(_ context.Context, id string) (questions.Question, error) {
	q, ok := f.byID[id]
	if !ok {
		return q, questions.ErrNotFound
	}
	return q, nil
}

func (f *fakeQuestions) Cancel(_ context.Context, id string, _ bool) (questions.Question, error) {
	q, ok := f.byID[id]
	if !ok {
		return q, questions.ErrNotFound
	}
	if q.Status != questions.StatusOpen {
		return q, questions.ErrNotOpen
	}
	q.Status = questions.StatusCancelled
	f.byID[id] = q
	return q, nil
}

// settle answers (or expires) a question as the human would, without telling the service.
func (f *fakeQuestions) settle(id string, status questions.Status, value any, note string) questions.Question {
	q := f.byID[id]
	q.Status, q.AnswerValue, q.AnswerNote = status, value, note
	f.byID[id] = q
	return q
}

func (f *fakeQuestions) last() questions.AskInput { return f.asked[len(f.asked)-1] }

var (
	orchestrator = Actor{Subject: SubjectOrchestrator, PaneID: "p-orch"}
	hourly       = ScheduleInput{Every: "1h", BodyMD: "# Look around\nCheck the fleet."}
)

func named(input ScheduleInput, name string) ScheduleInput { input.Name = name; return input }

// agentHarness is a service under the approval policy (RequireApproval), which most of these
// tests exercise; defaultAgentHarness is one under DefaultAgentPolicy (no approval).
func agentHarness(t *testing.T) (*harness, *Service, *fakeQuestions, Actor) {
	t.Helper()
	h, service, asker, lead := defaultAgentHarness(t)
	policy := DefaultAgentPolicy
	policy.RequireApproval = true
	service.opts.AgentPolicy = &policy
	return h, service, asker, lead
}

func defaultAgentHarness(t *testing.T) (*harness, *Service, *fakeQuestions, Actor) {
	t.Helper()
	h := newHarness(t)
	projectDir := t.TempDir()
	h.projects = map[string]int64{"alpha": 7, "beta": 8}
	service := h.appService()
	asker := &fakeQuestions{}
	service.opts.Questions = asker
	lead := Actor{Subject: "lead:alpha", PaneID: "p-lead", ProjectID: 7, ProjectDir: projectDir}
	return h, service, asker, lead
}

func dueNames(service *Service, now time.Time, projectID int64) []string {
	var names []string
	for _, task := range service.DueTasksFor(context.Background(), now, projectID) {
		names = append(names, task.Name)
	}
	return names
}

func TestAgentScheduleRunsWithoutApprovalByDefault(t *testing.T) {
	if DefaultAgentPolicy.RequireApproval || DefaultAgentPolicy.MaxPerScope != 10 || DefaultAgentPolicy.MinInterval != time.Hour {
		t.Fatalf("default policy = %+v, want no approval, ten per scope, at most hourly", DefaultAgentPolicy)
	}
	h, service, asker, lead := defaultAgentHarness(t)
	ctx := context.Background()
	row, err := service.AgentCreate(ctx, orchestrator, named(hourly, "look"))
	if err != nil {
		t.Fatal(err)
	}
	if row.CreatedBy != "orchestrator" || row.Approval != store.ScheduleApprovalApproved || row.Review != ReviewApproved || row.QuestionID != "" || !row.Enabled {
		t.Fatalf("row = %+v, want made by the orchestrator, approved, on, no question", row)
	}
	if got := dueNames(service, h.now, 0); len(got) != 1 || got[0] != "look" {
		t.Fatalf("an agent's schedule must run without approval: due %v", got)
	}
	// The human is told with a notice: no answer wanted, nothing typed back, not a gate.
	if len(asker.asked) != 1 {
		t.Fatalf("asked %+v", asker.asked)
	}
	notice := asker.last()
	if notice.Kind != questions.KindNotice || questions.IsGate(notice.Context) || asker.callers[0].PaneID != "" ||
		!strings.Contains(notice.Title, "orchestrator made scheduled task look") || !strings.Contains(notice.BodyMD, "Check the fleet.") {
		t.Fatalf("notice = %+v from %+v", notice, asker.callers[0])
	}
	// An edit applies at once and tells the human again.
	edited := hourly
	edited.BodyMD = "# Look around\nCheck the fleet twice."
	if row, err = service.AgentUpdate(ctx, orchestrator, "look", edited); err != nil {
		t.Fatal(err)
	}
	if row.Approval != store.ScheduleApprovalApproved || !strings.Contains(row.BodyMD, "twice") || len(asker.asked) != 2 ||
		asker.last().Kind != questions.KindNotice || !strings.Contains(asker.last().Title, "changed") {
		t.Fatalf("after the edit: %+v, asked %+v", row, asker.asked)
	}
	if got := dueNames(service, h.now, 0); len(got) != 1 {
		t.Fatalf("edited but not due: %v", got)
	}
	// Switched off (by the agent or the human), an edit does not switch it back on.
	if err := service.AgentDisable(ctx, orchestrator, "look"); err != nil {
		t.Fatal(err)
	}
	if row, err = service.AgentUpdate(ctx, orchestrator, "look", hourly); err != nil || row.Enabled {
		t.Fatalf("edit of a switched-off schedule: %+v, %v", row, err)
	}
	if got := dueNames(service, h.now, 0); len(got) != 0 {
		t.Fatalf("an edit switched it back on: %v", got)
	}
	// The other limits still hold: ownership and cadence.
	if _, err := service.AgentUpdate(ctx, lead, "look", hourly); !errors.Is(err, ErrNotYours) && !errors.Is(err, ErrNoTask) {
		t.Fatalf("a lead edits the orchestrator's: %v", err)
	}
	fast := named(hourly, "fast")
	fast.Every = "30m"
	if _, err := service.AgentCreate(ctx, orchestrator, fast); !isInvalid(err, "too often") {
		t.Fatalf("30m: %v", err)
	}
	page, _ := h.journal.List(ctx, journal.Query{Kinds: []journal.Kind{journal.KindTask}})
	var summaries []string
	for _, entry := range page.Entries {
		summaries = append(summaries, entry.Summary)
	}
	if joined := strings.Join(summaries, "\n"); !strings.Contains(joined, "orchestrator made scheduled task look") || strings.Contains(joined, "waiting for your approval") {
		t.Fatalf("journal = %s", joined)
	}
}

func TestAgentScheduleWaitsForApproval(t *testing.T) {
	h, service, asker, _ := agentHarness(t)
	ctx := context.Background()
	row, err := service.AgentCreate(ctx, orchestrator, named(hourly, "look"))
	if err != nil {
		t.Fatal(err)
	}
	if row.CreatedBy != "orchestrator" || row.UpdatedBy != "orchestrator" || row.Approval != store.ScheduleApprovalPending || row.Review != ReviewNeeded {
		t.Fatalf("row = %+v, want made by the orchestrator, pending, needing review", row)
	}
	if !strings.Contains(row.Source, "every: 1h") || !strings.Contains(row.Source, "Check the fleet.") || row.Hash == "" {
		t.Fatalf("the sheet must show every field and the body: %q", row.Source)
	}
	if len(asker.asked) != 1 || asker.callers[0].PaneID != "p-orch" {
		t.Fatalf("asked %+v from %+v", asker.asked, asker.callers)
	}
	question := asker.last()
	if question.Context[questions.ContextTaskReview] != "look" || question.Context[questions.ContextTaskHash] != row.Hash || !questions.IsGate(question.Context) {
		t.Fatalf("the question must be a gate naming the schedule and its hash: %+v", question.Context)
	}
	if got := dueNames(service, h.now, 0); len(got) != 0 {
		t.Fatalf("a pending schedule ran: %v", got)
	}
	// A plain Approve of what was shown: it runs.
	service.ApprovalSettled(ctx, asker.settle("q_1", questions.StatusAnswered, "approve", ""))
	if got := dueNames(service, h.now, 0); len(got) != 1 || got[0] != "look" {
		t.Fatalf("approved but not due: %v", got)
	}
	page, _ := h.journal.List(ctx, journal.Query{Kinds: []journal.Kind{journal.KindTask}})
	var summaries []string
	for _, entry := range page.Entries {
		summaries = append(summaries, entry.Summary)
	}
	joined := strings.Join(summaries, "\n")
	if !strings.Contains(joined, "orchestrator made scheduled task look") || !strings.Contains(joined, "you approved it") {
		t.Fatalf("journal = %s", joined)
	}
}

func TestAgentScheduleNotConsent(t *testing.T) {
	cases := []struct {
		name   string
		status questions.Status
		value  any
		note   string
	}{
		{"deny", questions.StatusAnswered, "deny", ""},
		{"approve with a note", questions.StatusAnswered, "approve", "only on weekdays"},
		{"expired", questions.StatusExpired, nil, ""},
		{"cancelled", questions.StatusCancelled, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, service, asker, _ := agentHarness(t)
			ctx := context.Background()
			if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, "look")); err != nil {
				t.Fatal(err)
			}
			service.ApprovalSettled(ctx, asker.settle("q_1", tc.status, tc.value, tc.note))
			if got := dueNames(service, h.now, 0); len(got) != 0 {
				t.Fatalf("ran after %s: %v", tc.name, got)
			}
			if row := taskNamed(t, service.List(ctx), "look"); row.Approval != store.ScheduleApprovalDenied {
				t.Fatalf("approval = %q, want denied", row.Approval)
			}
		})
	}
}

// TestAgentEditKeepsAnOldDenial: a schedule the human denied under the approval rule (v0.4.0)
// stays denied when its agent edits it under the default policy; a pending one runs once edited.
func TestAgentEditKeepsAnOldDenial(t *testing.T) {
	h, service, asker, _ := agentHarness(t)
	ctx := context.Background()
	for _, name := range []string{"denied", "pending"} {
		if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, name)); err != nil {
			t.Fatal(err)
		}
	}
	service.ApprovalSettled(ctx, asker.settle("q_1", questions.StatusAnswered, "deny", ""))
	service.opts.AgentPolicy = nil // the upgrade: DefaultAgentPolicy, no approval
	edited := hourly
	edited.BodyMD = "# Look around\nCheck the fleet again."
	row, err := service.AgentUpdate(ctx, orchestrator, "denied", edited)
	if err != nil {
		t.Fatal(err)
	}
	if row.Approval != store.ScheduleApprovalDenied {
		t.Fatalf("approval after the agent's edit = %q, want denied", row.Approval)
	}
	notice := asker.last()
	if notice.Kind != questions.KindNotice || !strings.Contains(notice.BodyMD, "stays off") {
		t.Fatalf("notice = %+v", notice)
	}
	if _, err := service.AgentUpdate(ctx, orchestrator, "pending", edited); err != nil {
		t.Fatal(err)
	}
	if got := dueNames(service, h.now, 0); len(got) != 1 || got[0] != "pending" {
		t.Fatalf("due = %v, want only the edited pending one", got)
	}
	// Only the human's Approve in the sheet brings the denied one back.
	if err := service.Approve(ctx, "denied", row.Hash); err != nil {
		t.Fatal(err)
	}
	if got := dueNames(service, h.now, 0); len(got) != 2 {
		t.Fatalf("after the human's approve: due %v", got)
	}
}

func TestAgentEditAsksAgainAndIgnoresTheOldAnswer(t *testing.T) {
	h, service, asker, _ := agentHarness(t)
	ctx := context.Background()
	if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, "look")); err != nil {
		t.Fatal(err)
	}
	service.ApprovalSettled(ctx, asker.settle("q_1", questions.StatusAnswered, "approve", ""))
	edited := hourly
	edited.BodyMD = "Now do something else."
	row, err := service.AgentUpdate(ctx, orchestrator, "look", edited)
	if err != nil {
		t.Fatal(err)
	}
	if row.Approval != store.ScheduleApprovalPending || len(asker.asked) != 2 {
		t.Fatalf("an edit must be pending and asked again: %+v, %d asked", row, len(asker.asked))
	}
	if got := dueNames(service, h.now, 0); len(got) != 0 {
		t.Fatalf("an edited schedule ran before approval: %v", got)
	}
	// Edit again: q_2 is withdrawn; an approve of q_2 arriving late approves nothing.
	edited.BodyMD = "A third thing."
	if _, err := service.AgentUpdate(ctx, orchestrator, "look", edited); err != nil {
		t.Fatal(err)
	}
	if asker.byID["q_2"].Status != questions.StatusCancelled {
		t.Fatalf("the superseded question is %s, want cancelled", asker.byID["q_2"].Status)
	}
	service.ApprovalSettled(ctx, asker.settle("q_2", questions.StatusAnswered, "approve", ""))
	if row := taskNamed(t, service.List(ctx), "look"); row.Approval != store.ScheduleApprovalPending || row.QuestionID != "q_3" {
		t.Fatalf("a stale answer changed the schedule: %+v", row)
	}
}

func TestAgentScope(t *testing.T) {
	h, service, _, lead := agentHarness(t)
	ctx := context.Background()
	// A lead's schedule is its own project's: the project defaults to it, another is refused.
	row, err := service.AgentCreate(ctx, lead, named(hourly, "lead-look"))
	if err != nil || row.ProjectID != 7 || row.Target != TargetLead {
		t.Fatalf("lead create: %+v, %v", row, err)
	}
	other := named(hourly, "other")
	other.ProjectID = 8
	if _, err := service.AgentCreate(ctx, lead, other); !isInvalid(err, "only for its own project") {
		t.Fatalf("another project: %v", err)
	}
	// A lead's job runs inside the project: dir defaults to it, outside is refused (a symlink out too).
	job := named(ScheduleInput{Every: "1d", As: "job", BodyMD: "Build it."}, "nightly")
	row, err = service.AgentCreate(ctx, lead, job)
	if err != nil || row.Dir != lead.ProjectDir {
		t.Fatalf("lead job: %+v, %v", row, err)
	}
	outside := job
	outside.Name, outside.Dir = "escape", t.TempDir()
	if _, err := service.AgentCreate(ctx, lead, outside); !isInvalid(err, "outside your project") {
		t.Fatalf("outside dir: %v", err)
	}
	link := filepath.Join(lead.ProjectDir, "out")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	outside.Dir = link
	if _, err := service.AgentCreate(ctx, lead, outside); !isInvalid(err, "outside your project") {
		t.Fatalf("a symlink out of the project: %v", err)
	}
	inner := job
	inner.Name, inner.Dir = "inner", filepath.Join(lead.ProjectDir, "sub")
	if _, err := service.AgentCreate(ctx, lead, inner); err != nil {
		t.Fatalf("a dir inside the project: %v", err)
	}
	// Only the maker changes its schedules: not the human's, not another agent's, not a file.
	if err := service.Create(ctx, named(hourly, "human")); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, "orch")); err != nil {
		t.Fatal(err)
	}
	h.write(t, h.dir, "filed.md", "---\nevery: 1h\n---\nx\n")
	for _, name := range []string{"human", "orch"} {
		if _, err := service.AgentUpdate(ctx, lead, name, hourly); !errors.Is(err, ErrNotYours) {
			t.Errorf("lead edits %s: %v", name, err)
		}
		if err := service.AgentDelete(ctx, lead, name); !errors.Is(err, ErrNotYours) {
			t.Errorf("lead deletes %s: %v", name, err)
		}
		if err := service.AgentDisable(ctx, lead, name); !errors.Is(err, ErrNotYours) {
			t.Errorf("lead disables %s: %v", name, err)
		}
	}
	if _, err := service.AgentUpdate(ctx, orchestrator, "human", hourly); !errors.Is(err, ErrNotYours) {
		t.Errorf("the orchestrator edits the human's: %v", err)
	}
	if err := service.AgentDelete(ctx, orchestrator, "filed"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("an agent deletes a task file: %v", err)
	}
	if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, "filed")); !errors.Is(err, ErrNameTaken) {
		t.Errorf("an agent takes a task file's name: %v", err)
	}
	// A lead sees its own project's schedules; the orchestrator sees them all.
	for _, row := range service.AgentList(ctx, lead).Tasks {
		if row.ProjectID != 7 {
			t.Errorf("a lead sees %s of project %d", row.Name, row.ProjectID)
		}
	}
	if got := len(service.AgentList(ctx, orchestrator).Tasks); got < 6 {
		t.Errorf("the orchestrator sees %d tasks", got)
	}
	// No identity is nobody.
	if _, err := service.AgentCreate(ctx, Actor{}, named(hourly, "anon")); !errors.Is(err, ErrNotYours) {
		t.Errorf("no identity: %v", err)
	}
}

func TestAgentLimits(t *testing.T) {
	_, service, _, lead := agentHarness(t)
	ctx := context.Background()
	refused := []struct{ every, want string }{
		{"30m", "too often"}, {"59m", "too often"}, {"poke", "not available to agents"}, {"change", "not available to agents"},
	}
	for _, tc := range refused {
		input := named(hourly, "c")
		input.Every = tc.every
		if _, err := service.AgentCreate(ctx, orchestrator, input); !isInvalid(err, tc.want) {
			t.Errorf("every %s: %v", tc.every, err)
		}
	}
	allowed := []ScheduleInput{
		{Every: "60m"}, {Every: "1d", After: "17:00"}, {Every: "once", At: "2026-12-24 09:00"},
	}
	for i, input := range allowed {
		input.Name, input.BodyMD = fmt.Sprintf("ok-%d", i), "x"
		if _, err := service.AgentCreate(ctx, orchestrator, input); err != nil {
			t.Errorf("%+v: %v", input, err)
		}
	}
	// Ten per scope: the orchestrator has 3; seven more, then the eleventh is refused.
	for i := range 7 {
		if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, fmt.Sprintf("more-%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, "eleventh")); !isInvalid(err, "already have 10") {
		t.Fatalf("eleventh: %v", err)
	}
	// The human's schedules do not count, and a lead is a scope of its own.
	if err := service.Create(ctx, named(hourly, "human")); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AgentCreate(ctx, lead, named(hourly, "lead-1")); err != nil {
		t.Fatalf("a lead's first: %v", err)
	}
	// Removing one makes room.
	if err := service.AgentDelete(ctx, orchestrator, "more-0"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, "eleventh")); err != nil {
		t.Fatalf("after a removal: %v", err)
	}
	// An edit is held to the same cadence rules.
	fast := hourly
	fast.Every = "15m"
	if _, err := service.AgentUpdate(ctx, orchestrator, "eleventh", fast); !isInvalid(err, "too often") {
		t.Fatalf("edit to 15m: %v", err)
	}
}

func TestAgentDisableDeleteAndTheHumansHand(t *testing.T) {
	h, service, asker, _ := agentHarness(t)
	ctx := context.Background()
	row, err := service.AgentCreate(ctx, orchestrator, named(hourly, "look"))
	if err != nil {
		t.Fatal(err)
	}
	// The sheet's Approve: a stale hash is refused, the shown one approves and withdraws the question.
	if err := service.Approve(ctx, "look", "nope"); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("stale hash: %v", err)
	}
	if err := service.Approve(ctx, "look", row.Hash); err != nil {
		t.Fatal(err)
	}
	if asker.byID["q_1"].Status != questions.StatusCancelled || len(dueNames(service, h.now, 0)) != 1 {
		t.Fatalf("sheet approve: question %s, due %v", asker.byID["q_1"].Status, dueNames(service, h.now, 0))
	}
	// The agent switches its own off, without asking.
	if err := service.AgentDisable(ctx, orchestrator, "look"); err != nil {
		t.Fatal(err)
	}
	if got := dueNames(service, h.now, 0); len(got) != 0 {
		t.Fatalf("disabled but due: %v", got)
	}
	// The human's edit of an agent's schedule is their approval; it keeps who made it.
	if err := service.AgentDelete(ctx, orchestrator, "look"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, "look2")); err != nil {
		t.Fatal(err)
	}
	if err := service.Update(ctx, "look2", hourly); err != nil {
		t.Fatal(err)
	}
	row = taskNamed(t, service.List(ctx), "look2")
	if row.Approval != store.ScheduleApprovalApproved || row.CreatedBy != "orchestrator" || row.UpdatedBy != "" || asker.byID["q_2"].Status != questions.StatusCancelled {
		t.Fatalf("after the human's edit: %+v, question %s", row, asker.byID["q_2"].Status)
	}
	// The human deletes an agent's schedule; its open question goes with it.
	if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, "look3")); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(ctx, "look3"); err != nil {
		t.Fatal(err)
	}
	if asker.byID["q_3"].Status != questions.StatusCancelled {
		t.Fatalf("question of a deleted schedule: %s", asker.byID["q_3"].Status)
	}
}

func TestTickReconcilesAnAnswerItMissed(t *testing.T) {
	h, service, asker, _ := agentHarness(t)
	ctx := context.Background()
	job := named(ScheduleInput{Every: "1d", As: "job", Dir: t.TempDir(), BodyMD: "Build it."}, "nightly")
	if _, err := service.AgentCreate(ctx, orchestrator, job); err != nil {
		t.Fatal(err)
	}
	service.Tick(ctx)
	if len(h.jobs.created) != 0 {
		t.Fatalf("a pending job schedule started a job: %+v", h.jobs.created)
	}
	asker.settle("q_1", questions.StatusAnswered, "approve", "") // the callback never came
	service.Tick(ctx)
	if len(h.jobs.created) != 1 || !strings.Contains(h.jobs.created[0].Brief, "made by orchestrator") {
		t.Fatalf("after the approval: %+v", h.jobs.created)
	}
}

func TestAgentOneOffRunsOnce(t *testing.T) {
	h, service, asker, _ := agentHarness(t)
	ctx := context.Background()
	input := named(ScheduleInput{Every: "once", At: "2026-11-26 19:00", BodyMD: "Remind me."}, "remind")
	row, err := service.AgentCreate(ctx, orchestrator, input)
	if err != nil || row.Schedule != "once at 2026-11-26 19:00" || row.At != "2026-11-26 19:00" {
		t.Fatalf("one-off: %+v, %v", row, err)
	}
	service.ApprovalSettled(ctx, asker.settle("q_1", questions.StatusAnswered, "approve", ""))
	if got := dueNames(service, h.now, 0); len(got) != 0 { // 18:00: not yet
		t.Fatalf("early: %v", got)
	}
	h.now = h.now.Add(time.Hour)
	if got := dueNames(service, h.now, 0); len(got) != 1 {
		t.Fatalf("at its time: %v", got)
	}
	service.Delivered(ctx, h.now, []string{"remind"})
	h.now = h.now.Add(48 * time.Hour)
	if got := dueNames(service, h.now, 0); len(got) != 0 {
		t.Fatalf("a one-off ran twice: %v", got)
	}
}

func isInvalid(err error, want string) bool {
	var invalid *ValidationError
	return errors.As(err, &invalid) && strings.Contains(invalid.Message, want)
}

// An agent that switches off its pending schedule withdraws the question: an Approve that reaches
// it later must not switch on what the agent switched off. The sheet can still approve it.
func TestAgentDisableWithdrawsTheOpenQuestion(t *testing.T) {
	h, service, asker, _ := agentHarness(t)
	ctx := context.Background()
	row, err := service.AgentCreate(ctx, orchestrator, named(hourly, "look"))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.AgentDisable(ctx, orchestrator, "look"); err != nil {
		t.Fatal(err)
	}
	if asker.byID["q_1"].Status != questions.StatusCancelled {
		t.Fatalf("the open question stayed %s", asker.byID["q_1"].Status)
	}
	// The cancel's settle, and a late Approve of the same question, change nothing.
	service.ApprovalSettled(ctx, asker.byID["q_1"])
	service.ApprovalSettled(ctx, asker.settle("q_1", questions.StatusAnswered, "approve", ""))
	got := taskNamed(t, service.List(ctx), "look")
	if got.Approval != store.ScheduleApprovalPending || got.QuestionID != "" || len(dueNames(service, h.now, 0)) != 0 {
		t.Fatalf("after disable and a late answer: approval %s, question %q, due %v", got.Approval, got.QuestionID, dueNames(service, h.now, 0))
	}
	if err := service.Approve(ctx, "look", row.Hash); err != nil {
		t.Fatalf("the sheet's Approve after a disable: %v", err)
	}
	if got := dueNames(service, h.now, 0); len(got) != 1 {
		t.Fatalf("approved in the sheet but not due: %v", got)
	}
}

// The sheet's Approve is bound to the content the human saw, even when no question guards it.
func TestSheetApproveRefusesContentChangedSince(t *testing.T) {
	_, service, _, _ := agentHarness(t)
	ctx := context.Background()
	service.opts.Questions = nil // no question: only the content can guard the approval
	if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, "look")); err != nil {
		t.Fatal(err)
	}
	seen, err := service.find(ctx, "look")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.AgentUpdate(ctx, orchestrator, "look", ScheduleInput{Every: "2h", BodyMD: "Something else."}); err != nil {
		t.Fatal(err)
	}
	// Approve's hash check passed on what the human saw; the edit landed after it.
	if err := service.approveApp(ctx, seen); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("approving content the human did not see: %v", err)
	}
	if got := taskNamed(t, service.List(ctx), "look"); got.Approval != store.ScheduleApprovalPending {
		t.Fatalf("approval = %s", got.Approval)
	}
}

// Concurrent creates cannot pass the per-scope limit together.
func TestAgentLimitHoldsUnderConcurrentCreates(t *testing.T) {
	_, service, _, _ := agentHarness(t)
	ctx := context.Background()
	limit := service.policy().MaxPerScope
	for i := range limit - 1 {
		if _, err := service.AgentCreate(ctx, orchestrator, named(hourly, fmt.Sprintf("s%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for i := range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = service.AgentCreate(ctx, orchestrator, named(hourly, fmt.Sprintf("race%d", i)))
		}()
	}
	wg.Wait()
	mine := 0
	for _, task := range service.List(ctx).Tasks {
		if task.CreatedBy == SubjectOrchestrator {
			mine++
		}
	}
	if mine != limit {
		t.Fatalf("the orchestrator holds %d schedules, want exactly %d", mine, limit)
	}
}
