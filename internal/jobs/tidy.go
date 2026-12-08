// Tidy (j_125 plan, step 9; j_122 plan section 6): one list of what settled jobs leave behind, in
// two groups. Safe: a worktree with nothing to lose (no commits that are neither on the base nor
// pushed, no changed or untracked files, no open question, no fix job), and a settled job record
// with no worktree left, to archive. Has work: everything else, each saying what would be lost.
//
// Tidy removes worktrees only through Teardown, so the six proofs (worktree_proof.go) still
// decide, and a dirty worktree is never forced. Close space keeps the worktree and the branch.
// What is safe is judged again when the human acts, never from the list they were shown.

package jobs

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/layout"
	"github.com/jclement/crowsnest/internal/store"
)

// Tidy item kinds.
const (
	TidyWorktree = "worktree" // a settled job's worktree and branch, still on disk
	TidyRecord   = "record"   // a settled job's record, nothing left on disk
)

// Tidy and bulk actions.
const (
	TidyClose   = "close"   // close the job's Space; worktree and branch are kept
	TidyRemove  = "remove"  // remove the worktree (Teardown): only when there is nothing to lose
	TidyDiscard = "discard" // remove the worktree and delete the branch, losing what Loss says
	TidyArchive = "archive" // hide the settled job from the board, as retention does
)

// TidyLoss is what removing a worktree would lose.
type TidyLoss struct {
	Commits   int  `json:"commits"`   // on the branch, not on the base, not pushed
	Changed   int  `json:"changed"`   // uncommitted changes to tracked files
	Untracked int  `json:"untracked"` // files git does not track
	Questions int  `json:"questions"` // open questions
	FixJob    bool `json:"fix_job"`   // a fix job works in the worktree
}

// Any reports whether anything would be lost.
func (l TidyLoss) Any() bool {
	return l.Commits > 0 || l.Changed > 0 || l.Untracked > 0 || l.Questions > 0 || l.FixJob
}

// Words says the loss in plain words: "3 commits not merged or pushed, 2 changed files".
func (l TidyLoss) Words() string {
	var parts []string
	add := func(n int, one, many string) {
		switch {
		case n == 1:
			parts = append(parts, "1 "+one)
		case n > 1:
			parts = append(parts, strconv.Itoa(n)+" "+many)
		}
	}
	add(l.Commits, "commit not merged or pushed", "commits not merged or pushed")
	add(l.Changed, "changed file", "changed files")
	add(l.Untracked, "untracked file", "untracked files")
	add(l.Questions, "open question", "open questions")
	if l.FixJob {
		parts = append(parts, "a fix job working there")
	}
	return strings.Join(parts, ", ")
}

// TidyItem is one thing Tidy lists.
type TidyItem struct {
	Job       Job      `json:"job"`
	Kind      string   `json:"kind"` // worktree | record
	Safe      bool     `json:"safe"`
	Loss      TidyLoss `json:"loss"`
	LossText  string   `json:"loss_text,omitempty"`
	SpaceOpen bool     `json:"space_open"`
	// Note is why an item needs a person: the worktree cannot be read, it was made before marks.
	Note string `json:"note,omitempty"`
	// Actions are what this item offers, safest first.
	Actions []string `json:"actions"`
	AgeS    int64    `json:"age_seconds"` // since it settled
}

// TidyView is Tidy's sheet.
type TidyView struct {
	Safe []TidyItem `json:"safe"`
	Work []TidyItem `json:"work"`
}

// TidyOutcome is one item's result.
type TidyOutcome struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
}

// tidyLimit bounds Tidy's lists.
const tidyLimit = 500

// Tidy lists what settled jobs leave behind; project nil is every project, else its id (0 is
// Unfiled).
func (s *Service) Tidy(ctx context.Context, project *int64) (TidyView, error) {
	view := TidyView{Safe: []TidyItem{}, Work: []TidyItem{}}
	worktrees, err := s.opts.Store.ListUnlandedWorktrees(ctx, tidyLimit)
	if err != nil {
		return view, err
	}
	archived, err := s.opts.Store.ArchivedJobIDs(ctx)
	if err != nil {
		return view, err
	}
	for _, record := range worktrees {
		if !inProject(record, project) || record.FixOf != 0 {
			continue
		}
		item := s.tidyWorktree(ctx, record)
		view.add(item)
	}
	records, err := s.opts.Store.ListSettledUnarchived(ctx, tidyLimit)
	if err != nil {
		return view, err
	}
	for _, record := range records {
		if !inProject(record, project) || archived[record.ID] || hasWorktree(record) {
			continue
		}
		view.add(TidyItem{Job: s.toJob(record, 0), Kind: TidyRecord, Safe: true, Actions: []string{TidyArchive}, AgeS: s.ageOf(record)})
	}
	return view, nil
}

func (v *TidyView) add(item TidyItem) {
	if item.Safe {
		v.Safe = append(v.Safe, item)
	} else {
		v.Work = append(v.Work, item)
	}
}

func inProject(record store.JobRecord, project *int64) bool {
	return project == nil || record.ProjectID == *project
}

// hasWorktree reports whether a settled job's worktree may still be on disk.
func hasWorktree(record store.JobRecord) bool {
	return record.WorktreeBranch != "" && record.TornDownAt.IsZero() && record.ReviewOf == 0
}

func (s *Service) ageOf(record store.JobRecord) int64 {
	settled := record.SettledAt
	if settled.IsZero() {
		settled = record.CreatedAt
	}
	return int64(s.opts.Now().Sub(settled) / time.Second)
}

// tidyWorktree judges one settled job's worktree.
func (s *Service) tidyWorktree(ctx context.Context, record store.JobRecord) TidyItem {
	open := 0
	if list, err := s.questionsOf(ctx, record.ID); err == nil {
		open = countOpen(list)
	}
	job := s.toJob(record, open)
	item := TidyItem{Job: job, Kind: TidyWorktree, AgeS: s.ageOf(record)}
	item.Loss.Questions = open
	item.Loss.FixJob = job.FixJob != ""
	if ws := s.workspaceOf(ctx, job); ws != "" && s.opts.Herdr != nil {
		item.SpaceOpen = s.spaceOpen(ctx, ws)
	}
	inspected := false
	if job.WorkDir != "" {
		if produced, err := landing.Inspect(ctx, job.WorkDir, job.BaseBranch, record.BaseCommit); err == nil {
			inspected = true
			if !produced.Pushed && job.LandState != LandedMerged {
				item.Loss.Commits = produced.Ahead
			}
			for _, line := range produced.Dirty {
				if strings.HasPrefix(line, "??") {
					item.Loss.Untracked++
				} else {
					item.Loss.Changed++
				}
			}
		}
	}
	if job.LandState == "" {
		if _, ok, _ := layout.ReadMark(ctx, s.opts.Store, record.ID); !ok {
			item.Note = "Made before crowsnest marked the worktrees it creates: remove " + job.WorkDir + " (branch " + job.WorktreeBranch + ") by hand"
		}
	}
	if !inspected {
		item.Note = firstNonEmptyDir(item.Note, "Its worktree "+job.WorkDir+" cannot be read; look at it by hand")
	}
	item.LossText = item.Loss.Words()
	item.Safe = inspected && item.Note == "" && !item.Loss.Any()
	if item.SpaceOpen {
		item.Actions = append(item.Actions, TidyClose)
	}
	switch {
	case item.Note != "":
	case item.Safe:
		item.Actions = append(item.Actions, TidyRemove)
	case item.Loss.Changed == 0 && item.Loss.Untracked == 0 && !item.Loss.FixJob:
		item.Actions = append(item.Actions, TidyDiscard) // commits are lost; files would be refused anyway
	}
	return item
}

// TidyItemOf judges one job now, as Tidy would list it; ok is false when Tidy would not list it.
func (s *Service) TidyItemOf(ctx context.Context, id string) (TidyItem, bool) {
	numeric, err := ParseID(id)
	if err != nil {
		return TidyItem{}, false
	}
	record, err := s.opts.Store.GetJob(ctx, numeric)
	if err != nil || !State(record.State).Terminal() {
		return TidyItem{}, false
	}
	if hasWorktree(record) {
		return s.tidyWorktree(ctx, record), true
	}
	return TidyItem{Job: s.toJob(record, 0), Kind: TidyRecord, Safe: true, Actions: []string{TidyArchive}, AgeS: s.ageOf(record)}, true
}

// TidyApply runs action on each job, judging each again now. Remove (and a bulk Discard) acts only
// on what is safe now; Discard with loss runs only when confirmedLoss is true and acts on one job
// at a time (its counts were repeated to the human). Archive needs a settled job; Close space keeps
// the worktree and the branch.
func (s *Service) TidyApply(ctx context.Context, action string, ids []string, confirmedLoss bool) []TidyOutcome {
	out := make([]TidyOutcome, 0, len(ids))
	for _, id := range ids {
		outcome := TidyOutcome{ID: id, Action: action}
		if err := s.tidyOne(ctx, action, id, confirmedLoss && len(ids) == 1); err != nil {
			outcome.Error = err.Error()
		} else {
			outcome.OK = true
		}
		out = append(out, outcome)
	}
	return out
}

func (s *Service) tidyOne(ctx context.Context, action, id string, lossConfirmed bool) error {
	item, ok := s.TidyItemOf(ctx, id)
	if !ok {
		return invalid("%s is not a settled job", id)
	}
	switch action {
	case TidyArchive:
		n, err := s.opts.Store.ArchiveJobs(ctx, []int64{mustParse(id)}, s.opts.Now())
		if err != nil {
			return err
		}
		if n == 0 {
			return invalid("%s is already archived", id)
		}
		_ = s.Journal(ctx, id, EventLand, "Archived: hidden from the board; nothing on disk changed", nil)
		return nil
	case TidyClose:
		return s.CloseSpace(ctx, id)
	case TidyRemove, TidyDiscard:
		if item.Kind != TidyWorktree {
			return invalid("%s has no worktree left", id)
		}
		if item.Note != "" {
			return invalid("%s", item.Note)
		}
		if !item.Safe && (action == TidyRemove || !lossConfirmed) {
			return invalid("%s has work: %s. Left as it is", id, firstNonEmptyDir(item.LossText, "it is not safe to remove"))
		}
		if item.Loss.Changed > 0 || item.Loss.Untracked > 0 {
			return invalid("%s has uncommitted or untracked files (%s); crowsnest never forces a worktree removal: clean it in its Terminal first", id, item.LossText)
		}
		if item.Loss.FixJob || item.Loss.Questions > 0 {
			return invalid("%s has %s; settle that first", id, item.LossText)
		}
		result, err := s.Teardown(ctx, id)
		if err != nil {
			return err
		}
		if result.TeardownError != "" {
			return invalid("%s", result.TeardownError)
		}
		return nil
	}
	return invalid("unknown tidy action %q: give close, remove, discard or archive", action)
}

// CloseSpace closes a settled job's Space on the human's word, keeping the worktree and the branch
// (Reopen opens it again). Its reviewers are stopped first: they run in that Space.
func (s *Service) CloseSpace(ctx context.Context, id string) error {
	if s.opts.Herdr == nil {
		return invalid("herdr is not connected")
	}
	detail, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	job := detail.Job
	switch {
	case !job.State.Terminal():
		return invalid("%s is still %s: cancel it first", id, job.State)
	case job.WorktreeBranch == "" || job.TornDownAt != nil:
		return invalid("%s has no worktree Space", id)
	case job.FixJob != "":
		return invalid("a fix job (%s) works in %s's worktree", job.FixJob, id)
	}
	ws := s.workspaceOf(ctx, job)
	if ws == "" || !s.spaceOpen(ctx, ws) {
		return invalid("%s's Space is already closed", id)
	}
	if why := s.worktreeIsTheJobs(ctx, ws, job); why != "" {
		return invalid("%s: left open", why)
	}
	s.stopReviewers(ctx, id)
	callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
	err = s.opts.Herdr.WorkspaceClose(callCtx, ws)
	cancel()
	if err != nil {
		return invalid("herdr did not close the Space: %s", oneLine(err.Error(), 200))
	}
	_ = s.Journal(ctx, id, EventLand, "Closed its Space; the worktree "+job.WorkDir+" and branch "+job.WorktreeBranch+" are kept (Reopen opens it again)", nil)
	return nil
}

// ProjectDeleteBlocked says why project id may not be deleted yet ("" when it may): a job that is
// not settled, an open question or pending approval, or a worktree still on disk (Tidy them
// first; Has work items say what they hold). q_55: only a project holding no work is deleted.
func (s *Service) ProjectDeleteBlocked(ctx context.Context, id int64) (store.ProjectHoldings, string) {
	holdings, err := s.opts.Store.ProjectHoldingsOf(ctx, id)
	if err != nil {
		return holdings, "its jobs could not be read (" + oneLine(err.Error(), 160) + ")"
	}
	switch {
	case holdings.Live > 0:
		return holdings, countOf(holdings.Live, "job is", "jobs are") + " not finished: cancel or finish them first"
	case holdings.Questions > 0:
		return holdings, countOf(holdings.Questions, "question is", "questions are") + " still open"
	case holdings.Approvals > 0:
		return holdings, countOf(holdings.Approvals, "approval is", "approvals are") + " still pending"
	}
	view, err := s.Tidy(ctx, &id)
	if err != nil {
		return holdings, "its worktrees could not be read (" + oneLine(err.Error(), 160) + ")"
	}
	var work, safe int
	for _, item := range append(view.Work, view.Safe...) {
		if item.Kind != TidyWorktree {
			continue
		}
		if item.Safe {
			safe++
		} else {
			work++
		}
	}
	switch {
	case work > 0:
		return holdings, countOf(work, "worktree holds", "worktrees hold") + " work (see Tidy): land, discard or remove them by hand first"
	case safe > 0:
		return holdings, countOf(safe, "worktree is", "worktrees are") + " still on disk: Tidy them first"
	}
	return holdings, ""
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
