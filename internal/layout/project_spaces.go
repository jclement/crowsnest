// A project's own Spaces, for Close project (DESIGN.md 21.1.1): what runs in them, and closing
// them. Only Spaces crowsnest recorded as the project's or its jobs' are listed or closed; one the
// human opened by hand is neither. Closing a Space never removes a worktree or a branch.

package layout

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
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
	// Command tells one foreground command from another (commandKey); empty at the prompt.
	Command string `json:"-"`
}

const (
	paneReads       = 6           // panes asked at once what runs in them
	paneReadTimeout = time.Second // each; a pane that does not answer is Unknown
	// A Space is closed only on a reading of its shells this fresh, tried closeReads times.
	readingFresh = 2 * time.Second
	closeReads   = 3
)

// ProjectSpaces lists project's open Spaces, its jobs' first (the order they are closed in).
func (k *Keeper) ProjectSpaces(ctx context.Context, projectID int64) ([]ProjectSpace, error) {
	spaces, err := k.recordedSpaces(ctx, projectID)
	if err != nil {
		return nil, err
	}
	k.readPanes(ctx, spaces)
	return spaces, nil
}

// readPanes fills in what runs in the shells of spaces. It is called without the keeper's lock: a
// pane slow to answer must not hold up other projects.
func (k *Keeper) readPanes(ctx context.Context, spaces []ProjectSpace) {
	var wait sync.WaitGroup
	slots := make(chan struct{}, paneReads)
	for _, space := range spaces {
		for j := range space.Panes {
			pane := &space.Panes[j]
			if pane.Agent != "" {
				continue
			}
			wait.Add(1)
			go func() {
				defer wait.Done()
				slots <- struct{}{}
				defer func() { <-slots }()
				k.foreground(ctx, pane)
			}()
		}
	}
	wait.Wait()
}

// recordedSpaces is ProjectSpaces without what runs in the shells.
func (k *Keeper) recordedSpaces(ctx context.Context, projectID int64) ([]ProjectSpace, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.recordedSpacesLocked(ctx, projectID)
}

func (k *Keeper) recordedSpacesLocked(ctx context.Context, projectID int64) ([]ProjectSpace, error) {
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

// foreground reads what runs in a shell pane besides its shell.
func (k *Keeper) foreground(ctx context.Context, pane *SpacePane) {
	ctx, cancel := context.WithTimeout(ctx, paneReadTimeout)
	defer cancel()
	info, err := k.opts.Herdr.PaneProcessInfo(ctx, pane.ID)
	if err != nil || info.ShellPID == 0 {
		pane.Unknown = true
		return
	}
	for _, process := range info.ForegroundProcesses {
		if process.PID != info.ShellPID {
			pane.Running = append(pane.Running, filepath.Base(process.Name))
		}
	}
	pane.Command = commandKey(info)
}

// commandKey names the command in the foreground: its process group and that group's leader, which
// stay while its children come and go. A shell without job control runs commands in its own group;
// there it is the processes themselves.
func commandKey(info herdr.ProcessInfo) string {
	var pids []string
	leader := ""
	for _, process := range info.ForegroundProcesses {
		if process.PID == info.ShellPID {
			continue
		}
		pids = append(pids, fmt.Sprintf("%d %s", process.PID, process.Name))
		if process.PID == info.ForegroundGroup {
			leader = process.Name
		}
	}
	if len(pids) == 0 {
		return ""
	}
	if info.ForegroundGroup != 0 && info.ForegroundGroup != info.ShellPID {
		return fmt.Sprintf("group %d %s", info.ForegroundGroup, leader)
	}
	slices.Sort(pids)
	return strings.Join(pids, ", ")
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
	for i := range spaces {
		closed, err := k.closeFresh(ctx, projectID, spaces[i], confirmed)
		if err != nil {
			return out, err
		}
		if closed != nil {
			out = append(out, *closed)
		}
	}
	_, err = k.recordedSpaces(ctx, projectID) // OpenSpaces follows at once, not at the next pass
	return out, err
}

// closeFresh reads space's shells and closes it, again when the reading was old by then.
func (k *Keeper) closeFresh(ctx context.Context, projectID int64, space ProjectSpace, confirmed map[string]SpacePane) (*SpaceClosed, error) {
	for range closeReads {
		read := space
		read.Panes = slices.Clone(space.Panes)
		began := time.Now()
		k.readPanes(ctx, []ProjectSpace{read})
		closed, err := k.closeRead(ctx, projectID, read, began, confirmed)
		if !errors.Is(err, errOldReading) {
			return closed, err
		}
	}
	return &SpaceClosed{Label: space.Label, Err: errOldReading}, nil
}

var errOldReading = errors.New("herdr is too slow to say what runs in it right now: look again")

// closeRead closes read, a Space whose shells were read from began on (errOldReading: too long
// ago). It looks at the Space once more and
// closes it under the keeper's lock, so nothing crowsnest opens can land in between. nil: it was
// already gone, or is no longer the project's.
func (k *Keeper) closeRead(ctx context.Context, projectID int64, read ProjectSpace, began time.Time, confirmed map[string]SpacePane) (*SpaceClosed, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	spaces, err := k.recordedSpacesLocked(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if time.Since(began) > readingFresh {
		return nil, errOldReading
	}
	i := slices.IndexFunc(spaces, func(space ProjectSpace) bool { return space.ID == read.ID })
	if i < 0 {
		return nil, nil
	}
	shells := map[string]SpacePane{}
	for _, pane := range read.Panes {
		shells[pane.ID] = pane
	}
	closed := &SpaceClosed{Label: spaces[i].Label}
	for _, pane := range spaces[i].Panes {
		if pane.Agent == "" {
			shell, ok := shells[pane.ID]
			// A pane that is new, or whose agent left since, has not been read.
			pane.Running, pane.Command, pane.Unknown = shell.Running, shell.Command, shell.Unknown || !ok || shell.Agent != ""
		}
		if closed.Err = refuseUnseen(pane, confirmed); closed.Err != nil {
			return closed, nil
		}
	}
	if err := k.opts.Herdr.WorkspaceClose(ctx, read.ID); !herdr.IsNotFound(err) {
		closed.Err = err
	}
	return closed, nil
}

// refuseUnseen says why a pane may not be closed: it holds something the human was not shown.
func refuseUnseen(pane SpacePane, confirmed map[string]SpacePane) error {
	was, ok := confirmed[pane.ID]
	switch {
	case !ok:
		return fmt.Errorf("the tab %q was opened in it since: look again", pane.Tab)
	case pane.Agent != "" && pane.Agent != was.Agent:
		return fmt.Errorf("%s was started in the tab %q since: look again", pane.Agent, pane.Tab)
	case pane.Unknown && !was.Unknown:
		return fmt.Errorf("herdr cannot say what runs in the tab %q: look again", pane.Tab)
	case pane.Command != "" && pane.Command != was.Command:
		return fmt.Errorf("%s was started in the tab %q since: look again", pane.Running[0], pane.Tab)
	}
	return nil
}
