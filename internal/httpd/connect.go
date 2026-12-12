package httpd

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/connect"
	"github.com/jclement/crowsnest/internal/link"
)

func (s *Server) registerConnect(mux *http.ServeMux) {
	b := s.deps.Connect
	if b == nil {
		return
	}
	mux.HandleFunc("GET "+link.Base+"socket", b.Socket)
	mux.HandleFunc("GET "+link.Base+"download/{file}", s.downloadClient)
	mux.Handle("GET "+link.Base+"status", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { writeData(w, 200, b.Status()) })))
	mux.Handle("POST "+link.Base+"action", s.requireAuth(http.HandlerFunc(s.connectAction)))
}

func (s *Server) connectAction(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Action, Code, Job string
		Port              int
		Enabled           bool
	}
	if !decodeSmall(w, r, &input, "Choose a Connect action") {
		return
	}
	b := s.deps.Connect
	var err error
	switch input.Action {
	case "pair":
		err = b.Pair(input.Code)
	case "disconnect":
		b.Disconnect()
	case "fallback":
		b.Fallback(input.Enabled)
	case "remove":
		b.Remove(input.Port)
	case "forward":
		var publish connect.Publisher
		var project int64
		if input.Job != "" {
			service := s.jobService(w)
			if service == nil {
				return
			}
			job, e := service.Get(r.Context(), input.Job)
			if e != nil {
				s.writeJobError(w, r, e)
				return
			}
			if job.Sandbox {
				project = job.ProjectID
				publish = func() (int, func(), error) { return service.PublishPreview(r.Context(), input.Job, input.Port) }
			}
		}
		err = b.Forward(input.Port, project, publish)
	case "open":
		err = errors.New("wait for this port to be forwarded")
		for _, p := range b.Status().Ports {
			if p.Port == input.Port && p.Local > 0 {
				ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
				_, err = b.Call(ctx, link.Message{Kind: "open", Text: "http://" + link.Addr(p.Local) + "/"})
				cancel()
				break
			}
		}
	default:
		err = errors.New("unknown action")
	}
	if err != nil {
		writeError(w, 400, codeValidation, err.Error())
		return
	}
	writeData(w, 200, b.Status())
}

const bootstrap = `set -eu
umask 077
base=$1
case "$(uname -s)" in Darwin) os=darwin;; Linux) os=linux;; *) echo "Requires macOS or Linux" >&2; exit 1;; esac
case "$(uname -m)" in x86_64|amd64) arch=amd64;; arm64|aarch64) arch=arm64;; *) echo "Requires x86-64 or ARM64" >&2; exit 1;; esac
dir=$(mktemp -d)
trap 'rm -f "$dir/client" "$dir/client.gz"; rmdir "$dir"' EXIT
file=crowlink-$os-$arch.gz
case "$file" in
@checks@
*) echo "Client unavailable" >&2; exit 1;;
esac
curl -fsS "$base/api/v1/connect/download/$file" -o "$dir/client.gz"
if command -v sha256sum >/dev/null; then actual=$(sha256sum "$dir/client.gz"); else actual=$(shasum -a 256 "$dir/client.gz"); fi
[ "${actual%% *}" = "$expected" ] || { echo "Client checksum mismatch" >&2; exit 1; }
gzip -dc "$dir/client.gz" > "$dir/client"
chmod 700 "$dir/client"
"$dir/client" "$base" </dev/tty
`

func (s *Server) downloadClient(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	w.Header().Set("Cache-Control", "no-store")
	if s.deps.Clients == nil {
		http.NotFound(w, r)
		return
	}
	var checks strings.Builder
	for _, platform := range []string{"darwin-amd64", "darwin-arm64", "linux-amd64", "linux-arm64"} {
		name := "crowlink-" + platform + ".gz"
		if file != name && file != "start" {
			continue
		}
		raw, err := fs.ReadFile(s.deps.Clients, "bundle/"+name)
		if err != nil {
			http.Error(w, "Rebuild with mise run build to include computer clients", http.StatusServiceUnavailable)
			return
		}
		if file == name {
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(raw)
			return
		}
		fmt.Fprintf(&checks, "%s) expected=%x;;\n", name, sha256.Sum256(raw))
	}
	if file != "start" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = fmt.Fprint(w, strings.Replace(bootstrap, "@checks@", checks.String(), 1))
}
