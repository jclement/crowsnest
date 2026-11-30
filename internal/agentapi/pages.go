// Publishing a page (DESIGN.md 24): POST /api/v1/pages, behind `crowsnest publish` and the
// `publish` MCP tool. The caller's token decides whose page it is, never the request: a job
// agent publishes for its own job; a standing agent for a job it holds when it names one, else for
// its project (a lead) or the instance (the orchestrator). A caller without a token publishes
// nothing, because crowsnest reads the files.

package agentapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jclement/crowsnest/internal/pages"
	"github.com/jclement/crowsnest/internal/questions"
)

// A publish reads up to 25 MB: a few at once while an agent fixes one up, then one every 20 s.
const (
	publishBurst  = 10
	publishRefill = 20 * time.Second
	maxPageBody   = 64 << 10
)

// PagePublisher is what the socket needs of pages (serve adapts internal/pages to it).
type PagePublisher interface {
	// PublisherFor says what caller's pages belong to and where it may publish from. caller.JobID
	// was checked; ok is false for a caller crowsnest cannot place.
	PublisherFor(ctx context.Context, caller questions.Caller) (by pages.Publisher, ok bool)
	Publish(ctx context.Context, input pages.Input, by pages.Publisher) (pages.Published, error)
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) {
	if s.pages == nil {
		writeError(w, http.StatusServiceUnavailable, "UNAVAILABLE", "Pages are not available on this crowsnest.")
		return
	}
	var input pages.Input
	if !decodeBody(w, r, maxPageBody, &input) {
		return
	}
	caller, ok := s.publishCaller(w, r, strings.TrimSpace(input.JobID))
	if !ok {
		return
	}
	if ok, retry := s.publishes.Allow(quotaKey(caller)); !ok {
		writeQuota(w, retry, "Too many pages published in a short time.")
		return
	}
	by, ok := s.pages.PublisherFor(r.Context(), caller)
	if !ok {
		writeError(w, http.StatusForbidden, codeForbidden, "crowsnest cannot tell which job or project you work for, so it cannot publish a page for you.")
		return
	}
	published, err := s.pages.Publish(r.Context(), input, by)
	var refused *pages.RefusedError
	switch {
	case errors.As(err, &refused):
		writeError(w, http.StatusBadRequest, codeValidation, refused.Message)
	case err != nil:
		s.logger.Error("publishing a page failed", "pane", caller.PaneID, "job", caller.JobID, "err", err)
		writeError(w, http.StatusInternalServerError, codeInternal, "crowsnest failed to publish the page; its log has the detail.")
	default:
		writeData(w, http.StatusCreated, published)
	}
}

// publishCaller identifies the caller and checks the job it names, by the job verbs' rule: the
// token was issued for the job, or for the pane that holds it while it is live. ok is false when
// a refusal was written.
func (s *Server) publishCaller(w http.ResponseWriter, r *http.Request, jobID string) (questions.Caller, bool) {
	caller := s.callerOf(r)
	switch {
	case caller.PaneID == "":
		writeError(w, http.StatusForbidden, codeForbidden, "Only an agent crowsnest started can publish a page (no valid CROWSNEST_TOKEN came with this request).")
		return caller, false
	case jobID == "" || jobID == caller.JobID:
		return caller, true
	case caller.JobID != "":
		writeError(w, http.StatusForbidden, codeForbidden, fmt.Sprintf("You hold job %s; you can publish pages only for your own job. Leave the job out.", caller.JobID))
		return caller, false
	}
	if s.jobs != nil {
		if job, err := s.jobs.Get(r.Context(), jobID); err == nil && job.PaneID == caller.PaneID && !job.State.Terminal() {
			caller.JobID = job.ID
			return caller, true
		}
	}
	writeError(w, http.StatusForbidden, codeForbidden, fmt.Sprintf("You do not hold a live job %s, so you cannot publish for it. Leave the job out to publish for your project or the instance.", jobID))
	return caller, false
}

// ---- Client and MCP tool -----------------------------------------------------------------

// Publish publishes a page. A relative path is the caller's own.
func (c *Client) Publish(ctx context.Context, input pages.Input) (pages.Published, error) {
	if input.Path != "" && !filepath.IsAbs(input.Path) {
		if absolute, err := filepath.Abs(input.Path); err == nil {
			input.Path = absolute
		}
	}
	if input.JobID == "" {
		input.JobID = c.job
	}
	var out pages.Published
	err := c.do(ctx, http.MethodPost, "/api/v1/pages", input, &out)
	return out, err
}

// PublishedText tells the agent what it published, and what did not come along.
func PublishedText(published pages.Published) string {
	var out strings.Builder
	page := published.Page
	fmt.Fprintf(&out, "Published %s %q, version %d (%d files).", page.ID, page.Title, page.Version, published.Files)
	if len(published.Skipped) > 0 {
		out.WriteString(" Left out, so the page shows without them:\n- " + strings.Join(published.Skipped, "\n- ") + "\nFix the references and publish again.")
	}
	return out.String()
}

// PublishArgs are publish's arguments.
type PublishArgs struct {
	Path    string   `json:"path" jsonschema:"the page: a .md, .html, .diff or .patch file, or a folder with index.md or index.html, inside your working or job directory"`
	Title   string   `json:"title,omitempty" jsonschema:"what the human sees in lists; default: the page's first heading or <title>"`
	Name    string   `json:"name,omitempty" jsonschema:"identifies the page: the same name again makes a new version. Default: the file's name"`
	PageID  string   `json:"page_id,omitempty" jsonschema:"publish a new version of this page (pg_<n>), whatever its name"`
	Include []string `json:"include,omitempty" jsonschema:"extra files the page's script loads (data.json), relative to the page's folder. Images, links, CSS and imports come along by themselves"`
	JobID   string   `json:"job_id,omitempty" jsonschema:"a job you hold (j_<n>). Leave empty in a job's own session; a standing agent leaves it empty for a page of its project or the instance"`
}

const publishDescription = "Publish something worth reading at length (a report, a comparison, a mock-up, an annotated diff) as a page in crowsnest, instead of pasting it into chat. The human reads it on any device, and it outlives your worktree. " +
	"Markdown: GitHub tables, task lists, footnotes, highlighted code, images by relative path, ```mermaid diagrams, ```diff fences shown as real diffs, and a ```changes fence (one file path per line, or empty for all) that shows your job's live diff. Raw HTML in Markdown is dropped. " +
	"HTML runs in a sandbox with its own files only: no network, no links out, no storage. Publish again to make a new version. " +
	"Limits: page 2 MB, file 10 MB, 25 MB and 200 files together. A page asks nothing: use ask for a decision."

func init() {
	registerTool("publish", func(server *mcp.Server, client *Client) {
		mcp.AddTool(server, &mcp.Tool{Name: "publish", Title: "Publish a page", Description: publishDescription},
			func(ctx context.Context, _ *mcp.CallToolRequest, args PublishArgs) (*mcp.CallToolResult, any, error) {
				published, err := client.Publish(ctx, pages.Input{Path: args.Path, Title: args.Title, Name: args.Name, PageID: args.PageID, Include: args.Include, JobID: args.JobID})
				if err != nil {
					return errorResult(toolError("The page was not published", err)), nil, nil
				}
				return textResult(PublishedText(published)), nil, nil
			})
	})
}
