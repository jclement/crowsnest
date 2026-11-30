// Renaming and ordering for the fake, as herdr does them: only labels and the sidebar order
// change; every id and pane stays.

package fake

import (
	"context"
	"slices"

	"github.com/jclement/crowsnest/internal/herdr"
)

// WorkspaceRename implements herdr.Client.
func (f *Fake) WorkspaceRename(_ context.Context, workspaceID, label string) error {
	if err := f.takeFailure("workspace.rename"); err != nil {
		return err
	}
	f.mu.Lock()
	ws, ok := f.workspaces[workspaceID]
	if !ok {
		f.mu.Unlock()
		return &herdr.Error{Code: herdr.CodeWorkspaceNotFound, Message: "workspace " + workspaceID + " not found", Method: "workspace.rename"}
	}
	ws.info.Label = label
	f.arranged = append(f.arranged, "rename "+workspaceID+" "+label)
	f.mu.Unlock()
	f.emit(herdr.Event{Kind: "workspace_renamed", WorkspaceID: workspaceID})
	return nil
}

// WorkspaceMove implements herdr.Client.
func (f *Fake) WorkspaceMove(_ context.Context, workspaceID, before string) error {
	if err := f.takeFailure("workspace.move_block"); err != nil {
		return err
	}
	f.mu.Lock()
	for _, id := range []string{workspaceID, before} {
		if id != "" && f.workspaces[id] == nil {
			f.mu.Unlock()
			return &herdr.Error{Code: herdr.CodeWorkspaceNotFound, Message: "workspace " + id + " not found", Method: "workspace.move_block"}
		}
	}
	if workspaceID == before {
		f.mu.Unlock()
		return &herdr.Error{Code: "workspace_move_block_failed", Message: "before_workspace_id must not be part of workspace_ids", Method: "workspace.move_block"}
	}
	order := slices.DeleteFunc(slices.Clone(f.order), func(id string) bool { return id == workspaceID })
	at := len(order)
	if before != "" {
		at = slices.Index(order, before)
	}
	f.order = slices.Insert(order, at, workspaceID)
	for i, id := range f.order {
		f.workspaces[id].info.Number = i + 1
	}
	f.arranged = append(f.arranged, "move "+workspaceID+" "+before)
	f.mu.Unlock()
	f.emit(herdr.Event{Kind: "workspace_reordered", WorkspaceID: workspaceID})
	return nil
}

// TabRename implements herdr.Client.
func (f *Fake) TabRename(_ context.Context, tabID, label string) error {
	if err := f.takeFailure("tab.rename"); err != nil {
		return err
	}
	f.mu.Lock()
	t, ok := f.tabs[tabID]
	if !ok {
		f.mu.Unlock()
		return &herdr.Error{Code: herdr.CodeTabNotFound, Message: "tab " + tabID + " not found", Method: "tab.rename"}
	}
	t.info.Label = label
	f.arranged = append(f.arranged, "tab "+tabID+" "+label)
	workspaceID := t.info.WorkspaceID
	f.mu.Unlock()
	f.emit(herdr.Event{Kind: "tab_renamed", WorkspaceID: workspaceID})
	return nil
}

// Arranged lists every rename and move accepted, in order ("rename w1 x", "move w2 w1",
// "tab w1:t1 x").
func (f *Fake) Arranged() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.arranged...)
}
