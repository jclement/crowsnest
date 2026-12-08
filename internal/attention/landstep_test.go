package attention

import (
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/projects"
)

// TestSentBackJobIsNeverReadyToLand (R11 Opus N-B2): after the human sends a finished job back
// with comments, its board chip and header say "Changes requested"; the queue must not still list
// it as "Ready to land". While the fix job works nothing waits on the human; once the fix is made
// the item says so; every other step's words are the board's (lib/jobs.ts finishedStep).
func TestSentBackJobIsNeverReadyToLand(t *testing.T) {
	finished := func(id, changes, accept string) jobs.Job {
		j := job(id, 1, "", jobs.StateDone, false, "")
		j.WorktreeBranch, j.ChangesState, j.AcceptState = "job/"+id[2:]+"-x", changes, accept
		j.ResultMD = "Fetch now retries a failed call three times. Two tests cover it."
		return j
	}
	src := Sources{Projects: []projects.Project{crow}, Jobs: []jobs.Job{
		finished("j_1", jobs.ChangesRequested, jobs.AcceptAccepted),
		finished("j_2", jobs.ChangesRequested, jobs.AcceptUnverified),
		finished("j_3", jobs.ChangesMade, jobs.AcceptAccepted),
		finished("j_4", jobs.ChangesFixFailed, ""),
		finished("j_5", "", jobs.AcceptUnverified),
		finished("j_6", "", jobs.AcceptAccepted),
	}}
	got := map[string]Item{}
	for _, item := range Build(src, testNow) {
		got[item.ID] = item
	}
	for _, sentBack := range []string{"job:j_1", "job:j_2"} {
		if item, ok := got[sentBack]; ok {
			t.Errorf("%s is in the queue while its fix job works: %q", sentBack, item.Detail)
		}
	}
	want := map[string]string{
		"job:j_3": "Review the changes: ",
		"job:j_4": "Fix failed: ",
		"job:j_5": "Ready to land, not tested (the project has no check command, so crowsnest ran nothing on it): Fetch now retries a failed call three times.",
		"job:j_6": "Ready to land: Fetch now retries a failed call three times.",
	}
	for id, prefix := range want {
		item, ok := got[id]
		if !ok {
			t.Errorf("%s missing from the queue", id)
			continue
		}
		if !strings.HasPrefix(item.Detail, prefix) {
			t.Errorf("%s detail %q, want it to start %q", id, item.Detail, prefix)
		}
		if strings.Contains(item.Detail, "job/") {
			t.Errorf("%s detail names the branch, not what lands: %q", id, item.Detail)
		}
	}
	for _, id := range []string{"job:j_3", "job:j_4"} {
		if strings.Contains(got[id].Detail, "Ready to land") {
			t.Errorf("%s says Ready to land while changes are open: %q", id, got[id].Detail)
		}
	}
}

// TestLandStepOf: the human's request for changes wins over any evidence, as on the board.
func TestLandStepOf(t *testing.T) {
	cases := []struct {
		changes, accept string
		want            LandStep
	}{
		{"", "", LandReady},
		{"", jobs.AcceptAccepted, LandReady},
		{"", jobs.AcceptUnverified, LandUnchecked},
		{"", jobs.AcceptNeedsRebase, LandNeedsRebase},
		{"", jobs.AcceptStale, LandRecheck},
		{"", jobs.AcceptFailed, LandCheckFailed},
		{"", jobs.AcceptChecking, LandChecking},
		{jobs.ChangesRequested, jobs.AcceptAccepted, LandChangesRequested},
		{jobs.ChangesRequested, jobs.AcceptUnverified, LandChangesRequested},
		{jobs.ChangesFixFailed, jobs.AcceptAccepted, LandFixFailed},
		{jobs.ChangesMade, jobs.AcceptUnverified, LandChangesMade},
		{jobs.ChangesMade, jobs.AcceptStale, LandRecheck},
	}
	for _, c := range cases {
		if got := LandStepOf(jobs.Job{ChangesState: c.changes, AcceptState: c.accept}); got != c.want {
			t.Errorf("changes %q accept %q: %q, want %q", c.changes, c.accept, got, c.want)
		}
	}
}

// A failed job keeps its agent and worktree until the human discards them (6.11); its item says
// so, and stops saying it once they are gone or when it never had a worktree.
func TestFailedJobSaysWhatItKeeps(t *testing.T) {
	failed := func(id, branch, landed string) jobs.Job {
		settled := testNow
		j := job(id, 1, "", jobs.StateFailed, false, "")
		j.WorktreeBranch, j.LandState, j.FailReason, j.SettledAt = branch, landed, "superseded by j_32", &settled
		return j
	}
	src := Sources{Projects: []projects.Project{crow}, Jobs: []jobs.Job{
		failed("j_1", "job/1-x", ""), failed("j_2", "job/2-x", jobs.LandedDiscarded), failed("j_3", "", ""),
	}}
	kept := map[string]bool{}
	for _, item := range Build(src, testNow) {
		if !strings.HasSuffix(item.Detail, "superseded by j_32") {
			t.Errorf("%s lost its reason: %q", item.ID, item.Detail)
		}
		kept[item.ID] = strings.Contains(item.Detail, "kept until you discard them")
	}
	if len(kept) != 3 || !kept["job:j_1"] || kept["job:j_2"] || kept["job:j_3"] {
		t.Fatalf("kept = %v", kept)
	}
}
