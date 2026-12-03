package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/herdr"
)

// shellNotReady is herdr 0.9.5's refusal of a long command line typed into a pane whose shell has
// not drawn its prompt yet (the terminal still in canonical mode), as seen on a loaded machine.
func shellNotReady() error {
	return &herdr.Error{Code: herdr.CodeAgentStartInputFailed, Method: "agent.start",
		Message: "input contains a 1317-byte line but the terminal is in canonical mode with a 1024-byte limit; wait for the shell prompt and retry"}
}

func TestStartRetriesAShellNotAtItsPromptYet(t *testing.T) {
	r := newRig(t, nil)
	r.fake.FailNext("agent.start", shellNotReady())
	r.fake.FailNext("agent.start", shellNotReady())
	job := r.create(CreateInput{Brief: "Do it", Dir: t.TempDir()})
	if job.State != StateRunning || len(r.fake.Starts()) != 1 {
		t.Fatalf("a start refused while the shell was not at its prompt was not retried: starts %d %+v", len(r.fake.Starts()), job.Job)
	}
}

// steppingClock moves on by step each time it is read, so a retry window runs out in a few
// attempts without the test waiting it out.
type steppingClock struct {
	clock
	step time.Duration
}

func (c *steppingClock) Now() time.Time {
	c.Advance(c.step)
	return c.clock.Now()
}

func TestStartGivesUpOnAShellThatNeverReachesItsPrompt(t *testing.T) {
	stepper := &steppingClock{clock: clock{now: time.Unix(1_800_000_000, 0)}, step: 25 * time.Second}
	r := newRig(t, func(o *Options) { o.Now = stepper.Now })
	for range 20 {
		r.fake.FailNext("agent.start", shellNotReady())
	}
	began := time.Now()
	_, err := r.svc.agentStart(context.Background(), herdr.AgentStartParams{PaneID: "w1:p1", Name: "job-1"})
	if !herdr.IsShellNotReady(err) || !strings.Contains(err.Error(), "did not reach its prompt within 1m0s") {
		t.Fatalf("want the canonical-mode refusal, explained, after the wait: %v", err)
	}
	if elapsed := time.Since(began); elapsed > 5*time.Second {
		t.Fatalf("giving up took %s of real time; the retries are not bounded by the clock", elapsed)
	}
}

func TestStartDoesNotRetryOtherInputFailures(t *testing.T) {
	r := newRig(t, nil)
	r.fake.FailNext("agent.start", &herdr.Error{Code: herdr.CodeAgentStartInputFailed, Message: "writing to the pane failed: broken pipe"})
	_, err := r.svc.agentStart(context.Background(), herdr.AgentStartParams{PaneID: "w1:p1", Name: "job-1"})
	if err == nil || herdr.IsShellNotReady(err) || !strings.Contains(err.Error(), "broken pipe") {
		t.Fatalf("an input failure that is not the canonical-mode refusal must fail at once: %v", err)
	}
}
