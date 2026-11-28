package jobs

import (
	"testing"

	"github.com/jclement/crowsnest/internal/store"
)

// TestCountOf (R11 Opus N-B3): a queued job is never counted as running; a stuck live job needs
// the human; a settled one counts nowhere.
func TestCountOf(t *testing.T) {
	cases := []struct {
		state State
		stuck bool
		want  Count
	}{
		{StateQueued, false, CountQueued},
		{StateRunning, false, CountRunning},
		{StateBlocked, false, CountRunning},
		{StateInReview, false, CountRunning},
		{StateNeedsYou, false, CountNeedsYou},
		{StateRunning, true, CountNeedsYou},
		{StateDone, false, CountNone},
		{StateFailed, true, CountNone},
		{StateCancelled, false, CountNone},
	}
	for _, c := range cases {
		if got := CountOf(c.state, c.stuck); got != c.want {
			t.Errorf("CountOf(%s, %v) = %q, want %q", c.state, c.stuck, got, c.want)
		}
	}
}

// TestOpenQuestionsSaidFromTheLiveCount (R11 Opus F-new 15): a job that stopped on one question
// and was asked a second says "2 open questions", as its card's chip counts them.
func TestOpenQuestionsSaidFromTheLiveCount(t *testing.T) {
	job := newRig(t, nil).svc.toJob(store.JobRecord{ID: 15, State: string(StateNeedsYou), Cause: string(CauseQuestions), CauseDetail: "1 open question"}, 2)
	if job.CauseDetail != "2 open questions" || job.OpenQuestions != 2 {
		t.Fatalf("detail %q open %d", job.CauseDetail, job.OpenQuestions)
	}
}

// TestWithoutVerdict: a reviewer's result is quoted without its protocol line (R11 Opus polish).
func TestWithoutVerdict(t *testing.T) {
	cases := map[string]string{
		"VERDICT: approve\n\nThe retry is bounded.": "The retry is bounded.",
		"VERDICT: changes\n1. a race":               "1. a race",
		"No verdict here.":                          "No verdict here.",
	}
	for in, want := range cases {
		if got := WithoutVerdict(in); got != want {
			t.Errorf("WithoutVerdict(%q) = %q, want %q", in, got, want)
		}
	}
}
