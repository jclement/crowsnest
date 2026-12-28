// A project's own Spaces, for Close project (DESIGN.md 21.1.1): what runs in them, and closing
// them. Only Spaces crowsnest recorded as the project's or its jobs' are listed or closed; one the
// human opened by hand is neither. Closing a Space never removes a worktree or a branch.

package layout

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/jclement/crowsnest/internal/herdr"
)

// ProjectSpace is one open Space of a project and what is in it.
type ProjectSpace struct {
	ID    string      `json:"id"`
	Label string      `json:"label"`
	Kind  Kind        `json:"kind"`
	JobID int64       `json:"job_id,omitempty"`
	Panes []SpacePane `json:"panes"`
}

// SpacePane is a pane that closing its Space ends.
type SpacePane struct {
	ID      string            `json:"id"`
	Tab     string            `json:"tab"`
	Agent   string            `json:"agent,omitempty"` // its name, else its kind
	Status  herdr.AgentStatus `json:"status,omitempty"`
	Running []string          `json:"running"` // foreground commands of a shell; empty at its prompt
	Unknown bool              `json:"unknown"` // herdr could not say what runs there
}

// ProjectSpaces lists project's open Spaces: its own and its jobs'.
func (k *Keeper) ProjectSpaces(ctx context.Context, projectID int64) ([]ProjectSpace, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.projectSpaces(ctx, projectID)
}

func (k *Keeper) projectSpaces(ctx context.Context, projectID int64) ([]ProjectSpace, error) {
	s, err := k.read(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the herdr session: %w", err)
	}
	agents := map[string]herdr.Agent{}
	for _, agent := range s.snapshot.Agents {
		agents[agent.PaneID] = agent
	}
	out := []ProjectSpace{}
	for _, space := range s.spaces {
		if space.ProjectID != projectID || (space.Kind != KindProject && space.Kind != KindJob) {
			continue
		}
		ws, _ := s.workspace(space.ID)
		view := ProjectSpace{ID: space.ID, Label: ws.Label, Kind: space.Kind, JobID: space.JobID, Panes: []SpacePane{}}
		for _, pane := range s.snapshot.Panes {
			if pane.WorkspaceID != space.ID {
				continue
			}
			entry := SpacePane{ID: pane.ID, Tab: s.tabLabel(pane.TabID), Running: []string{}}
			if agent, ok := agents[pane.ID]; ok {
				entry.Agent, entry.Status = agent.Name, agent.AgentStatus
				if entry.Agent == "" {
					entry.Agent = agent.Agent
				}
			} else {
				entry.Running, entry.Unknown = k.foreground(ctx, pane.ID)
			}
			view.Panes = append(view.Panes, entry)
		}
		out = append(out, view)
	}
	return out, nil
}

// foreground names what runs in a shell pane besides its shell.
func (k *Keeper) foreground(ctx context.Context, paneID string) (running []string, unknown bool) {
	info, err := k.opts.Herdr.PaneProcessInfo(ctx, paneID)
	if err != nil || info.ShellPID == 0 {
		return []string{}, true
	}
	running = []string{}
	for _, process := range info.ForegroundProcesses {
		if process.PID != info.ShellPID {
			running = append(running, filepath.Base(process.Name))
		}
	}
	return running, false
}

// SpaceClosed is what became of one Space CloseProjectSpaces looked at.
type SpaceClosed struct {
	Label string
	Err   error // nil: closed
}

// CloseProjectSpaces closes project's Spaces, its jobs' first. A Space that now holds a pane not in
// seen (what the human was shown) is left open.
func (k *Keeper) CloseProjectSpaces(ctx context.Context, projectID int64, seen map[string]bool) ([]SpaceClosed, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	spaces, err := k.projectSpaces(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var out []SpaceClosed
	for _, kind := range []Kind{KindJob, KindProject} {
		for _, space := range spaces {
			if space.Kind != kind {
				continue
			}
			out = append(out, SpaceClosed{Label: space.Label, Err: k.closeSeen(ctx, space, seen)})
		}
	}
	_, err = k.read(ctx) // OpenSpaces follows at once, not at the next pass
	return out, err
}

func (k *Keeper) closeSeen(ctx context.Context, space ProjectSpace, seen map[string]bool) error {
	for _, pane := range space.Panes {
		if !seen[pane.ID] {
			return fmt.Errorf("the tab %q was opened in it since: look again", pane.Tab)
		}
	}
	err := k.opts.Herdr.WorkspaceClose(ctx, space.ID)
	if herdr.IsNotFound(err) {
		return nil
	}
	return err
}
