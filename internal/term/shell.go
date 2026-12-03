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
// What the shell gets: herdr's default shell for a new pane ($SHELL, as herdr starts every pane) in
// the home directory, and the environment of the herdr server, which crowsnest scrubbed when it
// started it (DESIGN.md 4.10). workspace.create is given no env, so no agent token
// (CROWSNEST_TOKEN) or any other crowsnest secret is put into it. It is not an agent and not a
// job: nothing is started in it, no token is minted for it, and crowsnest never types into it.

package term

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/jclement/crowsnest/internal/herdr"
)

// ShellPaneKey is the kv key holding the plain shell's pane id.
const ShellPaneKey = "shell.pane"

// ShellWorkspaceLabel is what the shell's workspace is called in herdr (and so in Agents). It is
// a name for the human, never a key.
const ShellWorkspaceLabel = "Terminal"

// ErrNoShellPane is wrapped by ShellPanes.Pane when the herdr session cannot be reached.
var ErrNoShellPane = errors.New("no shell pane")

// ShellHerdr is the part of the herdr client the shell needs.
type ShellHerdr interface {
	PaneGet(ctx context.Context, paneID string) (herdr.Pane, error)
	WorkspaceCreate(ctx context.Context, params herdr.WorkspaceCreateParams) (herdr.WorkspaceCreated, error)
}

// ShellStore keeps the shell's pane id. GetKV returns an error (any) when the key is absent.
type ShellStore interface {
	GetKV(ctx context.Context, key string) (string, error)
	SetKV(ctx context.Context, key, value string) error
}

// ShellPanes finds the plain shell's pane, or opens one. Safe for concurrent use: two browsers
// opening Terminal at once get the same pane.
type ShellPanes struct {
	Herdr ShellHerdr
	Store ShellStore
	// Home is the directory a new shell starts in: the user's home directory.
	Home string

	mu sync.Mutex
}

// Pane returns the shell's pane id: the recorded one while herdr still has it, else a new pane
// in a new "Terminal" workspace, which is then recorded.
func (s *ShellPanes) Pane(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if recorded, err := s.Store.GetKV(ctx, ShellPaneKey); err == nil && recorded != "" {
		_, err := s.Herdr.PaneGet(ctx, recorded)
		switch {
		case err == nil:
			return recorded, nil
		case !herdr.IsNotFound(err):
			return "", fmt.Errorf("%w: looking up pane %s: %w", ErrNoShellPane, recorded, err)
		}
		// Gone (exit, or the workspace was closed): open a fresh one below.
	}
	// No Env, on purpose: herdr gives workspace.create's env to the first pane, and this pane
	// must carry nothing of crowsnest's.
	created, err := s.Herdr.WorkspaceCreate(ctx, herdr.WorkspaceCreateParams{Label: ShellWorkspaceLabel, Cwd: s.Home})
	if err != nil {
		return "", fmt.Errorf("%w: opening a workspace: %w", ErrNoShellPane, err)
	}
	paneID := created.RootPane.ID
	if paneID == "" {
		return "", fmt.Errorf("%w: herdr opened a workspace with no pane", ErrNoShellPane)
	}
	if err := s.Store.SetKV(ctx, ShellPaneKey, paneID); err != nil {
		// The shell works this once; the next open makes another. Say so rather than hide it.
		return paneID, fmt.Errorf("recording the shell pane %s: %w", paneID, err)
	}
	return paneID, nil
}
