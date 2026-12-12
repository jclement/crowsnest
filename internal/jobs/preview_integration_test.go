//go:build integration

package jobs

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/connect"
	"github.com/jclement/crowsnest/internal/link"
	"github.com/jclement/crowsnest/internal/sandbox"
)

// A real local VM, HTTP app, Connect broker and laptop binary. No Claude account.
func TestIntegrationPreview(t *testing.T) {
	if os.Getenv("CROWSNEST_TEST_PREVIEW") != "1" {
		t.Skip("mise run test:preview")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	client := filepath.Join(t.TempDir(), "crowlink")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", client, "../../cmd/crowlink").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	s := newSandboxRig(t)
	names := sandbox.Names{Prefix: "cntest-preview" + link.Token(3) + "-"}
	s.svc.opts.Sandbox.Names = names
	job := s.startSandboxed("Preview")
	vm := names.Project(s.project)
	if job.SandboxName != vm {
		t.Fatal(job.SandboxName)
	}
	run := sandbox.ExecRunner("")
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "index.html"), []byte("preview inside VM"), 0600); err != nil {
		t.Fatal(err)
	}
	args, err := sandbox.CreateArgs(sandbox.CreateSpec{Name: vm, Workspace: work, CPUs: 2, Memory: "4g", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = run(ctx, args...); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop, done := context.WithTimeout(context.Background(), time.Minute)
		defer done()
		if _, err := run(stop, sandbox.RemoveArgs(vm)...); err != nil {
			t.Error(err)
		}
	}()
	go func() {
		_, _ = run(ctx, sandbox.ExecArgs(vm, work, false, "python3", "-m", "http.server", "5173", "--bind", "0.0.0.0")...)
	}()
	s.svc.opts.Sandbox.Run = run
	broker := connect.New(2769)
	web := httptest.NewServer(http.HandlerFunc(broker.Socket))
	defer web.Close()
	cmd := exec.CommandContext(ctx, client, web.URL)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	defer broker.Disconnect()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(line, "\"")
	code, _, _ := strings.Cut(rest, "\"")
	if err := broker.Pair(code); err != nil {
		t.Fatal(err)
	}
	if err := broker.Forward(5173, s.project, func() (int, func(), error) { return s.svc.PublishPreview(ctx, job.ID, 5173) }); err != nil {
		t.Fatal(err)
	}
	httpClient := http.Client{Timeout: 3 * time.Second}
	for attempt := 0; attempt < 45; attempt++ {
		time.Sleep(time.Second)
		p := broker.Status().Ports[0]
		if p.Local == 0 {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, "GET", "http://"+link.Addr(p.Local), nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := httpClient.Do(req)
		if err != nil {
			continue
		}
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || string(body) != "preview inside VM" {
			t.Fatalf("preview response %q %v", body, err)
		}
		broker.Remove(5173)
		t.Logf("verified VM %s port 5173 through computer port %d", vm, p.Local)
		return
	}
	t.Fatal("VM preview never became reachable")
}
