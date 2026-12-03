// The plain shell (More → Terminal, DESIGN.md 12): an ordinary shell as the user, in their home
// directory, for when they want a terminal on this machine and not an agent's pane.
//
// It is a pane of the herdr session, opened in a workspace of its own and recorded by pane id in
// kv, and the browser reaches it through the pane bridge like any other pane. That is what makes
// it survive a reload or a dropped phone connection: the shell lives in herdr, not in the socket,
// so the next socket reattaches to the same shell (with --takeover, the newest browser wins). Only
// when the pane is gone (the user typed exit, or closed the workspace) does the next open start a
// fresh shell. No label is ever a key (DESIGN.md 5.2): the workspace is called "Terminal" so the
// human can see what it is, but the pane is found by its recorded id.
//
// A pane id alone is not proof: herdr can hand a closed pane's id to a new pane (DESIGN.md 20,
// R3-L2), and attaching More → Terminal to an agent's pane with --takeover would type the human's
// shell into a job. So the record also holds the pane's workspace id and terminal id, and the pane
// is reused only when both still match and crowsnest does not know it as an agent's pane (one it
// minted a token for). Anything else gets a fresh shell; the other pane is never touched.
//
// What the shell gets: herdr's default shell for a new pane ($SHELL, as herdr starts every pane) in
// the home directory, and the environment of the herdr server, which crowsnest scrubbed when it
// started it (DESIGN.md 4.10). workspace.create is given no env, so no agent token
// (CROWSNEST_TOKEN) or any other crowsnest secret is put into it. It is not an agent and not a
// job: nothing is started in it, no token is minted for it, and crowsnest never types into it.

package term

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/jclement/crowsnest/internal/herdr"
)

// ShellPaneKey is the kv key holding the plain shell's record (shellRecord, JSON).
const ShellPaneKey = "shell.pane"

// ShellWorkspaceLabel is what the shell's workspace is called in herdr (and so in Agents). It is
// a name for the human, never a key.
const ShellWorkspaceLabel = "Terminal"

// ErrNoShellPane is wrapped by ShellPanes.Pane when the shell can be neither found nor safely
// opened: herdr or the store failed in a way other than "not there".
var ErrNoShellPane = errors.New("no shell pane")

// ShellHerdr is the part of the herdr client the shell needs.
type ShellHerdr interface {
	PaneGet(ctx context.Context, paneID string) (herdr.Pane, error)
	WorkspaceCreate(ctx context.Context, params herdr.WorkspaceCreateParams) (herdr.WorkspaceCreated, error)
}

// ShellStore keeps the shell's record.
type ShellStore interface {
	GetKV(ctx context.Context, key string) (string, error)
	SetKV(ctx context.Context, key, value string) error
}

// shellRecord is what kv holds: the pane, and what proves it is still the same pane.
type shellRecord struct {
	Pane      string `json:"pane"`
	Workspace string `json:"workspace"`
	Terminal  string `json:"terminal,omitempty"` // herdr's terminal_id; empty if herdr gave none
}

// ShellPanes finds the plain shell's pane, or opens one. Safe for concurrent use: two browsers
// opening Terminal at once get the same pane.
type ShellPanes struct {
	Herdr ShellHerdr
	Store ShellStore
	// NotFound is the error Store.GetKV wraps for a missing key (store.ErrNotFound). Any other
	// GetKV error is a failure, not "no shell yet": a busy database must not open a new shell on
	// every try.
	NotFound error
	// AgentPane reports whether crowsnest knows paneID as an agent's (it holds a token crowsnest
	// minted: the orchestrator, a lead, a job). Nil: no pane is known as one.
	AgentPane func(ctx context.Context, paneID string) (bool, error)
	// Home is the directory a new shell starts in: the user's home directory.
	Home string

	mu sync.Mutex
}

// Pane returns the shell's pane id: the recorded one while it is provably still the shell, else a
// new pane in a new "Terminal" workspace, which is then recorded.
func (s *ShellPanes) Pane(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := s.Store.GetKV(ctx, ShellPaneKey)
	switch {
	case err == nil:
		reuse, err := s.stillTheShell(ctx, raw)
		if err != nil {
			return "", err
		}
		if reuse != "" {
			return reuse, nil
		}
	case s.NotFound == nil || !errors.Is(err, s.NotFound):
		return "", fmt.Errorf("%w: reading %s: %w", ErrNoShellPane, ShellPaneKey, err)
	}
	return s.open(ctx)
}

// stillTheShell returns the recorded pane when herdr still has it in the recorded workspace with
// the recorded terminal, and it is not an agent's; "" when a fresh shell is needed; an error when
// that cannot be told.
func (s *ShellPanes) stillTheShell(ctx context.Context, raw string) (string, error) {
	record, ok := decodeShellRecord(raw)
	if !ok {
		return "", nil // unreadable: replace it
	}
	pane, err := s.Herdr.PaneGet(ctx, record.Pane)
	switch {
	case herdr.IsNotFound(err):
		return "", nil // gone: exit, or the workspace was closed
	case err != nil:
		return "", fmt.Errorf("%w: looking up pane %s: %w", ErrNoShellPane, record.Pane, err)
	}
	if pane.WorkspaceID != record.Workspace || (record.Terminal != "" && pane.TerminalID != record.Terminal) {
		return "", nil // the id now names another pane
	}
	if s.AgentPane != nil {
		agent, err := s.AgentPane(ctx, record.Pane)
		if err != nil {
			return "", fmt.Errorf("%w: checking pane %s: %w", ErrNoShellPane, record.Pane, err)
		}
		if agent {
			return "", nil
		}
	}
	return record.Pane, nil
}

// decodeShellRecord reads kv's record; ok is false for anything unreadable or incomplete.
func decodeShellRecord(raw string) (shellRecord, bool) {
	var record shellRecord
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		return shellRecord{}, false
	}
	return record, record.Pane != "" && record.Workspace != ""
}

// open creates the shell's workspace and records its pane.
func (s *ShellPanes) open(ctx context.Context) (string, error) {
	// No Env, on purpose: herdr gives workspace.create's env to the first pane, and this pane
	// must carry nothing of crowsnest's.
	created, err := s.Herdr.WorkspaceCreate(ctx, herdr.WorkspaceCreateParams{Label: ShellWorkspaceLabel, Cwd: s.Home})
	if err != nil {
		return "", fmt.Errorf("%w: opening a workspace: %w", ErrNoShellPane, err)
	}
	pane := created.RootPane
	if pane.ID == "" {
		return "", fmt.Errorf("%w: herdr opened a workspace with no pane", ErrNoShellPane)
	}
	workspace := pane.WorkspaceID
	if workspace == "" {
		workspace = created.Workspace.ID
	}
	record, _ := json.Marshal(shellRecord{Pane: pane.ID, Workspace: workspace, Terminal: pane.TerminalID})
	if err := s.Store.SetKV(ctx, ShellPaneKey, string(record)); err != nil {
		// The shell works this once; the next open makes another. Say so rather than hide it.
		return pane.ID, fmt.Errorf("recording the shell pane %s: %w", pane.ID, err)
	}
	return pane.ID, nil
}
