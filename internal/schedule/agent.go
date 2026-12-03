// Schedules agents make (DESIGN.md 7.8, "Agent schedules"): the orchestrator and project leads
// may add, list, change and remove app schedules through the agent socket (MCP tools and
// `crowsnest schedule`). They are ordinary app schedule rows, validated by the same code
// (validate, taskFromRecord), plus the rules here:
//
//   - Who: the caller's identity comes from its token (the agent socket resolves it to an Actor);
//     nothing a caller sends names who it is. A lead works only inside its own project.
//   - Whose: an agent changes, switches off or removes only the schedules it made (created_by is
//     its own name). The human's schedules and task files are never an agent's to touch.
//   - Limits and approval: AgentPolicy, the one place they are decided.
//
// Under the default policy a new or edited agent schedule runs without asking (the human's
// answer to q_39: "No approval"). It is journalled, shown in the Schedule sheet with who made it,
// and announced in the Inbox as a notice that needs no answer; the human may switch it off, edit
// or delete it. An agent's edit never switches a schedule back on.
//
// With AgentPolicy.RequireApproval set, a new or edited agent schedule is pending instead: it does
// not run (review.go holds it exactly as it holds a task file waiting for review) until the human
// approves it, through a question in the Inbox (a crowsnest gate an agent cannot forge) or the
// Schedule sheet's Approve. A deny, a note on an approve, an expiry or a cancel is not approval:
// the schedule is "denied" and stays off until the human approves it in the sheet or the agent
// edits it (which asks again). Under the default policy, a schedule left pending by v0.4.0 runs
// once its agent edits it (the human is told); one the human denied stays denied whatever the
// agent does, until the human approves it in the sheet.

package schedule

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/store"
	"github.com/jclement/crowsnest/internal/termtext"
)

// AgentPolicy is what agents may schedule: the one place the limits and the approval rule live,
// so changing them is changing this value (Options.AgentPolicy).
type AgentPolicy struct {
	// MaxPerScope is how many schedules one agent scope (the orchestrator, or one project's lead)
	// may have at once, spent one-offs included until removed.
	MaxPerScope int
	// MinInterval is the shortest cadence an agent may give. every: poke and change are refused
	// outright: they come round with pokes or changes, as often as every few minutes.
	MinInterval time.Duration
	// RequireApproval: a new or edited agent schedule waits for the human's approval. False
	// approves it at once (still journalled and shown with who made it).
	RequireApproval bool
}

// DefaultAgentPolicy is the policy crowsnest runs with: ten per scope and at most hourly (j_67/
// j_68), and no approval (the human's answer to q_39, j_92): an agent's schedule runs at once.
var DefaultAgentPolicy = AgentPolicy{MaxPerScope: 10, MinInterval: 60 * time.Minute}

// Actor is an agent acting on schedules, as the agent socket resolved it from the caller's token.
type Actor struct {
	// Subject is the agent's name: "orchestrator", or "lead:<slug>" for a project's lead. It is
	// what created_by and updated_by record, and what ownership compares.
	Subject string
	// PaneID is the agent's pane: the approval question's answer is typed back there.
	PaneID string
	// ProjectID and ProjectDir are a lead's project (0 and "" for the orchestrator).
	ProjectID  int64
	ProjectDir string
}

// SubjectOrchestrator is the orchestrator's Actor.Subject.
const SubjectOrchestrator = "orchestrator"

func (a Actor) lead() bool { return a.ProjectID != 0 }

// Questions is what agent schedules need of the questions service (*questions.Service). Nil in
// Options: approval cannot be asked, and a pending schedule is approved only from the sheet.
type Questions interface {
	Ask(ctx context.Context, input questions.AskInput, caller questions.Caller) (questions.Question, error)
	Get(ctx context.Context, id string) (questions.Question, error)
	Cancel(ctx context.Context, id string, byAsker bool) (questions.Question, error)
}

// ErrNotYours refuses an agent's change to a schedule it did not make.
var ErrNotYours = errors.New("not yours")

// Approval answers.
const (
	approvalYes = "approve"
	approvalNo  = "deny"
)

func (s *Service) policy() AgentPolicy {
	if s.opts.AgentPolicy != nil {
		return *s.opts.AgentPolicy
	}
	return DefaultAgentPolicy
}

// ---- What agents may do ----------------------------------------------------------------------

// agentInput applies a lead's scope to input before it is validated: a lead's schedule is its
// own project's (project_id defaults to it, and no other is allowed), and a lead's job runs
// inside the project (dir defaults to the project's directory).
func agentInput(actor Actor, input ScheduleInput) (ScheduleInput, error) {
	if !actor.lead() {
		return input, nil
	}
	if input.ProjectID == 0 {
		input.ProjectID = actor.ProjectID
	}
	if input.ProjectID != actor.ProjectID {
		return input, invalid("a lead schedules only for its own project (id %d); leave project empty", actor.ProjectID)
	}
	if strings.TrimSpace(input.As) == string(RunAsJob) {
		if strings.TrimSpace(input.Dir) == "" {
			input.Dir = actor.ProjectDir
		}
		if !inside(strings.TrimSpace(input.Dir), actor.ProjectDir) {
			return input, invalid("dir %q is outside your project's directory %s; a lead's scheduled job runs inside its project", input.Dir, actor.ProjectDir)
		}
	}
	return input, nil
}

// inside reports whether dir is root or below it, after cleaning and resolving symbolic links
// where they exist (a link inside the project pointing out of it is outside).
func inside(dir, root string) bool {
	if dir == "" || root == "" || !filepath.IsAbs(dir) {
		return false
	}
	// resolve follows links in the deepest part of path that exists, and keeps the rest (a job's
	// directory may not exist yet).
	resolve := func(path string) string {
		path = filepath.Clean(path)
		rest := ""
		for {
			if real, err := filepath.EvalSymlinks(path); err == nil {
				return filepath.Join(real, rest)
			}
			parent := filepath.Dir(path)
			if parent == path {
				return filepath.Join(path, rest)
			}
			rest = filepath.Join(filepath.Base(path), rest)
			path = parent
		}
	}
	rel, err := filepath.Rel(resolve(root), resolve(dir))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

// checkCadence applies the policy's cadence rules to a validated schedule.
func (p AgentPolicy) checkCadence(task Task) error {
	switch task.Every.Kind {
	case CadencePoke, CadenceChange:
		return invalid("every: %s is not available to agents: it comes round with every poke or change, far more often than every %s. Give an interval (%s or more), days (1d) or once", task.Every.Text, short(p.MinInterval), short(p.MinInterval))
	case CadenceInterval:
		if task.Every.Interval < p.MinInterval {
			return invalid("every: %s is too often for an agent's schedule; the shortest is %s", task.Every.Text, short(p.MinInterval))
		}
	}
	return nil
}

func short(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return d.String()
}

// owned reads the app schedule name and checks actor made it. A task file's name is ErrReadOnly;
// another's schedule ErrNotYours (with who made it in the message).
func (s *Service) owned(ctx context.Context, actor Actor, name string) (store.ScheduleRecord, error) {
	if s.fileNames()[name] != "" {
		return store.ScheduleRecord{}, ErrReadOnly
	}
	if s.opts.Store == nil {
		return store.ScheduleRecord{}, ErrNoTask
	}
	record, err := s.opts.Store.GetScheduleByName(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return record, ErrNoTask
	}
	if err != nil {
		return record, fmt.Errorf("reading schedule %s: %w", name, err)
	}
	if record.CreatedBy != actor.Subject || actor.Subject == "" {
		who := record.CreatedBy
		if who == "" {
			who = "the human"
		}
		return record, fmt.Errorf("%w: schedule %s was made by %s; an agent changes only the schedules it made", ErrNotYours, name, who)
	}
	return record, nil
}

// ---- The verbs -------------------------------------------------------------------------------

// AgentCreate makes a schedule for actor. It runs at once under the default policy (the human
// gets a notice); with RequireApproval it is pending and the question is asked here. A *ValidationError names what to fix.
func (s *Service) AgentCreate(ctx context.Context, actor Actor, input ScheduleInput) (TaskView, error) {
	if s.opts.Store == nil {
		return TaskView{}, ErrNoAppSchedules
	}
	if actor.Subject == "" {
		return TaskView{}, fmt.Errorf("%w: no agent identity", ErrNotYours)
	}
	policy := s.policy()
	input, err := agentInput(actor, input)
	if err != nil {
		return TaskView{}, err
	}
	record, err := s.validate(ctx, input)
	if err != nil {
		return TaskView{}, err
	}
	task, _ := taskFromRecord(record) // validate already built it
	if err := policy.checkCadence(task); err != nil {
		return TaskView{}, err
	}
	if s.fileNames()[record.Name] != "" {
		return TaskView{}, ErrNameTaken
	}
	s.agentMu.Lock() // the count and the insert are one step
	defer s.agentMu.Unlock()
	all, err := s.opts.Store.ListSchedules(ctx)
	if err != nil {
		return TaskView{}, err
	}
	mine := 0
	for _, row := range all {
		if row.CreatedBy == actor.Subject {
			mine++
		}
	}
	if mine >= policy.MaxPerScope {
		return TaskView{}, invalid("you already have %d schedules, the most an agent may; remove one (schedule_delete) before adding another", mine)
	}
	now := s.opts.Now()
	record.CreatedAt, record.UpdatedAt = now, now
	record.CreatedBy, record.UpdatedBy = actor.Subject, actor.Subject
	record.Approval = store.ScheduleApprovalApproved
	if policy.RequireApproval {
		record.Approval = store.ScheduleApprovalPending
	}
	if record.ID, err = s.opts.Store.InsertSchedule(ctx, record); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return TaskView{}, ErrNameTaken
		}
		return TaskView{}, fmt.Errorf("creating schedule %s: %w", record.Name, err)
	}
	s.afterAgentWrite(ctx, actor, record, "made")
	return s.agentView(ctx, record.Name)
}

// AgentUpdate replaces every field of a schedule actor made (not its name). Under the default
// policy the edit applies at once (a switched-off schedule stays off); with RequireApproval it is
// pending again until the human approves it: approval is of content, and this is new content.
func (s *Service) AgentUpdate(ctx context.Context, actor Actor, name string, input ScheduleInput) (TaskView, error) {
	s.agentMu.Lock() // an approval in flight sees the old content or the new, never approves the new unseen
	defer s.agentMu.Unlock()
	existing, err := s.owned(ctx, actor, name)
	if err != nil {
		return TaskView{}, err
	}
	if input.Name != "" && input.Name != name {
		return TaskView{}, invalid("a schedule cannot be renamed; delete it and make a new one")
	}
	input.Name = name
	if input, err = agentInput(actor, input); err != nil {
		return TaskView{}, err
	}
	record, err := s.validate(ctx, input)
	if err != nil {
		return TaskView{}, err
	}
	task, _ := taskFromRecord(record)
	if err := s.policy().checkCadence(task); err != nil {
		return TaskView{}, err
	}
	record.ID, record.CreatedAt, record.UpdatedAt = existing.ID, existing.CreatedAt, s.opts.Now()
	record.CreatedBy, record.UpdatedBy = existing.CreatedBy, actor.Subject
	record.Approval, record.QuestionID = store.ScheduleApprovalApproved, ""
	switch {
	case s.policy().RequireApproval:
		record.Approval = store.ScheduleApprovalPending
	case existing.Approval == store.ScheduleApprovalDenied:
		// The human said no (under the approval rule): an agent's edit is not a way round it. It
		// stays denied until the human approves it in the Schedule sheet.
		record.Approval = store.ScheduleApprovalDenied
	}
	if err := s.opts.Store.UpdateSchedule(ctx, record); err != nil {
		return TaskView{}, fmt.Errorf("updating schedule %s: %w", name, err)
	}
	s.withdraw(ctx, existing.QuestionID)
	if record.RunAs != string(RunAsPoke) {
		s.unmaterialise(name)
	}
	s.afterAgentWrite(ctx, actor, record, "changed")
	return s.agentView(ctx, name)
}

// AgentDelete removes a schedule actor made. No approval: removing never makes anything run.
func (s *Service) AgentDelete(ctx context.Context, actor Actor, name string) error {
	if _, err := s.owned(ctx, actor, name); err != nil {
		return err
	}
	if err := s.Delete(ctx, name); err != nil { // Delete withdraws its open question
		return err
	}
	s.opts.Journal.Add(ctx, journal.KindTask, actor.Subject+" removed its scheduled task "+name, map[string]any{"task": name, "by": actor.Subject})
	return nil
}

// AgentDisable switches off a schedule actor made. Switching one on is not an agent's: the
// human's switch, or (under RequireApproval) the human's approval of an edit, turns it on. An open approval question is
// withdrawn (its approval state kept): approving it would switch on what the agent switched off,
// and the question does not say so. The human can still approve it in the Schedule sheet.
func (s *Service) AgentDisable(ctx context.Context, actor Actor, name string) error {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	existing, err := s.owned(ctx, actor, name)
	if err != nil {
		return err
	}
	if existing.QuestionID != "" {
		// Detach first, so the cancel's settle finds no schedule carrying the question.
		if err := s.opts.Store.SetScheduleApproval(ctx, existing.ID, existing.QuestionID, existing.Approval, ""); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		s.withdraw(ctx, existing.QuestionID)
	}
	if err := s.setDisabled(ctx, name, true); err != nil {
		return err
	}
	s.opts.Journal.Add(ctx, journal.KindTask, actor.Subject+" switched off its scheduled task "+name, map[string]any{"task": name, "by": actor.Subject})
	return nil
}

// AgentList is the Schedule view as actor may see it: every task for the orchestrator, a lead's
// own project's for a lead.
func (s *Service) AgentList(ctx context.Context, actor Actor) View {
	if actor.lead() {
		return s.ListProject(ctx, actor.ProjectID)
	}
	return s.List(ctx)
}

// agentView is one row of the view, by name.
func (s *Service) agentView(ctx context.Context, name string) (TaskView, error) {
	for _, row := range s.List(ctx).Tasks {
		if row.Name == name {
			return row, nil
		}
	}
	return TaskView{}, ErrNoTask
}

// afterAgentWrite asks for approval (when the record is pending) or posts a notice (when it runs
// at once), journals the change and tells the view. A question that cannot be asked leaves the
// schedule pending: the sheet still approves. A notice that cannot be posted is only logged.
func (s *Service) afterAgentWrite(ctx context.Context, actor Actor, record store.ScheduleRecord, verb string) {
	task, _ := taskFromRecord(record)
	summary := fmt.Sprintf("%s %s scheduled task %s (%s, %s)", actor.Subject, verb, record.Name, task.Schedule(), targetWords(task))
	detail := map[string]any{"task": record.Name, "by": actor.Subject}
	if record.Approval == store.ScheduleApprovalPending {
		if id := s.askApproval(ctx, actor, record, task); id != "" {
			detail["question"] = id
			summary += "; waiting for your approval (" + id + ")"
		} else {
			summary += "; waiting for your approval in the Schedule view"
		}
	} else if id := s.notify(ctx, actor, record, task, verb); id != "" {
		detail["notice"] = id
	}
	s.opts.Journal.Add(ctx, journal.KindTask, summary, detail)
	s.publish()
}

func targetWords(task Task) string {
	switch task.Target() {
	case TargetJob:
		where := "a job"
		if task.Dir != "" {
			where += " in " + task.Dir
		}
		return where
	case TargetLead:
		return "a poke to the lead of project " + fmt.Sprint(task.ProjectID)
	}
	return "a poke to the orchestrator"
}

// ---- Approval --------------------------------------------------------------------------------

// askApproval asks the human about a pending schedule and links the question to it; "" when it
// could not be asked.
func (s *Service) askApproval(ctx context.Context, actor Actor, record store.ScheduleRecord, task Task) string {
	if s.opts.Questions == nil {
		return ""
	}
	question, err := s.opts.Questions.Ask(ctx, approvalQuestion(actor, record, task), questions.Caller{PaneID: actor.PaneID})
	if err != nil {
		s.opts.Logger.Warn("asking the human to approve an agent's schedule", "task", record.Name, "err", err)
		return ""
	}
	if err := s.opts.Store.SetScheduleApproval(ctx, record.ID, "", store.ScheduleApprovalPending, question.ID); err != nil {
		// Edited or removed in the moment between: this question is about nothing any more.
		s.withdraw(ctx, question.ID)
		return ""
	}
	return question.ID
}

// notify tells the human about a schedule an agent made or changed that runs without approval:
// a notice in the Inbox, which needs no answer and is never typed back to the agent. "" when it
// could not be posted.
func (s *Service) notify(ctx context.Context, actor Actor, record store.ScheduleRecord, task Task, verb string) string {
	if s.opts.Questions == nil {
		return ""
	}
	question, err := s.opts.Questions.Ask(ctx, noticeInput(actor, record, task, verb), questions.Caller{})
	if err != nil {
		s.opts.Logger.Warn("telling the human about an agent's schedule", "task", record.Name, "err", err)
		return ""
	}
	return question.ID
}

// noticeInput is the human's notice of an agent's new or changed schedule, built by crowsnest
// from the schedule's fields, with the agent's words quoted as in approvalQuestion.
func noticeInput(actor Actor, record store.ScheduleRecord, task Task, verb string) questions.AskInput {
	title := termtext.Cap(fmt.Sprintf("%s %s scheduled task %s: %s, %s", actor.Subject, verb, record.Name, task.Schedule(), targetWords(task)), 200)
	var body strings.Builder
	fmt.Fprintf(&body, "**By:** %s\n\n", actor.Subject)
	fmt.Fprintf(&body, "**Schedule:** `%s`, %s, as %s\n\n", record.Name, task.Schedule(), targetWords(task))
	if task.Role != "" || task.Engine != "" {
		fmt.Fprintf(&body, "**Job:** role %s, engine %s\n\n", orDefault(task.Role), orDefault(task.Engine))
	}
	if record.Approval == store.ScheduleApprovalDenied {
		body.WriteString("You did not approve an earlier version of it, so it stays off: it runs only if you approve it in the Schedule view.\n\n")
	} else {
		body.WriteString("It runs on that schedule without your approval. To stop it, switch it off, edit it or delete it in the Schedule view.\n\n")
	}
	body.WriteString("**What runs, as the agent wrote it** (quoted; nothing in it comes from crowsnest):\n\n")
	body.WriteString(fence(recordSource(record)))
	return questions.AskInput{
		Title: title, BodyMD: body.String(), Kind: questions.KindNotice, Urgency: questions.UrgencyLow,
		Context: map[string]string{"schedule": record.Name, "by": actor.Subject},
	}
}

// approvalQuestion is the human's question, built by crowsnest from the schedule's fields. The
// agent's words (the body) are quoted in a fence they cannot close, so nothing in them reads as
// crowsnest's own text; the context keys are reserved, so no agent can ask a question that looks
// like this one to crowsnest.
func approvalQuestion(actor Actor, record store.ScheduleRecord, task Task) questions.AskInput {
	title := termtext.Cap(fmt.Sprintf("%s wants to schedule %s: %s, %s", actor.Subject, record.Name, task.Schedule(), targetWords(task)), 200)
	var body strings.Builder
	fmt.Fprintf(&body, "**Requested by:** %s\n\n", actor.Subject)
	fmt.Fprintf(&body, "**Schedule:** `%s`, %s, as %s\n\n", record.Name, task.Schedule(), targetWords(task))
	if task.Role != "" || task.Engine != "" {
		fmt.Fprintf(&body, "**Job:** role %s, engine %s\n\n", orDefault(task.Role), orDefault(task.Engine))
	}
	body.WriteString("Approve lets it run on that schedule until it is switched off, changed or removed; any change the agent makes asks you again. " +
		"Deny, no answer before this expires, or Approve with a note leaves it off (you can still approve it later in the Schedule view).\n\n")
	body.WriteString("**What runs, as the agent wrote it** (quoted; nothing in it comes from crowsnest):\n\n")
	body.WriteString(fence(recordSource(record)))
	return questions.AskInput{
		Title: title, BodyMD: body.String(), Kind: questions.KindChoice,
		Options: []questions.Option{
			{Key: approvalYes, Label: "Approve: let it run"},
			{Key: approvalNo, Label: "Deny: leave it off"},
		},
		Recommend: approvalNo, Urgency: questions.UrgencyNormal, ExpiresInHours: 72,
		Context: map[string]string{questions.ContextTaskReview: record.Name, questions.ContextTaskHash: task.Hash},
	}
}

func orDefault(value string) string {
	if value == "" {
		return "(default)"
	}
	return value
}

// fence quotes text in a fenced block its content cannot close.
func fence(text string) string {
	text = termtext.Block(text)
	longest, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	marks := strings.Repeat("`", max(3, longest+1))
	return marks + "text\n" + strings.TrimRight(text, "\n") + "\n" + marks + "\n"
}

// IsApprovalQuestion reports whether a question asks to approve an agent's schedule.
func IsApprovalQuestion(question questions.Question) bool {
	return question.Context[questions.ContextTaskReview] != "" && question.Context[questions.ContextTaskHash] != ""
}

// ApprovalSettled applies the human's answer to the schedule a settled question asked about. It
// does nothing for a question still open, or one the schedule no longer carries (edited, approved
// in the sheet or removed since). Only a plain Approve of the content the question showed
// approves; anything else (deny, a note, expiry, a cancel) is "denied".
func (s *Service) ApprovalSettled(ctx context.Context, question questions.Question) {
	if !IsApprovalQuestion(question) || question.Status == questions.StatusOpen || s.opts.Store == nil {
		return
	}
	name := question.Context[questions.ContextTaskReview]
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	record, err := s.opts.Store.GetScheduleByName(ctx, name)
	if err != nil || record.QuestionID != question.ID || record.CreatedBy == "" {
		return
	}
	task, err := taskFromRecord(record)
	approved := err == nil && question.Status == questions.StatusAnswered && question.AnswerValue == approvalYes &&
		strings.TrimSpace(question.AnswerNote) == "" && task.Hash == question.Context[questions.ContextTaskHash]
	state, verb := store.ScheduleApprovalDenied, "did not approve"
	if approved {
		state, verb = store.ScheduleApprovalApproved, "approved"
	}
	if err := s.opts.Store.SetScheduleApproval(ctx, record.ID, question.ID, state, ""); err != nil {
		return
	}
	if approved {
		_ = s.setDisabled(ctx, name, false)
	}
	why := string(question.Status)
	if question.Status == questions.StatusAnswered && !approved {
		why = "not a plain Approve"
	}
	s.opts.Journal.Add(ctx, journal.KindTask, fmt.Sprintf("Scheduled task %s by %s: you %s it (%s, %s)", name, record.CreatedBy, verb, question.ID, why),
		map[string]any{"task": name, "question": question.ID, "approval": state})
	s.publish()
}

// reconcileApprovals settles pending schedules whose question was answered while nothing was
// listening (a restart between the answer and the callback). The tick calls it.
func (s *Service) reconcileApprovals(ctx context.Context) {
	if s.opts.Store == nil || s.opts.Questions == nil {
		return
	}
	records, err := s.opts.Store.ListSchedules(ctx)
	if err != nil {
		return
	}
	for _, record := range records {
		if record.Approval != store.ScheduleApprovalPending || record.QuestionID == "" {
			continue
		}
		if question, err := s.opts.Questions.Get(ctx, record.QuestionID); err == nil && question.Status != questions.StatusOpen {
			s.ApprovalSettled(ctx, question)
		}
	}
}

// approveApp is the sheet's Approve of an agent's schedule (Approve checked the hash): it is
// approved and switched on, and its open question withdrawn.
func (s *Service) approveApp(ctx context.Context, task Task) error {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	// Check the content again under the lock: an agent's edit since Approve's check is new content.
	record, err := s.opts.Store.GetScheduleByName(ctx, task.Name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrStaleReview
		}
		return err
	}
	if current, err := taskFromRecord(record); err != nil || record.ID != task.RecordID || current.Hash != task.Hash {
		return ErrStaleReview
	}
	if err := s.opts.Store.SetScheduleApproval(ctx, record.ID, record.QuestionID, store.ScheduleApprovalApproved, ""); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrStaleReview
		}
		return err
	}
	s.withdraw(ctx, record.QuestionID)
	_ = s.setDisabled(ctx, task.Name, false)
	s.opts.Journal.Add(ctx, journal.KindTask, "You approved scheduled task "+task.Name+" by "+task.CreatedBy+" as it reads now",
		map[string]any{"task": task.Name, "hash": task.Hash})
	s.publish()
	return nil
}

// withdraw cancels a question that is no longer about anything ("" or a settled one: nothing).
func (s *Service) withdraw(ctx context.Context, id string) {
	if id == "" || s.opts.Questions == nil {
		return
	}
	if _, err := s.opts.Questions.Cancel(context.WithoutCancel(ctx), id, true); err != nil && !errors.Is(err, questions.ErrNotOpen) && !errors.Is(err, questions.ErrNotFound) {
		s.opts.Logger.Warn("withdrawing a schedule's approval question", "question", id, "err", err)
	}
}

// setDisabled is SetEnabled without the lookup (the caller found the schedule).
func (s *Service) setDisabled(ctx context.Context, name string, off bool) error {
	s.mu.Lock()
	s.loadLocked(ctx)
	s.state.Disabled = slices.DeleteFunc(s.state.Disabled, func(n string) bool { return n == name })
	if off {
		s.state.Disabled = append(s.state.Disabled, name)
		slices.Sort(s.state.Disabled)
	}
	s.saveLocked(ctx)
	s.mu.Unlock()
	s.publish()
	return nil
}
