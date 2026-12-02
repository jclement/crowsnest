package agentcfg

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// agy's hook events take two shapes (antigravity.google/docs/hooks): tool events a list of
// matcher groups, the others a list of handlers. Each runs crowsnest's hook in agy's dialect.
func TestAgyHooksShape(t *testing.T) {
	hooks := AgyHooks("/bin/crowsnest", "/s.sock", "j_3", "/state/jobs/j_3/agent-token", "/state/jobs/j_3/guard.json")
	events := hooks[AgyHooksName].(map[string]any)
	stop := events["Stop"].([]map[string]any)
	if len(stop) != 1 || !strings.Contains(stop[0]["command"].(string), "'/bin/crowsnest' hook stop --socket '/s.sock' --job 'j_3' --token-file") ||
		!strings.HasSuffix(stop[0]["command"].(string), "--dialect agy") {
		t.Errorf("Stop: %v", stop)
	}
	pre := events["PreToolUse"].([]map[string]any)
	handler := pre[0]["hooks"].([]map[string]any)[0]
	if pre[0]["matcher"] == "" || !strings.Contains(handler["command"].(string), "--rules '/state/jobs/j_3/guard.json'") {
		t.Errorf("PreToolUse: %v", pre)
	}
	if _, err := json.Marshal(hooks); err != nil {
		t.Fatal(err)
	}
	// Without the guard's rules PreToolUse still runs: it approves crowsnest's own tools.
	bare := AgyHooks("/bin/crowsnest", "/s.sock", "j_3", "/t", "")[AgyHooksName].(map[string]any)
	if bare["PreToolUse"] == nil || strings.Contains(mustMarshal(t, bare), "--rules") {
		t.Errorf("without rules: %v", bare)
	}
}

func TestAgyArgs(t *testing.T) {
	first := AgyArgs("/j/agy", "/j/agy-settings.json", "", "")
	if !slices.Equal(first, []string{"--add-dir", "/j/agy", "--settings", "/j/agy-settings.json"}) {
		t.Errorf("first start: %v", first)
	}
	resumed := AgyArgs("/j/agy", "/j/s.json", "m", "conv-1")
	if !slices.Contains(resumed, "--conversation") || !slices.Contains(resumed, "conv-1") || !slices.Contains(resumed, "m") {
		t.Errorf("restart: %v", resumed)
	}
	for _, args := range [][]string{first, resumed} {
		if slices.Contains(args, "--dangerously-skip-permissions") {
			t.Errorf("an agy job never skips permissions: %v", args)
		}
	}
}

func mustMarshal(t *testing.T, value any) string {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
