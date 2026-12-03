package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/agentapi"
	"github.com/jclement/crowsnest/internal/agentid"
	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/schedule"
	"github.com/jclement/crowsnest/internal/store"
)

// scheduleSocket serves the agent API with a real schedule service behind scheduleProxy; the
// exported token's pane (w2:p3) is the orchestrator.
func scheduleSocket(t *testing.T) *schedule.Service {
	t.Helper()
	db, err := store.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	questionService := questions.New(questions.Options{Store: db})
	service := schedule.New(schedule.Options{KV: db, Store: db, StateDir: t.TempDir(), Questions: questionService, Journal: journal.New(db, nil, nil, nil)})
	proxy := &scheduleProxy{}
	proxy.service.Store(service)
	identity := agentid.New(db, nil)
	token, err := identity.Mint(context.Background(), agentid.Binding{PaneID: "w2:p3", Kind: agentid.KindPane})
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("/tmp", "cn-sched-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "agent.sock")
	ctx, cancel := context.WithCancel(context.Background())
	listener, err := agentapi.Listen(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = agentapi.NewServer(agentapi.ServerOptions{Questions: questionService, Identity: identity, Schedules: proxy,
			ScheduleActor: func(_ context.Context, pane string) (schedule.Actor, bool) {
				return schedule.Actor{Subject: schedule.SubjectOrchestrator}, pane == "w2:p3"
			}}).Serve(ctx, listener)
		close(done)
	}()
	t.Cleanup(func() { cancel(); <-done })
	t.Setenv(agentapi.EnvSocket, path)
	t.Setenv(agentapi.EnvToken, token)
	t.Setenv(agentapi.EnvJob, "")
	return service
}

func TestScheduleCLI(t *testing.T) {
	service := scheduleSocket(t)
	out, code, err := runCLI(t, "# Digest\nWrite the digest.\n", "schedule", "add", "digest", "--every", "1d", "--after", "17:00", "--body-file", "-")
	if code != 0 || err != nil || !strings.Contains(out, "does not run until the human approves it") {
		t.Fatalf("add: %q %d %v", out, code, err)
	}
	if out, code, err = runCLI(t, "", "schedule", "edit", "digest", "--after", "-"); code != 0 || err != nil {
		t.Fatalf("edit: %q %d %v", out, code, err)
	}
	row := service.AgentList(context.Background(), schedule.Actor{Subject: "orchestrator"}).Tasks[0]
	if row.After != "" || row.Every != "1d" || !strings.Contains(row.BodyMD, "Write the digest.") {
		t.Fatalf("after the edit: %+v", row)
	}
	if out, code, err = runCLI(t, "", "schedule", "list"); code != 0 || !strings.Contains(out, "**digest** (yours)") {
		t.Fatalf("list: %q %d %v", out, code, err)
	}
	if out, code, err = runCLI(t, "", "schedule", "add", "fast", "--every", "10m", "--body", "x"); code == 0 || !strings.Contains(out+errText(err), "too often") {
		t.Fatalf("10m: %q %d %v", out, code, err)
	}
	if out, code, err = runCLI(t, "", "schedule", "off", "digest"); code != 0 || !strings.Contains(out, "Switched off") {
		t.Fatalf("off: %q %d %v", out, code, err)
	}
	if out, code, err = runCLI(t, "", "schedule", "rm", "digest"); code != 0 || !strings.Contains(out, "Removed") {
		t.Fatalf("rm: %q %d %v", out, code, err)
	}
}

func TestScheduleActorOfNeedsAStandingAgent(t *testing.T) {
	proxy := &scheduleProxy{refs: &jobRefs{}}
	for _, pane := range []string{"", "w1:p1"} {
		if _, ok := proxy.actorOf(context.Background(), pane); ok {
			t.Fatalf("pane %q is no standing agent", pane)
		}
	}
	if _, err := proxy.AgentCreate(context.Background(), schedule.Actor{Subject: "orchestrator"}, schedule.ScheduleInput{}); err == nil {
		t.Fatal("a proxy without a service must refuse")
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
