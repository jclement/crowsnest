// Make a project (DESIGN.md 12.12, step 8): a Space the human opened, on a folder, becomes a new
// project's own Space, at the human's request. It is the one way a Space crowsnest did not make
// becomes crowsnest's; until then crowsnest never renames, moves or closes one.

package layout

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// Errors AdoptSpace returns; each leaves the Space as it was.
var (
	// ErrSpaceTaken: the Space is already crowsnest's (Home, a project's or a job's).
	ErrSpaceTaken = errors.New("that Space is already one of crowsnest's")
	// ErrProjectHasSpace: the project already has a Space of its own open.
	ErrProjectHasSpace = errors.New("the project already has a Space open")
	// ErrSpaceElsewhere: the Space is not on the project's folder.
	ErrSpaceElsewhere = errors.New("that Space is not on the project's folder")
)

// AdoptSpace records the open workspace workspaceID as project projectID's own Space. Only a
// Space crowsnest did not make, on the project's folder (its checkout, else the folder its first
// pane is in), not a linked worktree, and only while the project has no Space open. The next pass
// names it for the project and places it, as any project's Space; nothing in it is touched.
func (k *Keeper) AdoptSpace(ctx context.Context, workspaceID string, projectID int64) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	s, err := k.read(ctx)
	if err != nil {
		return fmt.Errorf("reading the herdr session: %w", err)
	}
	ws, open := s.workspace(workspaceID)
	if !open {
		return ErrNoSpace
	}
	if slices.ContainsFunc(s.spaces, func(space Space) bool { return space.ID == workspaceID }) {
		return ErrSpaceTaken
	}
	project, ok := s.projects[projectID]
	if !ok {
		return fmt.Errorf("no project %d", projectID)
	}
	if s.home(projectID) != "" {
		return ErrProjectHasSpace
	}
	if ws.Worktree != nil && ws.Worktree.IsLinked {
		return ErrSpaceElsewhere
	}
	folder := ""
	if ws.Worktree != nil {
		folder = ws.Worktree.CheckoutPath
	}
	if folder == "" {
		for _, pane := range s.snapshot.Panes {
			if pane.WorkspaceID == ws.ID {
				folder = pane.Cwd
				break
			}
		}
	}
	if !sameDir(folder, project.Dir) {
		return ErrSpaceElsewhere
	}
	s.spaces = append(s.spaces, Space{ID: ws.ID, Kind: KindProject, ProjectID: projectID, Label: ws.Label})
	if err := k.save(ctx, s); err != nil {
		return fmt.Errorf("recording the Space: %w", err)
	}
	k.settle(ctx)
	return nil
}
