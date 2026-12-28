package httpd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/herdr/fake"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/layout"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/store"
)

type closeRig struct {
	t      *testing.T
	h      *harness
	db     *store.Store
	herdr  *fake.Fake
	keeper *layout.Keeper
	cookie *http.Cookie
	repo   string
	space  string
	pane   string
}

// newCloseRig is project "old" with its own Space open and one running job.
func newCloseRig(t *testing.T) *closeRig {
	t.Helper()
	ctx := context.Background()
	db, err := store.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	home := t.TempDir()
	r := &closeRig{t: t, db: db, herdr: fake.New(), repo: filepath.Join(home, "repo")}
	if err := os.MkdirAll(r.repo, 0o700); err != nil {
		t.Fatal(err)
	}
	r.keeper = layout.New(layout.Options{Herdr: r.herdr, Store: db, OrchestratorDir: t.TempDir()})
	jobService := jobs.New(jobs.Options{Store: db, Herdr: r.herdr, Synchronous: true,
		Launch: jobs.LaunchOptions{StateDir: t.TempDir(), Executable: "/bin/crowsnest", AgentSocket: "/tmp/test.sock"}})
	r.h = newHarness(t, harnessOptions{projects: projects.New(projects.Options{Store: db, Home: home}), jobs: jobService, herdr: r.herdr, projectSpaces: r.keeper})
	r.cookie = r.h.login()
	if code, body := r.send(http.MethodPost, "/api/v1/projects", fmt.Sprintf(`{"name":"Old","dir":%q}`, r.repo)); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	if r.pane, err = r.keeper.LeadPane(1)(ctx, r.repo, nil); err != nil {
		t.Fatal(err)
	}
	pane, err := r.herdr.PaneGet(ctx, r.pane)
	if err != nil {
		t.Fatal(err)
	}
	r.space = pane.WorkspaceID
	if _, err := db.InsertJob(ctx, store.JobRecord{Title: "Widget", State: "running", ProjectID: 1, Engine: "claude", Role: "builder", VerifiedJSON: "[]", NotVerifiedJSON: "[]", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *closeRig) send(method, target, body string) (int, string) {
	r.t.Helper()
	response := r.h.do(withCookie(request(method, target, body), r.cookie))
	return response.Code, response.Body.String()
}

func (r *closeRig) plan() projectClosePlan {
	r.t.Helper()
	code, body := r.send(http.MethodGet, "/api/v1/projects/old/close", "")
	var out struct{ Data projectClosePlan }
	if err := json.Unmarshal([]byte(body), &out); code != http.StatusOK || err != nil {
		r.t.Fatalf("plan: %d %s", code, body)
	}
	return out.Data
}

func (r *closeRig) close(plan projectClosePlan, archive bool) (int, projectCloseResult) {
	r.t.Helper()
	code, body := r.send(http.MethodPost, "/api/v1/projects/old/close", fmt.Sprintf(`{"confirm":true,"fingerprint":%q,"archive":%t}`, plan.Fingerprint, archive))
	var out struct{ Data projectCloseResult }
	_ = json.Unmarshal([]byte(body), &out)
	return code, out.Data
}

func (r *closeRig) archived() bool {
	r.t.Helper()
	project, err := r.db.GetProject(context.Background(), 1)
	if err != nil {
		r.t.Fatal(err)
	}
	return !project.ArchivedAt.IsZero()
}

func TestProjectCloseShowsThenStopsAndArchives(t *testing.T) {
	r := newCloseRig(t)
	plan := r.plan()
	if len(plan.Jobs) != 1 || len(plan.Spaces) != 1 || plan.Fingerprint == "" || plan.Archived {
		t.Fatalf("plan %+v", plan)
	}
	if code, _ := r.send(http.MethodPost, "/api/v1/projects/old/close", fmt.Sprintf(`{"fingerprint":%q}`, plan.Fingerprint)); code != http.StatusConflict {
		t.Fatalf("without confirm: %d", code)
	}
	// Something opened since: refused, and nothing is touched.
	if _, err := r.keeper.OpenTerminal(context.Background(), r.space, nil); err != nil {
		t.Fatal(err)
	}
	if code, _ := r.close(plan, true); code != http.StatusConflict || len(r.herdr.Closed()) != 0 || r.archived() {
		t.Fatalf("a stale plan: %d, closed %v", code, r.herdr.Closed())
	}
	code, result := r.close(r.plan(), true)
	if code != http.StatusOK || !result.Done || !result.Archived || !r.archived() {
		t.Fatalf("close: %d %+v", code, result)
	}
	if job, _ := r.db.GetJob(context.Background(), 1); job.State != "cancelled" {
		t.Fatalf("the job is %s", job.State)
	}
	if closed := r.herdr.Closed(); len(closed) != 1 || closed[0] != r.space {
		t.Fatalf("closed %v", closed)
	}
	if _, err := os.Stat(r.repo); err != nil {
		t.Fatal("the folder was touched")
	}
}

// A Space that will not close keeps the project in the tree, so nothing runs out of sight.
func TestProjectCloseDoesNotArchiveWhatIsStillOpen(t *testing.T) {
	r := newCloseRig(t)
	r.herdr.FailNext("workspace.close", errors.New("herdr said no"))
	code, result := r.close(r.plan(), true)
	if code != http.StatusOK || result.Done || result.Archived || r.archived() {
		t.Fatalf("close: %d %+v", code, result)
	}
	if last := result.Steps[len(result.Steps)-1]; last.OK || !strings.Contains(last.Error, "herdr said no") {
		t.Fatalf("steps %+v", result.Steps)
	}
	if code, result := r.close(r.plan(), true); code != http.StatusOK || !result.Done || !r.archived() {
		t.Fatalf("again: %d %+v", code, result)
	}
}

// slowSpaces gives the project a job while its Spaces close, as a schedule may.
type slowSpaces struct {
	*layout.Keeper
	meanwhile func()
}

func (s slowSpaces) CloseProjectSpaces(ctx context.Context, id int64, shown []layout.ProjectSpace) ([]layout.SpaceClosed, error) {
	s.meanwhile()
	return s.Keeper.CloseProjectSpaces(ctx, id, shown)
}

func TestProjectCloseSeesWorkThatStartedMeanwhile(t *testing.T) {
	r := newCloseRig(t)
	r.h.server.deps.ProjectSpaces = slowSpaces{r.keeper, func() {
		_, _ = r.db.InsertJob(context.Background(), store.JobRecord{Title: "Scheduled", State: "queued", ProjectID: 1, Engine: "claude", Role: "builder", VerifiedJSON: "[]", NotVerifiedJSON: "[]", CreatedAt: time.Now()})
	}}
	if code, result := r.close(r.plan(), true); code != http.StatusOK || result.Done || r.archived() || !strings.Contains(fmt.Sprint(result.Steps), "j_2 was started meanwhile") {
		t.Fatalf("close: %d %+v", code, result)
	}
}

// goneAfter cannot be read once the project is archived.
type goneAfter struct {
	*layout.Keeper
	archived func() bool
}

func (l goneAfter) ProjectSpaces(ctx context.Context, id int64) ([]layout.ProjectSpace, error) {
	if l.archived() {
		return nil, errors.New("herdr went away")
	}
	return l.Keeper.ProjectSpaces(ctx, id)
}

func TestProjectCloseTakesTheArchiveBack(t *testing.T) {
	r := newCloseRig(t)
	if err := os.RemoveAll(r.repo); err != nil {
		t.Fatal(err)
	}
	r.h.server.deps.ProjectSpaces = goneAfter{Keeper: r.keeper, archived: r.archived}
	code, result := r.close(r.plan(), true)
	if code != http.StatusOK || result.Done || result.Archived || r.archived() {
		t.Fatalf("close: %d %+v", code, result)
	}
}

func TestProjectWithItsFolderGoneCanBeArchived(t *testing.T) {
	r := newCloseRig(t)
	if err := os.Remove(r.repo); err != nil {
		t.Fatal(err)
	}
	if code, result := r.close(r.plan(), true); code != http.StatusOK || !result.Done || !r.archived() {
		t.Fatalf("close: %d %+v", code, result)
	}
}

func TestProjectCloseNeedsASession(t *testing.T) {
	r := newCloseRig(t)
	for _, req := range []*http.Request{request(http.MethodGet, "/api/v1/projects/old/close", ""), request(http.MethodPost, "/api/v1/projects/old/close", `{"confirm":true}`)} {
		if response := r.h.do(req); response.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d", req.Method, response.Code)
		}
	}
}
