package pages

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/store"
)

// ---- Helpers -------------------------------------------------------------------------------

type fixture struct {
	*Service
	db   *store.Store
	root string // the agent's working directory
	now  time.Time
}

func newFixture(t *testing.T, quota int64) *fixture {
	t.Helper()
	db, err := store.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &fixture{db: db, root: t.TempDir(), now: time.Now()}
	service, err := New(Options{Store: db, Dir: filepath.Join(t.TempDir(), "pages"), Hub: hub.New(), Quota: quota, Now: func() time.Time { return f.now }})
	if err != nil {
		t.Fatal(err)
	}
	f.Service = service
	return f
}

// write makes files under the agent's directory, by slash-separated relative path.
func (f *fixture) write(t *testing.T, files map[string]string) {
	t.Helper()
	for name, body := range files {
		target := filepath.Join(f.root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *fixture) as(jobID, projectID int64) Publisher {
	return Publisher{Owner: Owner{JobID: jobID, ProjectID: projectID}, Agent: "builder", Roots: []string{f.root}}
}

func (f *fixture) path(name string) string { return filepath.Join(f.root, filepath.FromSlash(name)) }

func (f *fixture) publish(t *testing.T, input Input, by Publisher) Published {
	t.Helper()
	published, err := f.Publish(context.Background(), input, by)
	if err != nil {
		t.Fatalf("publishing %s: %v", input.Path, err)
	}
	return published
}

// refused publishes input and wants a RefusedError holding every one of words.
func (f *fixture) refused(t *testing.T, input Input, by Publisher, words ...string) {
	t.Helper()
	_, err := f.Publish(context.Background(), input, by)
	var refusal *RefusedError
	if !errors.As(err, &refusal) {
		t.Fatalf("publishing %s: %v, want a refusal", input.Path, err)
	}
	for _, word := range words {
		if !strings.Contains(refusal.Message, word) {
			t.Errorf("refusal %q does not say %q", refusal.Message, word)
		}
	}
}

func (f *fixture) fileNames(t *testing.T, page Page) []string {
	t.Helper()
	version, err := f.Version(context.Background(), page.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, file := range version.Files {
		names = append(names, file.Path)
	}
	sort.Strings(names)
	return names
}

// ---- Versions and owners -------------------------------------------------------------------

func TestPublishingAgainMakesAVersionAndKeepsTheOldOne(t *testing.T) {
	f := newFixture(t, 0)
	ctx := context.Background()
	f.write(t, map[string]string{"report.md": "# First *look*\n\none"})
	first := f.publish(t, Input{Path: f.path("report.md")}, f.as(3, 7)).Page
	if first.ID != "pg_1" || first.JobID != "j_3" || first.ProjectID != 7 || first.Version != 1 || first.Title != "First look" {
		t.Fatalf("first %+v", first)
	}
	if _, err := f.SetViewed(ctx, first.ID, 1); err != nil {
		t.Fatal(err)
	}
	f.write(t, map[string]string{"report.md": "two"})
	second := f.publish(t, Input{Path: f.path("report.md"), Title: "Second"}, f.as(3, 7)).Page
	if second.ID != first.ID || second.Version != 2 || second.Title != "Second" || second.Viewed || second.ViewedVersion != 1 {
		t.Fatalf("second %+v", second)
	}
	for version, want := range map[int]string{1: "# First *look*\n\none", 2: "two"} {
		if _, text, err := f.Text(ctx, first.ID, version); err != nil || text != want {
			t.Errorf("version %d: %q, %v", version, text, err)
		}
	}
	detail, err := f.Get(ctx, first.ID)
	if err != nil || len(detail.Versions) != 2 || detail.Versions[0].Version != 2 {
		t.Fatalf("detail %+v, %v", detail, err)
	}

	// The same name under another owner is another page.
	for _, by := range []Publisher{f.as(4, 7), f.as(0, 7), f.as(0, 0)} {
		if page := f.publish(t, Input{Path: f.path("report.md")}, by).Page; page.ID == first.ID || page.Version != 1 {
			t.Errorf("owner %+v got %+v", by.Owner, page)
		}
	}
	list, err := f.List(ctx, ListFilter{JobID: 3})
	if err != nil || len(list) != 1 || list[0].ID != first.ID {
		t.Fatalf("job's pages %+v, %v", list, err)
	}
	if list, _ := f.List(ctx, ListFilter{ProjectID: 7}); len(list) != 3 {
		t.Fatalf("project's pages %+v", list)
	}
}

func TestAPageIDIsOnlyGoodForItsOwner(t *testing.T) {
	f := newFixture(t, 0)
	f.write(t, map[string]string{"a.md": "a", "b.md": "b"})
	page := f.publish(t, Input{Path: f.path("a.md")}, f.as(1, 0)).Page
	if again := f.publish(t, Input{Path: f.path("b.md"), PageID: page.ID}, f.as(1, 0)).Page; again.ID != page.ID || again.Version != 2 || again.Name != "a.md" {
		t.Fatalf("by id %+v", again)
	}
	f.refused(t, Input{Path: f.path("b.md"), PageID: page.ID}, f.as(2, 0), page.ID, "not one of your pages")
	f.refused(t, Input{Path: f.path("b.md"), PageID: "pg_99"}, f.as(1, 0), "not one of your pages")
	f.refused(t, Input{Path: f.path("b.md"), PageID: "7"}, f.as(1, 0), "not a page id")
}

func TestVersionsAreBounded(t *testing.T) {
	f := newFixture(t, 0)
	f.write(t, map[string]string{"a.md": "a"})
	for range MaxVersions {
		f.publish(t, Input{Path: f.path("a.md")}, f.as(1, 0))
	}
	f.refused(t, Input{Path: f.path("a.md")}, f.as(1, 0), "versions", "another name")
}

func TestTitlesAndNames(t *testing.T) {
	f := newFixture(t, 0)
	f.write(t, map[string]string{
		"plain.md":              "no heading",
		"mock.html":             "<html><head><TITLE>\n A mock-up &amp; more </TITLE></head>",
		"design/index.html":     "x",
		"change.patch":          "diff --git a/x b/x",
		"tricky.md":             "# a\u202eb\u200bc",
		"folder/README.md":      "# In a folder",
		"folder/pics/photo.png": "png",
	})
	for _, tc := range []struct{ path, title, name, kind string }{
		{"plain.md", "plain.md", "plain.md", KindMarkdown},
		{"mock.html", "A mock-up & more", "mock.html", KindHTML},
		{"design/index.html", "design/index.html", "design/index.html", KindHTML},
		{"change.patch", "change.patch", "change.patch", KindDiff},
		{"tricky.md", "abc", "tricky.md", KindMarkdown},
		{"folder", "In a folder", "folder", KindMarkdown},
	} {
		page := f.publish(t, Input{Path: f.path(tc.path)}, f.as(1, 0)).Page
		if page.Title != tc.title || page.Name != tc.name || page.Kind != tc.kind {
			t.Errorf("%s: title %q, name %q, kind %q", tc.path, page.Title, page.Name, page.Kind)
		}
	}
}

// ---- What travels --------------------------------------------------------------------------

func TestAFileBringsWhatItRefersTo(t *testing.T) {
	f := newFixture(t, 0)
	f.write(t, map[string]string{
		"docs/report.md": "![chart](img/chart%201.png \"t\") [data](<data.csv>) ![ref][pic] [web](https://example.com/x.png) [top](#top)\n" +
			"![gone](img/gone.png) ![up](../secret.txt) ![abs](/etc/passwd) ![hidden](.env)\n\n[pic]: img/ref.svg\n",
		"docs/img/chart 1.png": "png", "docs/img/ref.svg": "<svg/>", "docs/data.csv": "a,b", "docs/.env": "TOKEN=1", "docs/unused.png": "x",
		"secret.txt": "no",
	})
	published := f.publish(t, Input{Path: f.path("docs/report.md")}, f.as(1, 0))
	if got, want := f.fileNames(t, published.Page), []string{"data.csv", "img/chart 1.png", "img/ref.svg", "report.md"}; !reflect.DeepEqual(got, want) {
		t.Errorf("files %q, want %q", got, want)
	}
	skipped := strings.Join(published.Skipped, "\n")
	if len(published.Skipped) != 2 || !strings.Contains(skipped, "img/gone.png: no such file") || !strings.Contains(skipped, "../secret.txt: outside the page's folder") {
		t.Errorf("skipped %q", published.Skipped)
	}

	f.write(t, map[string]string{
		"mock/mock.html": `<link rel=stylesheet href="css/a.css"><script type="module" src='js/app.js'></script><img srcset="s.png 1x, l.png 2x">`,
		"mock/css/a.css": `@import "b.css"; body { background: url('../bg.png') }`, "mock/css/b.css": "i{}", "mock/bg.png": "x",
		"mock/js/app.js": `import { x } from "./lib.js"; fetch("data.json")`, "mock/js/lib.js": "export const x = 1", "mock/s.png": "s", "mock/l.png": "l",
		"mock/data.json": "{}",
	})
	html := f.publish(t, Input{Path: f.path("mock/mock.html"), Include: []string{"data.json"}}, f.as(1, 0))
	want := []string{"bg.png", "css/a.css", "css/b.css", "data.json", "js/app.js", "js/lib.js", "l.png", "mock.html", "s.png"}
	if got := f.fileNames(t, html.Page); !reflect.DeepEqual(got, want) || len(html.Skipped) != 0 {
		t.Errorf("files %q (skipped %q), want %q", got, html.Skipped, want)
	}
	for _, include := range []string{"../secret.txt", "/etc/passwd", ".env", "missing.json"} {
		if _, err := f.Publish(context.Background(), Input{Path: f.path("mock/mock.html"), Include: []string{include}}, f.as(1, 0)); err == nil {
			t.Errorf("including %s was accepted", include)
		}
	}
}

func TestAFolderGoesWholeButNothingHidden(t *testing.T) {
	f := newFixture(t, 0)
	f.write(t, map[string]string{"site/index.html": "x", "site/README.md": "r", "site/a/b.json": "{}", "site/.git/config": "c", "site/.env": "e", "empty/a.txt": "x"})
	if err := os.Symlink(f.path("site/README.md"), f.path("site/link.md")); err != nil {
		t.Fatal(err)
	}
	page := f.publish(t, Input{Path: f.path("site")}, f.as(1, 0)).Page
	if got, want := f.fileNames(t, page), []string{"README.md", "a/b.json", "index.html"}; !reflect.DeepEqual(got, want) {
		t.Errorf("files %q, want %q", got, want)
	}
	if page.Kind != KindHTML {
		t.Errorf("kind %s: index.html comes before README.md", page.Kind)
	}
	f.refused(t, Input{Path: f.path("empty")}, f.as(1, 0), "has no index.md")
	f.refused(t, Input{Path: f.root}, f.as(1, 0), "not your whole working directory")
}

func TestOnlyFilesInThePublishersDirectories(t *testing.T) {
	f := newFixture(t, 0)
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.write(t, map[string]string{"page.md": "![x](linked.md) ![y](dir/secret.md)", "binary.md": "\xff\xfe", "blank.md": ""})
	for link, target := range map[string]string{"linked.md": secret, "dir": outside} {
		if err := os.Symlink(target, f.path(link)); err != nil {
			t.Fatal(err)
		}
	}
	by := f.as(1, 0)
	f.refused(t, Input{Path: secret}, by, "inside your working or job directory")
	f.refused(t, Input{Path: f.path("linked.md")}, by, "could not be read")
	f.refused(t, Input{Path: f.root + "/../" + filepath.Base(outside) + "/secret.md"}, by, "could not be read")
	f.refused(t, Input{Path: f.path("dir")}, by, "cannot be published")
	f.refused(t, Input{Path: "page.md"}, by, "Name the file")
	f.refused(t, Input{Path: f.path("page.md")}, Publisher{}, "directory you may publish from")
	f.refused(t, Input{Path: f.path("binary.md")}, by, "UTF-8")
	f.refused(t, Input{Path: f.path("blank.md")}, by, "not empty")

	published := f.publish(t, Input{Path: f.path("page.md")}, by)
	if got := f.fileNames(t, published.Page); len(got) != 1 || len(published.Skipped) != 2 || !strings.Contains(published.Skipped[0], "outside your directories") {
		t.Errorf("a link out came along: files %q, skipped %q", got, published.Skipped)
	}
}

// TestAFIFOIsRefusedNotWaitedFor: opening a FIFO with no writer would otherwise hang the publish.
func TestAFIFOIsRefusedNotWaitedFor(t *testing.T) {
	f := newFixture(t, 0)
	if err := syscall.Mkfifo(f.path("pipe.md"), 0o600); err != nil {
		t.Skip("no FIFOs here:", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := f.Publish(context.Background(), Input{Path: f.path("pipe.md")}, f.as(1, 0))
		var refusal *RefusedError
		if !errors.As(err, &refusal) {
			t.Errorf("a FIFO: %v, want a refusal", err)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("publishing a FIFO waited for a writer")
	}
}

// ---- Limits --------------------------------------------------------------------------------

func TestLimitsAreRefusedByName(t *testing.T) {
	f := newFixture(t, 0)
	big := string(bytes.Repeat([]byte("x"), MaxFileBytes))
	f.write(t, map[string]string{
		"entry.md":  string(bytes.Repeat([]byte("x"), MaxEntryBytes+1)),
		"one.md":    "![](too-big.bin)",
		"three.md":  "![](1.bin) ![](2.bin) ![](3.bin)",
		"1.bin":     big,
		"2.bin":     big + "",
		"3.bin":     big,
		"atmost.md": string(bytes.Repeat([]byte("x"), MaxEntryBytes)),
	})
	f.write(t, map[string]string{"too-big.bin": big + "x"})
	by := f.as(1, 0)
	f.refused(t, Input{Path: f.path("entry.md")}, by, "entry.md", "2 MB")
	f.refused(t, Input{Path: f.path("one.md")}, by, "too-big.bin", "10 MB")
	f.refused(t, Input{Path: f.path("three.md")}, by, "25 MB")
	f.publish(t, Input{Path: f.path("atmost.md")}, by)

	many := map[string]string{"many/index.md": "x"}
	for i := range MaxFiles {
		many["many/"+strings.Repeat("a", 1+i%100)+string(rune('a'+i/100))+".txt"] = "x"
	}
	f.write(t, many)
	f.refused(t, Input{Path: f.path("many")}, by, "200 files")
}

func TestTheQuotaCountsABlobOnce(t *testing.T) {
	f := newFixture(t, 10)
	f.write(t, map[string]string{"a.md": "12345678", "b.md": "other"})
	f.publish(t, Input{Path: f.path("a.md")}, f.as(1, 0))
	f.publish(t, Input{Path: f.path("a.md")}, f.as(1, 0)) // the same bytes cost nothing
	f.refused(t, Input{Path: f.path("b.md")}, f.as(1, 0), "ask the human")
}

// ---- Reading, viewed, deleting and the sweep -----------------------------------------------

func TestOpenFindsOnlyAVersionsOwnPaths(t *testing.T) {
	f := newFixture(t, 0)
	ctx := context.Background()
	f.write(t, map[string]string{"a.md": "![](p.png)", "p.png": "png"})
	page := f.publish(t, Input{Path: f.path("a.md")}, f.as(1, 0)).Page
	found, file, err := f.Open(ctx, page.ID, 1, "p.png")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(file)
	_ = file.Close()
	if string(data) != "png" || found.Type != "image/png" {
		t.Errorf("got %q as %s", data, found.Type)
	}
	for _, name := range []string{"", ".", "../a.md", "./p.png", "/p.png", "P.png", found.sha} {
		if _, _, err := f.Open(ctx, page.ID, 1, name); !errors.Is(err, ErrNotFound) {
			t.Errorf("opening %q: %v", name, err)
		}
	}
	for _, id := range []string{"pg_2", "1", "", "pg_-1", "pg_x"} {
		if _, err := f.Get(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("page %q: %v", id, err)
		}
	}
	if _, err := f.Version(ctx, page.ID, 2); !errors.Is(err, ErrNotFound) {
		t.Errorf("version 2: %v", err)
	}
}

func TestViewed(t *testing.T) {
	f := newFixture(t, 0)
	ctx := context.Background()
	f.write(t, map[string]string{"a.md": "a"})
	page := f.publish(t, Input{Path: f.path("a.md")}, f.as(1, 0)).Page
	if marked, err := f.SetViewed(ctx, page.ID, 1); err != nil || !marked.Viewed {
		t.Fatalf("marked %+v, %v", marked, err)
	}
	if _, err := f.SetViewed(ctx, page.ID, 2); !errors.Is(err, ErrNotFound) {
		t.Errorf("a version that does not exist: %v", err)
	}
	if cleared, err := f.SetViewed(ctx, page.ID, 0); err != nil || cleared.Viewed {
		t.Fatalf("cleared %+v, %v", cleared, err)
	}
}

func TestDeletedPagesLoseTheirBlobsAtTheSweep(t *testing.T) {
	f := newFixture(t, 0)
	ctx := context.Background()
	f.write(t, map[string]string{"a.md": "shared", "b.md": "shared", "c.md": "alone"})
	a := f.publish(t, Input{Path: f.path("a.md")}, f.as(1, 0)).Page
	f.publish(t, Input{Path: f.path("b.md")}, f.as(1, 0))
	c := f.publish(t, Input{Path: f.path("c.md")}, f.as(1, 0)).Page
	stray := filepath.Join(f.opts.Dir, "notes.txt")
	if err := os.WriteFile(stray, []byte("not ours"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, page := range []Page{a, c} {
		if err := f.Delete(ctx, page.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Delete(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting twice: %v", err)
	}
	if removed, err := f.Sweep(ctx); err != nil || removed != 0 {
		t.Fatalf("a sweep took %d young blobs, %v", removed, err)
	}
	f.now = f.now.Add(2 * blobGrace)
	if removed, err := f.Sweep(ctx); err != nil || removed != 1 {
		t.Fatalf("the sweep took %d blobs, %v; want only c's", removed, err)
	}
	if _, text, err := f.Text(ctx, "pg_2", 1); err != nil || text != "shared" {
		t.Errorf("b lost the blob it shared: %q, %v", text, err)
	}
	if _, err := os.Stat(stray); err != nil {
		t.Errorf("the sweep took a file that is not a blob: %v", err)
	}
}

func TestAJobsPagesGoWithItsRecord(t *testing.T) {
	f := newFixture(t, 0)
	ctx := context.Background()
	id, err := f.db.InsertJob(ctx, store.JobRecord{Title: "t", BriefMD: "b", State: "done", CreatedAt: f.now, SettledAt: f.now})
	if err != nil {
		t.Fatal(err)
	}
	f.write(t, map[string]string{"a.md": "a"})
	mine := f.publish(t, Input{Path: f.path("a.md")}, f.as(id, 5)).Page
	kept := f.publish(t, Input{Path: f.path("a.md")}, f.as(0, 5)).Page
	if deleted, _, err := f.db.DeleteJobs(ctx, []int64{id}); err != nil || deleted != 1 {
		t.Fatalf("deleted %d, %v", deleted, err)
	}
	if _, err := f.Get(ctx, mine.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the job's page outlived it: %v", err)
	}
	if _, err := f.Version(ctx, kept.ID, 1); err != nil {
		t.Errorf("the project's page went too: %v", err)
	}
}
