// Landing a finished job (DESIGN.md 6.11): the Review tab's data, and the three ways a job's
// branch leaves the board: merged into its base locally, pushed with a pull request, or
// discarded. Then the teardown, in one step and in this order: stop the job's agent (and any
// reviewer still running), remove the worktree through herdr (worktree.remove, which refuses a
// dirty tree: the refusal is shown, never forced), close its workspace, delete the branch when it
// was merged or discarded, revoke the job's tokens and remove its state directory. Every step is
// on the job's timeline.
//
// Only the human lands. An agent (a project's lead, the orchestrator) may only *request* a land
// action (RequestLand): that becomes a question for the human, and only their Allow runs it.

package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/store"
)

// Land actions.
const (
	LandMerge   = "merge"
	LandPR      = "pr"
	LandDiscard = "discard"
)

// Land states recorded on a job.
const (
	LandedMerged    = "merged"
	LandedPR        = "pr"
	LandedDiscarded = "discarded"
)

// ValidLandAction reports whether action is merge, pr or discard.
func ValidLandAction(action string) bool {
	return action == LandMerge || action == LandPR || action == LandDiscard
}

// ReviewRound is one reviewer job as the Review tab lists it.
type ReviewRound struct {
	JobID    string `json:"job_id"`
	Round    int    `json:"round"`
	Engine   string `json:"engine"`
	State    State  `json:"state"`
	Verdict  string `json:"verdict"` // "" while it runs
	Findings string `json:"findings"`
}

// ReviewView is the Review tab: what the job produced, in reading order, with the agent's own
// account beside it, the review rounds, and which land actions are open and why not.
type ReviewView struct {
	JobID       string            `json:"job_id"`
	Produced    *landing.Produced `json:"produced"`
	InspectErr  string            `json:"inspect_error,omitempty"`
	ResultMD    string            `json:"result_md"`
	Walkthrough string            `json:"walkthrough_md"`
	Verified    []string          `json:"verified"`
	NotVerified []string          `json:"not_verified"`
	Reviews     []ReviewRound     `json:"reviews"`
	Land        LandOptions       `json:"land"`
	// WriteBlocked is why nothing may write in the job's worktree now (a fix job, a Terminal):
	// its Space is closed, or was reopened and a proof failed. Changes stay readable.
	WriteBlocked string `json:"write_blocked,omitempty"`
	// ReviewedCommit is the commit the latest review round looked at ("" when there was none):
	// the tab says so when the branch has moved past it.
	ReviewedCommit string `json:"reviewed_commit,omitempty"`
}

// LandOptions says what the human may do now, with a sentence for each action that is closed.
type LandOptions struct {
	State    string `json:"state"` // land_state
	Detail   string `json:"detail"`
	TornDown bool   `json:"torn_down"`
	Base     string `json:"base"`
	Branch   string `json:"branch"`
	// Pushed is the upstream that already holds the branch's exact commit ("" when none does).
	Pushed    string            `json:"pushed,omitempty"`
	MergeMode string            `json:"merge_mode"`
	Protected bool              `json:"base_protected"`
	Allowed   map[string]bool   `json:"allowed"`
	Why       map[string]string `json:"why,omitempty"` // action → why it is not allowed
	Confirm   map[string]string `json:"confirm"`       // action → exactly what it will do
	Request   string            `json:"request,omitempty"`
	// Evidence is why crowsnest's evidence does not support merging or pushing this revision
	// (6.15): "" when it does, else stale, failed, missing, checking or needs_rebase, with
	// EvidenceWhy. Land then needs the human's explicit override.
	Evidence    string `json:"evidence,omitempty"`
	EvidenceWhy string `json:"evidence_why,omitempty"`
	// Head is the branch's commit as this view read it (R5-S4): the browser sends it back as
	// expected_head, and Land merges or pushes that commit or refuses.
	Head string `json:"head,omitempty"`
}

// LandFlags are the human's choices with a land action.
type LandFlags struct {
	// Override lands over crowsnest's evidence (6.15).
	Override bool
	// Head is the commit the human reviewed (R5-S4): Land refuses when the branch has moved past
	// it, and merges or pushes exactly it. Empty: the branch's tip (callers that showed no commit).
	Head string
}

// ReviewOf builds the Review tab for a job.
func (s *Service) ReviewOf(ctx context.Context, id string) (ReviewView, error) {
	detail, err := s.Get(ctx, id)
	if err != nil {
		return ReviewView{}, err
	}
	job := s.refreshNoChanges(ctx, s.followBranch(ctx, detail.Job))
	view := ReviewView{JobID: job.ID, ResultMD: job.ResultMD, Walkthrough: job.WalkthroughMD, Verified: job.Verified,
		NotVerified: job.NotVerified, Reviews: []ReviewRound{}}
	if job.WorktreeBranch != "" && job.TornDownAt == nil && job.WorkDir != "" {
		record, _ := s.opts.Store.GetJob(ctx, mustParse(job.ID))
		view.ReviewedCommit = record.ReviewCommit
		produced, err := landing.Inspect(ctx, job.WorkDir, job.BaseBranch, record.BaseCommit)
		if err != nil {
			view.InspectErr = oneLine(err.Error(), 300)
		} else {
			produced.Files = landing.Order(produced.Files, job.WalkthroughMD)
			view.Produced = &produced
		}
	}
	reviewers, err := s.opts.Store.ListReviewJobs(ctx, mustParse(job.ID))
	if err != nil {
		return ReviewView{}, err
	}
	for i, record := range reviewers {
		round := ReviewRound{JobID: FormatID(record.ID), Round: i + 1, Engine: record.Engine, State: State(record.State), Findings: record.ResultMD}
		switch State(record.State) {
		case StateDone:
			round.Verdict = ParseVerdict(record.ResultMD)
		case StateFailed, StateCancelled:
			round.Verdict, round.Findings = VerdictError, firstNonEmptyDir(record.FailReason, "cancelled")
		}
		view.Reviews = append(view.Reviews, round)
	}
	if len(view.Reviews) == 0 && job.ReviewMD != "" {
		// The verdict is on the job even when its reviewer rows are not (seeded, or imported).
		view.Reviews = append(view.Reviews, ReviewRound{Round: max(job.ReviewRound, 1), Verdict: job.ReviewVerdict, Findings: job.ReviewMD, State: StateDone})
	}
	view.Land = s.landOptions(job, view.Produced)
	for _, action := range []string{LandMerge, LandPR, LandDiscard} {
		if why := s.landProofBlocked(ctx, job, action); why != "" && view.Land.Allowed[action] {
			view.Land.Allowed[action], view.Land.Why[action] = false, why
		}
	}
	view.WriteBlocked = s.WriteBlocked(ctx, job)
	var snap *landing.Snapshot
	if view.Produced != nil {
		snap = &landing.Snapshot{Head: view.Produced.Head, Clean: view.Produced.Clean, Ahead: view.Produced.Ahead, Behind: view.Produced.Behind,
			Based: view.Produced.DiffBase != ""}
	}
	if job.LandState == "" {
		view.Land.Evidence, view.Land.EvidenceWhy = s.LandEvidence(ctx, job, snap)
	}
	return view, nil
}

// landOptions decides which actions are open for job.
func (s *Service) landOptions(job Job, produced *landing.Produced) LandOptions {
	head := ""
	if produced != nil {
		head = produced.Head
	}
	pushedUpstream := ""
	if produced != nil && produced.Pushed {
		pushedUpstream = produced.Upstream
	}
	opts := LandOptions{Pushed: pushedUpstream, State: job.LandState, Detail: job.LandDetail, TornDown: job.TornDownAt != nil, Base: job.BaseBranch, Head: head,
		Branch: job.WorktreeBranch, MergeMode: s.mergeModeFor(job),
		Protected: slices.Contains(s.landing().Protected, job.BaseBranch), Request: job.LandRequest,
		Allowed: map[string]bool{}, Why: map[string]string{}, Confirm: map[string]string{}}
	for _, action := range []string{LandMerge, LandPR, LandDiscard} {
		if why := s.landBlocked(job, action, produced); why != "" {
			opts.Why[action] = why
		} else if action == LandMerge && pushedUpstream != "" {
			opts.Why[action] = pushedWhy(pushedUpstream)
		} else {
			opts.Allowed[action] = true
		}
		opts.Confirm[action] = confirmText(job, action, opts.MergeMode, head)
	}
	return opts
}

// mergeModeFor is how Land merges job: the server's mode, except that a sandboxed job's branch is
// always merged with a merge commit (DESIGN.md 25.6): its worker commits unsigned, and the merge
// commit, made on the host with the user's git and its signing, is what carries the signature.
func (s *Service) mergeModeFor(job Job) string {
	if job.Sandbox {
		return landing.ModeMerge
	}
	return firstNonEmptyDir(s.landing().MergeMode, landing.ModeMerge)
}

// pushedWhy is why a branch that is already pushed is not merged here.
func pushedWhy(upstream string) string {
	return "the branch is already pushed to " + upstream + ", so it is for its pull request: merge it there. " +
		"Discard removes only this worktree and branch; the pushed copy stays"
}

// followBranch keeps the job's branch name in step with the branch its worktree has checked out:
// a builder may rename job/<n>-<slug> (a repository can demand feature/…), push it and open a
// pull request, and the Land card must follow, not look for a branch that is gone. A detached or
// unreadable worktree changes nothing.
func (s *Service) followBranch(ctx context.Context, job Job) Job {
	if job.WorktreeBranch == "" || job.WorkDir == "" || job.TornDownAt != nil || job.LandState != "" {
		return job
	}
	now, err := landing.CurrentBranch(ctx, job.WorkDir)
	if err != nil || now == "" || now == job.WorktreeBranch {
		return job
	}
	was := job.WorktreeBranch
	updated, err := s.mutate(ctx, job.ID, func(r *store.JobRecord, c *change) error {
		if r.WorktreeBranch != was || r.LandState != "" {
			return nil // changed meanwhile
		}
		r.WorktreeBranch = now
		c.event(EventLand, "The worktree's branch is now "+now+" (it was "+was+"); Land follows it", map[string]any{"from": was, "to": now})
		return nil
	})
	if err != nil {
		return job
	}
	return updated
}

// landBlocked is why action cannot run on job now ("" when it can).
func (s *Service) landBlocked(job Job, action string, produced *landing.Produced) string {
	switch {
	case job.WorktreeBranch == "":
		return "the job did not run in a worktree of its own, so there is nothing to land"
	case job.TornDownAt != nil:
		return "the job's worktree is already gone"
	case job.LandState != "":
		return "the job was already " + landWord(job.LandState) + "; its teardown can be retried from the sweep"
	case job.ReviewOf != "":
		return "this is a reviewer job; land the job it reviews"
	case job.FixJob != "":
		// R9-C1/C2: a fix job works in this worktree; landing or removing it now would take its
		// branch from under it.
		return "fix job " + job.FixJob + " is working in this job's worktree; wait for it to finish, or cancel it"
	}
	if why := changesBlock(job); why != "" && action != LandDiscard {
		return why
	}
	landable := job.State == StateDone || (job.State == StateNeedsYou && job.Cause == CauseReview)
	if action == LandDiscard {
		if !landable && !job.State.Terminal() {
			return "the job is still " + string(job.State) + "; cancel it first, or wait for it to finish"
		}
		return ""
	}
	if !landable {
		return "only a finished job is landed (it is " + string(job.State) + ")"
	}
	if action == LandMerge {
		if job.BaseBranch == "" {
			return "crowsnest does not know the branch this job started from; open a pull request instead"
		}
		if slices.Contains(s.landing().Protected, job.BaseBranch) {
			return job.BaseBranch + " is a protected branch: Land never merges into it. Open a pull request instead"
		}
		if produced != nil && produced.Ahead == 0 {
			return "the branch has no commits ahead of " + job.BaseBranch + ": nothing to merge. If it was merged by hand, crowsnest settles the job as merged within a few minutes; otherwise discard it"
		}
	}
	if action != LandDiscard && job.AcceptState == AcceptNoChanges {
		return "the job changed no code: there is nothing to merge or push. Its result is the report; close it to remove the worktree and branch"
	}
	if action == LandPR && slices.Contains(s.landing().Protected, job.WorktreeBranch) {
		return job.WorktreeBranch + " is a protected branch: Land never pushes to it"
	}
	return ""
}

// confirmText says exactly what an action will do, for the confirmation.
func confirmText(job Job, action, mode, head string) string {
	text := confirmBody(job, action, mode)
	if head != "" && action != LandDiscard {
		text = fmt.Sprintf("Commit %s, as reviewed: ", shortHash(head)) + text + fmt.Sprintf(" If the branch has moved past %s, nothing is landed.", shortHash(head))
	}
	return text
}

// confirmBody is the confirmation without the pinned commit.
func confirmBody(job Job, action, mode string) string {
	teardown := "Then stop " + firstNonEmptyDir(job.AgentName, "the agent") + ", remove the worktree " + firstNonEmptyDir(job.WorkDir, "") +
		" and its workspace"
	switch action {
	case LandMerge:
		how := "with a merge commit"
		if mode == landing.ModeFF {
			how = "as a fast-forward only"
		}
		return fmt.Sprintf("Merge %s into %s %s, in the main checkout %s. Refused, with nothing changed, if that checkout has uncommitted changes or the merge conflicts. %s, and delete the branch %s.",
			job.WorktreeBranch, firstNonEmptyDir(job.BaseBranch, "its base"), how, job.Dir, teardown, job.WorktreeBranch)
	case LandPR:
		return fmt.Sprintf("Push %s to its remote and open a pull request into %s (GitHub with gh; elsewhere it is pushed only). No reviewers are assigned. %s; the branch is kept for the pull request.",
			job.WorktreeBranch, firstNonEmptyDir(job.BaseBranch, "the default branch"), teardown)
	default:
		return fmt.Sprintf("Throw the work away: %s, and delete the branch %s with its commits. Refused if the worktree has uncommitted changes. This cannot be undone.",
			strings.TrimPrefix(teardown, "Then s"), job.WorktreeBranch)
	}
}

func landWord(state string) string {
	switch state {
	case LandedMerged:
		return "merged"
	case LandedPR:
		return "pushed with a pull request"
	case LandedDiscarded:
		return "discarded"
	}
	return state
}

// FileDiffView is one file's diff for the Review tab, fetched only when its row is opened.
type FileDiffView struct {
	Path   string `json:"path"`
	Diff   string `json:"diff"`
	Binary bool   `json:"binary"`
	Cut    bool   `json:"cut"`
}

// FileDiff returns one changed file's diff. Only files the branch changed are served.
func (s *Service) FileDiff(ctx context.Context, id, path string) (FileDiffView, error) {
	detail, err := s.Get(ctx, id)
	if err != nil {
		return FileDiffView{}, err
	}
	job := detail.Job
	if job.WorktreeBranch == "" || job.TornDownAt != nil || job.WorkDir == "" {
		return FileDiffView{}, invalid("job %s has no worktree to read a diff from", job.ID)
	}
	record, _ := s.opts.Store.GetJob(ctx, mustParse(job.ID))
	produced, err := landing.Inspect(ctx, job.WorkDir, job.BaseBranch, record.BaseCommit)
	if err != nil {
		return FileDiffView{}, invalid("the worktree cannot be read: %v", err)
	}
	for _, file := range produced.Files {
		if file.Path == path {
			diff, binary, cut, err := landing.FileDiff(ctx, job.WorkDir, produced.DiffBase, file.Path, file.OldPath)
			if err != nil {
				return FileDiffView{}, err
			}
			return FileDiffView{Path: path, Diff: diff, Binary: binary || file.Binary, Cut: cut}, nil
		}
	}
	return FileDiffView{}, invalid("%s is not one of the files this job changed", path)
}

// ---- Land ----------------------------------------------------------------------------------

// LandResult is what a land action did.
type LandResult struct {
	Job      Job    `json:"job"`
	Action   string `json:"action"`
	Detail   string `json:"detail"`
	TornDown bool   `json:"torn_down"`
	// TeardownError says what of the teardown did not happen (a dirty worktree herdr would not
	// remove), when the land itself succeeded. The sweep lists the job until it is retried.
	TeardownError string `json:"teardown_error,omitempty"`
}

// Land runs a land action for the human (by names them on the timeline: "you", or "you, as
// lead-x asked"). A refusal changes nothing and comes back as a ValidationError.
func (s *Service) Land(ctx context.Context, id, action, by string) (LandResult, error) {
	return s.LandWith(ctx, id, action, by, LandFlags{})
}

// LandWith is Land with the human's explicit override of crowsnest's evidence (6.15): without
// it, a merge or push of a revision whose check is stale, failed or missing, or whose base has
// moved on, is refused.
func (s *Service) LandWith(ctx context.Context, id, action, by string, flags LandFlags) (LandResult, error) {
	override := flags.Override
	if !ValidLandAction(action) {
		return LandResult{}, invalid("unknown land action %q: give merge, pr or discard", action)
	}
	wasEmpty := s.recordedNoChanges(ctx, id) // before Get, which reads the branch again
	detail, err := s.Get(ctx, id)
	if err != nil {
		return LandResult{}, err
	}
	job := s.refreshNoChanges(ctx, s.followBranch(ctx, detail.Job))
	if action == LandDiscard && wasEmpty && job.AcceptState != AcceptNoChanges {
		// The human was shown "nothing to land, close it"; the branch has commits now. Discarding
		// them on that view would delete work nobody looked at (j_114 review, finding 1).
		return LandResult{}, invalid("this job's branch has changed since it finished with no code changes: %s. Nothing was done; open its review again", job.AcceptDetail)
	}
	if why := s.landBlocked(job, action, nil); why != "" {
		return LandResult{}, invalid("%s", why)
	}
	if why := s.landProofBlocked(ctx, job, action); why != "" {
		return LandResult{}, invalid("%s", why)
	}
	if action == LandMerge {
		// A branch already pushed is for its pull request (a builder may have opened one itself,
		// on a host crowsnest cannot see): merging it locally would go round that.
		if upstream, pushed := landing.PushedTo(ctx, job.WorkDir); pushed {
			return LandResult{}, invalid("%s", pushedWhy(upstream))
		}
	}
	// R9-C2: the branch is reserved for this land, so no fix job or check starts on it meanwhile
	// (and none is running: takeLand refuses then). The requested-changes state is read again
	// under the same lock.
	release, err := s.takeLand(ctx, job.ID, action)
	if err != nil {
		return LandResult{}, err
	}
	defer release()
	if action == LandDiscard {
		if flags.Head != "" {
			// What is thrown away is what was shown (j_114 review): a commit since stops it here.
			if head, err := landing.Head(ctx, job.WorkDir); err != nil || head != flags.Head {
				return LandResult{}, invalid("the branch is now at %s, but you were shown %s: a commit came since. Nothing was discarded; open the review again", shortHash(head), shortHash(flags.Head))
			}
		}
		return s.discard(ctx, job, by)
	}
	if flags.Head != "" {
		// What is landed is what was reviewed (R5-S4): a commit after the review stops it here.
		if head, err := landing.Head(ctx, job.WorkDir); err != nil || head != flags.Head {
			why := fmt.Sprintf("the branch is now at %s, but you reviewed %s: a commit came after the review. Open the review again", shortHash(head), shortHash(flags.Head))
			_ = s.Journal(ctx, job.ID, EventLand, "Land ("+action+") refused: "+why, map[string]any{"evidence": landing.CodeHeadMoved})
			return LandResult{}, &EvidenceError{Code: landing.CodeHeadMoved, Message: why + "; nothing was changed"}
		}
	}
	if gate := s.viewedGate.Load(); gate != nil && *gate != nil {
		// R7-C07: the Viewed gate is here, in the one path every Land takes (the app's and an
		// agent's approved request), against the commit that will land: without a head from the
		// caller, the one read now, which the merge or push is then pinned to.
		if flags.Head == "" {
			head, err := landing.Head(ctx, job.WorkDir)
			if err != nil {
				return LandResult{}, invalid("the branch's head cannot be read, so its viewed files cannot be counted: %v", err)
			}
			flags.Head = head
		}
		if err := (*gate)(ctx, job.ID, flags.Head); err != nil {
			_ = s.Journal(ctx, job.ID, EventLand, "Land ("+action+") refused: "+oneLine(err.Error(), 240), nil)
			return LandResult{}, err
		}
	}
	if code, why := s.LandEvidence(ctx, job, nil); code != "" {
		if !override {
			s.markEvidence(ctx, job.ID, code, why)
			_ = s.Journal(ctx, job.ID, EventLand, "Land ("+action+") refused: "+why, map[string]any{"evidence": code})
			return LandResult{}, &EvidenceError{Code: code, Message: why + ". Land it anyway only with an explicit override"}
		}
		_ = s.Journal(ctx, job.ID, EventLand, "Landed over crowsnest's evidence by "+firstNonEmptyDir(by, "you")+" ("+code+": "+why+")", map[string]any{"evidence": code, "override": true})
	}
	detailText, err := s.landRemote(ctx, job, action, flags.Head)
	if err != nil {
		var refusal *landing.Refusal
		if errors.As(err, &refusal) && refusal.Code == landing.CodeHeadMoved {
			_ = s.Journal(ctx, job.ID, EventLand, "Land ("+action+") refused: "+oneLine(err.Error(), 240), nil)
			return LandResult{}, &EvidenceError{Code: landing.CodeHeadMoved, Message: refusal.Message}
		}
		if landing.IsRefusal(err) {
			_ = s.Journal(ctx, job.ID, EventLand, "Land ("+action+") refused: "+oneLine(err.Error(), 240), nil)
			return LandResult{}, invalid("%s", err.Error())
		}
		return LandResult{}, err
	}
	state := LandedMerged
	if action == LandPR {
		state = LandedPR
	}
	landed, err := s.recordLanded(ctx, job.ID, state, detailText, by)
	if err != nil {
		return LandResult{}, err
	}
	result := LandResult{Job: landed, Action: action, Detail: detailText}
	result.TornDown, result.TeardownError = s.teardown(ctx, landed, action == LandMerge, false)
	result.Job = s.jobNow(ctx, job.ID, landed)
	return result, nil
}

// landRemote merges or pushes; it returns the sentence recorded as land_detail.
func (s *Service) landRemote(ctx context.Context, job Job, action, head string) (string, error) {
	mainDir, err := landing.MainCheckout(ctx, job.Dir)
	if err != nil {
		return "", invalid("the repository's main checkout cannot be found: %v", err)
	}
	if action == LandMerge {
		result, err := landing.Merge(ctx, landing.MergeInput{MainDir: mainDir, WorkDir: job.WorkDir, Branch: job.WorktreeBranch, Base: job.BaseBranch,
			Mode: s.mergeModeFor(job), Message: fmt.Sprintf("Merge job %s: %s", job.ID, job.Title), Protected: s.landing().Protected, Commit: head})
		if err != nil {
			return "", err
		}
		how := "merge commit"
		if result.FastForward {
			how = "fast-forward"
		}
		return fmt.Sprintf("Merged into %s (%s, %s)", job.BaseBranch, how, shortHash(result.Commit)), nil
	}
	push, err := landing.Push(ctx, landing.PushInput{WorkDir: job.WorkDir, Branch: job.WorktreeBranch, Base: job.BaseBranch,
		Title: job.Title, Body: prBody(job), Protected: s.landing().Protected, GH: s.landing().GH, Commit: head})
	if err != nil {
		return "", err
	}
	if push.PRURL != "" {
		return push.PRURL, nil
	}
	return "Pushed " + job.WorktreeBranch + " to " + push.Remote + ": " + push.Note, nil
}

func shortHash(hash string) string {
	if len(hash) > 10 {
		return hash[:10]
	}
	return hash
}

// prBody is the pull request's description: the result, the walkthrough and the review.
func prBody(job Job) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n", job.ResultMD)
	if len(job.Verified) > 0 || len(job.NotVerified) > 0 {
		b.WriteString("## Verified\n\n")
		for _, item := range job.Verified {
			b.WriteString("- " + item + "\n")
		}
		b.WriteString("\n## Not verified\n\n")
		for _, item := range job.NotVerified {
			b.WriteString("- " + item + "\n")
		}
		b.WriteString("\n")
	}
	if job.WalkthroughMD != "" {
		b.WriteString("## Walkthrough\n\n" + job.WalkthroughMD + "\n\n")
	}
	if job.ReviewMD != "" {
		fmt.Fprintf(&b, "## Review (round %d, %s)\n\n%s\n\n", job.ReviewRound, firstNonEmptyDir(job.ReviewVerdict, "pending"), job.ReviewMD)
	}
	fmt.Fprintf(&b, "_Crowsnest job %s._\n", job.ID)
	return b.String()
}

// discard tears the job down first (a dirty worktree refuses, and nothing is recorded), then
// records it and deletes the branch.
func (s *Service) discard(ctx context.Context, job Job, by string) (LandResult, error) {
	if job.WorkDir != "" {
		if produced, err := landing.Inspect(ctx, job.WorkDir, job.BaseBranch, ""); err == nil && !produced.Clean {
			return LandResult{}, invalid("the job's worktree has uncommitted changes (%s); herdr will not remove a dirty worktree and crowsnest never forces it. Clean it in the terminal first",
				strings.Join(produced.Dirty[:min(3, len(produced.Dirty))], "; "))
		}
	}
	landed, err := s.recordLanded(ctx, job.ID, LandedDiscarded, "Discarded", by)
	if err != nil {
		return LandResult{}, err
	}
	result := LandResult{Job: landed, Action: LandDiscard, Detail: "Discarded"}
	if landed.State == StateCancelled {
		s.cancelQuestions(ctx, landed.ID, "the job was discarded")
	}
	result.TornDown, result.TeardownError = s.teardown(ctx, landed, false, true)
	result.Job = s.jobNow(ctx, job.ID, landed)
	return result, nil
}

// recordLanded marks the job landed (and done, when it was waiting on the human after its
// review, or cancelled when a live job is discarded).
func (s *Service) recordLanded(ctx context.Context, id, state, detail, by string) (Job, error) {
	return s.mutate(ctx, id, func(r *store.JobRecord, c *change) error {
		if r.LandState != "" {
			return invalid("job %s was already %s", FormatID(r.ID), landWord(r.LandState))
		}
		if !State(r.State).Terminal() {
			waitingAfterReview := State(r.State) == StateNeedsYou && Cause(r.Cause) == CauseReview
			if state == LandedDiscarded && !waitingAfterReview {
				r.State = string(StateCancelled)
			} else {
				r.State = string(StateDone)
				r.Cause, r.CauseDetail = "", ""
			}
		}
		r.LandState, r.LandDetail, r.LandedAt = state, oneLine(detail, 500), s.opts.Now()
		clearLandRequest(r) // a request still waiting is moot; its question's token now matches nothing
		c.event(EventLand, landWord(state)+" by "+firstNonEmptyDir(by, "you")+": "+oneLine(detail, 200), map[string]any{"state": state})
		return nil
	})
}

// teardown stops the job's agent and any live reviewer, removes the worktree and workspace,
// deletes the branch (merged: only if git agrees it is merged; discarded: forced), revokes the
// job's tokens and removes its state directory. It reports whether the worktree is gone, and what
// went wrong otherwise; the steps that could run, ran, and each is on the timeline.
func (s *Service) teardown(ctx context.Context, job Job, deleteMerged, deleteUnmerged bool) (bool, string) {
	if s.opts.Herdr == nil {
		return false, "herdr is not connected"
	}
	s.stopReviewers(ctx, job.ID)
	if job.PaneID != "" && s.paneGone(ctx, job.PaneID) {
		job.PaneID = "" // closed with its Space: there is no agent to stop
	}
	if job.PaneID != "" {
		if err := s.stopAgent(ctx, job.PaneID, job.AgentName); err != nil {
			_ = s.Journal(ctx, job.ID, EventLand, "Teardown: the agent was not stopped: "+oneLine(err.Error(), 200), nil)
		} else {
			_ = s.Journal(ctx, job.ID, EventLand, "Teardown: stopped "+job.AgentName, nil)
		}
	}
	if job.Sandbox {
		s.teardownSandbox(ctx, job) // sandbox_teardown.go (DESIGN.md 25.8)
	}
	// The workspace id comes from the job's record, and a restored backup's records are someone
	// else's (R10 new-H1): the record's Space, when open, must be on the job's own worktree; a
	// closed one is reopened only by the creation mark's branch. Then all six proofs must hold
	// (worktree_proof.go): anything missing or in doubt removes nothing.
	workspace, why := s.spaceFor(ctx, job)
	if why != "" {
		return false, s.teardownFailed(ctx, job.ID, why+", so the worktree was not removed; remove it by hand")
	}
	proof, why := s.proveWorktree(ctx, job, proofRemove)
	if why == "" && proof.workspace != workspace {
		why = "the job's Space " + workspace + " is not the one open on the marked worktree " + proof.mark.Path
	}
	if why != "" {
		return false, s.teardownFailed(ctx, job.ID, why+", so the worktree was not removed and no branch was deleted; remove it by hand")
	}
	removeCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	_, err := s.opts.Herdr.WorktreeRemove(removeCtx, herdr.WorktreeRemoveParams{WorkspaceID: workspace})
	cancel()
	if err != nil {
		return false, s.teardownFailed(ctx, job.ID, "herdr did not remove the worktree: "+oneLine(err.Error(), 240)+
			" (a dirty worktree is never forced: commit or clean it in its terminal, then use Tear down again)")
	}
	_ = s.Journal(ctx, job.ID, EventLand, "Teardown: removed the worktree "+job.WorkDir, nil)
	// worktree.remove closes the workspace; close it anyway in case herdr left it open.
	_ = s.opts.Herdr.WorkspaceClose(ctx, workspace)
	s.deleteBranch(ctx, job, proof.mark.Branch, deleteMerged, deleteUnmerged)
	s.releaseFiles(ctx, job)
	_, _ = s.mutate(ctx, job.ID, func(r *store.JobRecord, c *change) error {
		r.TornDownAt = s.opts.Now()
		c.event(EventLand, "Teardown finished: agent, worktree and workspace are gone", nil)
		return nil
	})
	return true, ""
}

// paneGone reports whether herdr says the pane no longer exists (closed with its Space).
func (s *Service) paneGone(ctx context.Context, paneID string) bool {
	callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
	defer cancel()
	_, err := s.opts.Herdr.PaneGet(callCtx, paneID)
	return herdr.IsNotFound(err)
}

// worktreeIsTheJobs says why herdr workspace ws is not open on job's own worktree ("" when it is).
func (s *Service) worktreeIsTheJobs(ctx context.Context, ws string, job Job) string {
	if job.WorkDir == "" {
		return "the job records no worktree"
	}
	list, err := s.opts.Herdr.WorkspaceList(ctx)
	if err != nil {
		return "herdr's workspaces could not be read (" + oneLine(err.Error(), 160) + ")"
	}
	for _, candidate := range list {
		if candidate.ID != ws {
			continue
		}
		if candidate.Worktree == nil || !candidate.Worktree.IsLinked {
			return "the herdr workspace " + ws + " is not open on a linked git worktree"
		}
		if !sameDir(candidate.Worktree.CheckoutPath, job.WorkDir) {
			return "the herdr workspace " + ws + " is open on " + candidate.Worktree.CheckoutPath + ", not on the job's worktree " + job.WorkDir
		}
		return ""
	}
	return "the herdr workspace " + ws + " is not open"
}

// sameDir reports whether two paths name the same directory once links are resolved.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func (s *Service) teardownFailed(ctx context.Context, id, why string) string {
	_ = s.Journal(ctx, id, EventLand, "Teardown stopped: "+why, nil)
	return why
}

// workspaceOf is the job's recorded workspace, else the one its pane is in.
func (s *Service) workspaceOf(ctx context.Context, job Job) string {
	record, err := s.opts.Store.GetJob(ctx, mustParse(job.ID))
	if err == nil && record.WorkspaceID != "" {
		return record.WorkspaceID
	}
	if job.PaneID == "" {
		return ""
	}
	pane, err := s.opts.Herdr.PaneGet(ctx, job.PaneID)
	if err != nil {
		return ""
	}
	return pane.WorkspaceID
}

// deleteBranch deletes branch: the creation mark's, after the proofs confirmed it, never the
// record's.
func (s *Service) deleteBranch(ctx context.Context, job Job, branch string, merged, unmerged bool) {
	if !merged && !unmerged {
		return
	}
	mainDir, err := landing.MainCheckout(ctx, job.Dir)
	if err == nil {
		err = landing.DeleteBranch(ctx, mainDir, branch, unmerged)
	}
	if err != nil {
		_ = s.Journal(ctx, job.ID, EventLand, "Teardown: the branch was kept: "+oneLine(err.Error(), 200), nil)
		return
	}
	_ = s.Journal(ctx, job.ID, EventLand, "Teardown: deleted the branch "+branch, nil)
}

// releaseFiles revokes the job's tokens and removes its state directory (brief, prompt,
// settings, review findings).
func (s *Service) releaseFiles(ctx context.Context, job Job) {
	if record, err := s.opts.Store.GetJob(ctx, mustParse(job.ID)); err == nil {
		s.mu.Lock()
		s.revokeTokensLocked(ctx, record)
		s.mu.Unlock()
	}
	if s.opts.Launch.StateDir == "" {
		return
	}
	dir, err := s.jobDir(job.ID)
	if err == nil {
		_ = os.RemoveAll(dir)
	}
}

// stopReviewers cancels the job's reviewers still running (a landed job needs no review).
func (s *Service) stopReviewers(ctx context.Context, id string) {
	reviewers, err := s.opts.Store.ListReviewJobs(ctx, mustParse(id))
	if err != nil {
		return
	}
	for _, record := range reviewers {
		if State(record.State).Terminal() {
			continue
		}
		reviewer := FormatID(record.ID)
		if _, err := s.Cancel(ctx, reviewer); err == nil && record.PaneID != "" {
			_ = s.stopAgent(ctx, record.PaneID, record.AgentName)
		}
	}
}

// Teardown retries the teardown of a landed job whose worktree is still around (the sweep), or
// tears down a finished job whose branch should simply go: discarded by default.
func (s *Service) Teardown(ctx context.Context, id string) (LandResult, error) {
	wasEmpty := s.recordedNoChanges(ctx, id)
	detail, err := s.Get(ctx, id) // reads a no-changes branch again (refreshNoChanges)
	if err != nil {
		return LandResult{}, err
	}
	job := detail.Job
	if job.WorktreeBranch == "" || job.TornDownAt != nil {
		return LandResult{}, invalid("job %s has no worktree left to tear down", job.ID)
	}
	if job.LandState == "" {
		if wasEmpty && job.AcceptState != AcceptNoChanges {
			return LandResult{}, invalid("this job's branch has changed since it finished with no code changes: %s. Nothing was done; open its review again", job.AcceptDetail)
		}
		return s.Land(ctx, id, LandDiscard, "you")
	}
	result := LandResult{Job: job, Action: "teardown", Detail: job.LandDetail}
	result.TornDown, result.TeardownError = s.teardown(ctx, job, job.LandState == LandedMerged, job.LandState == LandedDiscarded)
	result.Job = s.jobNow(ctx, id, job)
	return result, nil
}

// recordedNoChanges reports whether the job is recorded as having no code changes, as the
// human's view last showed it (read before anything reads the branch again).
func (s *Service) recordedNoChanges(ctx context.Context, id string) bool {
	numeric, err := ParseID(id)
	if err != nil {
		return false
	}
	record, err := s.opts.Store.GetJob(ctx, numeric)
	return err == nil && record.AcceptState == AcceptNoChanges
}

// ---- The sweep -----------------------------------------------------------------------------

// SweepItem is a finished job whose worktree is still around.
type SweepItem struct {
	Job   Job           `json:"job"`
	Age   time.Duration `json:"-"`
	AgeS  int64         `json:"age_seconds"` // since it settled
	Dirty bool          `json:"dirty"`
}

// Sweep lists finished jobs that still have a worktree, oldest first.
func (s *Service) Sweep(ctx context.Context) ([]SweepItem, error) {
	records, err := s.opts.Store.ListUnlandedWorktrees(ctx, listLimit)
	if err != nil {
		return nil, err
	}
	now := s.opts.Now()
	out := make([]SweepItem, 0, len(records))
	for _, record := range records {
		job := s.toJob(record, 0)
		settled := record.SettledAt
		if settled.IsZero() {
			settled = record.CreatedAt
		}
		item := SweepItem{Job: job, Age: now.Sub(settled), AgeS: int64(now.Sub(settled).Seconds())}
		if job.WorkDir != "" {
			if produced, err := landing.Inspect(ctx, job.WorkDir, job.BaseBranch, record.BaseCommit); err == nil {
				item.Dirty = !produced.Clean
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func landVerb(action string) string {
	switch action {
	case LandMerge:
		return "merge it"
	case LandPR:
		return "push it and open a pull request"
	default:
		return "discard it"
	}
}

func answerKey(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []any:
		if len(v) == 1 {
			if s, ok := v[0].(string); ok {
				return s
			}
		}
	}
	return ""
}

// EvidenceError is Land's refusal for want of evidence: Code is stale, failed, missing, checking
// or needs_rebase. The HTTP layer answers 409 with the code, so the app can offer the override.
type EvidenceError struct {
	Code    string
	Message string
}

func (e *EvidenceError) Error() string { return e.Message }

// markEvidence records what Land found (stale, needs rebase) on a finished job's accept state.
func (s *Service) markEvidence(ctx context.Context, id, code, why string) {
	if code != AcceptStale && code != AcceptNeedsRebase {
		return
	}
	_, _ = s.mutate(ctx, id, func(r *store.JobRecord, c *change) error {
		if r.AcceptState == code || r.AcceptState == AcceptChecking || r.AcceptState == AcceptNone {
			return errSkip
		}
		r.AcceptState, r.AcceptDetail = code, oneLine(why, 300)
		c.event(EventAccept, "Land found: "+oneLine(why, 200), nil)
		return nil
	})
}
