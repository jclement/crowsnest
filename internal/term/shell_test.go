// Tests for the plain shell's pane (shell.go): it is opened once in the home directory with no
// environment of crowsnest's, found again by its recorded id (so a reload reattaches), replaced
// when it is gone or when its id now names another pane (never attached to an agent's), and
// never replaced while herdr or the store merely fails to answer.

package term

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/jclement/crowsnest/internal/herdr/fake"
)

// errMissing is mapStore's not-found error (store.ErrNotFound in the real thing).
var errMissing = errors.New("not found")

func newPanes(f *fake.Fake, db *mapStore) *ShellPanes {
	return &ShellPanes{Herdr: f, Store: db, NotFound: errMissing, Home: "/home/me"}
}

// recorded is the pane id in db's record.
func recorded(t *testing.T, db *mapStore) string {
	t.Helper()
	db.mu.Lock()
	defer db.mu.Unlock()
	var record shellRecord
	if err := json.Unmarshal([]byte(db.values[ShellPaneKey]), &record); err != nil {
		t.Fatalf("record %q: %v", db.values[ShellPaneKey], err)
	}
	return record.Pane
}

// mapStore is a ShellStore in memory.
type mapStore struct {
	mu      sync.Mutex
	values  map[string]string
	fail    error // SetKV's error, when set
	getFail error // GetKV's error, when set
}

func (m *mapStore) GetKV(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getFail != nil {
		return "", m.getFail
	}
	value, ok := m.values[key]
	if !ok {
		return "", errMissing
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
	panes := newPanes(f, db)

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
	if got := recorded(t, db); got != first {
		t.Errorf("recorded pane %q, want %q", got, first)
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
	restarted := newPanes(f, db)
	if again, err := restarted.Pane(ctx); err != nil || again != first {
		t.Fatalf("after a restart = %q, %v; want %q", again, err, first)
	}
}

func TestShellPaneReplacedWhenGone(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	db := &mapStore{}
	panes := newPanes(f, db)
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
	if got := recorded(t, db); got != second {
		t.Errorf("kv not updated to the new pane: %q", got)
	}
}

func TestShellPaneNotReplacedWhileHerdrFails(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	db := &mapStore{}
	panes := newPanes(f, db)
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
	if recorded(t, db) != first {
		t.Error("the recorded pane was dropped while herdr was failing")
	}
}

func TestShellPaneUnrecordedStillServed(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	db := &mapStore{fail: errors.New("disk full")}
	panes := newPanes(f, db)
	got, err := panes.Pane(ctx)
	if got == "" || err == nil {
		t.Fatalf("= %q, %v; want the pane and the recording error", got, err)
	}
}

func TestShellPaneConcurrentOpensShareOnePane(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	panes := newPanes(f, &mapStore{})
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

// A pane id herdr gave to another pane (another workspace, another terminal, or an agent's) is
// never attached to: a fresh shell is opened and the other pane is left alone.
func TestShellPaneNeverAttachesToAReusedID(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	_, _, agentPane := f.AddWorkspace("job", "/src") // w1:p1, an agent's
	for name, record := range map[string]shellRecord{
		"another workspace": {Pane: agentPane, Workspace: "w9", Terminal: "term_fake_w1_p1"},
		"another terminal":  {Pane: agentPane, Workspace: "w1", Terminal: "term_old"},
		"unreadable":        {Pane: agentPane},
	} {
		t.Run(name, func(t *testing.T) {
			raw, _ := json.Marshal(record)
			db := &mapStore{values: map[string]string{ShellPaneKey: string(raw)}}
			got, err := newPanes(f, db).Pane(ctx)
			if err != nil || got == "" || got == agentPane {
				t.Fatalf("= %q, %v; want a fresh pane, not %s", got, err, agentPane)
			}
			if recorded(t, db) != got {
				t.Error("the fresh pane was not recorded")
			}
		})
	}

	// Everything matches, but crowsnest knows the pane as an agent's: still a fresh shell.
	pane, _ := f.PaneGet(ctx, agentPane)
	raw, _ := json.Marshal(shellRecord{Pane: agentPane, Workspace: pane.WorkspaceID, Terminal: pane.TerminalID})
	db := &mapStore{values: map[string]string{ShellPaneKey: string(raw)}}
	panes := newPanes(f, db)
	panes.AgentPane = func(_ context.Context, id string) (bool, error) { return id == agentPane, nil }
	if got, err := panes.Pane(ctx); err != nil || got == agentPane {
		t.Fatalf("agent's pane: = %q, %v; want a fresh pane", got, err)
	}
	// And when that cannot be told, nothing is opened.
	before, _ := f.WorkspaceList(ctx)
	db = &mapStore{values: map[string]string{ShellPaneKey: string(raw)}}
	panes = newPanes(f, db)
	panes.AgentPane = func(context.Context, string) (bool, error) { return false, errors.New("db busy") }
	if got, err := panes.Pane(ctx); !errors.Is(err, ErrNoShellPane) || got != "" {
		t.Fatalf("agent check failing: = %q, %v; want ErrNoShellPane", got, err)
	}
	if after, _ := f.WorkspaceList(ctx); len(after) != len(before) {
		t.Error("a workspace was opened while the agent check failed")
	}
}

// A store that fails to read (not "no such key") opens nothing: no trail of shells.
func TestShellPaneStoreReadErrorOpensNothing(t *testing.T) {
	ctx := context.Background()
	f := fake.New()
	db := &mapStore{getFail: errors.New("database is locked")}
	if got, err := newPanes(f, db).Pane(ctx); !errors.Is(err, ErrNoShellPane) || got != "" {
		t.Fatalf("= %q, %v; want ErrNoShellPane", got, err)
	}
	if workspaces, _ := f.WorkspaceList(ctx); len(workspaces) != 0 {
		t.Errorf("%d workspaces opened on a read error", len(workspaces))
	}
}
