//go:build integration

package herdr

import (
	"context"
	"testing"
	"time"
)

// A sandboxed job's pane runs `sbx exec`, which herdr does not detect as an agent (spike S1).
// crowsnest reports it instead: the report makes it an agent herdr lists and gets by pane, it can
// be named, and it keeps the state reported (herdr does no detection of its own over it).
func TestIntegrationReportAgentOnAPaneHerdrCannotDetect(t *testing.T) {
	session := newTestSession(t)
	client := session.Client
	ctx := context.Background()
	created, err := client.WorkspaceCreate(ctx, WorkspaceCreateParams{Cwd: t.TempDir(), Label: "report"})
	if err != nil {
		t.Fatal(err)
	}
	pane := created.RootPane.ID
	eventually(t, 10*time.Second, "a shell", func() bool {
		info, err := client.PaneProcessInfo(ctx, pane)
		return err == nil && info.ShellPID > 0
	})
	// Something that is not an agent in the foreground, as `sbx exec` is to herdr.
	if err := client.PaneRun(ctx, pane, "sleep 120"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	report := AgentReport{PaneID: pane, Source: "crowsnest", Agent: "claude", State: "idle", Seq: 1, AgentSessionID: "11111111-2222-3333-4444-555555555555"}
	if err := client.PaneReportAgent(ctx, report); err != nil {
		t.Fatalf("report_agent: %v", err)
	}
	agent, err := client.AgentGet(ctx, pane)
	if err != nil {
		t.Fatalf("agent.get after a report: %v", err)
	}
	t.Logf("after report: name=%q agent=%q status=%s ready=%v pending=%v session=%v", agent.Name, agent.Agent, agent.AgentStatus, agent.InteractiveReady, agent.LaunchPending, agent.AgentSession)
	if _, err := client.AgentRename(ctx, pane, "job-1"); err != nil {
		t.Fatalf("naming a reported agent: %v", err)
	}
	named, err := client.AgentGet(ctx, "job-1")
	if err != nil || named.PaneID != pane {
		t.Fatalf("agent.get by name: %+v %v", named, err)
	}
	report.State, report.Seq = "working", 2
	if err := client.PaneReportAgent(ctx, report); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	if working, _ := client.AgentGet(ctx, "job-1"); working.AgentStatus != StatusWorking {
		t.Fatalf("reported working did not stick: %s", working.AgentStatus)
	}
	report.State, report.Seq = "idle", 3
	_ = client.PaneReportAgent(ctx, report)
	after, _ := client.AgentGet(ctx, "job-1")
	t.Logf("after idle: status=%s name=%q", after.AgentStatus, after.Name)
	if _, err := client.AgentPrompt(ctx, pane, "hello", nil); err == nil {
		t.Log("agent.prompt was accepted on a reported pane")
	} else {
		t.Logf("agent.prompt on a reported pane: %v", err)
	}
	if err := client.PaneReleaseAgent(ctx, pane, "crowsnest", "claude"); err != nil {
		t.Fatalf("release_agent: %v", err)
	}
	if released, err := client.AgentGet(ctx, pane); err == nil {
		t.Logf("after release: %+v", released)
	} else {
		t.Logf("after release: %v", err)
	}
}
