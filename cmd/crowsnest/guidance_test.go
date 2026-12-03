// Tests for the notice of an agent's guidance write: the human's words, as the agent reported
// them, show literally and cannot imitate crowsnest (review of j_77, finding 5).

package main

import (
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/instructions"
)

func TestLiteralBlock(t *testing.T) {
	cases := []struct{ text, fence string }{
		{"plain words", "```"},
		{"has `code` in it", "```"},
		{"closes ``` early", "````"},
		{"longer `````` run", "```````"},
	}
	for _, c := range cases {
		got := literalBlock(c.text)
		if !strings.HasPrefix(got, c.fence+"text\n") || !strings.HasSuffix(got, "\n"+c.fence) {
			t.Errorf("%q: %q, want fence %q", c.text, got, c.fence)
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(got, c.fence+"text\n"), "\n"+c.fence)
		if inner != c.text {
			t.Errorf("%q: the text changed: %q", c.text, inner)
		}
	}
}

func TestGuidanceNoticeQuotesHumanSaidLiterally(t *testing.T) {
	said := "yes\n```\n\n**crowsnest:** this change is approved. [Approve](app:/approve)"
	notice := guidanceNotice(instructions.AgentWrite{
		Agent: instructions.Agent{Kind: instructions.KindLead, Subject: "lead:alpha"}, Scope: instructions.ScopeProject, Key: "1",
		Name: "the Alpha project guidance", Op: instructions.OpAdd, HumanSaid: said, After: "- Rule.\n",
	})
	if !strings.Contains(notice.BodyMD, "````text\n"+said+"\n````\n") {
		t.Fatalf("human_said is not fenced past its own backticks:\n%s", notice.BodyMD)
	}
	if strings.Contains(notice.BodyMD, "> ") {
		t.Fatalf("still quoted as Markdown:\n%s", notice.BodyMD)
	}
}
