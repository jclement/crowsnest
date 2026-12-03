// Typed herdr errors. herdr answers a failed call with {"error":{"code","message"}}; the code is
// stable and is what callers branch on, so every such answer becomes an *Error and the codes
// crowsnest acts on have sentinels that match with errors.Is.

package herdr

import (
	"errors"
	"fmt"
	"strings"
)

// Error codes herdr returns that crowsnest handles specifically. The list is not exhaustive;
// any other code still arrives as an *Error with that code.
const (
	CodeAgentBlocked       = "agent_blocked"        // a dialog is up; nothing was sent
	CodeAgentNotReady      = "agent_not_ready"      // start hit a trust/login prompt or timed out
	CodeAgentPromptStalled = "agent_prompt_stalled" // submitted, but no turn started within 5 s
	CodeAgentNotFound      = "agent_not_found"
	CodePaneNotFound       = "pane_not_found"
	CodeTabNotFound        = "tab_not_found"
	CodeWorkspaceNotFound  = "workspace_not_found"
	CodeTimeout            = "timeout"
	CodeEventsLost         = "events_lost" // subscriber fell behind; resync from a snapshot
	CodeInvalidRequest     = "invalid_request"
	// CodeAgentStartInputFailed: agent.start could not type the launch command into the pane.
	// One cause is transient: a pane whose shell has not reached its prompt yet (see
	// IsShellNotReady). Found in the herdr 0.9.5 binary next to that message.
	CodeAgentStartInputFailed = "agent_start_input_failed"
)

// Error is an error answer from herdr.
type Error struct {
	Code    string
	Message string
	Method  string // the method that failed, when known
}

func (e *Error) Error() string {
	if e.Method != "" {
		return fmt.Sprintf("herdr %s: %s (%s)", e.Method, e.Message, e.Code)
	}
	return fmt.Sprintf("herdr: %s (%s)", e.Message, e.Code)
}

// Is matches another *Error by code, so errors.Is(err, herdr.ErrAgentBlocked) works whatever
// the message or method.
func (e *Error) Is(target error) bool {
	var other *Error
	if !errors.As(target, &other) {
		return false
	}
	return other.Code == e.Code
}

// Sentinels for errors.Is.
var (
	ErrAgentBlocked       = &Error{Code: CodeAgentBlocked, Message: "agent is blocked on a dialog"}
	ErrAgentNotReady      = &Error{Code: CodeAgentNotReady, Message: "agent is not ready"}
	ErrAgentPromptStalled = &Error{Code: CodeAgentPromptStalled, Message: "prompt submitted but no turn started"}
	ErrAgentNotFound      = &Error{Code: CodeAgentNotFound, Message: "agent not found"}
	ErrPaneNotFound       = &Error{Code: CodePaneNotFound, Message: "pane not found"}
	ErrTimeout            = &Error{Code: CodeTimeout, Message: "timed out"}
	ErrEventsLost         = &Error{Code: CodeEventsLost, Message: "event subscription fell behind; resync with session.snapshot"}
	ErrInvalidRequest     = &Error{Code: CodeInvalidRequest, Message: "invalid request"}
)

// ErrNoResponse marks a call whose request was written to herdr but whose answer never came:
// the connection failed or the deadline passed while waiting. herdr may have acted on it, so a
// caller must not treat it as "nothing happened" (R1-C09: a prompt can have been typed).
var ErrNoResponse = errors.New("the request reached herdr but no answer came back")

// IsNotFound reports whether err says the addressed workspace, tab, pane or agent does not exist.
func IsNotFound(err error) bool {
	var herdrErr *Error
	if !errors.As(err, &herdrErr) {
		return false
	}
	switch herdrErr.Code {
	case CodeAgentNotFound, CodePaneNotFound, CodeTabNotFound, CodeWorkspaceNotFound:
		return true
	}
	return false
}

// IsShellNotReady reports whether agent.start was refused because the pane's terminal is still in
// canonical (cooked) mode: its shell has not drawn its prompt yet, so the kernel's line limit
// (1024 bytes on macOS) applies and herdr will not type a longer command line. herdr 0.9.5 says
// "input contains a N-byte line but the terminal is in canonical mode with a 1024-byte limit; wait
// for the shell prompt and retry" with code agent_start_input_failed. That code may cover other
// input failures too, so the message has to say canonical mode or ask to wait for the prompt.
func IsShellNotReady(err error) bool {
	var herdrErr *Error
	if !errors.As(err, &herdrErr) || herdrErr.Code != CodeAgentStartInputFailed {
		return false
	}
	message := strings.ToLower(herdrErr.Message)
	return strings.Contains(message, "canonical mode") || strings.Contains(message, "wait for the shell prompt")
}
