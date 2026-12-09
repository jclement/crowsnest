// worktree.create for the fake: a workspace labelled and rooted at the "checkout" path, with the
// worktree recorded so tests can assert on the branch. No git is run; the path is whatever the
// caller asked for, or <cwd>/.worktrees/<branch>.

package fake

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jclement/crowsnest/internal/herdr"
)

// WorktreeCreate implements herdr.Client.
func (f *Fake) WorktreeCreate(ctx context.Context, params herdr.WorktreeCreateParams) (herdr.WorktreeCreated, error) {
	if err := f.takeFailure("worktree.create"); err != nil {
		return herdr.WorktreeCreated{}, err
	}
	path := params.Path
	if path == "" {
		path = filepath.Join(params.Cwd, ".worktrees", strings.ReplaceAll(params.Branch, "/", "-"))
	}
	f.mu.Lock()
	realGit := f.realGit
	f.mu.Unlock()
	if realGit {
		args := []string{"-C", params.Cwd, "worktree", "add", "-q", "-b", params.Branch, path}
		if params.Base != "" {
			args = append(args, params.Base)
		}
		if out, err := exec.CommandContext(ctx, "git", args...).CombinedOutput(); err != nil { //nolint:gosec // test fake
			return herdr.WorktreeCreated{}, &herdr.Error{Code: "worktree_failed", Message: strings.TrimSpace(string(out)), Method: "worktree.create"}
		}
	}
	f.mu.Lock()
	open := !f.repoWorkspaces
	for _, p := range f.panes {
		open = open || p.info.Cwd == params.Cwd
	}
	f.mu.Unlock()
	if !open {
		if _, err := f.WorkspaceCreate(ctx, herdr.WorkspaceCreateParams{Label: filepath.Base(params.Cwd), Cwd: params.Cwd}); err != nil {
			return herdr.WorktreeCreated{}, err
		}
	}
	created, err := f.WorkspaceCreate(ctx, herdr.WorkspaceCreateParams{Label: params.Label, Cwd: path})
	if err != nil {
		return herdr.WorktreeCreated{}, err
	}
	info := herdr.WorktreeInfo{Path: path, Branch: params.Branch, Label: params.Label}
	f.mu.Lock()
	f.workspaces[created.Workspace.ID].info.Worktree = &herdr.Worktree{RepoRoot: params.Cwd, CheckoutPath: path, IsLinked: true, RepoName: filepath.Base(params.Cwd), RepoKey: filepath.Join(params.Cwd, ".git")}
	f.worktrees = append(f.worktrees, params)
	created.Workspace = f.workspaces[created.Workspace.ID].info
	f.mu.Unlock()
	return herdr.WorktreeCreated{Workspace: created.Workspace, Tab: created.Tab, RootPane: created.RootPane, Worktree: info}, nil
}

// Worktrees returns every accepted worktree.create, in order.
func (f *Fake) Worktrees() []herdr.WorktreeCreateParams {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]herdr.WorktreeCreateParams(nil), f.worktrees...)
}

// RealGitWorktrees makes worktree.create run `git worktree add` and worktree.remove run `git
// worktree remove` (which refuses a dirty tree, as herdr does): landing tests then exercise
// real checkouts while everything else stays in memory.
func (f *Fake) RealGitWorktrees() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.realGit = true
}

// OpensRepoWorkspaces makes worktree.create do what real herdr does when no workspace is open on
// the repository: open one, named for its directory, before the worktree's. Off by default.
func (f *Fake) OpensRepoWorkspaces() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.repoWorkspaces = true
}

// WorktreeRemove implements herdr.Client: the workspace's worktree is removed (for real with
// RealGitWorktrees) and the workspace closed. A dirty tree is refused unless forced.
func (f *Fake) WorktreeRemove(ctx context.Context, params herdr.WorktreeRemoveParams) (herdr.WorktreeRemoved, error) {
	if err := f.takeFailure("worktree.remove"); err != nil {
		return herdr.WorktreeRemoved{}, err
	}
	f.mu.Lock()
	ws, ok := f.workspaces[params.WorkspaceID]
	if !ok || ws.info.Worktree == nil {
		f.mu.Unlock()
		return herdr.WorktreeRemoved{}, &herdr.Error{Code: "workspace_not_found", Message: "no worktree workspace " + params.WorkspaceID, Method: "worktree.remove"}
	}
	tree := *ws.info.Worktree
	realGit := f.realGit
	f.mu.Unlock()
	if realGit {
		args := []string{"-C", tree.RepoRoot, "worktree", "remove", tree.CheckoutPath}
		if params.Force {
			args = append(args, "--force")
		}
		if out, err := exec.CommandContext(ctx, "git", args...).CombinedOutput(); err != nil { //nolint:gosec // test fake
			return herdr.WorktreeRemoved{}, &herdr.Error{Code: "worktree_dirty", Message: strings.TrimSpace(string(out)), Method: "worktree.remove"}
		}
	}
	f.mu.Lock()
	f.removed = append(f.removed, params.WorkspaceID)
	f.closeWorkspaceLocked(params.WorkspaceID)
	f.mu.Unlock()
	f.emit(herdr.Event{Kind: "workspace_closed", WorkspaceID: params.WorkspaceID})
	return herdr.WorktreeRemoved{WorkspaceID: params.WorkspaceID, Worktree: herdr.WorktreeInfo{Path: tree.CheckoutPath}, Forced: params.Force}, nil
}

// WorktreeOpen implements herdr.Client: the checkout of the branch (or at the path) among the
// worktrees this fake created, opened as a workspace again. A branch no worktree.create made is
// herdr's not-found. With RealGitWorktrees the checkout must still exist on disk.
func (f *Fake) WorktreeOpen(ctx context.Context, params herdr.WorktreeOpenParams) (herdr.WorktreeOpened, error) {
	if err := f.takeFailure("worktree.open"); err != nil {
		return herdr.WorktreeOpened{}, err
	}
	f.mu.Lock()
	var made *herdr.WorktreeCreateParams
	for i := range f.worktrees {
		w := f.worktrees[i]
		path := w.Path
		if path == "" {
			path = filepath.Join(w.Cwd, ".worktrees", strings.ReplaceAll(w.Branch, "/", "-"))
		}
		if (params.Branch != "" && w.Branch == params.Branch) || (params.Path != "" && path == params.Path) {
			w.Path = path
			made = &w
		}
	}
	var already *workspace
	if made != nil {
		for _, id := range f.order {
			if ws := f.workspaces[id]; ws.info.Worktree != nil && ws.info.Worktree.CheckoutPath == made.Path {
				already = ws
			}
		}
	}
	f.opened = append(f.opened, params)
	f.mu.Unlock()
	if made == nil {
		return herdr.WorktreeOpened{}, &herdr.Error{Code: "worktree_not_found", Message: "no worktree for " + params.Branch + params.Path, Method: "worktree.open"}
	}
	info := herdr.WorktreeInfo{Path: made.Path, Branch: made.Branch, Label: params.Label}
	if already != nil {
		return herdr.WorktreeOpened{Workspace: already.info, Worktree: info, AlreadyOpen: true}, nil
	}
	if f.realGit {
		if out, err := exec.CommandContext(ctx, "git", "-C", made.Path, "rev-parse", "--git-dir").CombinedOutput(); err != nil { //nolint:gosec // test fake
			return herdr.WorktreeOpened{}, &herdr.Error{Code: "worktree_not_found", Message: strings.TrimSpace(string(out)), Method: "worktree.open"}
		}
	}
	created, err := f.WorkspaceCreate(ctx, herdr.WorkspaceCreateParams{Label: params.Label, Cwd: made.Path})
	if err != nil {
		return herdr.WorktreeOpened{}, err
	}
	f.mu.Lock()
	f.workspaces[created.Workspace.ID].info.Worktree = &herdr.Worktree{RepoRoot: made.Cwd, CheckoutPath: made.Path, IsLinked: true, RepoName: filepath.Base(made.Cwd), RepoKey: filepath.Join(made.Cwd, ".git")}
	ws := f.workspaces[created.Workspace.ID].info
	f.mu.Unlock()
	return herdr.WorktreeOpened{Workspace: ws, Worktree: info}, nil
}

// Opened lists every worktree.open asked, in order.
func (f *Fake) Opened() []herdr.WorktreeOpenParams {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]herdr.WorktreeOpenParams(nil), f.opened...)
}

// WorkspaceClose implements herdr.Client.
func (f *Fake) WorkspaceClose(_ context.Context, workspaceID string) error {
	if err := f.takeFailure("workspace.close"); err != nil {
		return err
	}
	f.mu.Lock()
	if _, ok := f.workspaces[workspaceID]; !ok {
		f.mu.Unlock()
		return &herdr.Error{Code: "workspace_not_found", Message: fmt.Sprintf("no workspace %s", workspaceID), Method: "workspace.close"}
	}
	f.closed = append(f.closed, workspaceID)
	f.closeWorkspaceLocked(workspaceID)
	f.mu.Unlock()
	f.emit(herdr.Event{Kind: "workspace_closed", WorkspaceID: workspaceID})
	return nil
}

// TabClose implements herdr.Client.
func (f *Fake) TabClose(_ context.Context, tabID string) error {
	if err := f.takeFailure("tab.close"); err != nil {
		return err
	}
	f.mu.Lock()
	t, ok := f.tabs[tabID]
	if !ok {
		f.mu.Unlock()
		return &herdr.Error{Code: "tab_not_found", Message: fmt.Sprintf("no tab %s", tabID), Method: "tab.close"}
	}
	for _, paneID := range t.panes {
		delete(f.panes, paneID)
	}
	delete(f.tabs, tabID)
	for _, ws := range f.workspaces {
		ws.tabs = slices.DeleteFunc(ws.tabs, func(id string) bool { return id == tabID })
	}
	f.revision++
	f.mu.Unlock()
	f.emit(herdr.Event{Kind: "tab_closed"})
	return nil
}

func (f *Fake) closeWorkspaceLocked(id string) {
	ws, ok := f.workspaces[id]
	if !ok {
		return
	}
	for _, tabID := range ws.tabs {
		if t, ok := f.tabs[tabID]; ok {
			for _, paneID := range t.panes {
				delete(f.panes, paneID)
			}
		}
		delete(f.tabs, tabID)
	}
	delete(f.workspaces, id)
	f.order = slices.DeleteFunc(f.order, func(w string) bool { return w == id })
	f.revision++
}

// Removed and Closed list the workspaces whose worktree was removed, and those closed.
func (f *Fake) Removed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.removed...)
}

// Closed lists the workspaces closed with workspace.close.
func (f *Fake) Closed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.closed...)
}
