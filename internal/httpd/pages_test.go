// Tests for the page routes (DESIGN.md 24): who may read, what is served inline, and each line of
// the sandbox's threat model that the server is responsible for. What the browser then does with
// the policy is tested in a real one (web/e2e/hermetic/pages.spec.ts).

package httpd

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/pages"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/store"
)

// pagesHarness has a Markdown page (pg_1) and an HTML one (pg_2), each with a picture.
func pagesHarness(t *testing.T, opts harnessOptions) *harness {
	t.Helper()
	ctx := context.Background()
	db, err := store.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	service, err := pages.New(pages.Options{Store: db, Dir: filepath.Join(t.TempDir(), "pages")})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for name, body := range map[string]string{
		"report.md": "# Report\n\n![](pic.svg) [d](data.html)", "mock.html": `<title>Mock</title><script src="app.js"></script><img src="pic.svg">`,
		"pic.svg": "<svg xmlns='http://www.w3.org/2000/svg'><script>1</script></svg>", "app.js": "1", "data.html": "<script>1</script>",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	by := pages.Publisher{Owner: pages.Owner{JobID: 3, ProjectID: 2}, Agent: "builder", Roots: []string{root}}
	for _, name := range []string{"report.md", "mock.html"} {
		if _, err := service.Publish(ctx, pages.Input{Path: filepath.Join(root, name)}, by); err != nil {
			t.Fatal(err)
		}
	}
	opts.pages = service
	return newHarness(t, opts)
}

// openPage mints the HTML page's capability URL.
func openPage(t *testing.T, h *harness, cookie *http.Cookie) string {
	t.Helper()
	r := request(http.MethodPost, "/api/v1/pages/pg_2/versions/1/open", "")
	if cookie != nil {
		r = withCookie(r, cookie)
	}
	response := h.do(r)
	if response.Code != http.StatusCreated {
		t.Fatalf("opening: %d %s", response.Code, response.Body)
	}
	return decodeData[map[string]string](t, response.Body.Bytes())["url"]
}

func TestPagesAreServedOnlyToASignedInPerson(t *testing.T) {
	h := pagesHarness(t, harnessOptions{})
	for _, r := range []*http.Request{
		request(http.MethodGet, "/api/v1/pages", ""),
		request(http.MethodGet, "/api/v1/pages/pg_1", ""),
		request(http.MethodGet, "/api/v1/pages/pg_1/versions/1", ""),
		request(http.MethodGet, "/api/v1/pages/pg_1/versions/1/files/pic.svg", ""),
		request(http.MethodPost, "/api/v1/pages/pg_2/versions/1/open", ""),
		request(http.MethodPut, "/api/v1/pages/pg_1/viewed", `{"version":1}`),
		request(http.MethodDelete, "/api/v1/pages/pg_1", ""),
	} {
		if response := h.do(r); response.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d", r.Method, r.URL.Path, response.Code)
		}
	}
	for _, target := range []string{"guess/mock.html", "/mock.html", "", "guess"} {
		if response := h.do(request(http.MethodGet, pageContentPrefix+target, "")); response.Code != http.StatusNotFound {
			t.Errorf("content %q without a token: %d", target, response.Code)
		}
	}
}

func TestPageListsReaderAndViewed(t *testing.T) {
	h := pagesHarness(t, harnessOptions{})
	cookie := h.login()
	get := func(target string) (int, []byte) {
		response := h.do(withCookie(request(http.MethodGet, target, ""), cookie))
		return response.Code, response.Body.Bytes()
	}
	for target, want := range map[string]int{"": 2, "?job=j_3": 2, "?job=j_4": 0, "?project=2": 2, "?project=9": 0} {
		code, body := get("/api/v1/pages" + target)
		if list := decodeData[[]pages.Page](t, body); code != http.StatusOK || len(list) != want {
			t.Errorf("list%s: %d with %d pages, want %d", target, code, len(list), want)
		}
	}
	if code, _ := get("/api/v1/pages?job=x"); code != http.StatusBadRequest {
		t.Errorf("a bad filter: %d", code)
	}
	if _, body := get("/api/v1/pages/pg_1/versions/1"); !strings.HasPrefix(decodeData[PageVersionView](t, body).Text, "# Report") {
		t.Errorf("the Markdown page's text: %s", body)
	}
	// An HTML page's markup never reaches the app's own origin as something to render.
	if _, body := get("/api/v1/pages/pg_2/versions/1"); decodeData[PageVersionView](t, body).Text != "" {
		t.Errorf("the HTML page's text was sent to the app: %s", body)
	}
	if response := h.do(withCookie(request(http.MethodPut, "/api/v1/pages/pg_1/viewed", `{"version":1}`), cookie)); !decodeData[pages.Page](t, response.Body.Bytes()).Viewed {
		t.Errorf("viewed: %d %s", response.Code, response.Body)
	}
	for body, want := range map[string]int{`{}`: 400, `{"version":9}`: 404, `nope`: 400} {
		if response := h.do(withCookie(request(http.MethodPut, "/api/v1/pages/pg_1/viewed", body), cookie)); response.Code != want {
			t.Errorf("viewed %s: %d, want %d", body, response.Code, want)
		}
	}
	if response := h.do(withCookie(request(http.MethodDelete, "/api/v1/pages/pg_1", ""), cookie)); response.Code != http.StatusNoContent {
		t.Errorf("delete: %d", response.Code)
	}
	if code, _ := get("/api/v1/pages/pg_1"); code != http.StatusNotFound {
		t.Errorf("a deleted page: %d", code)
	}
}

func TestPageFilesAreInertInTheAppsOrigin(t *testing.T) {
	h := pagesHarness(t, harnessOptions{})
	cookie := h.login()
	for target, inline := range map[string]bool{"pg_1/versions/1/files/pic.svg": true, "pg_1/versions/1/files/data.html": false, "pg_2/versions/1/files/mock.html": false, "pg_2/versions/1/files/app.js": false} {
		response := h.do(withCookie(request(http.MethodGet, "/api/v1/pages/"+target, ""), cookie))
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d", target, response.Code)
		}
		if got := strings.HasPrefix(response.Header().Get("Content-Disposition"), "inline"); got != inline {
			t.Errorf("%s: inline %v, want %v", target, got, inline)
		}
		policy := response.Header().Get("Content-Security-Policy")
		if !strings.HasPrefix(policy, "sandbox;") || strings.Contains(policy, "allow-") {
			t.Errorf("%s: policy %q", target, policy)
		}
	}
}

// TestPageContentHasAnOpaqueOriginAndOnlyItsOwnFiles: no access to the session or the API, no
// network, no frames, forms, popups or top-level navigation.
func TestPageContentHasAnOpaqueOriginAndOnlyItsOwnFiles(t *testing.T) {
	h := pagesHarness(t, harnessOptions{})
	address := openPage(t, h, h.login())
	base := strings.TrimSuffix(address, "mock.html")
	for name, kind := range map[string]string{"mock.html": "text/html", "app.js": "text/javascript", "pic.svg": "image/svg+xml"} {
		response := h.do(request(http.MethodGet, base+name, "")) // no cookie: none is needed or read
		header := response.Header()
		if response.Code != http.StatusOK || !strings.HasPrefix(header.Get("Content-Type"), kind) {
			t.Fatalf("%s: %d %s", name, response.Code, header.Get("Content-Type"))
		}
		policy := header.Get("Content-Security-Policy")
		directives := map[string]string{}
		for _, directive := range strings.Split(policy, "; ") {
			key, value, _ := strings.Cut(directive, " ")
			directives[key] = value
		}
		if directives["sandbox"] != "allow-scripts" {
			t.Errorf("%s: sandbox %q must allow scripts and nothing else", name, directives["sandbox"])
		}
		for _, key := range []string{"default-src", "frame-src", "worker-src", "object-src", "base-uri", "form-action"} {
			if directives[key] != "'none'" {
				t.Errorf("%s: %s is %q, want 'none'", name, key, directives[key])
			}
		}
		host := request(http.MethodGet, "/", "").Host
		own := "http://" + host + base + " https://" + host + base
		for _, key := range []string{"script-src", "style-src", "img-src", "font-src", "media-src", "connect-src"} {
			if !strings.HasSuffix(directives[key], own) || strings.Contains(directives[key], "'self'") || strings.Contains(directives[key], "*") {
				t.Errorf("%s: %s is %q; it may name only this page's own files", name, key, directives[key])
			}
		}
		if strings.Contains(policy, "unsafe-eval") || directives["frame-ancestors"] != "'self'" {
			t.Errorf("%s: policy %q", name, policy)
		}
		if header.Get("Referrer-Policy") != "no-referrer" || header.Get("X-Content-Type-Options") != "nosniff" ||
			header.Get("Cache-Control") != "no-store" || header.Get("X-Frame-Options") != "" || len(header.Values("Set-Cookie")) != 0 {
			t.Errorf("%s: headers %v", name, header)
		}
	}
}

func TestAPageTokenOpensOnlyItsOwnVersion(t *testing.T) {
	h := pagesHarness(t, harnessOptions{})
	base := strings.TrimSuffix(openPage(t, h, h.login()), "mock.html")
	// None of these may redirect either: after a redirect a browser stops checking the policy's
	// paths, which would open the rest of the API to the page.
	for _, rest := range []string{"report.md", "", "../../pages", "..%2f..%2fpages", "%2e%2e/%2e%2e/pages", "/app.js", "./app.js", "a/../app.js", "//", `..\pages`} {
		r := request(http.MethodGet, "/", "")
		parsed, err := r.URL.Parse(base + "x")
		if err != nil {
			t.Fatal(err)
		}
		r.URL.Path, r.URL.RawPath = strings.TrimSuffix(parsed.Path, "x")+unescaped(rest), strings.TrimSuffix(parsed.Path, "x")+rest
		response := h.do(r)
		if response.Code != http.StatusNotFound {
			t.Errorf("%q: %d (Location %q), want 404", rest, response.Code, response.Header().Get("Location"))
		}
		if policy := response.Header().Get("Content-Security-Policy"); !strings.HasPrefix(policy, "sandbox") || strings.Contains(policy, "script-src 'self'") {
			t.Errorf("%q: a refusal's policy is %q", rest, policy)
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		if response := h.do(request(method, base+"mock.html", "")); response.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", method, response.Code)
		}
	}
}

func unescaped(path string) string {
	return strings.NewReplacer("%2f", "/", "%2e", ".").Replace(path)
}

func TestAPageTokenEndsWithTheSignInAndWhenIdle(t *testing.T) {
	h := pagesHarness(t, harnessOptions{})
	cookie := h.login()
	address := openPage(t, h, cookie)
	if response := h.do(request(http.MethodGet, address, "")); response.Code != http.StatusOK {
		t.Fatalf("signed in: %d", response.Code)
	}
	if response := h.do(withCookie(request(http.MethodPost, "/api/v1/auth/logout", ""), cookie)); response.Code >= 300 {
		t.Fatalf("logout: %d", response.Code)
	}
	if response := h.do(request(http.MethodGet, address, "")); response.Code != http.StatusNotFound {
		t.Errorf("after signing out: %d", response.Code)
	}

	var grants pageGrants
	start := time.Now()
	token, err := grants.add(&pageGrant{page: "pg_2", version: 1, used: start})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := grants.use(token, start.Add(pageGrantLife)); !ok {
		t.Error("a token within its life was refused")
	}
	if _, ok := grants.use(token, start.Add(2*pageGrantLife+time.Second)); ok {
		t.Error("a token idle past its life still works")
	}
	for i := range maxPageGrants + 5 {
		if _, err := grants.add(&pageGrant{used: start.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	if len(grants.grants) > maxPageGrants {
		t.Errorf("%d tokens are kept", len(grants.grants))
	}
}

// TestASandboxedPageCannotDriveTheApp: minting a URL needs the app's Origin and header, and a
// frame that navigates itself reaches no handler, with or without a login (a GET can act).
func TestASandboxedPageCannotDriveTheApp(t *testing.T) {
	for name, noAuth := range map[string]bool{"login": false, "no-auth": true} {
		t.Run(name, func(t *testing.T) {
			h := pagesHarness(t, harnessOptions{noAuth: noAuth})
			var cookie *http.Cookie
			if !noAuth {
				cookie = h.login()
			}
			signedIn := func(r *http.Request) *http.Request {
				if cookie != nil {
					return withCookie(r, cookie)
				}
				return r
			}
			fromSandbox := signedIn(request(http.MethodPost, "/api/v1/pages/pg_2/versions/1/open", ""))
			fromSandbox.Header.Set("Origin", "null")
			if response := h.do(fromSandbox); response.Code != http.StatusForbidden {
				t.Errorf("a sandboxed page minted a URL: %d", response.Code)
			}
			for _, dest := range []string{"iframe", "frame", "embed", "object"} {
				for _, target := range []string{"/api/v1/projects/1?open=1", "/api/v1/backup", "/api/v1/pages", "/"} {
					r := signedIn(request(http.MethodGet, target, ""))
					r.Header.Set("Sec-Fetch-Dest", dest)
					if response := h.do(r); response.Code != http.StatusForbidden {
						t.Errorf("%s as %s: %d", target, dest, response.Code)
					}
				}
			}
			// What a page that got past its policy would send, with the cookie WebKit adds.
			for _, target := range []string{"/api/v1/projects/1?open=1", "/api/v1/pages", "/api/v1/backup"} {
				r := signedIn(request(http.MethodGet, target, ""))
				r.Header.Set("Sec-Fetch-Site", "cross-site")
				if response := h.do(r); response.Code != http.StatusForbidden {
					t.Errorf("%s from another site: %d", target, response.Code)
				}
			}
			for _, site := range []string{"same-origin", "none", ""} { // the app, an address typed in, an old browser
				r := signedIn(request(http.MethodGet, "/api/v1/pages", ""))
				r.Header.Set("Sec-Fetch-Site", site)
				if response := h.do(r); response.Code != http.StatusOK {
					t.Errorf("the app's own request (%q): %d", site, response.Code)
				}
			}
			link := signedIn(request(http.MethodGet, "/pages/pg_1", "")) // a link to the app in a mail
			link.Header.Set("Sec-Fetch-Site", "cross-site")
			link.Header.Set("Sec-Fetch-Dest", "document")
			if response := h.do(link); response.Code != http.StatusOK {
				t.Errorf("a link into the app: %d", response.Code)
			}
			address := openPage(t, h, cookie)
			framed := request(http.MethodGet, address, "")
			framed.Header.Set("Sec-Fetch-Dest", "iframe")
			if response := h.do(framed); response.Code != http.StatusOK {
				t.Errorf("the reader's own frame: %d", response.Code)
			}
			// On its own in a tab it could navigate away with what it holds.
			alone := request(http.MethodGet, address, "")
			alone.Header.Set("Sec-Fetch-Dest", "document")
			if response := h.do(alone); response.Code != http.StatusForbidden {
				t.Errorf("a page opened by itself: %d", response.Code)
			}
		})
	}
}

func TestTheAppFramesOnlyPageContent(t *testing.T) {
	h := pagesHarness(t, harnessOptions{})
	r := request(http.MethodGet, "/", "")
	policy := h.do(r).Header().Get("Content-Security-Policy")
	want := "frame-src http://" + r.Host + pageContentPrefix + " https://" + r.Host + pageContentPrefix
	if !strings.HasSuffix(policy, want) {
		t.Errorf("policy %q, want it to end %q", policy, want)
	}
	for _, host := range []string{"[::1]:2769", "a b", "x;script-src *", ""} {
		if got := framePolicy(host); got != "; frame-src 'none'" {
			t.Errorf("host %q gave %q", host, got)
		}
		if got := pageContentPolicy(pageSources(host, "/x/")); strings.Contains(got, "/x/") || !strings.Contains(got, "connect-src 'none'") {
			t.Errorf("host %q gave %q", host, got)
		}
	}
}

func TestPageTokensStayOutOfTheLog(t *testing.T) {
	h := pagesHarness(t, harnessOptions{})
	address := openPage(t, h, h.login())
	h.do(request(http.MethodGet, address, ""))
	h.do(request(http.MethodGet, pageContentPrefix+"bare-token-value", ""))
	token, _, _ := strings.Cut(strings.TrimPrefix(address, pageContentPrefix), "/")
	if logs := h.logs.String(); strings.Contains(logs, token) || strings.Contains(logs, "bare-token-value") || !strings.Contains(logs, "mock.html") {
		t.Errorf("the log holds a page's token, or not the request:\n%s", logs)
	}
}

// A pull request's job works in a herdr worktree of a project's repository, outside the
// project's folder, so it is filed under no project; its pages are still listed as that project's.
func TestPagesOfAWorktreeJobAreItsProjects(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	home := t.TempDir()
	worktrees := filepath.Join(home, "worktrees")
	checkout := filepath.Join(worktrees, "be", "feature-1")
	repo := filepath.Join(home, "be")
	for _, dir := range []string{checkout, repo} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	projectService := projects.New(projects.Options{Store: db, Home: home, WorktreesDir: worktrees, Roles: func(string) bool { return true }})
	name := "Barreleye"
	project, err := projectService.Create(ctx, projects.Input{Name: &name, Dir: &repo})
	if err != nil {
		t.Fatal(err)
	}
	jobID, err := db.InsertJob(ctx, store.JobRecord{Title: "PR 1", BriefMD: "b", Role: "builder", Engine: "claude", State: "done", Dir: checkout, WorkDir: checkout, CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	pageService, err := pages.New(pages.Options{Store: db, Dir: filepath.Join(home, "pages")})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "explainer.md"), []byte("# PR 1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := pageService.Publish(ctx, pages.Input{Path: filepath.Join(checkout, "explainer.md")}, pages.Publisher{Owner: pages.Owner{JobID: jobID}, Agent: "job-1", Roots: []string{checkout}}); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, harnessOptions{pages: pageService, projects: projectService, jobs: jobs.New(jobs.Options{Store: db})})
	cookie := h.login()
	list := func(query string) string {
		response := h.do(withCookie(request(http.MethodGet, "/api/v1/pages"+query, ""), cookie))
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, response.Code, response.Body)
		}
		return response.Body.String()
	}
	want := fmt.Sprintf(`"project_id":%d`, project.ID)
	for _, query := range []string{"", fmt.Sprintf("?project=%d", project.ID)} {
		if body := list(query); !strings.Contains(body, `"pg_1"`) || !strings.Contains(body, want) {
			t.Errorf("%q: %s", query, body)
		}
	}
	if body := list(fmt.Sprintf("?project=%d", project.ID+1)); strings.Contains(body, `"pg_1"`) {
		t.Errorf("another project's list holds it: %s", body)
	}
}

// A project's list is chosen before it is cut to size: newer pages of other projects do not push
// its own out.
func TestProjectPagesSurviveTheListLimit(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	root := t.TempDir()
	now := time.Now()
	service, err := pages.New(pages.Options{Store: db, Dir: filepath.Join(t.TempDir(), "pages"), Now: func() time.Time { now = now.Add(time.Second); return now }})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "p.md")
	if err := os.WriteFile(file, []byte("# p"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range maxPagesList + 1 {
		project := int64(2)
		if i == 0 {
			project = 1 // the oldest, and the only one of its project
		}
		by := pages.Publisher{Owner: pages.Owner{ProjectID: project}, Agent: "a", Roots: []string{root}}
		if _, err := service.Publish(ctx, pages.Input{Path: file, Name: fmt.Sprintf("p%d", i)}, by); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, harnessOptions{pages: service})
	response := h.do(withCookie(request(http.MethodGet, "/api/v1/pages?project=1", ""), h.login()))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"pg_1"`) {
		t.Fatalf("%d %.300s", response.Code, response.Body)
	}
}
