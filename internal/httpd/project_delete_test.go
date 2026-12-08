package httpd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/herdr/fake"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/store"
)

// storeOps deletes for real, so the route's guard and the store's delete are tested together.
type storeOps struct {
	fakeOps
	db *store.Store
}

func (o storeOps) DeleteProject(ctx context.Context, id int64, slug string) (store.ProjectDeletion, error) {
	return o.db.DeleteProject(ctx, id, slug)
}

func TestProjectDeleteIsGuarded(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	service := projects.New(projects.Options{Store: db, Home: home})
	jobService := jobs.New(jobs.Options{Store: db, Herdr: fake.New(), Synchronous: true,
		Launch: jobs.LaunchOptions{StateDir: t.TempDir(), Executable: "/bin/crowsnest", AgentSocket: "/tmp/test.sock"}})
	h := newHarness(t, harnessOptions{projects: service, jobs: jobService, ops: storeOps{db: db}})
	cookie := h.login()
	send := func(method, target, body string) (int, string) {
		t.Helper()
		response := h.do(withCookie(request(method, target, body), cookie))
		return response.Code, response.Body.String()
	}
	if code, body := send(http.MethodPost, "/api/v1/projects", fmt.Sprintf(`{"name":"Old","dir":%q}`, repo)); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	now := time.Now()
	job, _ := db.InsertJob(ctx, store.JobRecord{Title: "running", State: "running", ProjectID: 1, CreatedAt: now})

	code, body := send(http.MethodGet, "/api/v1/projects/old/delete", "")
	if code != http.StatusOK || !strings.Contains(body, `"allowed":false`) || !strings.Contains(body, "archive it first") {
		t.Fatalf("preview of a live project: %d %s", code, body)
	}
	if code, _ := send(http.MethodPut, "/api/v1/projects/old", fmt.Sprintf(`{"name":"Old","dir":%q,"archived":true}`, repo)); code != http.StatusOK {
		t.Fatalf("archive: %d", code)
	}
	if code, body := send(http.MethodDelete, "/api/v1/projects/old", `{"confirm":true}`); code != http.StatusConflict || !strings.Contains(body, "not finished") {
		t.Fatalf("delete with a live job: %d %s", code, body)
	}
	record, _ := db.GetJob(ctx, job)
	record.State, record.SettledAt = "done", now
	_ = db.UpdateJob(ctx, record)
	if code, _ := send(http.MethodDelete, "/api/v1/projects/old", `{}`); code != http.StatusConflict {
		t.Fatalf("delete without confirm: %d", code)
	}
	code, body = send(http.MethodGet, "/api/v1/projects/old/delete", "")
	var preview struct{ Data projectDeleteView }
	if code != http.StatusOK || json.Unmarshal([]byte(body), &preview) != nil || !preview.Data.Allowed || preview.Data.Holdings.Jobs != 1 {
		t.Fatalf("preview: %d %s", code, body)
	}
	if code, body := send(http.MethodDelete, "/api/v1/projects/old", `{"confirm":true}`); code != http.StatusOK || !strings.Contains(body, `"jobs":1`) {
		t.Fatalf("delete: %d %s", code, body)
	}
	if code, _ := send(http.MethodGet, "/api/v1/projects/old", ""); code != http.StatusNotFound {
		t.Fatalf("the project is still served: %d", code)
	}
	if _, err := os.Stat(repo); err != nil {
		t.Fatal("the folder on disk was touched")
	}
}
