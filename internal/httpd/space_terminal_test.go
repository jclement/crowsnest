package httpd

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestSpaceTerminal: + Terminal answers with the tab it opened, refuses an odd id and a closed
// Space, and is a change like any other (Origin and X-Crowsnest).
func TestSpaceTerminal(t *testing.T) {
	var asked []string
	h := newHarness(t, harnessOptions{noAuth: true, spaceTerminal: func(_ context.Context, id string) (SpaceTerminal, error) {
		asked = append(asked, id)
		if id == "w9" {
			return SpaceTerminal{}, ErrNoSpace
		}
		return SpaceTerminal{PaneID: id + ":p4", TabID: id + ":t4", Label: "terminal 2"}, nil
	}})
	response := h.do(request(http.MethodPost, "/api/v1/spaces/w2/terminal", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct{ Data SpaceTerminal }
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Data.TabID != "w2:t4" || body.Data.Label != "terminal 2" {
		t.Errorf("answer %s (%v)", response.Body, err)
	}
	if response := h.do(request(http.MethodPost, "/api/v1/spaces/w9/terminal", "")); response.Code != http.StatusNotFound {
		t.Errorf("a closed Space: %d", response.Code)
	}
	if response := h.do(request(http.MethodPost, "/api/v1/spaces/w%20;rm/terminal", "")); response.Code != http.StatusBadRequest {
		t.Errorf("an odd id: %d", response.Code)
	}
	cross := request(http.MethodPost, "/api/v1/spaces/w2/terminal", "")
	cross.Header.Del("X-Crowsnest")
	if response := h.do(cross); response.Code != http.StatusForbidden {
		t.Errorf("without X-Crowsnest: %d", response.Code)
	}
	if strings.Join(asked, ",") != "w2,w9" {
		t.Errorf("asked for %v", asked)
	}
	none := newHarness(t, harnessOptions{noAuth: true})
	if response := none.do(request(http.MethodPost, "/api/v1/spaces/w2/terminal", "")); response.Code != http.StatusServiceUnavailable {
		t.Errorf("without SpaceTerminal: %d", response.Code)
	}
}

func TestCloseTerminal(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	calls := 0
	h.server.deps.CloseTerminal = func(_ context.Context, tab, pane string) (bool, error) {
		calls++
		return tab == "w3:t1" && pane == "w3:p1", nil
	}
	const path = "/api/v1/tabs/w3%3At1/close"
	const body = `{"pane_id":"w3:p1"}`
	if got := h.do(request("POST", path, body)); got.Code != 401 {
		t.Fatalf("anonymous %d", got.Code)
	}
	login := h.login()
	cross := withCookie(request("POST", path, body), login)
	cross.Header.Del("X-Crowsnest")
	if got := h.do(cross); got.Code != 403 {
		t.Fatalf("missing header %d", got.Code)
	}
	if got := h.do(withCookie(request("POST", path, "{}"), login)); got.Code != 400 || calls != 0 {
		t.Fatalf("invalid input %d, %d calls", got.Code, calls)
	}
	if got := h.do(withCookie(request("POST", path, `{"pane_id":"w3:p4"}`), login)); got.Code != 409 {
		t.Fatalf("stale tab %d", got.Code)
	}
	if got := h.do(withCookie(request("POST", path, body), login)); got.Code != 204 || calls != 2 {
		t.Fatalf("close %d: %s", got.Code, got.Body)
	}
}
