// Fresh evidence for a land the human allows (j_147). In j_142 an agent committed to a held job's
// branch after crowsnest's check passed; the human then allowed its land twice and Land refused
// both ("the check passed at 94926fa1ad, but the branch is now at 53a3401aa1: run it again"). The
// refusal went only to the timeline: nobody was told, the answered question looked done, and the
// job stayed where it was. Three changes, none of which weakens a safety rule (the stale-evidence
// refusal stays, and an agent's request still has no override):
//
//  1. At ask time (RequestLand), a request whose Allow could not land is not asked: when the
//     evidence would refuse it, the agent is told why at once. Stale evidence also starts a fresh
//     check (when one may run), so the agent can ask again once it passes.
//  2. When an allowed land is refused or fails (runApprovedLand), people are told: the job keeps
//     "Allowed, but not merged: <reason>" (land_refused) until it is asked for again or landed;
//     the requesting agent gets a typed line; the human gets a notice in the inbox.
//  3. When a finished or review-held job's branch moves past its last check, the supervisor runs
//     the check again by itself (scanMoved), so the evidence is fresh by the time anyone asks.
//     A project with no check ("none") is never checked; one head is checked at most once; and
//     after the accept rounds' worth of automatic re-checks that did not pass in a row, crowsnest
//     stops and leaves it to the human's "Run the check again".

package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/store"
)

// landAskEvidence is why an agent's request to merge or push job must not become a question now
// ("" when it may): Land would refuse the human's Allow on this evidence. Stale evidence starts a
// fresh check first, and the sentence says so.
func (s *Service) landAskEvidence(ctx context.Context, job Job, action string, caller questions.Caller) string {
	if action == LandDiscard {
		return ""
	}
	code, why := s.LandEvidence(ctx, job, nil)
	switch code {
	case "":
		return ""
	case "checking":
		return fmt.Sprintf("job %s's check is running, so an Allow now could not land it; ask again once it passes", job.ID)
	case AcceptStale:
		s.waitForRecheck(job.ID, caller.PaneID)
		if started, whyNot := s.recheckMoved(ctx, job.ID, "an agent asked to land it"); started {
			return fmt.Sprintf("job %s's evidence is stale (%s), so an Allow now would be refused. crowsnest is running the check again at the branch's tip and will type its result to you; ask again once it passes", job.ID, why)
		} else if whyNot != "" {
			s.waitForRecheck(job.ID, "")
			return fmt.Sprintf("job %s's evidence is stale (%s), so an Allow now would be refused, and crowsnest cannot run the check again by itself: %s", job.ID, why, whyNot)
		}
		s.waitForRecheck(job.ID, "")
	}
	return fmt.Sprintf("job %s cannot be landed on crowsnest's evidence (%s: %s), so an Allow now would be refused. Settle that first, then ask again", job.ID, code, why)
}

// recheckMoved runs the check again on a job whose branch moved past its evidence, if it may
// (automatically: a finished or review-held job, a check command, a clean tree, the branch free,
// this head not tried already, the rounds not used up). by says why, for the timeline. It
// reports whether a check started, else why not ("" when there is nothing to do).
func (s *Service) recheckMoved(ctx context.Context, id, by string) (bool, string) {
	numeric, err := ParseID(id)
	if err != nil {
		return false, ""
	}
	r, err := s.opts.Store.GetJob(ctx, numeric)
	if err != nil {
		return false, ""
	}
	if !movedCandidate(r) || !s.acceptApplies(ctx, r) {
		return false, ""
	}
	if command, source := s.checkCommandFor(ctx, r); command == "" {
		return false, source
	}
	latest, err := s.opts.Store.LatestCheck(ctx, r.ID)
	if err != nil || latest.Status == CheckRunning {
		return false, ""
	}
	snap, err := landing.Snap(ctx, r.WorkDir, "", "")
	switch {
	case err != nil || snap.Head == "":
		return false, "its worktree could not be read"
	case snap.Head == latest.Commit:
		return false, "" // the evidence is about this commit already
	case !snap.Clean:
		return false, "its worktree has uncommitted changes (" + strings.Join(capList(snap.Dirty, 4), "; ") + "), and only committed work is checked"
	}
	watch := s.watchOf(id)
	s.watchMu.Lock()
	tried, used := watch.autoCheckHead == snap.Head, watch.autoChecks
	s.watchMu.Unlock()
	if tried {
		return false, "it was already checked at " + shortHash(snap.Head)
	}
	if limit := s.accept().maxRounds(); used >= limit {
		return false, fmt.Sprintf("it was re-checked automatically %d times without a pass; run the check again by hand", used)
	}
	detail := fmt.Sprintf("The branch moved past the check (%s, now %s); crowsnest is running it again", shortHash(latest.Commit), shortHash(snap.Head))
	_, err = s.mutate(ctx, id, func(rec *store.JobRecord, c *change) error {
		if !movedCandidate(*rec) {
			return errSkip
		}
		rec.AcceptState, rec.AcceptDetail = AcceptChecking, detail
		c.event(EventAccept, detail+" ("+by+")", map[string]any{"from": latest.Commit, "head": snap.Head, "auto": true})
		return nil
	})
	if err != nil {
		return false, ""
	}
	s.watchMu.Lock()
	watch.autoCheckHead, watch.autoChecks = snap.Head, watch.autoChecks+1
	s.watchMu.Unlock()
	s.startCheck(ctx, id)
	return true, ""
}

// movedCandidate reports whether r may have its check run again by crowsnest alone: a finished
// job, or one held because its review objects, whose branch is undecided and free, with evidence
// a fresh check can renew (accepted, stale or failed; not a moved base, which needs a rebase).
func movedCandidate(r store.JobRecord) bool {
	if r.WorktreeBranch == "" || r.WorkDir == "" || r.LandState != "" || !r.TornDownAt.IsZero() || r.ReviewOf != 0 || r.FixOf != 0 {
		return false
	}
	if branchBusy(r) != "" || r.ChangesState != "" || !r.LandApprovedAt.IsZero() {
		return false
	}
	if !evidenceOnlyCheck(r) {
		return false
	}
	switch r.AcceptState {
	case AcceptAccepted, AcceptStale, AcceptFailed:
		return true
	}
	return false
}

// evidenceOnlyCheck reports whether a check of r only renews its evidence (it does not move the
// job on): a finished job, or one waiting on the human because its review objects.
func evidenceOnlyCheck(r store.JobRecord) bool {
	switch State(r.State) {
	case StateDone:
		return true
	case StateNeedsYou:
		return hasHold(r, HoldReview) && !hasHold(r, HoldCheck)
	}
	return false
}

// waitForRecheck records (or, with "", forgets) the pane to tell when job id's check finishes.
func (s *Service) waitForRecheck(id, pane string) {
	watch := s.watchOf(id)
	s.watchMu.Lock()
	watch.recheckWaiter = pane
	s.watchMu.Unlock()
}

// tellRecheckWaiter types a finished check's result to the agent whose land request was refused
// while crowsnest re-checked (j_147 review), so it need not poll for it. Once.
func (s *Service) tellRecheckWaiter(ctx context.Context, job Job, record store.CheckRecord) {
	watch := s.watchOf(job.ID)
	s.watchMu.Lock()
	pane := watch.recheckWaiter
	watch.recheckWaiter = ""
	s.watchMu.Unlock()
	if pane == "" || s.opts.Herdr == nil {
		return
	}
	text := fmt.Sprintf("[crowsnest land %s] The check you were waiting for ran at %s: %s. ", job.ID, shortHash(record.Commit), record.Status)
	if record.Status == CheckPassed {
		text += "You may ask to land it again."
	} else {
		text += "It cannot be landed on this evidence; see job_get for the output."
	}
	if err := s.sendText(ctx, pane, "", text); err != nil {
		s.opts.Logger.Warn("telling an agent its re-check finished", "job", job.ID, "pane", pane, "err", err)
	}
}

// autoCheckPassed resets the automatic re-check rounds once a check passes.
func (s *Service) autoCheckPassed(id string) {
	watch := s.watchOf(id)
	s.watchMu.Lock()
	watch.autoChecks = 0
	s.watchMu.Unlock()
}

// scanMoved is the supervisor's look at one undecided branch (scanMerged's pass): one that moved
// past its check is checked again.
func (s *Service) scanMoved(ctx context.Context, r store.JobRecord) {
	if !movedCandidate(r) {
		return
	}
	s.recheckMoved(ctx, FormatID(r.ID), "found by crowsnest")
}

// landRefused records and tells everyone that a land the human allowed did not happen (step 2):
// the job keeps the reason, the agent that asked gets a typed line, the human a notice.
func (s *Service) landRefused(ctx context.Context, jobID, token, action string, questionID int64, landErr error) {
	reason := oneLine(landErr.Error(), 300)
	verb := landVerb(action)
	label := ""
	if questionID != 0 {
		label = questions.FormatID(questionID)
	}
	sentence := "Allowed, but not " + landedWord(action) + ": " + reason
	job, err := s.mutate(ctx, jobID, func(r *store.JobRecord, c *change) error {
		if r.LandToken != token {
			return errSkip
		}
		clearLandRequest(r)
		r.LandRefused = oneLine(sentence, 500)
		c.event(EventLand, "The land you allowed"+inParens(label)+" was not done: "+reason, map[string]any{"question": label, "refused": true})
		return nil
	})
	if err != nil {
		return
	}
	next := s.afterRefusalHint(ctx, job, landErr)
	// The agent that asked: its question was answered "allow", and it must not take that as
	// landed.
	if questionID != 0 && s.opts.Herdr != nil {
		if q, err := s.opts.Store.GetQuestion(ctx, questionID); err == nil && q.SourcePane != "" {
			text := fmt.Sprintf("[crowsnest land %s] The human allowed your request to %s job %s%s, but crowsnest did not do it: %s. Nothing was landed. %s",
				jobID, verb, jobID, inParens(label), reason, next)
			if err := s.sendText(ctx, q.SourcePane, "", text); err != nil {
				s.opts.Logger.Warn("telling the agent that asked to land about the refusal", "job", jobID, "pane", q.SourcePane, "err", err)
				_ = s.Journal(ctx, jobID, EventLand, "The agent that asked could not be told the land was not done: "+oneLine(err.Error(), 160), nil)
			}
		}
	}
	// The human: a notice in the inbox (and on the phone), so the answered question does not
	// read as done.
	if s.opts.AskHuman != nil {
		body := fmt.Sprintf("You allowed the request to **%s** job %s, %q%s, but crowsnest did not do it:\n\n%s\n\n%s",
			verb, jobID, job.Title, inParens(label), indent(reason), next)
		_, err := s.opts.AskHuman(ctx, questions.AskInput{
			Title: oneLine(fmt.Sprintf("Allowed, but not %s: job %s", landedWord(action), jobID), 200), BodyMD: body, Kind: "notice", Urgency: "normal",
			Context: map[string]string{"job": jobID},
		}, questions.Caller{JobID: jobID})
		if err != nil {
			s.opts.Logger.Warn("posting the refused-land notice", "job", jobID, "err", err)
		}
	}
	s.opts.Notify(fmt.Sprintf("crowsnest: job %s: allowed, but not %s: %s", jobID, landedWord(action), oneLine(reason, 160)))
}

// afterRefusalHint says what happens next after an allowed land was refused: stale evidence is
// checked again by crowsnest, anything else is for the human or the agent to settle.
func (s *Service) afterRefusalHint(ctx context.Context, job Job, landErr error) string {
	code := ""
	var evidence *EvidenceError
	if errors.As(landErr, &evidence) {
		code = evidence.Code
	}
	switch code {
	case AcceptStale, landing.CodeHeadMoved:
		if started, whyNot := s.recheckMoved(ctx, job.ID, "an allowed land was refused on stale evidence"); started {
			return "crowsnest is running the check again at the branch's tip; once it passes, the land can be asked for again."
		} else if whyNot != "" {
			return "crowsnest cannot run the check again by itself (" + whyNot + "); run it from the job's page, then ask again."
		}
		return "Look at the branch again before asking for the land once more."
	}
	return "Open the job's Review tab to see why, settle it, and ask again."
}

// landedWord is the past tense of a land action, for "Allowed, but not …".
func landedWord(action string) string {
	switch action {
	case LandMerge:
		return "merged"
	case LandPR:
		return "pushed"
	case LandDiscard:
		return "discarded"
	}
	return "landed"
}

// inParens is " (s)", or "" for an empty s.
func inParens(text string) string {
	if text == "" {
		return ""
	}
	return " (" + text + ")"
}
