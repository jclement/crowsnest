package jobs

import (
	"strings"
	"testing"
)

// TestHeldForYouSaysWhyAndTheChoices (j_114): every job held for the human says why and what each
// choice does; one with nothing to land, or one that is not waiting on them, says nothing.
func TestHeldForYouSaysWhyAndTheChoices(t *testing.T) {
	land := Job{State: StateDone, WorktreeBranch: "job/3-widget", BaseBranch: "main", AcceptState: AcceptUnverified}
	cases := []struct {
		name    string
		job     Job
		why     string
		choices []string
	}{
		{"ready to land, not checked", land, "did not test it", []string{"Merge", "Push and open PR", "Discard"}},
		{"needs a rebase", func() Job { j := land; j.AcceptState = AcceptNeedsRebase; return j }(), "needs a rebase", []string{"Ask an agent to rebase", "Merge", "Push and open PR", "Discard"}},
		{"review objects", Job{State: StateNeedsYou, Cause: CauseReview, CauseDetail: "missing tests", ReviewRound: 2, WorktreeBranch: "job/3-x", BaseBranch: "main"},
			"still objects after 2 rounds: missing tests", []string{"Message the builder", "Merge anyway", "Push and open PR anyway", "Discard"}},
		{"review could not run", Job{State: StateNeedsYou, Cause: CauseReview, ReviewVerdict: VerdictError, CauseDetail: "the reviewer failed", WorktreeBranch: "job/3-x"},
			"could not run", []string{"Message the builder", "Merge anyway", "Push and open PR anyway", "Discard"}},
		{"check fails", Job{State: StateNeedsYou, Cause: CauseCheck, AcceptDetail: "The check still fails after 3 rounds"}, "fails", []string{"Run the check again", "Cancel"}},
		{"budget", Job{State: StateNeedsYou, Cause: CauseBudget, CauseDetail: "$5 of $5"}, "budget", []string{"Raise the budget", "Let it finish the step", "Stop"}},
		{"approval to start", Job{State: StateQueued, Cause: CauseApproval, CauseDetail: "past its depth"}, "allow", []string{"Allow", "Deny"}},
		{"blocked until you look", Job{State: StateBlocked, WakeKind: WakeHuman, BlockedReason: "need the API key"}, "need the API key", []string{"Wake it", "Message it"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			held := HeldForYou(tc.job)
			if held == nil || !strings.Contains(held.Why, tc.why) {
				t.Fatalf("why: %+v, want it to say %q", held, tc.why)
			}
			var labels []string
			for _, choice := range held.Choices {
				if choice.Does == "" {
					t.Fatalf("choice %q does not say what it does", choice.Label)
				}
				labels = append(labels, choice.Label)
			}
			if strings.Join(labels, "|") != strings.Join(tc.choices, "|") {
				t.Fatalf("choices %v, want %v", labels, tc.choices)
			}
		})
	}
	for name, job := range map[string]Job{
		"no code changes":       {State: StateDone, WorktreeBranch: "job/1-research", AcceptState: AcceptNoChanges},
		"done without worktree": {State: StateDone},
		"landed":                {State: StateDone, WorktreeBranch: "job/1-x", LandState: LandedMerged},
		"running":               {State: StateRunning},
		"a reviewer":            {State: StateNeedsYou, Cause: CauseReview, ReviewOf: "j_1"},
	} {
		if held := HeldForYou(job); held != nil {
			t.Errorf("%s: held for you %+v", name, held)
		}
	}
}
