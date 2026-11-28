package fake

import (
	"strings"
	"testing"
)

// TestDemoRepliesNeverQuoteCrowsnestsOwnMessages (R11 Fable B3): the demo orchestrator quoted the
// job hand-over and the answer line back ("On **You hold job j_10 …**"); a person's words are
// still quoted.
func TestDemoRepliesNeverQuoteCrowsnestsOwnMessages(t *testing.T) {
	for _, reply := range cannedReplies {
		for _, prompt := range []string{"[crowsnest job j_10]\nYou hold job j_10 (role lead). Its brief follows.", `[crowsnest answer q_8] "Friday"; the question was "Ship v0.2 on Friday?"`} {
			if got := replyText(reply.markdown, prompt); strings.Contains(got, "You hold job") || strings.Contains(got, "Friday") || strings.Contains(got, "{{prompt}}") {
				t.Errorf("reply quotes crowsnest's own message: %q", got)
			}
		}
	}
	if got := replyText(cannedReplies[0].markdown, "what is the status"); !strings.Contains(got, "what is the status") {
		t.Errorf("a person's prompt is quoted back: %q", got)
	}
}
