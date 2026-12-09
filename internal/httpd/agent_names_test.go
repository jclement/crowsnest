package httpd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestAgentNames: an agent is named and unnamed; a bad agent or name is refused; a message to the
// orchestrator that mentions a name gets a note saying who that is, and one to anyone else does not.
func TestAgentNames(t *testing.T) {
	h := newHarness(t, harnessOptions{noAuth: true})
	if response := h.do(request(http.MethodPut, "/api/v1/agent-names/lead-crowsnest", `{"name":"Bob"}`)); response.Code != http.StatusOK {
		t.Fatalf("naming: %d %s", response.Code, response.Body)
	}
	response := h.do(request(http.MethodGet, "/api/v1/agent-names", ""))
	var body struct{ Data AgentNamesResponse }
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Data.Names["lead-crowsnest"] != "Bob" {
		t.Fatalf("names %s (%v)", response.Body, err)
	}
	for _, bad := range []string{`/api/v1/agent-names/somebody`, `/api/v1/agent-names/job-3`} {
		payload := `{"name":"Bob"}`
		if strings.HasSuffix(bad, "job-3") {
			payload = `{"name":"<b>"}`
		}
		if response := h.do(request(http.MethodPut, bad, payload)); response.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, response.Code)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	if got := h.server.withAgentNames(r, "orchestrator", "Ask Bob about the deploy"); !strings.Contains(got, `"Bob" is lead-crowsnest`) {
		t.Errorf("to the orchestrator: %q", got)
	}
	if got := h.server.withAgentNames(r, "lead-crowsnest", "Ask Bob about the deploy"); got != "Ask Bob about the deploy" {
		t.Errorf("to a lead: %q", got)
	}
	if response := h.do(request(http.MethodPut, "/api/v1/agent-names/lead-crowsnest", `{"name":""}`)); response.Code != http.StatusOK || strings.Contains(response.Body.String(), "Bob") {
		t.Errorf("unnaming: %d %s", response.Code, response.Body)
	}
}
