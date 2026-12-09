package jobs

import (
	"context"
	"testing"

	"github.com/jclement/crowsnest/internal/herdr"
)

func TestAFinishedJobsTabIsClosed(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, func(o *Options) { o.SpaceCloseDelay = -1 })
	job := r.create(CreateInput{Brief: "look at the logs", Dir: t.TempDir()})
	agent, err := r.fake.AgentGet(ctx, job.PaneID)
	if err != nil {
		t.Fatal(err)
	}
	// A Space is never emptied by this: the job's tab needs a neighbour.
	if _, err := r.fake.TabCreate(ctx, herdr.TabCreateParams{WorkspaceID: agent.WorkspaceID}); err != nil {
		t.Fatal(err)
	}
	if err := r.fake.SetStatus(job.PaneID, herdr.StatusIdle); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Fail(ctx, job.ID, "nothing to find"); err != nil {
		t.Fatal(err)
	}
	tabs, err := r.fake.TabList(ctx, agent.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tab := range tabs {
		if tab.ID == agent.TabID {
			t.Fatalf("the finished job's tab is still open: %+v", r.get(job.ID).Timeline)
		}
	}
	if !hasEvent(r.get(job.ID), EventLand, "Closed its agent's tab") {
		t.Fatal("not on the timeline")
	}
}
