// A project's own Spaces, for Close project (DESIGN.md 21.1.1): what runs in them, and closing
// them. Only Spaces crowsnest recorded as the project's or its jobs' are listed or closed; one the
// human opened by hand is neither. Closing a Space never removes a worktree or a branch.

package layout

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"time"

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

const (
	paneReads       = 6               // panes asked at once what runs in them
	paneReadTimeout = 3 * time.Second // each; a pane that does not answer is Unknown
)

// ProjectSpaces lists project's open Spaces, its jobs' first (the order they are closed in).
func (k *Keeper) ProjectSpaces(ctx context.Context, projectID int64) ([]ProjectSpace, error) {
	spaces, err := k.recordedSpaces(ctx, projectID)
	if err != nil {
		return nil, err
	}
	// Outside the keeper's lock: a pane slow to answer must not hold up other projects.
	var wait sync.WaitGroup
	slots := make(chan struct{}, paneReads)
	for i := range spaces {
		for j := range spaces[i].Panes {
			pane := &spaces[i].Panes[j]
			if pane.Agent != "" {
				continue
			}
			wait.Add(1)
			go func() {
				defer wait.Done()
				slots <- struct{}{}
				defer func() { <-slots }()
				pane.Running, pane.Unknown = k.foreground(ctx, pane.ID)
			}()
		}
	}
	wait.Wait()
	return spaces, nil
}

// recordedSpaces is ProjectSpaces without what runs in the shells.
func (k *Keeper) recordedSpaces(ctx context.Context, projectID int64) ([]ProjectSpace, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s, err := k.read(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the herdr session: %w", err)
	}
	agents := map[string]string{}
	status := map[string]herdr.AgentStatus{}
	for _, agent := range s.snapshot.Agents {
		agents[agent.PaneID], status[agent.PaneID] = cmp.Or(agent.Name, agent.Agent), agent.AgentStatus
	}
	out := []ProjectSpace{}
	for _, kind := range []Kind{KindJob, KindProject} {
		for _, space := range s.spaces {
			if space.ProjectID != projectID || space.Kind != kind {
				continue
			}
			ws, _ := s.workspace(space.ID)
			view := ProjectSpace{ID: space.ID, Label: ws.Label, Kind: space.Kind, JobID: space.JobID, Panes: []SpacePane{}}
			for _, pane := range s.snapshot.Panes {
				if pane.WorkspaceID == space.ID {
					view.Panes = append(view.Panes, SpacePane{ID: pane.ID, Tab: s.tabLabel(pane.TabID), Agent: agents[pane.ID], Status: status[pane.ID], Running: []string{}})
				}
			}
			out = append(out, view)
		}
	}
	return out, nil
}

// foreground names what runs in a shell pane besides its shell.
func (k *Keeper) foreground(ctx context.Context, paneID string) (running []string, unknown bool) {
	ctx, cancel := context.WithTimeout(ctx, paneReadTimeout)
	defer cancel()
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

// CloseProjectSpaces closes project's Spaces, its jobs' first. Each is read again just before: one
// that holds anything not in shown (what the human confirmed) is left open. Agents and commands
// that ended since are fine.
func (k *Keeper) CloseProjectSpaces(ctx context.Context, projectID int64, shown []ProjectSpace) ([]SpaceClosed, error) {
	confirmed := map[string]SpacePane{}
	for _, space := range shown {
		for _, pane := range space.Panes {
			confirmed[pane.ID] = pane
		}
	}
	spaces, err := k.recordedSpaces(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var out []SpaceClosed
	for _, listed := range spaces {
		now, err := k.ProjectSpaces(ctx, projectID)
		if err != nil {
			return out, err
		}
		for _, space := range now {
			if space.ID == listed.ID {
				out = append(out, SpaceClosed{Label: space.Label, Err: k.closeConfirmed(ctx, space, confirmed)})
			}
		}
	}
	_, err = k.recordedSpaces(ctx, projectID) // OpenSpaces follows at once, not at the next pass
	return out, err
}

func (k *Keeper) closeConfirmed(ctx context.Context, space ProjectSpace, confirmed map[string]SpacePane) error {
	for _, pane := range space.Panes {
		was, ok := confirmed[pane.ID]
		switch {
		case !ok:
			return fmt.Errorf("the tab %q was opened in it since: look again", pane.Tab)
		case pane.Agent != "" && pane.Agent != was.Agent:
			return fmt.Errorf("%s was started in the tab %q since: look again", pane.Agent, pane.Tab)
		case pane.Unknown && !was.Unknown:
			return fmt.Errorf("herdr cannot say what runs in the tab %q: look again", pane.Tab)
		}
		for _, command := range pane.Running {
			if !slices.Contains(was.Running, command) {
				return fmt.Errorf("%s was started in the tab %q since: look again", command, pane.Tab)
			}
		}
	}
	err := k.opts.Herdr.WorkspaceClose(ctx, space.ID)
	if herdr.IsNotFound(err) {
		return nil
	}
	return err
}
