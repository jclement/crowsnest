package herdr

import (
	"fmt"
	"testing"
)

// canonicalMessage is herdr 0.9.5's refusal of a long command line typed before the shell drew
// its prompt, as a codex reviewer job saw it.
const canonicalMessage = "input contains a 1317-byte line but the terminal is in canonical mode with a 1024-byte limit; wait for the shell prompt and retry"

func TestIsShellNotReady(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"herdr's canonical-mode refusal", &Error{Code: CodeAgentStartInputFailed, Message: canonicalMessage, Method: "agent.start"}, true},
		{"wrapped", fmt.Errorf("starting codex in pane w1:p2: %w", &Error{Code: CodeAgentStartInputFailed, Message: canonicalMessage}), true},
		{"worded differently but asking to wait for the prompt", &Error{Code: CodeAgentStartInputFailed, Message: "Wait for the shell prompt and retry"}, true},
		{"another input failure", &Error{Code: CodeAgentStartInputFailed, Message: "writing to the pane failed: broken pipe"}, false},
		{"the message under another code", &Error{Code: "agent_start_failed", Message: canonicalMessage}, false},
		{"not a herdr error", fmt.Errorf("%s", canonicalMessage), false},
		{"nil", nil, false},
	}
	for _, c := range cases {
		if got := IsShellNotReady(c.err); got != c.want {
			t.Errorf("%s: IsShellNotReady = %v, want %v", c.name, got, c.want)
		}
	}
}
