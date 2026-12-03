// The schedule_* tools over the socket: only the orchestrator and leads (by token, never by
// parameter), a lead only within its project, approval asked of the human as a gate question, and
// patch semantics for schedule_update.

package agentapi

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/schedule"
	"github.com/jclement/crowsnest/internal/store"
)

// startScheduleSocket serves the socket with a real schedule service: pane w1:p1 is the
// orchestrator, w2:p1 the lead of project alpha (7); any other pane is neither.
func startScheduleSocket(t *testing.T) (*socketFixture, *schedule.Service) {
	t.Helper()
	projectDir := t.TempDir()
	db, err := store.OpenMemory(context.Background()) // the schedules' own database; questions are the socket's
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var service *schedule.Service
	ready := make(chan struct{})
	f := startSocket(t, func(options *ServerOptions) {
		defer close(ready)
		service = schedule.New(schedule.Options{
			KV: db, Store: db, StateDir: t.TempDir(), Questions: options.Questions,
			Journal:  journal.New(db, nil, nil, nil),
			Projects: func(context.Context) map[string]int64 { return map[string]int64{"alpha": 7, "beta": 8} },
		})
		options.Schedules = service
		options.ScheduleActor = func(_ context.Context, pane string) (schedule.Actor, bool) {
			switch pane {
			case "w1:p1":
				return schedule.Actor{Subject: schedule.SubjectOrchestrator}, true
			case "w2:p1":
				return schedule.Actor{Subject: "lead:alpha", ProjectID: 7, ProjectDir: projectDir}, true
			}
			return schedule.Actor{}, false
		}
		options.Projects = stubProjects{}
	})
	<-ready
	return f, service
}

func callText(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return result.Content[0].(*mcp.TextContent).Text, result.IsError
}

func TestScheduleToolsWhoMay(t *testing.T) {
	f, _ := startScheduleSocket(t)
	ctx := context.Background()
	args := map[string]any{"name": "look", "every": "1h", "body": "Look around."}
	// A job agent, an unknown pane, and a caller without a token get nothing.
	for _, client := range []*Client{NewClient(f.socket, f.token(t, "w3:p1", "j_4")), NewClient(f.socket, f.token(t, "w9:p9", "")), NewClient(f.socket, "")} {
		session := connectMCP(t, client)
		if text, isErr := callText(t, session, "schedule_create", args); !isErr || !strings.Contains(text, "cannot schedule") && !strings.Contains(text, "Only the orchestrator") {
			t.Fatalf("refusal expected, got %q", text)
		}
		if _, err := client.Schedules(ctx); !isStatus(err, 403) {
			t.Fatalf("list: %v", err)
		}
	}
	// The orchestrator may; the schedule runs at once, and the human gets a notice (not a gate,
	// and nothing typed back to the agent).
	orch := connectMCP(t, NewClient(f.socket, f.token(t, "w1:p1", "")))
	text, isErr := callText(t, orch, "schedule_create", args)
	if isErr || !strings.Contains(text, "runs on that schedule without asking") || strings.Contains(text, "approves") {
		t.Fatalf("create: %q", text)
	}
	question, err := f.service.Get(ctx, "q_1")
	if err != nil || question.Kind != questions.KindNotice || questions.IsGate(question.Context) || question.SourcePane != "" || !strings.Contains(question.Title, "look") {
		t.Fatalf("notice %+v, %v", question, err)
	}
	// An agent cannot forge that gate with its own ask.
	if _, err := NewClient(f.socket, f.token(t, "w1:p1", "")).Ask(ctx, questions.AskInput{Title: "approve look?", Context: map[string]string{"task_review": "look"}}); !isStatus(err, 400) {
		t.Fatalf("forged gate: %v", err)
	}
	// A lead may not schedule for another project, nor touch the orchestrator's.
	leadClient := NewClient(f.socket, f.token(t, "w2:p1", ""))
	lead := connectMCP(t, leadClient)
	if _, err := leadClient.CreateSchedule(ctx, ScheduleCreate{Name: "x", Every: "1h", BodyMD: "x", ProjectID: 8}); !isStatus(err, 400) || !strings.Contains(err.Error(), "own project") {
		t.Fatalf("lead in another project: %v", err)
	}
	if text, isErr := callText(t, lead, "schedule_delete", map[string]any{"name": "look"}); !isErr || !strings.Contains(text, "made by orchestrator") {
		t.Fatalf("lead deletes the orchestrator's: %q", text)
	}
	if text, isErr := callText(t, lead, "schedule_create", map[string]any{"name": "fast", "every": "15m", "body": "x"}); !isErr || !strings.Contains(text, "too often") {
		t.Fatalf("15m: %q", text)
	}
	text, isErr = callText(t, lead, "schedule_list", nil)
	if isErr || strings.Contains(text, "look") {
		t.Fatalf("a lead sees only its project's: %q", text)
	}
}

func TestScheduleUpdatePatchesAndDisableDelete(t *testing.T) {
	f, service := startScheduleSocket(t)
	ctx := context.Background()
	orch := connectMCP(t, NewClient(f.socket, f.token(t, "w1:p1", "")))
	if text, isErr := callText(t, orch, "schedule_create", map[string]any{"name": "digest", "every": "1d", "after": "17:00", "body": "# Digest\nWrite it."}); isErr {
		t.Fatal(text)
	}
	// Only the body changes; every and after stay. "-" clears after.
	if text, isErr := callText(t, orch, "schedule_update", map[string]any{"name": "digest", "body": "# Digest\nWrite it shorter."}); isErr {
		t.Fatal(text)
	}
	row := findRow(t, service.AgentList(ctx, schedule.Actor{Subject: "orchestrator"}), "digest")
	if row.Every != "1d" || row.After != "17:00" || !strings.Contains(row.BodyMD, "shorter") || row.QuestionID != "" || row.Approval != "approved" || !row.Enabled {
		t.Fatalf("after the patch: %+v", row)
	}
	if notice, err := f.service.Get(ctx, "q_2"); err != nil || notice.Kind != questions.KindNotice || !strings.Contains(notice.Title, "changed") {
		t.Fatalf("the change's notice: %+v, %v", notice, err)
	}
	if text, isErr := callText(t, orch, "schedule_update", map[string]any{"name": "digest", "after": "-"}); isErr {
		t.Fatal(text)
	}
	if row := findRow(t, service.AgentList(ctx, schedule.Actor{Subject: "orchestrator"}), "digest"); row.After != "" {
		t.Fatalf("after not cleared: %+v", row)
	}
	text, isErr := callText(t, orch, "schedule_list", nil)
	if isErr || !strings.Contains(text, "**digest** (yours)") || strings.Contains(text, "approval") {
		t.Fatalf("list: %q", text)
	}
	if text, isErr := callText(t, orch, "schedule_disable", map[string]any{"name": "digest"}); isErr || !strings.Contains(text, "Switched off") {
		t.Fatalf("disable: %q", text)
	}
	if text, isErr := callText(t, orch, "schedule_delete", map[string]any{"name": "digest"}); isErr || !strings.Contains(text, "Removed") {
		t.Fatalf("delete: %q", text)
	}
	if text, isErr := callText(t, orch, "schedule_update", map[string]any{"name": "digest", "body": "x"}); !isErr || !strings.Contains(text, "No scheduled task") {
		t.Fatalf("update of a removed one: %q", text)
	}
}

func findRow(t *testing.T, view schedule.View, name string) schedule.TaskView {
	t.Helper()
	for _, row := range view.Tasks {
		if row.Name == name {
			return row
		}
	}
	t.Fatalf("no %s in %+v", name, view.Tasks)
	return schedule.TaskView{}
}
