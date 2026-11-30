// Pages (DESIGN.md 24): the wiring that says whose page an agent publishes and from which
// directories, what a publish sets off (the job's timeline, a push notice), and the
// `crowsnest publish` command.

package main

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync/atomic"

	"github.com/spf13/cobra"

	"github.com/jclement/crowsnest/internal/agentapi"
	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/pages"
	"github.com/jclement/crowsnest/internal/push"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/store"
)

// pagesDir is where page blobs are kept.
func pagesDir(cfg config.Config) string { return filepath.Join(cfg.DataDir, "pages") }

// pageWiring adapts the pages service to the agent socket.
type pageWiring struct {
	*pages.Service
	cfg    config.Config
	refs   *jobRefs
	jobs   *jobs.Service
	pusher atomic.Pointer[push.Watcher] // set once Web Push is up
	logger *slog.Logger
}

// newPages builds the pages service and starts its sweep.
func newPages(ctx context.Context, cfg config.Config, db *store.Store, events *hub.Hub, refs *jobRefs, jobService *jobs.Service, logger *slog.Logger) (*pageWiring, error) {
	w := &pageWiring{cfg: cfg, refs: refs, jobs: jobService, logger: logger}
	service, err := pages.New(pages.Options{Store: db, Dir: pagesDir(cfg), Hub: events, Logger: logger, OnPublished: w.published})
	if err != nil {
		return nil, err
	}
	w.Service = service
	go service.Run(ctx)
	return w, nil
}

// published records a publish on its job's timeline and offers it to the push watcher.
func (w *pageWiring) published(ctx context.Context, page pages.Page) {
	ctx = context.WithoutCancel(ctx)
	if page.JobID != "" {
		summary := "Published: " + page.Title
		if page.Version > 1 {
			summary += fmt.Sprintf(" (version %d)", page.Version)
		}
		if err := w.jobs.Journal(ctx, page.JobID, jobs.EventPage, summary, map[string]any{"page": page.ID, "version": page.Version}); err != nil {
			w.logger.Warn("recording a published page on its job", "page", page.ID, "job", page.JobID, "err", err)
		}
	}
	if pusher := w.pusher.Load(); pusher != nil {
		go pusher.PagePublished(page)
	}
}

// PublisherFor says whose page caller publishes and where it may read files: a job's own
// directories for its job (caller.JobID, which the socket checked), the project's main checkout
// for its lead, the orchestrator's folder for the orchestrator. A standing agent that names a job
// it holds publishes from its own directories too, since that is where it works.
func (w *pageWiring) PublisherFor(ctx context.Context, caller questions.Caller) (pages.Publisher, bool) {
	var by pages.Publisher
	placed := false
	if lead, ok := w.refs.projects.leadProjectInPane(caller.PaneID); ok {
		placed = true
		by.Owner.ProjectID = lead.ID
		by.Agent = w.refs.projects.leadInPane(caller.PaneID)
		by.Roots = []string{lead.Dir, filepath.Join(w.cfg.StateDir, "leads", lead.Slug)}
	} else if o := w.refs.orchestrator; o != nil && caller.PaneID != "" && o.Status().PaneID == caller.PaneID {
		placed = true
		by.Agent = orch.Name
		by.Roots = []string{w.cfg.Dir, filepath.Join(w.cfg.StateDir, "orchestrator")}
	}
	if caller.JobID == "" {
		return by, placed
	}
	number, err := jobs.ParseID(caller.JobID)
	if err != nil {
		return pages.Publisher{}, false
	}
	job, err := w.jobs.Get(ctx, caller.JobID)
	if err != nil {
		return pages.Publisher{}, false
	}
	by.Owner = pages.Owner{JobID: number, ProjectID: job.ProjectID}
	if by.Agent == "" {
		by.Agent = job.AgentName
	}
	for _, dir := range []string{job.WorkDir, job.Dir, filepath.Join(w.cfg.StateDir, "jobs", job.ID)} {
		if dir != "" {
			by.Roots = append(by.Roots, dir)
		}
	}
	return by, true
}

func newPublishCommand() *cobra.Command {
	var input pages.Input
	command := &cobra.Command{
		Use:   "publish <file|folder> [--title …] [--name …] [--include file] [--job j_N]",
		Short: "Publish a page for the human to read (agent side)",
		Long: "Publishes a Markdown, HTML, diff or patch file as a page in crowsnest, with the files it\n" +
			"refers to by relative path (images, CSS, scripts) at or below its own folder; or a folder\n" +
			"holding index.md or index.html, whole. Publishing the same name again, or --page pg_N,\n" +
			"makes a new version. The page is kept with the job, not in the worktree.\n\n" +
			fmt.Sprintf("Limits: the page itself %d MB, any other file %d MB, %d MB and %d files together,\n%d versions. ",
				pages.MaxEntryBytes>>20, pages.MaxFileBytes>>20, pages.MaxVersionBytes>>20, pages.MaxFiles, pages.MaxVersions) +
			"Hidden files are never taken. Prints what was published, and any\nreference that was left out.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := agentClient()
			if err != nil {
				return err
			}
			input.Path = args[0]
			published, err := client.Publish(cmd.Context(), input)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), agentapi.PublishedText(published))
			return err
		},
	}
	command.Flags().StringVar(&input.Title, "title", "", "what the human sees in lists (default: the page's own title)")
	command.Flags().StringVar(&input.Name, "name", "", "identifies the page: the same name makes a new version (default: the file's name)")
	command.Flags().StringVar(&input.PageID, "page", "", "publish a new version of this page (pg_N), whatever its name")
	command.Flags().StringArrayVar(&input.Include, "include", nil, "another file the page's script loads, relative to the page's folder (repeatable)")
	command.Flags().StringVar(&input.JobID, "job", "", "a job you hold (default: CROWSNEST_JOB)")
	return command
}
