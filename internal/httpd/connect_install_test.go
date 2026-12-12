//go:build integration

package httpd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/jclement/crowsnest/internal/connect"
	"github.com/jclement/crowsnest/internal/link"
)

func TestConnectInstall(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	b := connect.New(2769)
	defer b.Disconnect()
	h.server.deps.Connect = b
	h.server.deps.Clients = os.DirFS("../../cmd/crowsnest")
	h.server.handler = h.server.middleware(h.server.routes())
	server := httptest.NewServer(h.server.Handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	login := h.login()
	res := h.do(withCookie(request("POST", link.Base+"action", `{"action":"invite"}`), login))
	var result struct{ Data struct{ Invite string } }
	if json.Unmarshal(res.Body.Bytes(), &result) != nil || len(result.Data.Invite) != 64 {
		t.Fatal("invalid invitation")
	}
	// Use a temporary home and a private script so the invitation stays out of argv.
	script := fmt.Sprintf("{ printf '%%s\\n' 'invite=%s'; curl -fsS '%s%sdownload/start'; } | sh -s -- '%s'\n", result.Data.Invite, server.URL, link.Base, server.URL)
	testFile := t.TempDir() + "/install.sh"
	if err := os.WriteFile(testFile, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, "sh", testFile)
	child.Env = append(os.Environ(), "HOME="+t.TempDir(), "TERM=xterm-256color")
	tty, err := pty.StartWithSize(child, &pty.Winsize{Rows: 24, Cols: 90})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tty.Close() }()
	var mu sync.Mutex
	var output strings.Builder
	go func() {
		data := make([]byte, 8192)
		for {
			n, err := tty.Read(data)
			mu.Lock()
			output.Write(data[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	wait := func(label string) {
		t.Helper()
		for ctx.Err() == nil {
			mu.Lock()
			ok := strings.Contains(output.String(), label)
			mu.Unlock()
			if ok {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("terminal did not show %q", label)
	}
	wait("Connected to")
	if !b.Status().Online {
		t.Fatal("pairing lost")
	}
	if runtime.GOOS == "darwin" && strings.Contains(b.Status().Services, "prettyprompt") {
		t.Log("detected prettyprompt")
	}
	if _, err = io.WriteString(tty, "r"); err != nil {
		t.Fatal(err)
	}
	wait("RULES")
	if _, err = io.WriteString(tty, "q"); err != nil {
		t.Fatal(err)
	}
	if err = child.Wait(); err != nil {
		t.Fatal(err)
	}
	if b.Status().Name != "" {
		t.Fatal("client did not disconnect")
	}
}

// Optional on Unix. Exercise the actual PowerShell download and decompression,
// replacing only the final Windows process launch with a PE machine check.
func TestConnectInstallPowerShell(t *testing.T) {
	if os.Getenv("CROWSNEST_TEST_PWSH") != "1" {
		t.Skip("requires pwsh")
	}
	h := newHarness(t, harnessOptions{})
	h.server.deps.Connect = connect.New(2769)
	h.server.deps.Clients = os.DirFS("../../cmd/crowsnest")
	h.server.handler = h.server.middleware(h.server.routes())
	server := httptest.NewServer(h.server.Handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	const test = `
$ErrorActionPreference = "Stop"
$base=$env:TEST_ORIGIN
$script=Invoke-RestMethod "$base/api/v1/connect/download/start.ps1"
$null=[scriptblock]::Create($script)
$launch='if ($Invite) { $Invite | & $exe $Base --pair } else { & $exe $Base }'
if (!$script.Contains($launch)) {throw "installer launch line missing"}
$stub='
$bin=[IO.File]::ReadAllBytes($exe)
$pe=[BitConverter]::ToInt32($bin,60)
if ([BitConverter]::ToUInt16($bin,$pe+4) -ne $expected) {throw "wrong architecture"}
Write-Output $arch'
$env:PROCESSOR_ARCHITEW6432=""
foreach ($cpu in "AMD64","ARM64") {
 $env:PROCESSOR_ARCHITECTURE=$cpu
 $expected=if ($cpu -eq "ARM64") {0xaa64} else {0x8664}
 & ([scriptblock]::Create($script.Replace($launch,$stub))) $base "test"
}
`
	cmd := exec.CommandContext(ctx, "pwsh", "-NoProfile", "-NonInteractive", "-Command", test)
	cmd.Env = append(os.Environ(), "TEST_ORIGIN="+server.URL)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "AMD64") || !strings.Contains(string(out), "ARM64") {
		t.Fatal(err, string(out))
	}
}
