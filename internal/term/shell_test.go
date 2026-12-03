// Tests for the plain shell's pane (shell.go): it is opened once in the home directory with no
// environment of crowsnest's, found again by its recorded id (so a reload reattaches), replaced
// when it is gone, and never replaced while herdr merely fails to answer.

package term

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jclement/crowsnest/internal/herdr/fake"
)

// mapStore is a ShellStore in memory.
type mapStore struct {
	mu     sync.Mutex
	values map[string]string
	fail   error // SetKV's error, when set
}

func (m *mapStore) GetKV(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	value, ok := m.values[key]
	if !ok {
		return "", errors.New("not found")
	}
	return value, nil
}

func (m *mapStore) SetKV(_ context.Context, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	if m.values == nil {
		m.values = map[string]string{}
	}
	m.values[key] = value
	return nil
}

func TestShellPaneOpensOnceInHomeWithNoEnv(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	f.AddWorkspace("orchestrator", "/src") // w1:p1, someone else's
	db := &mapStore{}
	panes := &ShellPanes{Herdr: f, Store: db, Home: "/home/me"}

	first, err := panes.Pane(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first == "w1:p1" {
		t.Fatal("the shell took over an existing pane")
	}
	pane, err := f.PaneGet(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	if pane.Cwd != "/home/me" {
		t.Errorf("shell opened in %q, want the home directory", pane.Cwd)
	}
	if env := f.PaneEnv(first); len(env) != 0 {
		t.Errorf("the shell pane was given an environment: %v", env)
	}
	workspaces, _ := f.WorkspaceList(ctx)
	if got := workspaces[len(workspaces)-1].Label; got != ShellWorkspaceLabel {
		t.Errorf("workspace label %q, want %q", got, ShellWorkspaceLabel)
	}
	if db.values[ShellPaneKey] != first {
		t.Errorf("kv %s = %q, want %q", ShellPaneKey, db.values[ShellPaneKey], first)
	}

	// A reload: the same shell, and no new workspace.
	again, err := panes.Pane(ctx)
	if err != nil || again != first {
		t.Fatalf("second open = %q, %v; want %q", again, err, first)
	}
	if after, _ := f.WorkspaceList(ctx); len(after) != len(workspaces) {
		t.Errorf("a second open made a workspace: %d, then %d", len(workspaces), len(after))
	}
	// So does a fresh ShellPanes (a crowsnest restart): the id is in the store.
	restarted := &ShellPanes{Herdr: f, Store: db, Home: "/home/me"}
	if again, err := restarted.Pane(ctx); err != nil || again != first {
		t.Fatalf("after a restart = %q, %v; want %q", again, err, first)
	}
}

func TestShellPaneReplacedWhenGone(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	db := &mapStore{}
	panes := &ShellPanes{Herdr: f, Store: db, Home: "/home/me"}
	first, err := panes.Pane(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pane, _ := f.PaneGet(ctx, first)
	if err := f.WorkspaceClose(ctx, pane.WorkspaceID); err != nil { // the user typed exit
		t.Fatal(err)
	}
	second, err := panes.Pane(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatal("reused a pane herdr no longer has")
	}
	if db.values[ShellPaneKey] != second {
		t.Errorf("kv not updated to the new pane: %q", db.values[ShellPaneKey])
	}
}

func TestShellPaneNotReplacedWhileHerdrFails(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	db := &mapStore{}
	panes := &ShellPanes{Herdr: f, Store: db, Home: "/home/me"}
	first, err := panes.Pane(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := f.WorkspaceList(ctx)
	f.FailNext("pane.get", errors.New("connection refused"))
	if got, err := panes.Pane(ctx); !errors.Is(err, ErrNoShellPane) || got != "" {
		t.Fatalf("with herdr failing = %q, %v; want ErrNoShellPane", got, err)
	}
	if after, _ := f.WorkspaceList(ctx); len(after) != len(before) {
		t.Error("a workspace was opened while herdr was failing")
	}
	if db.values[ShellPaneKey] != first {
		t.Error("the recorded pane was dropped while herdr was failing")
	}
}

func TestShellPaneUnrecordedStillServed(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	db := &mapStore{fail: errors.New("disk full")}
	panes := &ShellPanes{Herdr: f, Store: db, Home: "/home/me"}
	got, err := panes.Pane(ctx)
	if got == "" || err == nil {
		t.Fatalf("= %q, %v; want the pane and the recording error", got, err)
	}
}

func TestShellPaneConcurrentOpensShareOnePane(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	panes := &ShellPanes{Herdr: f, Store: &mapStore{}, Home: "/home/me"}
	const n = 8
	got := make([]string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], _ = panes.Pane(ctx)
		}()
	}
	wg.Wait()
	for _, id := range got {
		if id != got[0] || id == "" {
			t.Fatalf("concurrent opens got %v, want one pane", got)
		}
	}
	if workspaces, _ := f.WorkspaceList(ctx); len(workspaces) != 1 {
		t.Errorf("%d workspaces, want 1", len(workspaces))
	}
}
