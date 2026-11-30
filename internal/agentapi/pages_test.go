// Publishing over the socket and MCP (DESIGN.md 24): an agent publishes only for its own job, a
// standing agent for a job it holds or for none, and a caller without a token for nothing.

package agentapi

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/pages"
	"github.com/jclement/crowsnest/internal/questions"
)

// fakePages records who published what.
type fakePages struct {
	callers []questions.Caller
	inputs  []pages.Input
	refusal error
}

func (f *fakePages) PublisherFor(_ context.Context, caller questions.Caller) (pages.Publisher, bool) {
	f.callers = append(f.callers, caller)
	return pages.Publisher{Agent: caller.PaneID}, caller.PaneID != "w9:p9"
}

func (f *fakePages) Publish(_ context.Context, input pages.Input, _ pages.Publisher) (pages.Published, error) {
	f.inputs = append(f.inputs, input)
	if f.refusal != nil {
		return pages.Published{}, f.refusal
	}
	return pages.Published{Page: pages.Page{ID: "pg_4", Title: "Design", Version: 2}, Files: 3, Skipped: []string{"gone.png: no such file"}}, nil
}

func TestWhoMayPublishForWhichJob(t *testing.T) {
	fake := &fakePages{}
	f := startSocketWithOrchestrator(t, func(opts *ServerOptions) { opts.Pages = fake })
	ctx := context.Background()
	held, err := NewClient(f.socket, f.token(t, "w1:p1", "")).AdoptJob(ctx, jobs.AdoptInput{Title: "Held", Brief: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, pane, job, names string
		status                 int
		as                     string
	}{
		{"its own job", "w2:p1", "j_77", "", 0, "j_77"},
		{"its own job, named", "w2:p1", "j_77", "j_77", 0, "j_77"},
		{"another's job", "w2:p1", "j_77", held.ID, 403, ""},
		{"a job it holds", "w1:p1", "", held.ID, 0, held.ID},
		{"no job", "w1:p1", "", "", 0, ""},
		{"a job someone else holds", "w3:p1", "", held.ID, 403, ""},
		{"a job that does not exist", "w1:p1", "", "j_999", 403, ""},
		{"an agent crowsnest cannot place", "w9:p9", "", "", 403, ""},
	} {
		fake.callers, fake.inputs = nil, nil
		_, err := NewClient(f.socket, f.token(t, tc.pane, tc.job)).Publish(ctx, pages.Input{Path: "/x/report.md", JobID: tc.names})
		if tc.status != 0 {
			if !isStatus(err, tc.status) || len(fake.inputs) != 0 {
				t.Errorf("%s: %v (published %v), want %d", tc.name, err, fake.inputs, tc.status)
			}
			continue
		}
		if err != nil || len(fake.callers) != 1 || fake.callers[0].JobID != tc.as {
			t.Errorf("%s: %v, as %+v, want job %q", tc.name, err, fake.callers, tc.as)
		}
	}
	fake.inputs = nil
	if _, err := NewClient(f.socket, "").Publish(ctx, pages.Input{Path: "/x/report.md"}); !isStatus(err, 403) || len(fake.inputs) != 0 {
		t.Errorf("no token: %v", err)
	}
}

func TestPublishToolSaysWhatWasLeftOutAndWhy(t *testing.T) {
	fake := &fakePages{}
	f := startSocket(t, func(opts *ServerOptions) { opts.Pages = fake })
	ctx := context.Background()
	session := connectMCP(t, NewClient(f.socket, f.token(t, "w2:p1", "j_1")))
	call := func() *mcp.CallToolResult {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "publish", Arguments: map[string]any{"path": "report.md", "include": []string{"data.json"}}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	text := call().Content[0].(*mcp.TextContent).Text
	for _, want := range []string{"pg_4", `"Design"`, "version 2", "gone.png: no such file"} {
		if !strings.Contains(text, want) {
			t.Errorf("result %q lacks %q", text, want)
		}
	}
	if input := fake.inputs[0]; !filepath.IsAbs(input.Path) || len(input.Include) != 1 {
		t.Errorf("a relative path was sent as %+v", input)
	}
	fake.refusal = &pages.RefusedError{Message: "report.md is larger than 2 MB, the most it may be."}
	if result := call(); !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "larger than 2 MB") {
		t.Errorf("a refusal: %+v", result)
	}
	for range publishBurst {
		_ = call()
	}
	if result := call(); !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "Too many pages") {
		t.Errorf("past the quota: %+v", result)
	}
}

func TestPublishWithoutPagesIsUnavailable(t *testing.T) {
	f := startSocket(t)
	if _, err := NewClient(f.socket, f.token(t, "w2:p1", "j_1")).Publish(context.Background(), pages.Input{Path: "/x.md"}); !isStatus(err, 503) {
		t.Errorf("got %v", err)
	}
}
