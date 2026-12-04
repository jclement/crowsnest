// Tests for GET /fleet, GET /agents/{target}/screen and POST /agents/{target}/keys against the
// fake herdr, including the screen-hash binding that protects dialog answers.

package httpd

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/fleet"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/herdr/fake"
)

const dialogScreen = "\x1b[1mBash command\x1b[22m\n\n   rm -rf dist\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel\n"

// herdrHarness is a no-auth harness backed by a fake with one blocked agent ("builder") and a
// plain shell pane.
func herdrHarness(t *testing.T) (*harness, *fake.Fake, string) {
	t.Helper()
	f := fake.New()
	_, _, agentPane := f.AddWorkspace("crowsnest", "/src")
	if err := f.AddAgent(agentPane, "builder", "claude", herdr.StatusBlocked, "sess-1"); err != nil {
		t.Fatal(err)
	}
	_, shellPane := f.AddTab("w1", "shell", "/src")
	if err := f.SetScreen(agentPane, fleet.StripANSI(dialogScreen), dialogScreen); err != nil {
		t.Fatal(err)
	}
	cache := fleet.New(fleet.Options{Client: f, Session: "crowsnest-test"})
	h := newHarness(t, harnessOptions{noAuth: true, herdr: f, fleet: cache})
	return h, f, shellPane
}

func decodeData[T any](t *testing.T, body []byte) T {
	t.Helper()
	var envelope struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("not a data envelope: %s", body)
	}
	return envelope.Data
}

func TestFleetEndpoint(t *testing.T) {
	h, _, _ := herdrHarness(t)
	response := h.do(request(http.MethodGet, "/api/v1/fleet", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("GET /fleet = %d %s", response.Code, response.Body)
	}
	got := decodeData[fleet.Fleet](t, response.Body.Bytes())
	if got.Session != "crowsnest-test" || len(got.Workspaces) != 1 || len(got.Agents) != 1 {
		t.Fatalf("fleet = %+v", got)
	}
	if agent := got.Agents[0]; agent.Name != "builder" || !agent.HasDialog || !agent.NeedsYou {
		t.Fatalf("agent = %+v", agent)
	}
}

func TestFleetEndpointWithoutHerdr(t *testing.T) {
	h := newHarness(t, harnessOptions{noAuth: true})
	response := h.do(request(http.MethodGet, "/api/v1/fleet", ""))
	if response.Code != http.StatusServiceUnavailable || decodeError(t, response).Code != codeUnavailable {
		t.Fatalf("GET /fleet without herdr = %d %s", response.Code, response.Body)
	}
}

func TestHerdrRoutesRequireAuth(t *testing.T) {
	f := fake.New()
	h := newHarness(t, harnessOptions{herdr: f, fleet: fleet.New(fleet.Options{Client: f})})
	for _, r := range []*http.Request{
		request(http.MethodGet, "/api/v1/fleet", ""),
		request(http.MethodGet, "/api/v1/agents/builder/screen", ""),
		request(http.MethodPost, "/api/v1/agents/builder/keys", `{"keys":["esc"]}`),
	} {
		if response := h.do(r); response.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session = %d", r.Method, r.URL.Path, response.Code)
		}
	}
}

func TestScreenEndpoint(t *testing.T) {
	h, _, shellPane := herdrHarness(t)
	response := h.do(request(http.MethodGet, "/api/v1/agents/builder/screen", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("GET screen = %d %s", response.Code, response.Body)
	}
	screen := decodeData[ScreenResponse](t, response.Body.Bytes())
	if screen.Name != "builder" || screen.Kind != "claude" || screen.Status != herdr.StatusBlocked || screen.PaneID != "w1:p1" {
		t.Fatalf("screen header = %+v", screen)
	}
	if !screen.Dialog.Present || len(screen.Dialog.Options) != 2 || screen.Hash != fleet.ScreenHash(screen.Text) {
		t.Fatalf("screen dialog/hash = %+v", screen)
	}
	if screen.ANSI != dialogScreen || screen.Text == screen.ANSI {
		t.Fatal("screen should carry both the ANSI and the plain text")
	}

	// A pane id that is not an agent still has a screen.
	response = h.do(request(http.MethodGet, "/api/v1/agents/"+shellPane+"/screen", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("GET plain pane screen = %d %s", response.Code, response.Body)
	}
	if plain := decodeData[ScreenResponse](t, response.Body.Bytes()); plain.Kind != "" || plain.Dialog.Present {
		t.Fatalf("plain pane screen = %+v", plain)
	}

	for target, want := range map[string]int{"nobody": http.StatusNotFound, "bad%20name": http.StatusBadRequest} {
		if response := h.do(request(http.MethodGet, "/api/v1/agents/"+target+"/screen", "")); response.Code != want {
			t.Errorf("GET /agents/%s/screen = %d, want %d", target, response.Code, want)
		}
	}
}

func keysBody(t *testing.T, keys []string, hash string) string {
	t.Helper()
	body, err := json.Marshal(KeysRequest{Keys: keys, ScreenHash: hash})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// TestHerdrErrorTextStaysInTheLog is R1 I2: herdr's own message (which can name paths) goes to
// the server log, and the client gets a sentence that says what to do.
func TestHerdrErrorTextStaysInTheLog(t *testing.T) {
	for _, failure := range []*herdr.Error{
		{Code: herdr.CodeInvalidRequest, Message: "bad key in /Users/someone/secret/thing"},
		{Code: "agent_exploded", Message: "socket /Users/someone/.config/herdr/x failed"},
	} {
		h, f, _ := herdrHarness(t)
		f.FailNext("agent.send_keys", failure)
		response := h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, []string{"esc"}, "")))
		if response.Code < 400 || strings.Contains(response.Body.String(), "/Users/someone") {
			t.Fatalf("%s: %d %s", failure.Code, response.Code, response.Body)
		}
		if !strings.Contains(h.logs.String(), "/Users/someone") {
			t.Fatalf("%s: the detail was not logged: %s", failure.Code, h.logs.String())
		}
	}
}

func TestKeysBoundToScreenHash(t *testing.T) {
	h, f, _ := herdrHarness(t)
	screen := decodeData[ScreenResponse](t, h.do(request(http.MethodGet, "/api/v1/agents/builder/screen", "")).Body.Bytes())

	// The screen changes after it was shown: the press is refused and nothing is sent.
	if err := f.SetScreen("w1:p1", "something else entirely", ""); err != nil {
		t.Fatal(err)
	}
	response := h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, []string{"1"}, screen.Hash)))
	if response.Code != http.StatusConflict || decodeError(t, response).Code != codeConflict {
		t.Fatalf("stale press = %d %s", response.Code, response.Body)
	}
	if len(f.SentKeys()) != 0 {
		t.Fatalf("keys were sent despite the conflict: %+v", f.SentKeys())
	}

	// Against the current screen it goes through.
	current := decodeData[ScreenResponse](t, h.do(request(http.MethodGet, "/api/v1/agents/builder/screen", "")).Body.Bytes())
	response = h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, []string{"1"}, current.Hash)))
	if response.Code != http.StatusOK {
		t.Fatalf("fresh press = %d %s", response.Code, response.Body)
	}
	sent := f.SentKeys()
	if len(sent) != 1 || sent[0].PaneID != "w1:p1" || sent[0].Keys[0] != "1" {
		t.Fatalf("sent = %+v", sent)
	}
}

// An answer to a dialog says whether the dialog went: false while the same options are still on
// screen after the settle time, true once the screen moves on.
func TestKeysReportWhetherTheDialogWent(t *testing.T) {
	h, f, _ := herdrHarness(t)
	screen := decodeData[ScreenResponse](t, h.do(request(http.MethodGet, "/api/v1/agents/builder/screen", "")).Body.Bytes())
	if !screen.Dialog.Present {
		t.Fatal("the harness screen should show a dialog")
	}
	response := h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, []string{"1"}, screen.Hash)))
	stuck := decodeData[KeysResponse](t, response.Body.Bytes())
	if response.Code != http.StatusOK || stuck.DialogGone == nil || *stuck.DialogGone {
		t.Fatalf("an unanswered dialog: %d %s", response.Code, response.Body)
	}

	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = f.SetScreen("w1:p1", "❯ working on it", "")
	}()
	response = h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, []string{"1"}, screen.Hash)))
	gone := decodeData[KeysResponse](t, response.Body.Bytes())
	if response.Code != http.StatusOK || gone.DialogGone == nil || !*gone.DialogGone {
		t.Fatalf("an answered dialog: %d %s", response.Code, response.Body)
	}
}

// agyPermissionScreen is agy 1.5.21's own permission prompt (fleet's fixture, invented text).
const agyPermissionScreen = "Create file\n──────────────────────────────\n\n/home/example/notes.txt  +1\n  1  +  hi\nReason: outside workspace\n\n" +
	"Allow creation of this file?\n> 1. Yes, allow creation\n  2. Yes, and always allow non-workspace access\n  3. No, deny creation\n\n" +
	"  ↑/↓ Navigate · f full diff\nesc to cancel                                  auto · Gemini 4 Neon · high\n"

// agy's prompt takes from the browser only allow once ("1"), deny ("3") and esc: never the option
// that widens agy's permissions, by its digit or by moving the cursor onto it, and nothing at all
// when the screen was not read surely.
func TestKeysToAgyPromptOnlySafeAnswers(t *testing.T) {
	h, f, _ := herdrHarness(t)
	if err := f.SetScreen("w1:p1", agyPermissionScreen, ""); err != nil {
		t.Fatal(err)
	}
	screen := decodeData[ScreenResponse](t, h.do(request(http.MethodGet, "/api/v1/agents/builder/screen", "")).Body.Bytes())
	if screen.Dialog.Agy == nil || len(screen.Dialog.Options) != 2 {
		t.Fatalf("dialog = %+v", screen.Dialog)
	}
	for _, keys := range [][]string{{"2"}, {"down", "Enter"}, {"up", "up", "Enter"}, {"Enter"}, {"1", "2"}} {
		response := h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, keys, screen.Hash)))
		if response.Code != http.StatusForbidden || decodeError(t, response).Code != codeForbidden {
			t.Fatalf("keys %v = %d %s", keys, response.Code, response.Body)
		}
	}
	if len(f.SentKeys()) != 0 {
		t.Fatalf("refused keys were sent: %+v", f.SentKeys())
	}
	for _, keys := range [][]string{{"1"}, {"3"}, {"esc"}} {
		response := h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, keys, screen.Hash)))
		if response.Code != http.StatusOK {
			t.Fatalf("keys %v = %d %s", keys, response.Code, response.Body)
		}
	}
	if len(f.SentKeys()) != 3 {
		t.Fatalf("sent = %+v", f.SentKeys())
	}

	// A screen with no single cursor is not answered at all.
	unsure := strings.Replace(agyPermissionScreen, "> 1.", "  1.", 1)
	if err := f.SetScreen("w1:p1", unsure, ""); err != nil {
		t.Fatal(err)
	}
	screen = decodeData[ScreenResponse](t, h.do(request(http.MethodGet, "/api/v1/agents/builder/screen", "")).Body.Bytes())
	response := h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, []string{"1"}, screen.Hash)))
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "terminal") {
		t.Fatalf("unsure screen = %d %s", response.Code, response.Body)
	}
}

// An agent herdr detected but did not start by name (a Claude started by hand) refuses
// agent.send_keys with agent_not_ready; the press must still reach its pane (M9 real-herdr e2e).
func TestKeysFallBackToThePaneForAnAgentHerdrDidNotStart(t *testing.T) {
	h, f, _ := herdrHarness(t)
	screen := decodeData[ScreenResponse](t, h.do(request(http.MethodGet, "/api/v1/agents/builder/screen", "")).Body.Bytes())
	f.FailNext("agent.send_keys", herdr.ErrAgentNotReady)
	response := h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, []string{"3"}, screen.Hash)))
	if response.Code != http.StatusOK {
		t.Fatalf("press = %d %s", response.Code, response.Body)
	}
	sent := f.SentKeys()
	if len(sent) != 1 || sent[0].PaneID != "w1:p1" || sent[0].Keys[0] != "3" {
		t.Fatalf("sent = %+v", sent)
	}
	// Any other refusal is still an error, and nothing is sent twice.
	f.FailNext("agent.send_keys", herdr.ErrAgentBlocked)
	response = h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, []string{"3"}, screen.Hash)))
	if response.Code == http.StatusOK || len(f.SentKeys()) != 1 {
		t.Fatalf("blocked press = %d, sent %+v", response.Code, f.SentKeys())
	}
}

func TestKeysValidation(t *testing.T) {
	h, f, shellPane := herdrHarness(t)
	cases := []struct {
		name string
		body string
		want int
	}{
		{"not json", `keys=1`, http.StatusBadRequest},
		{"no keys", `{"keys":[],"screen_hash":"x"}`, http.StatusBadRequest},
		{"too many", keysBody(t, make([]string, 17), "x"), http.StatusBadRequest},
		{"control character", keysBody(t, []string{"a\nb"}, "x"), http.StatusBadRequest},
		// R1 I3: only letters, digits and a short list of named keys.
		{"a word", keysBody(t, []string{"rm"}, "x"), http.StatusBadRequest},
		{"ctrl+d", keysBody(t, []string{"ctrl+d"}, "x"), http.StatusBadRequest},
		{"punctuation", keysBody(t, []string{";"}, "x"), http.StatusBadRequest},
		{"an unknown name", keysBody(t, []string{"f13"}, "x"), http.StatusBadRequest},
		{"digit without a hash", keysBody(t, []string{"1"}, ""), http.StatusBadRequest},
		{"esc without a hash", keysBody(t, []string{"esc"}, ""), http.StatusOK},
		{"ctrl+c without a hash", keysBody(t, []string{"ctrl+c"}, ""), http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := h.do(request(http.MethodPost, "/api/v1/agents/builder/keys", tc.body))
			if response.Code != tc.want {
				t.Fatalf("= %d %s, want %d", response.Code, response.Body, tc.want)
			}
		})
	}
	if got := len(f.SentKeys()); got != 2 {
		t.Fatalf("%d key sends, want 2 (the interrupts)", got)
	}

	// Keys to a plain pane go through pane.send_keys.
	shellScreen := decodeData[ScreenResponse](t, h.do(request(http.MethodGet, "/api/v1/agents/"+shellPane+"/screen", "")).Body.Bytes())
	if response := h.do(request(http.MethodPost, "/api/v1/agents/"+shellPane+"/keys", keysBody(t, []string{"q"}, shellScreen.Hash))); response.Code != http.StatusOK {
		t.Fatalf("keys to a plain pane = %d %s", response.Code, response.Body)
	}
}

func TestAllowedKeys(t *testing.T) {
	for _, key := range []string{"1", "9", "a", "Z", "Enter", "esc", "ESCAPE", "tab", "space", "backspace", "up", "down", "left", "right", "ctrl+c", "Ctrl+C"} {
		if !allowedKey(key) {
			t.Errorf("%q refused", key)
		}
	}
	for _, key := range []string{"", "10", "ab", "ctrl+d", "ctrl+z", "alt+f4", "!", " ", "é", "enter\n"} {
		if allowedKey(key) {
			t.Errorf("%q allowed", key)
		}
	}
}

func TestKeysRequireOriginHeader(t *testing.T) {
	h, f, _ := herdrHarness(t)
	r := request(http.MethodPost, "/api/v1/agents/builder/keys", keysBody(t, []string{"esc"}, ""))
	r.Header.Del("X-Crowsnest")
	if response := h.do(r); response.Code != http.StatusForbidden {
		t.Fatalf("POST without X-Crowsnest = %d", response.Code)
	}
	if len(f.SentKeys()) != 0 {
		t.Fatal("a cross-site POST must not reach herdr")
	}
}

func TestMeReportsHerdr(t *testing.T) {
	h, _, _ := herdrHarness(t)
	me := decodeData[MeResponse](t, h.do(request(http.MethodGet, "/api/v1/auth/me", "")).Body.Bytes())
	if me.Features.Session != "crowsnest-test" || me.Features.HerdrVersion != "0.9.5-test" {
		t.Fatalf("me = %+v", me)
	}
}

func TestFleetEventsReachSSE(t *testing.T) {
	f := fake.New()
	_, _, pane := f.AddWorkspace("crowsnest", "/src")
	_ = f.AddAgent(pane, "builder", "claude", herdr.StatusIdle, "")
	h := newHarness(t, harnessOptions{noAuth: true, herdr: f})
	cache := fleet.New(fleet.Options{Client: f, Hub: h.hub, Debounce: 5 * time.Millisecond, Poll: time.Hour})
	sub := h.hub.Subscribe(8)
	defer sub.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go cache.Run(ctx)
	select {
	case event := <-sub.Events():
		if event.Type != fleet.EventType {
			t.Fatalf("first hub event = %q", event.Type)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no fleet event on the hub")
	}
}

// End agent ends a free-standing agent (its pane goes back to a shell) and refuses the
// orchestrator and a lead, whose owners would only start them again.
func TestEndAgent(t *testing.T) {
	f := fake.New()
	_, _, stray := f.AddWorkspace("scratch", "/src")
	if err := f.AddAgent(stray, "scratchpad", "claude", herdr.StatusIdle, ""); err != nil {
		t.Fatal(err)
	}
	_, leadPane := f.AddTab("w1", "lead", "/src")
	if err := f.AddAgent(leadPane, "lead-infra", "claude", herdr.StatusIdle, ""); err != nil {
		t.Fatal(err)
	}
	_, orchPane := f.AddTab("w1", "orch", "/src")
	if err := f.AddAgent(orchPane, "orchestrator", "claude", herdr.StatusIdle, ""); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, harnessOptions{noAuth: true, herdr: f, fleet: fleet.New(fleet.Options{Client: f})})

	for _, name := range []string{"lead-infra", "orchestrator"} {
		if response := h.do(request(http.MethodPost, "/api/v1/agents/"+name+"/end", "")); response.Code != http.StatusConflict {
			t.Fatalf("end %s = %d %s, want 409", name, response.Code, response.Body)
		}
	}
	response := h.do(request(http.MethodPost, "/api/v1/agents/scratchpad/end", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("end scratchpad = %d %s", response.Code, response.Body)
	}
	if _, err := f.AgentGet(context.Background(), "scratchpad"); !herdr.IsNotFound(err) {
		t.Fatalf("scratchpad still there after end: %v", err)
	}
	// The pane is a shell now: nothing to end.
	if response := h.do(request(http.MethodPost, "/api/v1/agents/"+stray+"/end", "")); response.Code != http.StatusConflict {
		t.Fatalf("end a shell = %d %s, want 409", response.Code, response.Body)
	}
}
