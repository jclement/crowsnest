// worktree.create (DESIGN.md 6.2): herdr makes a git worktree for a repository and opens a
// workspace on it. The job launcher uses it when a builder job is given a git directory. Kept in
// its own file so the socket client's core stays small.

package herdr

import (
	"context"
	"time"
)

// WorktreeCreateParams are worktree.create's options. Cwd names the repository (any directory
// inside it); Branch is created from Base (herdr's default when empty); Path is where the
// checkout goes (herdr's own ~/.herdr/worktrees/<repo>/<slug> when empty). herdr takes no pane
// environment here, so callers open a tab with their env in the new workspace.
type WorktreeCreateParams struct {
	Cwd    string `json:"cwd,omitempty"`
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base,omitempty"`
	Path   string `json:"path,omitempty"`
	Label  string `json:"label,omitempty"`
	Focus  bool   `json:"focus"`
}

// WorktreeInfo is the checkout herdr created.
type WorktreeInfo struct {
	Path   string `json:"path"`
	Branch string `json:"branch,omitempty"`
	Label  string `json:"label"`
}

// WorktreeCreated is the result of worktree.create.
type WorktreeCreated struct {
	Workspace Workspace    `json:"workspace"`
	Tab       Tab          `json:"tab"`
	RootPane  Pane         `json:"root_pane"`
	Worktree  WorktreeInfo `json:"worktree"`
}

// WorktreeRemoveParams are worktree.remove's options (protocol 22). Force is never set by
// crowsnest; it is here so the wire shape is complete.
type WorktreeRemoveParams struct {
	WorkspaceID string `json:"workspace_id"`
	Force       bool   `json:"force"`
}

// WorktreeRemoved is the result of worktree.remove.
type WorktreeRemoved struct {
	WorkspaceID string       `json:"workspace_id"`
	Worktree    WorktreeInfo `json:"worktree"`
	Forced      bool         `json:"forced"`
}

// WorktreeRemove implements Client.
func (c *SocketClient) WorktreeRemove(ctx context.Context, params WorktreeRemoveParams) (WorktreeRemoved, error) {
	var result WorktreeRemoved
	err := c.call(ctx, "worktree.remove", params, &result, 60*time.Second)
	return result, err
}

// WorkspaceClose implements Client.
func (c *SocketClient) WorkspaceClose(ctx context.Context, workspaceID string) error {
	return c.call(ctx, "workspace.close", map[string]any{"workspace_id": workspaceID}, nil, 0)
}

// TabClose implements Client.
func (c *SocketClient) TabClose(ctx context.Context, tabID string) error {
	return c.call(ctx, "tab.close", map[string]any{"tab_id": tabID}, nil, 0)
}

// WorktreeCreate implements Client.
func (c *SocketClient) WorktreeCreate(ctx context.Context, params WorktreeCreateParams) (WorktreeCreated, error) {
	var result WorktreeCreated
	err := c.call(ctx, "worktree.create", params, &result, 0)
	return result, err
}

// WorktreeOpenParams are worktree.open's options: an existing checkout, found by Branch (git's
// own list of worktrees, so not from any record of crowsnest's) or by Path, opened as a workspace
// grouped under WorkspaceID's repository.
type WorktreeOpenParams struct {
	WorkspaceID string `json:"workspace_id,omitempty"`
	Cwd         string `json:"cwd,omitempty"`
	Path        string `json:"path,omitempty"`
	Branch      string `json:"branch,omitempty"`
	Label       string `json:"label,omitempty"`
	Focus       bool   `json:"focus"`
}

// WorktreeOpened is the result of worktree.open. AlreadyOpen: herdr had a workspace on that
// checkout and returned it.
type WorktreeOpened struct {
	Workspace   Workspace    `json:"workspace"`
	Worktree    WorktreeInfo `json:"worktree"`
	AlreadyOpen bool         `json:"already_open"`
}

// WorktreeOpen implements Client.
func (c *SocketClient) WorktreeOpen(ctx context.Context, params WorktreeOpenParams) (WorktreeOpened, error) {
	var result WorktreeOpened
	err := c.call(ctx, "worktree.open", params, &result, 0)
	return result, err
}
