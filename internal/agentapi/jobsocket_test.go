package agentapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jclement/crowsnest/internal/agentid"
	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/questions"
)

// A sandboxed job's own socket answers that job's agent only.
func TestJobSocketPinsTheCallerToItsJob(t *testing.T) {
	f := startSocket(t)
	ctx := context.Background()
	id, _ := startRunningJobIn(t, f)
	server := NewServer(ServerOptions{Questions: questions.New(questions.Options{Store: f.db, Hub: hub.New()}), Identity: f.identity, Jobs: f.jobs, Hub: f.hub, Version: "test"})
	sockets := NewJobSockets(ctx, server)
	path := filepath.Join(shortDir(t), "sb", "sock", "agent.sock")
	if err := sockets.Open(ctx, id, path); err != nil {
		t.Fatal(err)
	}
	mine := NewClient(path, f.token(t, "w5:p1", id)).WithJob(id)
	if job, err := mine.UpdateJob(ctx, id, jobs.UpdateInput{Progress: "inside the sandbox"}); err != nil || job.Progress != "inside the sandbox" {
		t.Fatalf("the job's own agent was refused: %+v %v", job, err)
	}
	start, err := f.identity.Mint(ctx, agentid.Binding{PaneID: "w5:p1", JobID: id, Kind: agentid.KindStart})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewClient(path, start).WithJob(id).UpdateJob(ctx, id, jobs.UpdateInput{Progress: "start token"}); err != nil {
		t.Fatalf("the job's start token was refused: %v", err)
	}
	for name, client := range map[string]*Client{
		"no token":         NewClient(path, ""),
		"another job":      NewClient(path, f.token(t, "w7:p1", "j_99")).WithJob(id),
		"the orchestrator": NewClient(path, f.token(t, "w1:p1", "")),
		"a made-up token":  NewClient(path, "cnt_not-a-real-one"),
	} {
		if _, err := client.UpdateJob(ctx, id, jobs.UpdateInput{Progress: "x"}); !isStatus(err, 403) {
			t.Errorf("%s: %v, want 403", name, err)
		}
		if _, err := client.CreateJob(ctx, jobs.CreateInput{Brief: "x", Dir: t.TempDir()}); !isStatus(err, 403) {
			t.Errorf("%s create: %v, want 403", name, err)
		}
	}
	response, err := unixHTTP(path).Get("http://crowsnest/api/v1/health")
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("health: %v %v", response, err)
	}
	_ = response.Body.Close()
	sockets.Close(id)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the socket was left after Close: %v", err)
	}
}
