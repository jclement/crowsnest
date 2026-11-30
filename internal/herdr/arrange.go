// Renaming and ordering (DESIGN.md 5.2): what internal/layout uses to keep the session in the
// shape of the model. The CLI has no way to move a workspace; the socket does. There is
// deliberately no pane.move here: it gives the pane a new id and closes a workspace it empties,
// and crowsnest knows its agents by their pane ids.

package herdr

import "context"

// WorkspaceRename implements Client.
func (c *SocketClient) WorkspaceRename(ctx context.Context, workspaceID, label string) error {
	return c.call(ctx, "workspace.rename", map[string]any{"workspace_id": workspaceID, "label": label}, nil, 0)
}

// WorkspaceMove implements Client. It is workspace.move_block with a block of one: that names the
// neighbour, where workspace.move counts gaps in a list that may have changed since it was read.
func (c *SocketClient) WorkspaceMove(ctx context.Context, workspaceID, before string) error {
	params := map[string]any{"workspace_ids": []string{workspaceID}}
	if before != "" {
		params["before_workspace_id"] = before
	}
	return c.call(ctx, "workspace.move_block", params, nil, 0)
}

// TabRename implements Client.
func (c *SocketClient) TabRename(ctx context.Context, tabID, label string) error {
	return c.call(ctx, "tab.rename", map[string]any{"tab_id": tabID, "label": label}, nil, 0)
}

// WorkspaceRename implements Client.
func (l *Lazy) WorkspaceRename(ctx context.Context, workspaceID, label string) error {
	c, err := l.get()
	if err != nil {
		return err
	}
	return c.WorkspaceRename(ctx, workspaceID, label)
}

// WorkspaceMove implements Client.
func (l *Lazy) WorkspaceMove(ctx context.Context, workspaceID, before string) error {
	c, err := l.get()
	if err != nil {
		return err
	}
	return c.WorkspaceMove(ctx, workspaceID, before)
}

// TabRename implements Client.
func (l *Lazy) TabRename(ctx context.Context, tabID, label string) error {
	c, err := l.get()
	if err != nil {
		return err
	}
	return c.TabRename(ctx, tabID, label)
}
