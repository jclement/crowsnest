// Held for you (j_114): anything that waits on the human says, in plain words, why it waits and
// what each of the human's choices does. The card in the queue and the job's own page show the
// same words, so a held item is never just a chip and a button that look like a merge request.
//
// HeldForYou is computed from the job alone (no I/O): what is held is the job's state, cause,
// holds and landing fields, all already on the record. Questions, tool approvals and terminal
// dialogs are not covered here: their own items carry their options.

package jobs

import (
	"fmt"
	"strings"
)

// HeldChoice is one thing the human may do about a held job, and what it does.
type HeldChoice struct {
	Label string `json:"label"`
	Does  string `json:"does"`
}

// HeldFor says why a job waits on the human and what the human's choices are.
type HeldFor struct {
	Why     string       `json:"why"`
	Choices []HeldChoice `json:"choices"`
}

// HeldForYou is why job waits on the human and the choices, or nil when it does not wait on them
// (or what it waits on is a question or an approval, whose own item says it).
func HeldForYou(job Job) *HeldFor {
	switch {
	case job.ReviewOf != "":
		return nil // a reviewer: the job it reviews is the one held
	case job.State == StateDone:
		return heldToLand(job)
	case job.State == StateNeedsYou && job.Cause == CauseReview:
		return heldAfterReview(job)
	case job.State == StateNeedsYou && job.Cause == CauseCheck:
		return &HeldFor{
			Why: "crowsnest's check of the agent's work fails, and the agent has used its rounds: " + strings.TrimSuffix(firstNonEmptyDir(job.AcceptDetail, job.CauseDetail), "."),
			Choices: []HeldChoice{
				{Label: "Run the check again", Does: "crowsnest runs the project's check at the branch's tip; a pass finishes the job (and starts its review, if it has one)."},
				{Label: "Cancel", Does: "Stop the job. Its worktree and commits are kept until you discard them."},
			},
		}
	case job.State == StateNeedsYou && job.Cause == CauseBudget:
		return &HeldFor{
			Why: "It reached its budget: " + strings.TrimSuffix(firstNonEmptyDir(job.CauseDetail, "no detail"), "."),
			Choices: []HeldChoice{
				{Label: "Raise the budget", Does: "Give it more to spend; it carries on where it stopped."},
				{Label: "Let it finish the step", Does: "It may finish the step it is in, then stops."},
				{Label: "Stop", Does: "Cancel the job now. Its worktree and commits are kept."},
			},
		}
	case job.State == StateQueued && job.Cause == CauseApproval:
		return &HeldFor{
			Why: "An agent asked for this job beyond its own limits; it starts only if you allow it: " + strings.TrimSuffix(firstNonEmptyDir(job.CauseDetail, "no detail"), "."),
			Choices: []HeldChoice{
				{Label: "Allow", Does: "The job starts as briefed."},
				{Label: "Deny", Does: "The job is cancelled before it starts; the agent that asked is told."},
			},
		}
	case job.State == StateBlocked && job.WakeKind == WakeHuman:
		return &HeldFor{
			Why: "Its agent is blocked until you look: " + strings.TrimSuffix(firstNonEmptyDir(job.BlockedReason, "no reason given"), "."),
			Choices: []HeldChoice{
				{Label: "Wake it", Does: "The agent is told to look again and carry on."},
				{Label: "Message it", Does: "Type what it needs; it carries on from there."},
			},
		}
	}
	return nil
}

// heldToLand is a finished job whose worktree waits to be landed, or nil.
func heldToLand(job Job) *HeldFor {
	if job.WorktreeBranch == "" || job.LandState != "" || job.TornDownAt != nil || job.AcceptState == AcceptNoChanges {
		return nil // nothing to land: no worktree, already landed, or no code changes (j_114)
	}
	base := firstNonEmptyDir(job.BaseBranch, "its base")
	switch job.ChangesState {
	case ChangesRequested:
		return nil // a fix job is making the changes you asked for: nothing waits on you
	case ChangesFixFailed:
		return &HeldFor{
			Why: "The fix job for the changes you asked for did not finish.",
			Choices: []HeldChoice{
				{Label: "Send the comments again", Does: "A new fix job makes the changes in the same worktree."},
				{Label: "Set the request aside", Does: "Drop the request; the branch is as it was, ready to land."},
			},
		}
	case ChangesMade:
		return &HeldFor{
			Why: "The fix job made the changes you asked for; look at them before the branch lands.",
			Choices: []HeldChoice{
				{Label: "Accept the changes", Does: "The branch is ready to land again, with the fix in it."},
				{Label: "Ask for more changes", Does: "Comment on the diff; another fix job makes them."},
			},
		}
	}
	why := fmt.Sprintf("Finished with code on %s. It reaches %s only when you land it.", job.WorktreeBranch, base)
	if job.LandRefused != "" {
		// j_147: an Allow that did not land must not read as done.
		why = strings.TrimSuffix(job.LandRefused, ".") + ". " + why
	}
	switch job.AcceptState {
	case AcceptUnverified:
		why += " The project has no check, so crowsnest did not test it."
	case AcceptNeedsRebase:
		why += fmt.Sprintf(" %s moved on since the branch started: it needs a rebase and a fresh check first.", base)
	case AcceptStale:
		why += " A commit came after the check: run it again before landing."
	case AcceptFailed:
		why += " Its last check failed."
	}
	if job.ReviewVerdict == VerdictApprove {
		why += " The reviewer approved it."
	}
	choices := []HeldChoice{}
	switch job.AcceptState {
	case AcceptNeedsRebase:
		choices = append(choices, HeldChoice{Label: "Ask an agent to rebase", Does: fmt.Sprintf("A fix job merges %s in, resolves conflicts and commits; the check runs again after.", base)})
	case AcceptStale, AcceptFailed:
		choices = append(choices, HeldChoice{Label: "Run the check again", Does: "crowsnest runs the project's check at the branch's tip."})
	}
	return &HeldFor{Why: why, Choices: append(choices, landChoices(job, base)...)}
}

// heldAfterReview is a job whose final review objects, or could not run.
func heldAfterReview(job Job) *HeldFor {
	why := fmt.Sprintf("The reviewer still objects after %d rounds: %s. Its findings are on the Review tab.", job.ReviewRound, strings.TrimSuffix(job.CauseDetail, "."))
	if job.ReviewVerdict == VerdictError {
		why = "The review could not run: " + strings.TrimSuffix(job.CauseDetail, ".") + "."
	}
	if job.LandRefused != "" {
		why = strings.TrimSuffix(job.LandRefused, ".") + ". " + why
	}
	base := firstNonEmptyDir(job.BaseBranch, "its base")
	choices := landChoices(job, base)
	for i := range choices {
		if choices[i].Label != "Discard" {
			choices[i].Label += " anyway"
			choices[i].Does = "Over the review: " + choices[i].Does
		}
	}
	first := []HeldChoice{{Label: "Message the builder", Does: "Type what to do about the findings; the job runs again and calls done when it has."}}
	if job.AcceptState == AcceptStale || job.AcceptState == AcceptFailed {
		// j_147 review: a commit after the check makes Land refuse; the check can be run again
		// while the job stays held for its review.
		first = append(first, HeldChoice{Label: "Run the check again", Does: "crowsnest runs the project's check at the branch's tip; the job stays held for its review."})
	}
	return &HeldFor{Why: why, Choices: append(first, choices...)}
}

// landChoices are Land's actions in words: what each does to the branch and the worktree.
func landChoices(job Job, base string) []HeldChoice {
	return []HeldChoice{
		{Label: "Merge", Does: fmt.Sprintf("Merge %s into %s in the main checkout, then remove the worktree and delete the branch.", job.WorktreeBranch, base)},
		{Label: "Push and open PR", Does: fmt.Sprintf("Push %s and open a pull request into %s; the worktree is removed, the branch kept.", job.WorktreeBranch, base)},
		{Label: "Discard", Does: "Delete the branch and its commits and remove the worktree. This cannot be undone."},
	}
}
