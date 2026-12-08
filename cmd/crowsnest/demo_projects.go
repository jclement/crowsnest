// --demo's projects (DESIGN.md 21.5): five projects in throwaway directories under the demo's
// state directory, the demo's jobs filed under them by directory, three leads running (on the
// fake herdr, answering with canned replies), two schedules made in the app, and edited
// instruction layers, so every new view has something real to show and the hermetic suite has
// fixtures. The slugs and made-up directories are internal/demostory's, which the fake fleet's
// workspaces and the seeded jobs use too.

package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jclement/crowsnest/internal/agenttrust"
	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/demostory"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/instructions"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/layout"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/schedule"
)

// demoProject is one seeded project and the made-up directory its demo jobs name.
type demoProject struct {
	fakeDir string // the directory the demo jobs name (demostory.Dir: "~/src/crowsnest")
	input   projects.Input
	lead    bool // start its lead
}

func strPtr(s string) *string { return &s }

func demoProjectList() []demoProject {
	project := func(slug, name, description, role, leadStart string, lead bool) demoProject {
		input := projects.Input{Name: strPtr(name), Slug: strPtr(slug), Description: strPtr(description), LeadStart: strPtr(leadStart)}
		if role != "" {
			input.DefaultRole = strPtr(role)
		}
		return demoProject{fakeDir: demostory.Dir(slug), lead: lead, input: input}
	}
	return []demoProject{
		project(demostory.Crowsnest, "Crowsnest", "The web app and supervisor for herdr sessions.", "builder", projects.LeadOnJob, true),
		project(demostory.Website, "Website", "The marketing site and docs.", "builder", projects.LeadOnOpen, true),
		project(demostory.Infra, "Infra", "Deploy scripts and the devbox image.", "", projects.LeadManual, false),
		project(demostory.Mobile, "Mobile", "The iOS and Android app.", "builder", projects.LeadOnOpen, true),
		project(demostory.Handbook, "Handbook", "The team handbook, published as a static site.", "", projects.LeadOnJob, false),
	}
}

// seedDemoProjects creates the demo projects (once per demo database) and returns a mapping
// from the demo jobs' directories to them.
func seedDemoProjects(ctx context.Context, cfg config.Config, w *projectWiring, logger *slog.Logger) func(string) (int64, string) {
	byFake := map[string]projects.Project{}
	var dirs []string
	for _, seed := range demoProjectList() {
		dir := filepath.Join(cfg.StateDir, "demo-src", strings.TrimPrefix(seed.fakeDir, "~/src/"))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			logger.Warn("making a demo project directory", "err", err)
			continue
		}
		// Website's repository is the diff demo's (jobs.SeedDemoDiffs makes it, with worktrees).
		if *seed.input.Slug != demostory.Website {
			readme := "# " + *seed.input.Name + "\n\n" + *seed.input.Description + "\n"
			if err := jobs.SeedDemoRepo(dir, map[string]string{"README.md": readme}); err != nil {
				logger.Warn("making a demo project a git repository", "err", err)
			}
		}
		dirs = append(dirs, dir)
		seed.input.Dir = &dir
		project, err := w.service.Create(ctx, seed.input)
		if err != nil {
			if existing, getErr := w.service.Get(ctx, *seed.input.Slug); getErr == nil {
				project = existing
			} else {
				logger.Warn("seeding a demo project", "err", err)
				continue
			}
		}
		byFake[seed.fakeDir] = project
	}
	// The demo's folders are crowsnest's own made-up ones: trusted in the demo's agent config
	// (never the user's), so the first project page does not open on a trust warning.
	for _, result := range newFolderTrust(cfg, func() config.Config { return cfg }).Trust(dirs) {
		if result.Status == agenttrust.StatusFailed {
			logger.Debug("trusting a demo project folder", "agent", result.Agent, "detail", result.Detail)
		}
	}
	return func(dir string) (int64, string) {
		if project, ok := byFake[dir]; ok {
			return project.ID, project.Dir
		}
		return 0, ""
	}
}

// claimDemoSpaces records the fake fleet's workspaces, which are named for the demo projects'
// slugs, as those projects' own, as if crowsnest had opened them: the leads then join them. The
// one the demo orchestrator is in is Home (the keeper then names it so).
func claimDemoSpaces(ctx context.Context, client herdr.Client, keeper *layout.Keeper, w *projectWiring) {
	workspaces, err := client.WorkspaceList(ctx)
	if err != nil {
		return
	}
	if agents, err := client.AgentList(ctx); err == nil {
		for _, agent := range agents {
			if agent.Name == orch.Name {
				keeper.Claim(ctx, layout.Space{ID: agent.WorkspaceID, Kind: layout.KindOrchestrator, Label: layout.TabOrchestrator})
			}
		}
	}
	for _, workspace := range workspaces {
		if project, err := w.service.Get(ctx, workspace.Label); err == nil {
			keeper.Claim(ctx, layout.Space{ID: workspace.ID, Kind: layout.KindProject, ProjectID: project.ID, Label: workspace.Label})
		}
	}
}

// seedDemoExtras starts the demo leads and adds the demo's schedules and instruction layers.
func seedDemoExtras(ctx context.Context, w *projectWiring, leads *projects.Leads, tasks *schedule.Service, layers *instructions.Service, logger *slog.Logger) {
	// The project layer before any lead starts: a layer saved after a start makes that agent's
	// instructions "changed since start", and it would be restarted for them (orch freshness.go).
	if crowsnest, err := w.service.Get(ctx, "crowsnest"); err == nil && layers != nil {
		if err := layers.Save(ctx, "project", formatProjectKey(crowsnest.ID), "Crowsnest's gate is `mise run check`. Screenshots live in `web/screenshots`."); err != nil {
			logger.Debug("seeding a demo instruction layer", "scope", "project", "err", err)
		}
	}
	for _, seed := range demoProjectList() {
		project, err := w.service.Get(ctx, *seed.input.Slug)
		if err != nil || !seed.lead {
			continue
		}
		if _, err := leads.Start(ctx, project.ID); err != nil {
			logger.Warn("starting a demo lead", "project", project.Slug, "err", err)
		}
	}
	crowsnest, _ := w.service.Get(ctx, "crowsnest")
	website, _ := w.service.Get(ctx, "website")
	if tasks != nil {
		for _, input := range []schedule.ScheduleInput{
			{Name: "evening-review", Every: "1d", After: "18:00", As: "poke", ProjectID: crowsnest.ID,
				BodyMD: "# Evening review\n\nList what the project's jobs finished today and what is still open, in five lines."},
			{Name: "link-check", Every: "4h", As: "job", ProjectID: website.ID, Role: "tester",
				BodyMD: "# Check the site's links\n\nCrawl the built site and report broken links with the page they are on."},
		} {
			if err := tasks.Create(ctx, input); err != nil {
				logger.Debug("seeding a demo schedule", "name", input.Name, "err", err)
			}
		}
	}
}

// seedDemoLayers saves the demo's global and role instruction layers. serve calls it before the
// orchestrator starts, so no demo agent begins with instructions that then change under it.
func seedDemoLayers(ctx context.Context, layers *instructions.Service, logger *slog.Logger) {
	if layers == nil {
		return
	}
	for _, layer := range []struct{ scope, key, body string }{
		{"global", "", "Write for a phone: lead with the answer and keep replies short.\n\nNever push to `main`; open a pull request instead."},
		{"role", "builder", "# Role: builder\n\nYou implement one unit of work in your own worktree, test it, and report evidence.\n\n- Run only the tests for what you touched while working; the full suite once at the end.\n- Commit as you go."},
	} {
		if err := layers.Save(ctx, layer.scope, layer.key, layer.body); err != nil {
			logger.Debug("seeding a demo instruction layer", "scope", layer.scope, "err", err)
		}
	}
}

func formatProjectKey(id int64) string { return strconv.FormatInt(id, 10) }
