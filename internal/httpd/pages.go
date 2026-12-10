// The page routes (DESIGN.md 24.2 and 24.3): the lists, a version's text for the reader to render,
// the pictures a Markdown page shows, the viewed mark, and the sandbox an HTML page runs in.
//
// An agent wrote every byte here, so all of it is untrusted. Two ways out of the server:
//
//   - Files (requireAuth): what the app's own renderer asks for, a Markdown page's pictures and
//     downloads. Only pictures are inline, each with attachments' sandboxing policy, so an SVG
//     opened by itself runs nothing.
//   - Content (a capability URL, no cookie): an HTML page and its files, for the reader's
//     `<iframe sandbox="allow-scripts">`. A signed-in browser asks for the URL (a random token for
//     one version); every request checks that the sign-in that asked still holds. The policy on
//     each response gives the document an opaque origin however it is opened, and lets it load
//     only what is under its own token. 'self' is never in it: that would be the whole API.
//
// Content is served ahead of the router (withPageContent), because ServeMux answers an unclean
// path with a redirect, and after a redirect a browser no longer checks a policy's paths.

package httpd

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jclement/crowsnest/internal/attach"
	"github.com/jclement/crowsnest/internal/pages"
)

const (
	// pageContentPrefix is where capability URLs live: <prefix><token>/<path in the page>.
	pageContentPrefix = "/api/v1/page-content/"
	// pageGrantLife is how long a capability URL works after its last use.
	pageGrantLife = time.Hour
	// maxPageGrants bounds them; past it the one idle longest goes.
	maxPageGrants = 256
	maxPagesBody  = 4 << 10
	maxPagesList  = 500
	maxDemoPage   = 64 << 10
)

func (s *Server) registerPageRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/pages", s.requireAuth(http.HandlerFunc(s.handlePages)))
	mux.Handle("GET /api/v1/pages/{id}", s.requireAuth(http.HandlerFunc(s.handlePage)))
	mux.Handle("DELETE /api/v1/pages/{id}", s.requireAuth(http.HandlerFunc(s.handlePageDelete)))
	mux.Handle("PUT /api/v1/pages/{id}/viewed", s.requireAuth(http.HandlerFunc(s.handlePageViewed)))
	mux.Handle("GET /api/v1/pages/{id}/versions/{version}", s.requireAuth(http.HandlerFunc(s.handlePageVersion)))
	mux.Handle("GET /api/v1/pages/{id}/versions/{version}/files/{path...}", s.requireAuth(http.HandlerFunc(s.handlePageFile)))
	mux.Handle("POST /api/v1/pages/{id}/versions/{version}/open", s.requireAuth(http.HandlerFunc(s.handlePageOpen)))
	if s.deps.DemoPublish != nil {
		mux.Handle("POST /api/v1/pages/demo-publish", s.requireAuth(http.HandlerFunc(s.handlePageDemoPublish)))
	}
}

// handlePageDemoPublish publishes the demo's page again, or the HTML page in the body ({"html"}),
// which is how the browser tests publish a hostile one for real (--demo only).
func (s *Server) handlePageDemoPublish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		HTML string `json:"html"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDemoPage)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, codeValidation, `Send JSON like {"html":"<!doctype html>…"}, or nothing.`)
			return
		}
	}
	if err := s.deps.DemoPublish(r.Context(), body.HTML); err != nil {
		s.internalError(w, r, "publishing the demo's page", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) pagesReady(w http.ResponseWriter) bool {
	if s.deps.Pages == nil {
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "Pages are not available in this server.")
		return false
	}
	return true
}

func (s *Server) writePageError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, pages.ErrNotFound) {
		writeError(w, http.StatusNotFound, codeNotFound, "No such page, version or file (it may have been deleted with its job).")
		return
	}
	s.internalError(w, r, "handling a page", err)
}

// ---- Lists and the reader ----------------------------------------------------------------

// handlePages lists pages, newest first: all of them, ?job=j_3's or ?project=2's.
func (s *Server) handlePages(w http.ResponseWriter, r *http.Request) {
	if !s.pagesReady(w) {
		return
	}
	filter := pages.ListFilter{Limit: maxPagesList}
	query := r.URL.Query()
	for _, item := range []struct {
		raw    string
		target *int64
	}{{strings.TrimPrefix(query.Get("job"), "j_"), &filter.JobID}, {query.Get("project"), &filter.ProjectID}} {
		if item.raw == "" {
			continue
		}
		id, err := strconv.ParseInt(item.raw, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, codeValidation, "Filter pages by job (j_<n>) or by project (its id).")
			return
		}
		*item.target = id
	}
	// A project's pages include those of jobs filed under no project that worked in one of its
	// herdr worktrees, so the project is chosen here rather than in the query.
	wanted := filter.ProjectID
	if wanted != 0 {
		filter.ProjectID, filter.Limit = 0, 0 // cut after choosing, or older pages drop out
	}
	list, err := s.deps.Pages.List(r.Context(), filter)
	if err != nil {
		s.writePageError(w, r, err)
		return
	}
	s.fileWorktreePages(r.Context(), list)
	if wanted != 0 {
		list = slices.DeleteFunc(list, func(page pages.Page) bool { return page.ProjectID != wanted })
		list = list[:min(len(list), maxPagesList)]
	}
	writeList(w, list, ListMeta{Total: len(list)})
}

// fileWorktreePages gives each page of a job with no project the project whose herdr worktrees
// the job worked in (a pull request's worktree is outside the project's folder), if any. It
// changes only what is shown: neither the page nor the job moves.
func (s *Server) fileWorktreePages(ctx context.Context, list []pages.Page) {
	if s.deps.Jobs == nil || s.deps.Projects == nil {
		return
	}
	match := s.deps.Projects.WorktreeMatcher(ctx)
	found := map[string]int64{}
	for i := range list {
		id := list[i].JobID
		if list[i].ProjectID != 0 || id == "" {
			continue
		}
		project, known := found[id]
		if !known {
			if dir, err := s.deps.Jobs.Folder(ctx, id); err == nil {
				if owner, ok := match(dir); ok {
					project = owner.ID
				}
			}
			found[id] = project
		}
		list[i].ProjectID = project
	}
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	if !s.pagesReady(w) {
		return
	}
	detail, err := s.deps.Pages.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writePageError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail)
}

func (s *Server) handlePageDelete(w http.ResponseWriter, r *http.Request) {
	if !s.pagesReady(w) {
		return
	}
	if err := s.deps.Pages.Delete(r.Context(), r.PathValue("id")); err != nil {
		s.writePageError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePageViewed marks a version viewed ({"version": 2}), or clears the mark ({"version": 0}).
func (s *Server) handlePageViewed(w http.ResponseWriter, r *http.Request) {
	if !s.pagesReady(w) {
		return
	}
	var body struct {
		Version *int `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPagesBody)).Decode(&body); err != nil || body.Version == nil {
		writeError(w, http.StatusBadRequest, codeValidation, `Send JSON like {"version":2} (0 clears the mark).`)
		return
	}
	page, err := s.deps.Pages.SetViewed(r.Context(), r.PathValue("id"), *body.Version)
	if err != nil {
		s.writePageError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, page)
}

// pageVersionOf reads {version}; ok is false when a refusal was written.
func pageVersionOf(w http.ResponseWriter, r *http.Request) (int, bool) {
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || version <= 0 {
		writeError(w, http.StatusBadRequest, codeValidation, "A page's version is a number from 1.")
		return 0, false
	}
	return version, true
}

// PageVersionView is a version for the reader: its record, and its text when the app renders it
// (Markdown and diffs; an HTML page's text never reaches the app's origin).
type PageVersionView struct {
	pages.Version
	Text string `json:"text"`
}

func (s *Server) handlePageVersion(w http.ResponseWriter, r *http.Request) {
	if !s.pagesReady(w) {
		return
	}
	number, ok := pageVersionOf(w, r)
	if !ok {
		return
	}
	version, text, err := s.deps.Pages.Text(r.Context(), r.PathValue("id"), number)
	if err != nil {
		s.writePageError(w, r, err)
		return
	}
	if version.Kind == pages.KindHTML {
		text = ""
	}
	writeData(w, http.StatusOK, PageVersionView{Version: version, Text: text})
}

// pagePictures are the types a Markdown page may show; every other file is a download.
var pagePictures = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/avif": true, "image/svg+xml": true,
}

// handlePageFile serves one of a version's files to the app.
func (s *Server) handlePageFile(w http.ResponseWriter, r *http.Request) {
	if !s.pagesReady(w) {
		return
	}
	number, ok := pageVersionOf(w, r)
	if !ok {
		return
	}
	found, file, err := s.deps.Pages.Open(r.Context(), r.PathValue("id"), number, r.PathValue("path"))
	if err != nil {
		s.writePageError(w, r, err)
		return
	}
	defer func() { _ = file.Close() }()
	header := w.Header()
	header.Set("Content-Type", attach.ServedType(found.Type))
	header.Set("Content-Disposition", disposition(pagePictures[found.Type], path.Base(found.Path)))
	header.Set("Content-Security-Policy", attachmentCSP)
	header.Set("Cache-Control", "private, max-age=86400") // a version never changes
	http.ServeContent(w, r, "", time.Time{}, file)
}

// ---- The sandbox -------------------------------------------------------------------------

// pageGrant is one capability URL: a version of a page, and the signed-in request that asked.
type pageGrant struct {
	page    string
	version int
	request *http.Request
	used    time.Time
}

// pageGrants are the capability URLs in force. The zero value is ready.
type pageGrants struct {
	mu     sync.Mutex
	grants map[string]*pageGrant
}

func (g *pageGrants) add(grant *pageGrant) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.grants == nil {
		g.grants = map[string]*pageGrant{}
	}
	oldest := ""
	for key, have := range g.grants {
		if grant.used.Sub(have.used) > pageGrantLife {
			delete(g.grants, key)
		} else if oldest == "" || have.used.Before(g.grants[oldest].used) {
			oldest = key
		}
	}
	if len(g.grants) >= maxPageGrants {
		delete(g.grants, oldest)
	}
	g.grants[token] = grant
	return token, nil
}

// use returns a live grant and keeps it alive.
func (g *pageGrants) use(token string, now time.Time) (pageGrant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	grant, ok := g.grants[token]
	if !ok {
		return pageGrant{}, false
	}
	if now.Sub(grant.used) > pageGrantLife {
		delete(g.grants, token)
		return pageGrant{}, false
	}
	grant.used = now
	return *grant, true
}

func (g *pageGrants) drop(token string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.grants, token)
}

// handlePageOpen mints the capability URL the reader puts in its sandboxed frame. It is a POST,
// so it passes the Origin and X-Crowsnest checks: a sandboxed page cannot mint one.
func (s *Server) handlePageOpen(w http.ResponseWriter, r *http.Request) {
	if !s.pagesReady(w) {
		return
	}
	number, ok := pageVersionOf(w, r)
	if !ok {
		return
	}
	version, err := s.deps.Pages.Version(r.Context(), r.PathValue("id"), number)
	if err != nil {
		s.writePageError(w, r, err)
		return
	}
	if version.Kind != pages.KindHTML {
		writeError(w, http.StatusBadRequest, codeValidation, "Only an HTML page runs in the sandbox.")
		return
	}
	// The sign-in is checked again on every use (sessionStillValid), from this request's cookie
	// or Tailscale identity; its own context ends with this response.
	opener := r.Clone(context.WithoutCancel(r.Context()))
	opener.Body = nil
	token, err := s.pageGrants.add(&pageGrant{page: r.PathValue("id"), version: version.Version, request: opener, used: time.Now()})
	if err != nil {
		s.internalError(w, r, "making a page's address", err)
		return
	}
	address := (&url.URL{Path: pageContentPrefix + token + "/" + version.Entry}).EscapedPath()
	writeData(w, http.StatusCreated, map[string]string{"url": address})
}

// withPageContent answers capability URLs ahead of the router. It also refuses, before any handler
// runs or a session is read, what only a page that got past its policy would send: a request to
// fill any other frame (nothing else in crowsnest is ever framed), and an API request from another
// site, which is what a browser calls an opaque origin. A GET may act (GET /projects/{ref}?open=1
// starts a lead), and SameSite=Strict does not settle it: WebKit sends the session cookie with a
// sandboxed frame's requests. The policies stop these in the browser first; this is the second
// lock, where the browser says what a request is (HTTPS or localhost).
func (s *Server) withPageContent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.EscapedPath(), pageContentPrefix) {
			s.handlePageContent(w, r)
			return
		}
		switch r.Header.Get("Sec-Fetch-Dest") {
		case "iframe", "frame", "embed", "object", "fencedframe":
			writeError(w, http.StatusForbidden, codeForbidden, "crowsnest does not run inside a frame.")
			return
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" && strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusForbidden, codeForbidden, "Another site cannot use crowsnest's API.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handlePageContent serves an HTML page or one of its files by capability URL. It reads no
// cookie and never redirects.
func (s *Server) handlePageContent(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	// Set first, so a refusal is as inert as the page: no policy here may name the app's origin.
	header.Set("Content-Security-Policy", pageContentPolicy(""))
	header.Del("X-Frame-Options") // frame-ancestors 'self' says it, and DENY would win over it
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("X-DNS-Prefetch-Control", "off")
	header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), display-capture=(), clipboard-read=(), clipboard-write=()")
	header.Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Only GET is supported here.", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Sec-Fetch-Dest") == "document" {
		// On its own in a tab, the page could leave for another site and take what it holds along.
		http.Error(w, "Open this page in crowsnest.", http.StatusForbidden)
		return
	}
	token, name, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, pageContentPrefix), "/")
	grant, ok := s.pageGrants.use(token, time.Now())
	if ok && !s.sessionStillValid(grant.request) {
		s.pageGrants.drop(token)
		ok = false
	}
	if !ok || s.deps.Pages == nil {
		http.Error(w, "This page's address has expired. Open the page again in crowsnest.", http.StatusNotFound)
		return
	}
	found, file, err := s.deps.Pages.Open(r.Context(), grant.page, grant.version, name)
	if err != nil {
		if !errors.Is(err, pages.ErrNotFound) {
			s.deps.Logger.Error("serving a page's file", "page", grant.page, "err", err)
		}
		http.Error(w, "The page has no such file.", http.StatusNotFound)
		return
	}
	defer func() { _ = file.Close() }()
	header.Set("Content-Security-Policy", pageContentPolicy(pageSources(r.Host, pageContentPrefix+token+"/")))
	header.Set("Content-Type", attach.ServedType(found.Type))
	// The page's origin is opaque, so its own fonts, modules and fetches are cross-origin
	// requests. They carry no credentials, and the address is the whole permission.
	header.Set("Access-Control-Allow-Origin", "*")
	http.ServeContent(w, r, "", time.Time{}, file)
}

// pageHost is a Host header that may be written into a policy. An IPv6 literal is not one (a
// policy cannot name it), so there an HTML page shows without its files.
var pageHost = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]{1,5})?$`)

// pageSources are the policy sources for everything under prefix on host, "" when it cannot be
// named. Both schemes, because crowsnest behind a TLS proxy sees only plain HTTP.
func pageSources(host, prefix string) string {
	if !pageHost.MatchString(host) {
		return ""
	}
	return "http://" + host + prefix + " https://" + host + prefix
}

// pageContentPolicy is an HTML page's policy: an opaque origin, its own inline script and style,
// and nothing loaded or connected to but own (its files; "" for none).
func pageContentPolicy(own string) string {
	if own != "" {
		own = " " + own
	}
	connect := own
	if connect == "" {
		connect = " 'none'"
	}
	return "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'" + own + "; style-src 'unsafe-inline'" + own +
		"; img-src data: blob:" + own + "; font-src data:" + own + "; media-src data: blob:" + own + "; connect-src" + connect +
		"; frame-src 'none'; worker-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'; webrtc 'block'; frame-ancestors 'self'"
}

// framePolicy is the app's frame-src: only capability URLs on this host, so a sandboxed page
// cannot navigate its frame to another site or to the rest of crowsnest.
func framePolicy(host string) string {
	if sources := pageSources(host, pageContentPrefix); sources != "" {
		return "; frame-src " + sources
	}
	return "; frame-src 'none'"
}

// loggedPath is a request's path for the log: a capability URL's token is a secret.
func loggedPath(requested string) string {
	if rest, ok := strings.CutPrefix(requested, pageContentPrefix); ok {
		if _, name, found := strings.Cut(rest, "/"); found {
			return pageContentPrefix + "…/" + name
		}
		return pageContentPrefix + "…"
	}
	return requested
}
