package jobs

import (
	"context"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/herdr/fake"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/store"
)

// swallowedEnter types a brief line into the pane's input box and then answers as herdr does
// when the agent took the text but no turn started (agent_prompt_stalled): the Enter was lost.
type swallowedEnter struct{ *fake.Fake }

func (c swallowedEnter) AgentPrompt(ctx context.Context, target, text string, wait *herdr.PromptWait) (herdr.Agent, error) {
	agent, err := c.Fake.AgentPrompt(ctx, target, text, wait)
	if err != nil || !strings.HasPrefix(text, "[crowsnest job") {
		return agent, err
	}
	rule := "────────────────────────────────────────"
	box := rule + "\n❯ " + text + "\n" + rule + "\n"
	_ = c.Fake.SetScreen(agent.PaneID, box, box)
	_ = c.Fake.SetStatus(agent.PaneID, herdr.StatusIdle)
	return herdr.Agent{}, herdr.ErrAgentPromptStalled
}

// TestBriefLeftInTheInputBoxIsSubmitted is j_66 item 4 end to end: the brief line sits typed in
// the box after herdr's stall, crowsnest presses Enter, the turn starts and the timeline says so.
func TestBriefLeftInTheInputBoxIsSubmitted(t *testing.T) {
	r := newRig(t, nil)
	r.svc.opts.Herdr = swallowedEnter{r.fake}
	r.fake.OnKeys(func(f *fake.Fake, pane string, keys []string) {
		if len(keys) == 1 && keys[0] == "Enter" {
			_ = f.SetStatus(pane, herdr.StatusWorking)
		}
	})
	job := r.create(CreateInput{Brief: "Tidy the docs", Dir: t.TempDir(), Role: "builder"})
	if job.State != StateRunning || !hasEvent(job, EventLaunch, "pressed Enter again and the turn started") {
		t.Fatalf("state %s, timeline %+v", job.State, job.Timeline)
	}
	var enters int
	for _, keys := range r.fake.SentKeys() {
		if keys.PaneID == job.PaneID && len(keys.Keys) == 1 && keys.Keys[0] == "Enter" {
			enters++
		}
	}
	if enters != 1 {
		t.Fatalf("Enter pressed %d times, want once: %+v", enters, r.fake.SentKeys())
	}
}

// TestUnsubmittedBriefIsShownAndNotified: a brief still in the box after the extra Enter is on
// the timeline and on the human's phone, never recorded as plainly sent.
func TestUnsubmittedBriefIsShownAndNotified(t *testing.T) {
	var r store.JobRecord
	r.ID, r.PaneID = 7, "w1:p1"
	c := &change{}
	noteUnsubmittedLocked(&r, c, orch.PromptResult{Unsubmitted: true}, "job-7")
	if len(c.events) != 1 || !strings.Contains(c.events[0].Summary, "Not submitted") || !strings.Contains(c.notify, "press Enter") {
		t.Fatalf("events %+v notify %q", c.events, c.notify)
	}
	c = &change{}
	noteUnsubmittedLocked(&r, c, orch.PromptResult{Started: true}, "job-7")
	if len(c.events) != 0 || c.notify != "" {
		t.Fatalf("a plain send noted: %+v %q", c.events, c.notify)
	}
}
