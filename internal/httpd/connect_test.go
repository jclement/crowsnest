package httpd

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jclement/crowsnest/internal/connect"
	"github.com/jclement/crowsnest/internal/link"
)

func TestConnectRoutes(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	b := connect.New(2769)
	h.server.deps.Connect = b
	files := fstest.MapFS{}
	for _, platform := range []string{"linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64", "windows-amd64", "windows-arm64"} {
		files["bundle/crowlink-"+platform+".gz"] = &fstest.MapFile{Data: []byte(platform)}
	}
	files["bundle/guest.gz"] = &fstest.MapFile{Data: []byte("guest")}
	h.server.deps.Clients = files
	h.server.handler = h.server.middleware(h.server.routes())
	for _, route := range []string{"status", "action"} {
		method := "GET"
		if route == "action" {
			method = "POST"
		}
		r := request(method, link.Base+route, `{"action":"fallback","enabled":true}`)
		if res := h.do(r); res.Code != http.StatusUnauthorized {
			t.Fatalf("%s: %d", route, res.Code)
		}
	}
	if b.Status().Fallback {
		t.Fatal("settings changed without a login")
	}
	if res := h.do(request("POST", link.Base+"action", `{"action":"invite"}`)); res.Code != 401 {
		t.Fatal("anonymous invitation")
	}
	login := h.login()
	if res := h.do(withCookie(request("POST", link.Base+"action", `{"action":"invite"}`), login)); res.Code != 200 || res.Header().Get("Cache-Control") != "no-store" || !strings.Contains(res.Body.String(), `"invite"`) {
		t.Fatal("missing private invitation")
	}
	ps := h.do(request("GET", link.Base+"download/start.ps1", ""))
	if ps.Code != 200 || strings.Count(ps.Body.String(), ".gz'=") != 2 || strings.Contains(ps.Body.String(), "@checks@") {
		t.Fatal("Windows installer incomplete")
	}
	if res := h.do(withCookie(request("POST", link.Base+"action", `{"action":"fallback","enabled":true}`), login)); res.Code != 200 || !b.Status().Fallback {
		t.Fatal(res.Code, res.Body.String())
	}
	if res := h.do(request("GET", link.Base+"download/guest.gz", "")); res.Code != 404 {
		t.Fatal("unexpected guest download")
	}
	res := h.do(request("GET", link.Base+"download/start", ""))
	if res.Code != 200 || strings.Count(res.Body.String(), "expected=") != 4 {
		t.Fatal(res.Code, res.Body.String())
	}
}
