// Guidance over the socket: the caller is named by its token alone, job agents read but never
// write, the orchestrator's pane writes, and the MCP tools reach the same routes.

package agentapi

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jclement/crowsnest/internal/instructions"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/store"
)

func TestGuidanceOverTheSocket(t *testing.T) {
	ctx := context.Background()
	var writes []instructions.AgentWrite
	var layers *instructions.Service
	ready := make(chan struct{})
	f := startSocket(t, func(options *ServerOptions) {
		<-ready
		options.Guidance = layers
	})
	now := time.Now()
	project, err := f.db.InsertProject(ctx, store.ProjectRecord{Slug: "crowsnest", Name: "Crowsnest", Dir: "/src/c", RootDir: "/src/c", LeadStart: "manual", DefaultIsolate: -1, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	layers = instructions.New(instructions.Options{Store: f.db, RolesDir: t.TempDir()})
	layers.SetStandingOf(func(_ context.Context, pane string) string {
		if pane == "orch-pane" {
			return "orchestrator"
		}
		return ""
	})
	layers.SetAgentWriteHook(func(_ context.Context, write instructions.AgentWrite) error {
		writes = append(writes, write)
		return nil
	})
	close(ready)
	if err := layers.Save(ctx, instructions.ScopeProject, "1", "PR titles: `area: summary`."); err != nil || project != 1 {
		t.Fatal(project, err)
	}
	job, err := f.jobs.Create(ctx, jobs.CreateInput{Brief: "Build it"}, "")
	if err != nil {
		t.Fatal(err)
	}

	jobClient := NewClient(f.socket, f.token(t, "job-pane", job.ID))
	text, err := jobClient.Guidance(ctx, "")
	if err != nil || !strings.Contains(text, "not working in a project") {
		t.Fatalf("an unfiled job: %q %v", text, err)
	}
	text, err = jobClient.Guidance(ctx, "crowsnest")
	if err != nil || !strings.Contains(text, "PR titles") || !strings.Contains(text, "Crowsnest") {
		t.Fatalf("a job reads a project's guidance: %q %v", text, err)
	}
	var apiErr *APIError
	_, err = jobClient.EditGuidance(ctx, instructions.AgentEdit{Layer: "project", Op: "add", Text: "x", HumanSaid: "y"})
	if !errors.As(err, &apiErr) || apiErr.Status != 403 {
		t.Fatalf("a job writes: %v", err)
	}
	// A pane token with no job that is not the orchestrator's pane (a terminal, say) writes nothing.
	_, err = NewClient(f.socket, f.token(t, "other-pane", "")).EditGuidance(ctx, instructions.AgentEdit{Layer: "standing", Op: "add", Text: "x", HumanSaid: "y"})
	if !errors.As(err, &apiErr) || apiErr.Status != 403 {
		t.Fatalf("another pane writes: %v", err)
	}
	_, err = NewClient(f.socket, "").EditGuidance(ctx, instructions.AgentEdit{Layer: "standing", Op: "add", Text: "x", HumanSaid: "y"})
	if !errors.As(err, &apiErr) || apiErr.Status != 403 {
		t.Fatalf("an unidentified caller writes: %v", err)
	}

	// The orchestrator saves a standing rule through the MCP tool and reads it back.
	session := connectMCP(t, NewClient(f.socket, f.token(t, "orch-pane", "")))
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "guidance_edit", Arguments: map[string]any{
		"layer": "standing", "op": "add", "text": "Digest at 17:00.", "human_said": "send the digest at five",
	}})
	if err != nil || result.IsError || !strings.Contains(toolText(result), "revision 1") {
		t.Fatalf("guidance_edit: %v %+v", err, result)
	}
	if len(writes) != 1 || writes[0].Agent.Subject != "orchestrator" || writes[0].HumanSaid != "send the digest at five" {
		t.Fatalf("writes %+v", writes)
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "guidance_get", Arguments: map[string]any{"project": "crowsnest"}})
	if err != nil || result.IsError || !strings.Contains(toolText(result), "- Digest at 17:00.") || !strings.Contains(toolText(result), "PR titles") {
		t.Fatalf("guidance_get: %v %+v", err, result)
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "guidance_edit", Arguments: map[string]any{
		"layer": "standing", "op": "add", "text": "No words.",
	}})
	if err != nil || !result.IsError || !strings.Contains(toolText(result), "human_said") {
		t.Fatalf("no human_said: %v %+v", err, result)
	}
}

func toolText(result *mcp.CallToolResult) string {
	var b strings.Builder
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String()
}

// guidance_edit tells the agent when the human was not shown its write.
func TestEditSummaryCarriesTheWarning(t *testing.T) {
	ok := editSummary(instructions.AgentEditResult{Name: "the Alpha project guidance", Revision: 2, Text: "- Rule.\n"})
	if !strings.Contains(ok, "The human was shown a notice") || strings.Contains(ok, "WARNING") {
		t.Fatalf("summary %q", ok)
	}
	warned := editSummary(instructions.AgentEditResult{Name: "the Alpha project guidance", Revision: 2, Text: "- Rule.\n", Warning: "could not post the notice."})
	if strings.Contains(warned, "The human was shown") || !strings.Contains(warned, "WARNING: could not post the notice.") {
		t.Fatalf("summary %q", warned)
	}
}
