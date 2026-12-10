package orch

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/fleet"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/herdr/fake"
)

// A sandboxed pane is typed into with pane.send_input, never agent.prompt (herdr refuses it), and
// the turn counts as started once the reported state says so.
func TestPromptIntoASandboxPaneUsesPaneInput(t *testing.T) {
	f := fake.New()
	_, _, pane := f.AddWorkspace("w", "/x")
	_ = f.SetScreen(pane, fleet.StripANSI(emptyInput), emptyInput)
	if err := f.PaneReportAgent(context.Background(), herdr.AgentReport{PaneID: pane, Source: "crowsnest", Agent: "claude", State: "idle"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AgentRename(context.Background(), pane, "job-7"); err != nil {
		t.Fatal(err)
	}
	MarkSandboxPane(f, pane, true)
	t.Cleanup(func() { MarkSandboxPane(f, pane, false) })
	go func() {
		// The UserPromptSubmit hook, reported by crowsnest.
		time.Sleep(300 * time.Millisecond)
		_ = f.PaneReportAgent(context.Background(), herdr.AgentReport{PaneID: pane, Source: "crowsnest", Agent: "claude", State: "working", Seq: 2})
	}()
	result, err := Prompt(context.Background(), f, pane, PromptRequest{Text: "read brief.md", ExpectAgent: "job-7"})
	if err != nil || !result.Started || result.Status != herdr.StatusWorking {
		t.Fatalf("result = %+v %v", result, err)
	}
	if len(f.Prompts()) != 0 {
		t.Fatalf("agent.prompt was used: %+v", f.Prompts())
	}
	runs := f.Runs()
	if len(runs) != 1 || runs[0].Keys[0] != "read brief.md" {
		t.Fatalf("runs = %+v", runs)
	}
	// A text with a line break is pasted, so it is submitted whole.
	_ = f.PaneReportAgent(context.Background(), herdr.AgentReport{PaneID: pane, Source: "crowsnest", Agent: "claude", State: "working", Seq: 3})
	if _, err := Prompt(context.Background(), f, pane, PromptRequest{Text: "line one\nline two", ExpectAgent: "job-7"}); err != nil {
		t.Fatal(err)
	}
	if last := f.Runs()[1].Keys[0]; !strings.HasPrefix(last, pasteStart) || !strings.HasSuffix(last, pasteEnd) {
		t.Fatalf("multi-line text was not pasted: %q", last)
	}
	// Another agent in the pane now: nothing is typed.
	if _, err := Prompt(context.Background(), f, pane, PromptRequest{Text: "x", ExpectAgent: "job-8"}); !errors.Is(err, ErrWrongAgent) {
		t.Fatalf("wrong agent: %v", err)
	}
}

func TestPromptIntoASandboxPaneThatNeverStarts(t *testing.T) {
	old := sandboxStartWait
	sandboxStartWait = 300 * time.Millisecond
	t.Cleanup(func() { sandboxStartWait = old })
	f := fake.New()
	_, _, pane := f.AddWorkspace("w", "/x")
	_ = f.SetScreen(pane, fleet.StripANSI(emptyInput), emptyInput)
	_ = f.PaneReportAgent(context.Background(), herdr.AgentReport{PaneID: pane, Source: "crowsnest", Agent: "claude", State: "idle"})
	MarkSandboxPane(f, pane, true)
	t.Cleanup(func() { MarkSandboxPane(f, pane, false) })
	result, err := Prompt(context.Background(), f, pane, PromptRequest{Text: "hello"})
	if err != nil || result.Started || result.Uncertain {
		t.Fatalf("result = %+v %v; a turn that never started is typed-not-started, not an error", result, err)
	}
}
