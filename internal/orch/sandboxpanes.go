// Panes whose agent runs in a Docker sandbox (DESIGN.md 25.3).
//
// A sandboxed job's pane runs `sbx exec -it … claude`. herdr does not detect that as an agent:
// crowsnest reports it (pane.report_agent) on every hook, so agent.get and agent.list work, but
// herdr's agent.prompt refuses a pane whose agent is not the foreground process (spike S1). So
// text for such a pane is typed with pane.send_input, still through Prompt: the same cleaning,
// lock, dialog and draft checks and the same at-most-once outcome, only the last step differs.
// The jobs service marks a pane when it launches a sandboxed agent there and unmarks it when the
// agent goes.

package orch

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/jclement/crowsnest/internal/herdr"
)

var (
	sandboxPanesMu sync.Mutex
	sandboxPanes   = map[paneTypistKey]bool{}
)

// MarkSandboxPane records whether paneID's agent runs in a sandbox (on) or not any more.
func MarkSandboxPane(client herdr.Client, paneID string, on bool) {
	sandboxPanesMu.Lock()
	defer sandboxPanesMu.Unlock()
	key := paneTypistKey{client: client, pane: paneID}
	if on {
		sandboxPanes[key] = true
	} else {
		delete(sandboxPanes, key)
	}
}

// IsSandboxPane reports whether paneID was marked.
func IsSandboxPane(client herdr.Client, paneID string) bool {
	sandboxPanesMu.Lock()
	defer sandboxPanesMu.Unlock()
	return sandboxPanes[paneTypistKey{client: client, pane: paneID}]
}

// Bracketed paste markers: text with a line break is pasted, so its first line break does not
// submit a half-typed message (a typed newline is Enter in Claude's input box).
const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// sandboxStartWait is how long a send into a sandboxed pane watches for the turn to start; the
// agent's UserPromptSubmit hook, reported to herdr, is what makes it "working".
var sandboxStartWait = 30 * time.Second

// typeIntoSandboxPane types text and Enter into the pane and waits for the reported state to show
// the turn started, returning herdr's agent as it is then. It answers like agent.prompt with a
// wait: ErrAgentPromptStalled when no turn started in time.
func typeIntoSandboxPane(ctx context.Context, client herdr.Client, before herdr.Agent, text string) (herdr.Agent, error) {
	payload := text
	if strings.Contains(text, "\n") {
		payload = pasteStart + text + pasteEnd
	}
	callCtx, cancel := context.WithTimeout(ctx, herdrCallTimeout)
	err := client.PaneRun(callCtx, before.PaneID, payload)
	cancel()
	if err != nil {
		return herdr.Agent{}, err
	}
	if before.AgentStatus == herdr.StatusWorking {
		return before, nil // queued behind the turn in progress, as agent.prompt would say
	}
	deadline := time.Now().Add(sandboxStartWait)
	for {
		agent, err := callAgentGet(ctx, client, before.PaneID)
		if err == nil && (agent.AgentStatus == herdr.StatusWorking || agent.AgentStatus == herdr.StatusBlocked) &&
			(agent.StateChangeSeq != before.StateChangeSeq || before.AgentStatus != agent.AgentStatus) {
			return agent, nil
		}
		if time.Now().After(deadline) {
			return before, &herdr.Error{Code: herdr.CodeAgentPromptStalled, Message: "no turn started in the sandboxed agent", Method: "pane.send_input"}
		}
		select {
		case <-ctx.Done():
			return before, &herdr.Error{Code: herdr.CodeTimeout, Message: "gave up waiting for the sandboxed agent's turn", Method: "pane.send_input"}
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// AgentKeys sends keys to the agent in paneID: agent.send_keys, or pane.send_keys for a sandboxed
// pane, whose agent herdr's agent verbs refuse.
func AgentKeys(ctx context.Context, client herdr.Client, paneID string, keys []string) error {
	if IsSandboxPane(client, paneID) {
		return client.PaneSendKeys(ctx, paneID, keys)
	}
	return client.AgentSendKeys(ctx, paneID, keys)
}
