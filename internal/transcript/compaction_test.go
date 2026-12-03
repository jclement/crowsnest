// Compaction records fold into one KindCompaction message. The lines below copy the shapes of
// real Claude Code 2.1.x transcripts (manual /compact, automatic, and a /compact that failed),
// with the text shortened.

package transcript

import (
	"strings"
	"testing"
)

const (
	boundaryManual = `{"type":"system","subtype":"compact_boundary","uuid":"b1","timestamp":"2026-12-01T10:00:00Z","content":"Conversation compacted","level":"info","compactMetadata":{"trigger":"manual","preTokens":104489,"postTokens":40554}}`
	boundaryAuto   = `{"type":"system","subtype":"compact_boundary","uuid":"b2","timestamp":"2026-12-01T11:00:00Z","content":"Conversation compacted","level":"info","compactMetadata":{"trigger":"auto","preTokens":160000,"postTokens":30000}}`
	summary        = `{"type":"user","uuid":"s1","isCompactSummary":true,"isVisibleInTranscriptOnly":true,"timestamp":"2026-12-01T10:00:01Z","message":{"role":"user","content":"This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\nSummary: work on j_1."}}`
	summaryBlocks  = `{"type":"user","uuid":"s2","isCompactSummary":true,"timestamp":"2026-12-01T11:00:01Z","message":{"role":"user","content":[{"type":"text","text":"This session is being continued from a previous conversation. Auto summary."}]}}`
	caveat         = `{"type":"user","uuid":"m1","isMeta":true,"timestamp":"2026-12-01T10:00:02Z","message":{"role":"user","content":"<local-command-caveat>The command below was run directly in Claude Code.</local-command-caveat>"}}`
	compactCommand = `{"type":"user","uuid":"c1","timestamp":"2026-12-01T10:00:03Z","message":{"role":"user","content":"<command-name>/compact</command-name>\n            <command-message>compact</command-message>\n            <command-args>Keep: every open job</command-args>"}}`
	compactStdout  = `{"type":"user","uuid":"o1","timestamp":"2026-12-01T10:00:04Z","message":{"role":"user","content":"<local-command-stdout>\u001b[2mCompacted (ctrl+o to see full summary)\u001b[22m</local-command-stdout>"}}`
	compactStderr  = `{"type":"system","subtype":"local_command","uuid":"e1","timestamp":"2026-12-01T10:00:04Z","content":"<local-command-stderr>Error during compaction: API Error: Can't reach the API server</local-command-stderr>","level":"info"}`
	attachmentHook = `{"type":"attachment","uuid":"a1","timestamp":"2026-12-01T10:00:05Z","attachment":{"type":"hook_success","hookEvent":"SessionStart","content":"[claude-agent: global rules] # Working with Jeff"}}`
	humanAfter     = `{"type":"user","uuid":"h1","timestamp":"2026-12-01T10:01:00Z","message":{"role":"user","content":"What is the codeword now?"}}`
	replyAfter     = `{"type":"assistant","uuid":"r1","timestamp":"2026-12-01T10:01:05Z","message":{"id":"msg_1","content":[{"type":"text","text":"QUINCE-9"}]}}`
)

// run feeds lines through a Conversation, as the tailer would.
func run(lines ...string) []Message {
	conv := NewConversation(SourceTranscript, "test")
	norm := NewNormaliser()
	for _, line := range lines {
		conv.Apply(norm.Line([]byte(line)))
	}
	return conv.Page("", MaxPageLimit).Messages
}

func TestCompactionManual(t *testing.T) {
	got := run(humanAfter, boundaryManual, summary, caveat, compactCommand, compactStdout, attachmentHook, strings.Replace(humanAfter, `"h1"`, `"h2"`, 1), replyAfter)
	kinds := []Kind{}
	for _, msg := range got {
		kinds = append(kinds, msg.Kind)
	}
	if want := []Kind{KindUser, KindCompaction, KindUser, KindAssistant}; !equalKinds(kinds, want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
	c := got[1].Compaction
	if got[1].ID != "b1" || c == nil {
		t.Fatalf("compaction message = %+v", got[1])
	}
	if c.Trigger != "manual" || c.PreTokens != 104489 || c.PostTokens != 40554 {
		t.Errorf("metadata = %+v", c)
	}
	if c.Command != "/compact Keep: every open job" {
		t.Errorf("command = %q", c.Command)
	}
	if !strings.Contains(c.Summary, "Summary: work on j_1.") {
		t.Errorf("summary = %q", c.Summary)
	}
	if c.Output != "Compacted (ctrl+o to see full summary)" {
		t.Errorf("output = %q (ANSI should be gone)", c.Output)
	}
	if got[2].Text != "What is the codeword now?" || got[2].Tag != "" {
		t.Errorf("the human's next message changed: %+v", got[2])
	}
}

func TestCompactionAuto(t *testing.T) {
	got := run(replyAfter, boundaryAuto, summaryBlocks, attachmentHook, humanAfter)
	if len(got) != 3 || got[1].Kind != KindCompaction {
		t.Fatalf("messages = %+v", got)
	}
	c := got[1].Compaction
	if c.Trigger != "auto" || c.Command != "" || c.Output != "" || !strings.Contains(c.Summary, "Auto summary.") {
		t.Errorf("auto compaction = %+v", c)
	}
}

// A /compact that fails writes no boundary: the command and its error are one collapsed line.
// This is the order a real transcript shows after two failures and a retry that worked.
func TestCompactionFailedThenRetried(t *testing.T) {
	second := strings.Replace(compactCommand, `"c1"`, `"c2"`, 1)
	secondErr := strings.Replace(compactStderr, `"e1"`, `"e2"`, 1)
	third := strings.Replace(compactCommand, `"c1"`, `"c3"`, 1)
	got := run(compactCommand, compactStderr, second, secondErr, boundaryManual, summary, third, compactStdout, replyAfter)
	ids := []string{}
	for _, msg := range got {
		ids = append(ids, msg.ID)
	}
	if strings.Join(ids, " ") != "c1 c2 b1 r1" {
		t.Fatalf("ids = %v, want c1 c2 b1 r1", ids)
	}
	for _, msg := range got[:2] {
		c := msg.Compaction
		if msg.Kind != KindCompaction || c.Trigger != "" || c.Summary != "" || !strings.HasPrefix(c.Output, "Error during compaction") || c.Command == "" {
			t.Errorf("failed compaction %s = %+v", msg.ID, c)
		}
	}
	if c := got[2].Compaction; c.Trigger != "manual" || c.Summary == "" || c.Command == "" || !strings.HasPrefix(c.Output, "Compacted") {
		t.Errorf("compaction that worked = %+v", c)
	}
}

// An older order: the /compact command written before its boundary. The boundary joins it.
func TestCompactionCommandBeforeBoundary(t *testing.T) {
	got := run(compactCommand, boundaryManual, summary, compactStdout, replyAfter)
	if len(got) != 2 || got[0].ID != "c1" || got[0].Compaction.Trigger != "manual" || got[0].Compaction.Summary == "" || got[0].Compaction.Output == "" {
		t.Fatalf("messages = %+v, first = %+v", got, got[0].Compaction)
	}
}

// A /compact typed while Claude was busy is queued: the bare prompt comes before the boundary,
// and Claude's wrapped command after the summary. Both are the one compaction.
func TestCompactionQueuedPrompt(t *testing.T) {
	queued := `{"type":"user","uuid":"q1","timestamp":"2026-12-01T09:59:00Z","message":{"role":"user","content":"/compact Keep: every open job"}}`
	got := run(replyAfter, queued, boundaryManual, summary, caveat, compactCommand, compactStdout, humanAfter)
	if len(got) != 3 || got[1].ID != "q1" || got[1].Kind != KindCompaction {
		t.Fatalf("messages = %+v", got)
	}
	if c := got[1].Compaction; c.Trigger != "manual" || c.Command != "/compact Keep: every open job" || c.Summary == "" || !strings.HasPrefix(c.Output, "Compacted") {
		t.Errorf("compaction = %+v", c)
	}
}

// The same text typed or pasted by a human, outside a compaction, stays a message: only the
// records' own fields (the boundary, isCompactSummary) open a compaction, and Claude's command
// output folds in only while one is open.
func TestCompactionNotFromPastedText(t *testing.T) {
	pasted := `{"type":"user","uuid":"p1","timestamp":"2026-12-01T09:00:00Z","message":{"role":"user","content":"This session is being continued from a previous conversation that ran out of context. Look at this"}}`
	pastedOutput := strings.Replace(compactStdout, `"o1"`, `"o9"`, 1)
	quoted := `{"type":"user","uuid":"p2","timestamp":"2026-12-01T09:00:00Z","message":{"role":"user","content":"why does it print <command-name>/compact</command-name>?"}}`
	got := run(pasted, pastedOutput, quoted)
	if len(got) != 3 {
		t.Fatalf("messages = %+v", got)
	}
	for _, msg := range got {
		if msg.Kind != KindUser {
			t.Errorf("%s became %s", msg.ID, msg.Kind)
		}
	}
	if got[1].Tag != TagCommand {
		t.Errorf("stray command output should stay a command line: %+v", got[1])
	}
}

// A transcript picked up after the boundary still folds the summary into a compaction.
func TestCompactionSummaryWithoutBoundary(t *testing.T) {
	got := run(summary, humanAfter)
	if len(got) != 2 || got[0].Kind != KindCompaction || got[0].ID != "s1" || got[0].Compaction.Summary == "" {
		t.Fatalf("messages = %+v", got)
	}
}

// Each part arriving is a change to the one message, so a client paging by cursor sees it grow.
func TestCompactionUpdatesInPlace(t *testing.T) {
	conv := NewConversation(SourceTranscript, "test")
	norm := NewNormaliser()
	conv.Apply(norm.Line([]byte(boundaryManual)))
	cursor := conv.Cursor()
	if !conv.Apply(norm.Line([]byte(summary))) {
		t.Fatal("the summary did not change the compaction")
	}
	page := conv.Page(cursor, MaxPageLimit)
	if len(page.Messages) != 1 || page.Messages[0].ID != "b1" || page.Messages[0].Compaction.Summary == "" {
		t.Fatalf("page after the summary = %+v", page.Messages)
	}
	if conv.Len() != 1 {
		t.Errorf("len = %d, want 1", conv.Len())
	}
}
