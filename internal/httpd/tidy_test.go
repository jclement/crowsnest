package httpd

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestTidyRoutes(t *testing.T) {
	h, _, _, cookie := jobHarness(t)
	for _, r := range []*http.Request{request(http.MethodGet, "/api/v1/tidy", ""), request(http.MethodPost, "/api/v1/tidy", `{}`)} {
		if response := h.do(r); response.Code != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", r.Method, response.Code)
		}
	}
	response := h.do(withCookie(request(http.MethodGet, "/api/v1/tidy?project=unfiled", ""), cookie))
	var view struct {
		Data struct {
			Safe []any `json:"safe"`
			Work []any `json:"work"`
		}
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &view) != nil || view.Data.Safe == nil || view.Data.Work == nil {
		t.Fatalf("tidy: %d %s", response.Code, response.Body)
	}
	for body, want := range map[string]int{
		`{"action":"remove","ids":["j_1"]}`:                                           http.StatusConflict, // no confirm
		`{"action":"burn","ids":["j_1"],"confirm":true}`:                              http.StatusBadRequest,
		`{"action":"discard","ids":["j_1","j_2"],"confirm":true,"confirm_loss":true}`: http.StatusBadRequest,
		`{"action":"archive","ids":[],"confirm":true}`:                                http.StatusBadRequest,
	} {
		if response := h.do(withCookie(request(http.MethodPost, "/api/v1/tidy", body), cookie)); response.Code != want {
			t.Errorf("%s: %d, want %d", body, response.Code, want)
		}
	}
	response = h.do(withCookie(request(http.MethodPost, "/api/v1/tidy", `{"action":"archive","ids":["j_9"],"confirm":true}`), cookie))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"ok":false`) {
		t.Fatalf("archive of an unknown job: %d %s", response.Code, response.Body)
	}
}
