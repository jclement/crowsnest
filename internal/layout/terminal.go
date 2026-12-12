// + Terminal (DESIGN.md 12.12, the j_125 plan's step 5): a shell tab in a Space's folder, opened
// through the keeper. A `terminal` tab crowsnest opened is reused only when nothing but its shell
// runs in its foreground; otherwise the next one is `terminal 2`, and so on. A tab crowsnest did
// not open is never reused, nothing is typed into it, and it gets no token: herdr gives
// workspace.create's env to the first pane only, and tab.create is given none.

package layout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jclement/crowsnest/internal/herdr"
)

const kvTerminals = KVPrefix + "terminals"

// ErrNoSpace is returned by OpenTerminal for a workspace that is not open.
var ErrNoSpace = errors.New("no such Space")

// terminalRecord is a shell tab crowsnest opened, with what proves it is still the same pane.
type terminalRecord struct {
	Workspace string `json:"workspace"`
	Tab       string `json:"tab"`
	Pane      string `json:"pane"`
	Terminal  string `json:"terminal,omitempty"` // herdr's terminal_id, when it gave one
}

// TerminalOpened is the shell tab + Terminal opened or reused.
type TerminalOpened struct {
	PaneID string
	TabID  string
	Label  string
	Reused bool
}

// OpenTerminal opens a shell tab in the workspace's folder, or reuses an idle one crowsnest opened
// there. agentPane reports whether crowsnest knows a pane as an agent's (it minted a token for
// it); such a pane is never reused. Nil: none is.
func (k *Keeper) OpenTerminal(ctx context.Context, workspaceID string, agentPane func(context.Context, string) (bool, error)) (TerminalOpened, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s, err := k.read(ctx)
	if err != nil {
		return TerminalOpened{}, fmt.Errorf("reading the herdr session: %w", err)
	}
	ws, open := s.workspace(workspaceID)
	if !open {
		return TerminalOpened{}, ErrNoSpace
	}
	records := k.terminals(ctx)
	kept := records[:0]
	for _, record := range records {
		if _, live := s.paneOf[record.Pane]; live {
			kept = append(kept, record) // a closed one is forgotten
		}
	}
	records = kept
	for _, record := range records {
		if record.Workspace == workspaceID && k.idleShell(ctx, s, record, agentPane) {
			return TerminalOpened{PaneID: record.Pane, TabID: record.Tab, Label: s.tabLabel(record.Tab), Reused: true}, nil
		}
	}
	label := s.nextTerminalLabel(workspaceID)
	tab, err := k.opts.Herdr.TabCreate(ctx, herdr.TabCreateParams{WorkspaceID: workspaceID, Label: label, Cwd: k.folderOf(s, ws), Env: k.opts.TerminalEnv})
	if err != nil {
		return TerminalOpened{}, fmt.Errorf("opening a terminal tab: %w", err)
	}
	records = append(records, terminalRecord{Workspace: workspaceID, Tab: tab.Tab.ID, Pane: tab.RootPane.ID, Terminal: tab.RootPane.TerminalID})
	if err := k.saveTerminals(ctx, records); err != nil {
		k.opts.Logger.Warn("recording a terminal tab crowsnest opened; it will not be reused", "err", err)
	}
	return TerminalOpened{PaneID: tab.RootPane.ID, TabID: tab.Tab.ID, Label: label}, nil
}

// idleShell reports whether a recorded terminal is still that pane, in that tab, with no agent in
// it and nothing but its shell in the foreground.
func (k *Keeper) idleShell(ctx context.Context, s *session, record terminalRecord, agentPane func(context.Context, string) (bool, error)) bool {
	pane, ok := s.paneOf[record.Pane]
	if !ok || pane.WorkspaceID != record.Workspace || pane.TabID != record.Tab || pane.TerminalID != record.Terminal || pane.Agent != "" {
		return false
	}
	if slices.ContainsFunc(s.snapshot.Agents, func(agent herdr.Agent) bool { return agent.PaneID == pane.ID }) {
		return false
	}
	if agentPane != nil {
		if agent, err := agentPane(ctx, pane.ID); err != nil || agent {
			return false
		}
	}
	info, err := k.opts.Herdr.PaneProcessInfo(ctx, pane.ID)
	if err != nil || info.ShellPID == 0 {
		return false
	}
	for _, process := range info.ForegroundProcesses {
		if process.PID != info.ShellPID {
			return false
		}
	}
	return true
}

// folderOf is the folder a Space's terminal starts in: its worktree's checkout, its project's
// folder, the home directory for Home (else the orchestrator's), else where its first pane is.
func (k *Keeper) folderOf(s *session, ws herdr.Workspace) string {
	if ws.Worktree != nil && ws.Worktree.CheckoutPath != "" {
		return ws.Worktree.CheckoutPath
	}
	for _, space := range s.spaces {
		if space.ID != ws.ID {
			continue
		}
		switch space.Kind {
		case KindProject:
			if project, ok := s.projects[space.ProjectID]; ok {
				return project.Dir
			}
		case KindOrchestrator:
			if k.opts.HomeDir != "" {
				return k.opts.HomeDir
			}
			if k.opts.OrchestratorDir != "" {
				return k.opts.OrchestratorDir
			}
		}
	}
	for _, pane := range s.snapshot.Panes {
		if pane.WorkspaceID == ws.ID {
			return pane.Cwd
		}
	}
	return ""
}

// nextTerminalLabel is "terminal", or the first "terminal N" no tab of the workspace has.
func (s *session) nextTerminalLabel(workspaceID string) string {
	used := map[string]bool{}
	for _, tab := range s.snapshot.Tabs {
		if tab.WorkspaceID == workspaceID {
			used[tab.Label] = true
		}
	}
	if !used[TabTerminal] {
		return TabTerminal
	}
	for n := 2; ; n++ {
		if label := TabTerminal + " " + strconv.Itoa(n); !used[label] {
			return label
		}
	}
}

func (s *session) tabLabel(tabID string) string {
	for _, tab := range s.snapshot.Tabs {
		if tab.ID == tabID {
			return tab.Label
		}
	}
	return ""
}

func (k *Keeper) terminals(ctx context.Context) []terminalRecord {
	raw, err := k.opts.Store.GetKV(ctx, kvTerminals)
	if err != nil || strings.TrimSpace(raw) == "" {
		return nil
	}
	var records []terminalRecord
	if err := json.Unmarshal([]byte(raw), &records); err != nil {
		k.opts.Logger.Warn("the record of crowsnest's terminal tabs cannot be read; starting it again", "err", err)
		return nil
	}
	return records
}

func (k *Keeper) saveTerminals(ctx context.Context, records []terminalRecord) error {
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return k.opts.Store.SetKV(ctx, kvTerminals, string(raw))
}

// TerminalTabs returns the pane ID for each terminal safe to offer for closing.
// Use the recorded identities, even if the user has renamed the tab.
func (k *Keeper) TerminalTabs(ctx context.Context, snapshot herdr.Snapshot) map[string]string {
	return closeableTerminals(snapshot, k.terminals(ctx))
}

func closeableTerminals(snapshot herdr.Snapshot, records []terminalRecord) map[string]string {
	counts := make(map[string]int)
	tabs := make(map[string]herdr.Tab)
	for _, tab := range snapshot.Tabs {
		counts[tab.WorkspaceID]++
		tabs[tab.ID] = tab
	}
	panes := make(map[string]herdr.Pane)
	paneCounts := make(map[string]int)
	for _, pane := range snapshot.Panes {
		panes[pane.ID] = pane
		paneCounts[pane.TabID]++
	}
	result := make(map[string]string)
	for _, record := range records {
		tab, ok := tabs[record.Tab]
		if !ok || tab.WorkspaceID != record.Workspace || counts[record.Workspace] < 2 || paneCounts[record.Tab] != 1 || tab.PaneCount > 1 {
			continue
		}
		pane, ok := panes[record.Pane]
		if !ok || pane.TabID != tab.ID || pane.WorkspaceID != record.Workspace || pane.TerminalID != record.Terminal || pane.Agent != "" {
			continue
		}
		result[tab.ID] = pane.ID
	}
	for _, agent := range snapshot.Agents {
		delete(result, agent.TabID)
		delete(result, panes[agent.PaneID].TabID)
	}
	return result
}

// CloseTerminal rechecks the exact tab and pane the human confirmed against
// a fresh snapshot under the same lock as OpenTerminal. A foreground command
// is expected when closing a dev server, but never close an agent's pane.
func (k *Keeper) CloseTerminal(ctx context.Context, tabID, paneID string, agentPane func(context.Context, string) (bool, error)) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	records := k.terminals(ctx)
	if agentPane != nil {
		agent, err := agentPane(ctx, paneID)
		if agent || err != nil {
			return false, err
		}
	}
	snapshot, err := k.opts.Herdr.Snapshot(ctx)
	if err != nil {
		return false, err
	}
	if paneID == "" || closeableTerminals(snapshot, records)[tabID] != paneID {
		return false, nil
	}
	if err := k.opts.Herdr.TabClose(ctx, tabID); err != nil {
		return false, err
	}
	kept := slices.DeleteFunc(records, func(r terminalRecord) bool { return r.Tab == tabID })
	if err := k.saveTerminals(ctx, kept); err != nil {
		k.opts.Logger.Warn("forgetting a closed terminal", "err", err)
	}
	return true, nil
}
