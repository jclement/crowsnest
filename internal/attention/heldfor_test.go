package attention

import (
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/projects"
)

// TestNoChangesJobIsNotALandItem (j_114): a finished job whose branch changes nothing (research,
// design, an investigation) is a result to read, never a "Review and land" item; one with code is.
func TestNoChangesJobIsNotALandItem(t *testing.T) {
	research := job("j_1", 1, "", jobs.StateDone, false, "")
	research.WorktreeBranch, research.AcceptState = "job/1-research", jobs.AcceptNoChanges
	coded := job("j_2", 1, "", jobs.StateDone, false, "")
	coded.WorktreeBranch, coded.AcceptState = "job/2-widget", jobs.AcceptAccepted
	got := ids(Build(Sources{Projects: []projects.Project{crow}, Jobs: []jobs.Job{research, coded}}, testNow))
	if !equal(got, []string{"job:j_2"}) {
		t.Fatalf("items %v, want only the job with code", got)
	}
}

// TestJobWaitingOnALandIsOneItem (j_114): a job blocked only until the human lands another job is
// not a second, blocking row: the land item stands for it, carries its urgency and names it.
func TestJobWaitingOnALandIsOneItem(t *testing.T) {
	child := job("j_3", 1, "", jobs.StateDone, false, "")
	child.WorktreeBranch, child.AcceptState = "job/3-widget", jobs.AcceptUnverified
	parent := job("j_2", 1, "w1:p2", jobs.StateBlocked, false, "")
	parent.Title, parent.WakeKind, parent.BlockedReason = "Ship the release", jobs.WakeHuman, "Waiting for the human to merge j_3 so the release can build"
	byJob := job("j_4", 1, "w1:p3", jobs.StateBlocked, false, "")
	byJob.WakeKind, byJob.WakeJob = jobs.WakeJob, "j_3"
	// Blocked on the human for something else that happens to name j_3 (and a landing word, but
	// not about j_3): still its own item.
	other := job("j_5", 1, "w1:p4", jobs.StateBlocked, false, "")
	other.WakeKind, other.BlockedReason = jobs.WakeHuman, "Decide whether to push the config change; context in j_3"

	items := Build(Sources{Projects: []projects.Project{crow}, Jobs: []jobs.Job{child, parent, byJob, other}}, testNow)
	got := map[string]Item{}
	for _, item := range items {
		got[item.ID] = item
	}
	if _, ok := got["job:j_2"]; ok {
		t.Fatalf("the waiting parent is a second item: %v", ids(items))
	}
	land, ok := got["job:j_3"]
	if !ok {
		t.Fatalf("the land item is missing: %v", ids(items))
	}
	if LabelOf(land) != LabelBlocking || land.Action.Kind != "land" {
		t.Fatalf("the land item does not carry the waiter's urgency: %s %+v", LabelOf(land), land.Action)
	}
	if !strings.HasPrefix(land.Detail, "j_2 (Ship the release), j_4 (Job j_4) wait for this to land.") || !strings.Contains(land.Detail, "not tested") {
		t.Fatalf("the land item does not say who waits, or what not checked means: %q", land.Detail)
	}
	if !strings.HasPrefix(land.Waiting, "j_2 (Ship the release), j_4 (Job j_4) wait for this to land.") || !strings.Contains(land.Waiting, `j_2 said: "Waiting for the human to merge j_3`) {
		t.Fatalf("waiting %q", land.Waiting)
	}
	if _, ok := got["job:j_5"]; !ok {
		t.Fatalf("a job blocked on the human for something else was folded away: %v", ids(items))
	}
}

// TestWaiterKeptWhenTheLandIsNotListed (j_114 review, finding 2): when the land job is already
// stood for by another item (its open question), or is not listed at all (its check is running),
// the waiter is not folded into an item that never appears.
func TestWaiterKeptWhenTheLandIsNotListed(t *testing.T) {
	waiter := job("j_2", 1, "w1:p2", jobs.StateBlocked, false, "")
	waiter.WakeKind, waiter.BlockedReason = jobs.WakeHuman, "Waiting for you to merge j_3"
	checking := job("j_3", 1, "", jobs.StateDone, false, "")
	checking.WorktreeBranch, checking.AcceptState = "job/3-x", jobs.AcceptChecking
	items := Build(Sources{Projects: []projects.Project{crow}, Jobs: []jobs.Job{checking, waiter}}, testNow)
	if !equal(ids(items), []string{"job:j_2"}) {
		t.Fatalf("items %v: the waiter must stay while j_3's land is not listed", ids(items))
	}
}

// TestLandsJob: a landing word next to the id, before or after it, and nothing looser.
func TestLandsJob(t *testing.T) {
	for reason, want := range map[string]bool{
		"Waiting for the human to merge j_3 so the release can build": true,
		"waiting on the landing of j_3":                               true,
		"j_3 has to be merged first":                                  true,
		"push j_3's branch and open a PR":                             true,
		"Decide whether to push the config change; context in j_3":    false,
		"Need the staging password before testing j_3's output":       false,
		"merge j_31 first":                                            false,
	} {
		if got := landsJob(reason, "j_3"); got != want {
			t.Errorf("%q: %v, want %v", reason, got, want)
		}
	}
}
