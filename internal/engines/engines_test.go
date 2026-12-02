package engines

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

const manualPath = "../../docs/manual/reference/engines.md"

func TestManualEnginesReference(t *testing.T) {
	want := ManualMarkdown()
	if os.Getenv("UPDATE_MANUAL") == "1" {
		if err := os.WriteFile(manualPath, []byte(want), 0o644); err != nil { //nolint:gosec // a committed doc
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(manualPath)
	if err != nil || string(got) != want {
		t.Errorf("%s is out of date: run UPDATE_MANUAL=1 go test ./internal/engines -run Manual", manualPath)
	}
}

func TestEveryEngineListsTheSameRows(t *testing.T) {
	table := Table()
	if len(table) != len(IDs) {
		t.Fatalf("the table has %d engines, want %d", len(table), len(IDs))
	}
	for e, engine := range table {
		if engine.ID != IDs[e] {
			t.Errorf("engine %d is %s, want %s", e, engine.ID, IDs[e])
		}
		if len(engine.Capabilities) != len(order) {
			t.Fatalf("%s states every capability once: %d", engine.ID, len(engine.Capabilities))
		}
		for i, id := range order {
			if engine.Capabilities[i].ID != id {
				t.Errorf("%s row %d: %s, want %s", engine.ID, i, engine.Capabilities[i].ID, id)
			}
			if engine.Capabilities[i].Note == "" {
				t.Errorf("%s %s: every row says why", engine.ID, id)
			}
		}
	}
	if len(table[0].Without) != 0 {
		t.Errorf("Claude runs without nothing: %v", table[0].Without)
	}
	for _, engine := range table[1:] {
		for _, want := range []string{"Answer receipts", "Usage-limit detection", "Spinning detection"} {
			if !strings.Contains(strings.Join(engine.Without, "|"), want) {
				t.Errorf("%s's card must say it runs without %s: %v", engine.Name, want, engine.Without)
			}
		}
	}
	agy := table[2]
	// agy has no permission hook: its own prompt is read off the screen and answered from a card,
	// allow once or deny only, so the row is partial and says the widening answer stays in the
	// terminal.
	if approvals := agy.Capabilities[1]; approvals.ID != CapApprovals || !approvals.Partial || !strings.Contains(approvals.Note, "never offered or sent") {
		t.Errorf("agy's approvals row: %+v", approvals)
	}
	// An agy job reports by command, not MCP tools: the stop row says how, so nobody expects tools.
	if stop := agy.Capabilities[0]; !strings.Contains(stop.Note, "crowsnest job") || strings.Contains(agy.Summary, "MCP config") {
		t.Errorf("agy's stop row must say the job reports through `crowsnest job`: %s", stop.Note)
	}
}

func TestKnownEngines(t *testing.T) {
	for _, id := range []string{"claude", "codex", "agy"} {
		if !Known(id) {
			t.Errorf("%s is an engine", id)
		}
	}
	for _, id := range []string{"", "gemini", "Claude"} {
		if Known(id) {
			t.Errorf("%q is not an engine", id)
		}
	}
}

func TestAgyRescue(t *testing.T) {
	if RescueRefusal(Agy, RescueRestart) != "" {
		t.Error("an agy job restarts on its conversation (--conversation)")
	}
	for _, action := range []string{RescueCompact, RescueModel} {
		if RescueRefusal(Agy, action) == "" {
			t.Errorf("agy %s must be refused with a sentence", action)
		}
	}
}

func TestRescueRefusals(t *testing.T) {
	for _, action := range []string{RescueRestart, RescueCompact, RescueModel} {
		if RescueRefusal(Codex, action) == "" {
			t.Errorf("Codex %s must be refused with a sentence", action)
		}
		if RescueRefusal(Claude, action) != "" {
			t.Errorf("Claude %s is supported", action)
		}
	}
	for _, action := range []string{RescueInterrupt, RescueContinue, RescueNudge, RescueUnstick} {
		if RescueRefusal(Codex, action) != "" {
			t.Errorf("Codex %s works", action)
		}
	}
}

func TestCatalogReadsCodexModels(t *testing.T) {
	calls := 0
	catalog := &Catalog{
		LookPath: func(name string) (string, error) {
			if name == "codex" || name == "claude" {
				return "/bin/" + name, nil
			}
			return "", errors.New("not found")
		},
		Run: func(context.Context, string, ...string) ([]byte, error) {
			calls++
			return []byte(`{"models":[{"slug":"b","display_name":"B","visibility":"list","priority":2},{"slug":"hidden","visibility":"hide","priority":0},{"slug":"a","display_name":"A","visibility":"list","priority":1}]}`), nil
		},
	}
	table := catalog.Engines(context.Background())
	if len(table) != 3 || !table[0].Installed || !table[1].Installed || table[2].Installed {
		t.Fatalf("table = %+v", table)
	}
	models := table[1].Models
	if len(models) != 2 || models[0].ID != "a" || models[1].ID != "b" {
		t.Errorf("listed models by priority: %+v", models)
	}
	catalog.Engines(context.Background())
	if calls != 1 {
		t.Errorf("the model list is cached: %d calls", calls)
	}
}
