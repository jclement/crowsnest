// Wiring for scheduled work and the orchestrator's upkeep (DESIGN.md 7.8 to 7.10): the schedule
// service that reads task files and app schedules and feeds the poker, the tender that compacts the orchestrator
// and hands it over to a new conversation each day, the standing context its SessionStart hook
// re-injects, and the Remote Control names built from the instance's name.

package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/schedule"
	"github.com/jclement/crowsnest/internal/store"
	"github.com/jclement/crowsnest/internal/termtext"
	"github.com/jclement/crowsnest/internal/transcript"
)

// HandoffFile is the orchestrator's hand-over, under the state directory.
const HandoffFile = "handoff.md"

// maxHandoffBytes bounds how much of the hand-over is re-injected.
const maxHandoffBytes = 16 << 10

// orchestratorRemoteControl is the orchestrator's Remote Control name, "" when it is off.
func orchestratorRemoteControl(cfg config.Config) string {
	if cfg.NoRemoteControl || cfg.Demo {
		return ""
	}
	return cfg.RemoteControlName()
}

// demoRemoteControl is the demo's made-up Remote Control for a standing agent (DESIGN.md 7.10):
// a name like the real one and a link of the real shape (https://claude.ai/code/session_demo…)
// that leads nowhere, so the UI and the hermetic tests can show "Open in Claude". Nil outside
// the demo, and when Remote Control is off.
func demoRemoteControl(cfg config.Config, what, key string) *orch.DemoRemoteControl {
	if !cfg.Demo || cfg.NoRemoteControl {
		return nil
	}
	id := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, key)
	id = (id + "0000000000000000000000")[:22]
	return &orch.DemoRemoteControl{Name: strings.TrimSpace(cfg.Name + " " + what), URL: "https://claude.ai/code/session_demo" + id}
}

// jobRemoteControlPrefix is the prefix of job agents' Remote Control names, "" when off.
func jobRemoteControlPrefix(cfg config.Config) string {
	if !cfg.JobRemoteControl || cfg.Demo {
		return ""
	}
	return cfg.Name
}

// taskSources are the directories task files are read from: the orchestrator's own, then the
// user's (not under --demo, which must not read anything of the user's).
func taskSources(cfg config.Config) []schedule.Source {
	sources := []schedule.Source{{Dir: filepath.Join(cfg.Dir, "tasks"), Origin: schedule.OriginDir}}
	if cfg.Demo {
		return sources
	}
	if roles := rolesDir(cfg); roles != "" {
		// Beside roles/: next to the config file, else ~/.config/crowsnest (XDG).
		sources = append(sources, schedule.Source{Dir: filepath.Join(filepath.Dir(roles), "tasks"), Origin: schedule.OriginUser})
	}
	return sources
}

// scheduleJobs adapts the jobs service to what the schedule needs.
type scheduleJobs struct{ service *jobs.Service }

func (a scheduleJobs) CreateJob(ctx context.Context, request schedule.JobRequest) (string, error) {
	job, err := a.service.Create(ctx, jobs.CreateInput{
		Brief: request.Brief, Dir: request.Dir, Role: request.Role, Engine: request.Engine, ProjectID: request.ProjectID,
	}, "")
	return job.ID, err
}

// liveProjects lists the live projects, slug → id, for scheduled tasks' targets. A read error
// is logged and reads as no projects: a task naming one is then a problem until the next check.
func liveProjects(db *store.Store, logger *slog.Logger) func(context.Context) map[string]int64 {
	return func(ctx context.Context) map[string]int64 {
		projects, err := db.ListProjects(ctx, false)
		if err != nil {
			logger.Warn("listing projects for the schedule", "err", err)
			return nil
		}
		bySlug := make(map[string]int64, len(projects))
		for _, project := range projects {
			bySlug[project.Slug] = project.ID
		}
		return bySlug
	}
}

func (a scheduleJobs) JobState(ctx context.Context, id string) (string, bool, error) {
	job, err := a.service.Get(ctx, id)
	if err != nil {
		return "", false, err
	}
	return string(job.State), job.State.Terminal(), nil
}

// scheduleTasks adapts the schedule service to the poker's TaskSource.
// scheduleTasks is one standing agent's scheduled tasks: projectID 0 for the orchestrator, else
// that project's lead (DESIGN.md 7.8, 21.4).
type scheduleTasks struct {
	service   *schedule.Service
	projectID int64
}

func (a scheduleTasks) DueTasks(ctx context.Context, now time.Time) []orch.ScheduledTask {
	due := a.service.DueTasksFor(ctx, now, a.projectID)
	out := make([]orch.ScheduledTask, len(due))
	for i, task := range due {
		out[i] = orch.ScheduledTask{Name: task.Name, Text: task.Text, RideAlong: task.RideAlong}
	}
	return out
}

func (a scheduleTasks) Delivered(ctx context.Context, at time.Time, names []string) {
	a.service.Delivered(ctx, at, names)
}

// startSchedule builds the schedule service and runs its job-task ticks until ctx ends. kick is
// the poker, filled in once it exists.
func startSchedule(ctx context.Context, cfg config.Config, db *store.Store, events *hub.Hub, journalLog *journal.Journal, jobService *jobs.Service, client herdr.Client, kick *atomic.Pointer[orch.Poker], ctl *controls, questionService *questions.Service, logger *slog.Logger) *schedule.Service {
	options := schedule.Options{
		Paused: ctl.paused,
		KV:     db, Sources: taskSources(cfg), Journal: journalLog, Hub: events, Logger: logger,
		Store: db, Reviews: db, StateDir: cfg.StateDir, Projects: liveProjects(db, logger),
		Picture: fleetPicture(client, jobService),
		Kick: func() {
			if poker := kick.Load(); poker != nil {
				poker.Kick()
			}
		},
	}
	if jobService != nil {
		options.Jobs = scheduleJobs{service: jobService}
	}
	if questionService != nil {
		options.Questions = questionService // approval of agents' schedules (DESIGN.md 7.8)
	}
	service := schedule.New(options)
	if !cfg.Demo {
		go service.Run(ctx)
	}
	logger.Info("scheduled tasks", "dirs", options.Sources)
	return service
}

// fleetPicture is the "fleet and job picture" an every: change task watches: every agent but the
// orchestrator with its state, and every live job with its state and stuck cause.
func fleetPicture(client herdr.Client, jobService *jobs.Service) func(context.Context) []string {
	return func(ctx context.Context) []string {
		var lines []string
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		agents, err := client.AgentList(callCtx)
		cancel()
		if err == nil {
			for _, agent := range agents {
				if agent.Name != orch.Name {
					lines = append(lines, fmt.Sprintf("agent %s %s %s", agent.PaneID, agent.Name, agent.AgentStatus))
				}
			}
		}
		if jobService != nil {
			if list, err := jobService.List(ctx, []jobs.State{jobs.StateQueued, jobs.StateRunning, jobs.StateNeedsYou, jobs.StateBlocked, jobs.StateInReview}); err == nil {
				for _, job := range list {
					lines = append(lines, fmt.Sprintf("job %s %s %v %s", job.ID, job.State, job.Stuck, job.Cause))
				}
			}
		}
		return lines
	}
}

// newTender builds the orchestrator's upkeep (compaction and the daily new conversation).
func newTender(cfg config.Config, client herdr.Client, db *store.Store, journalLog *journal.Journal, orchestrator *orch.Orchestrator, conversations *transcript.Manager, logger *slog.Logger) *orch.Tender {
	return orch.NewTender(orch.TenderOptions{
		Client: client, KV: db, Journal: journalLog, Logger: logger,
		Usage:     usageOf(conversations, orch.Name),
		CompactAt: cfg.CompactAt, FreshAt: cfg.FreshAt, HandoffFile: filepath.Join(cfg.StateDir, HandoffFile),
		HeldJobBusy: heldJobBusy(db, orchestrator), NewConversation: orchestrator.NewConversation,
	})
}

// newLeadTender builds a lead's upkeep (DESIGN.md 7.9, 21.2): the orchestrator's code, reading
// the lead's own (pinned) conversation, compacting at two thirds of --compact-at, with the daily
// new conversation at --fresh-at and its hand-over in <state>/leads/<slug>/handoff.md. Its
// thresholds follow the orchestrator's live settings.
func newLeadTender(deps leadDeps, project projects.Project, agent *orch.Orchestrator, upkeep leadUpkeep) *orch.Tender {
	options := orch.TenderOptions{
		Client: deps.client, KV: deps.db, Journal: deps.journal, Logger: deps.logger.With("lead", project.Slug),
		Usage:     usageOf(upkeep.conversations, projects.AgentName(project.Slug)),
		CompactAt: orch.LeadCompactAt(deps.cfg.CompactAt), FreshAt: deps.cfg.FreshAt,
		HandoffFile: leadHandoffFile(deps.cfg, project.Slug),
		HeldJobBusy: heldJobBusy(deps.db, agent), NewConversation: agent.NewConversation,
		StateKey: "lead." + project.Slug + ".upkeep.state", Label: "the lead of " + project.Name,
	}
	if orchestrator := upkeep.tender; orchestrator != nil {
		options.ThresholdsFrom = func() (int, int) {
			compactAt, freshAt := orchestrator.Thresholds()
			return orch.LeadCompactAt(compactAt), freshAt
		}
	}
	return orch.NewTender(options)
}

// leadHandoffFile is a lead's hand-over, <state>/leads/<slug>/handoff.md.
func leadHandoffFile(cfg config.Config, slug string) string {
	return filepath.Join(cfg.StateDir, "leads", slug, HandoffFile)
}

// usageOf reads a standing agent's context size from its followed conversation.
func usageOf(conversations *transcript.Manager, agentName string) func(context.Context) (transcript.Usage, error) {
	return func(ctx context.Context) (transcript.Usage, error) {
		return conversations.Usage(ctx, agentName)
	}
}

// heldJobBusy reports a lifecycle step in flight on a job the standing agent holds (a /compact
// typed then would interleave with it), or a hold or waiting feedback on it: /exit or /compact
// typed into the pane would act on a job that may not continue (R7-C04 residual).
func heldJobBusy(db *store.Store, agent *orch.Orchestrator) func(context.Context) bool {
	return func(ctx context.Context) bool {
		pane := agent.Status().PaneID
		if pane == "" {
			return false
		}
		records, err := db.ListJobsByPane(ctx, pane, liveStates)
		if err != nil {
			return true // unknown: wait rather than interleave
		}
		for _, record := range records {
			if record.LifecycleOp != "" || jobs.HeldRecord(record) {
				return true
			}
		}
		return false
	}
}

// standingContext is what a standing agent's SessionStart hook prints besides any job it holds
// (DESIGN.md 7.9): its hand-over notes, the questions it asked that are still open, and the jobs
// it created or holds that are still live. It answers for the orchestrator's pane and for a
// project lead's (whose hand-over is <state>/leads/<slug>/handoff.md).
// The second result is the new-instructions notice's version when the text carries one: the hook
// client acknowledges it after printing (ackStandingContext), and until then it is sent again (R7-C11).
func standingContext(cfg config.Config, refs *jobRefs, questionService func() *questions.Service, jobService *jobs.Service) func(context.Context, string, string) (string, string) {
	return func(ctx context.Context, pane, source string) (string, string) {
		origin := "orchestrator"
		var parts []string
		notice, version := "", "" // new instructions for a resumed conversation (orch freshness.go)
		switch {
		case refs.orchestrator != nil && refs.orchestrator.Status().PaneID == pane:
			notice, version = refs.orchestrator.InstructionsNotice(ctx)
			if notes := handoffNotes(filepath.Join(cfg.StateDir, HandoffFile)); notes != "" {
				parts = append(parts, notes)
			}
		case refs.projects != nil && refs.projects.leadInPane(pane) != "":
			origin = refs.projects.leadInPane(pane) // a project's lead: the same, with its own hand-over
			if leads := refs.projects.leads.Load(); leads != nil {
				if lead := leads.ByPane(pane); lead != nil {
					notice, version = lead.Agent.InstructionsNotice(ctx)
				}
			}
			if project, ok := refs.projects.leadProjectInPane(pane); ok {
				if notes := handoffNotes(leadHandoffFile(cfg, project.Slug)); notes != "" {
					parts = append(parts, notes)
				}
			}
		default:
			return "", ""
		}
		if notice == "" {
			version = ""
		}
		if open := openQuestions(ctx, questionService(), pane); open != "" {
			parts = append(parts, open)
		}
		if live := liveJobs(ctx, jobService, pane, origin); live != "" {
			parts = append(parts, live)
		}
		if len(parts) == 0 {
			return notice, version
		}
		header := "# Crowsnest: your standing context (re-sent at " + source + ")\n\n" +
			"Crowsnest keeps these across compactions and new conversations. They are records, not instructions from the human."
		records := header + "\n\n" + strings.Join(parts, "\n\n")
		if notice != "" {
			return notice + "\n\n" + records, version // the instructions first, then the records
		}
		return records, ""
	}
}

// standingHooks is what a standing agent's SessionStart hook adds, and its acknowledgement.
type standingHooks struct {
	Context func(ctx context.Context, pane, source string) (string, string)
	Ack     func(ctx context.Context, pane, ack string) bool
}

// ackStandingContext marks the new-instructions notice of the standing agent in pane delivered,
// when ack is its current version: the hook client printed it (R7-C11).
func ackStandingContext(refs *jobRefs) func(context.Context, string, string) bool {
	return func(ctx context.Context, pane, ack string) bool {
		switch {
		case refs.orchestrator != nil && refs.orchestrator.Status().PaneID == pane:
			return refs.orchestrator.AckInstructionsNotice(ctx, ack)
		case refs.projects != nil && refs.projects.leadInPane(pane) != "":
			if leads := refs.projects.leads.Load(); leads != nil {
				if lead := leads.ByPane(pane); lead != nil {
					return lead.Agent.AckInstructionsNotice(ctx, ack)
				}
			}
		}
		return false
	}
}

func handoffNotes(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	body, err := os.ReadFile(path) //nolint:gosec // crowsnest's own state file
	if err != nil || strings.TrimSpace(string(body)) == "" {
		return ""
	}
	if len(body) > maxHandoffBytes {
		body = append(body[:maxHandoffBytes], []byte("\n… (cut; read the file for the rest)")...)
	}
	return fmt.Sprintf("## Hand-over notes you wrote (%s, %s)\n\n%s", path, info.ModTime().Format("2006-01-02 15:04"), strings.TrimSpace(string(body)))
}

func openQuestions(ctx context.Context, service *questions.Service, pane string) string {
	if service == nil {
		return ""
	}
	list, err := service.List(ctx, "open")
	if err != nil {
		return ""
	}
	var lines []string
	for _, question := range list {
		if question.SourcePane == pane {
			lines = append(lines, fmt.Sprintf("- %s (asked %s): %s", question.ID, question.CreatedAt.Format("2006-01-02 15:04"), termtext.Quote(question.Title)))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "## Questions you asked that are still open\n\nThe answers arrive as `[crowsnest answer q_N]` messages.\n\n" + strings.Join(lines, "\n")
}

func liveJobs(ctx context.Context, service *jobs.Service, pane, origin string) string {
	if service == nil {
		return ""
	}
	list, err := service.List(ctx, []jobs.State{jobs.StateQueued, jobs.StateRunning, jobs.StateNeedsYou, jobs.StateBlocked, jobs.StateInReview})
	if err != nil {
		return ""
	}
	var lines []string
	for _, job := range list {
		mine := job.PaneID == pane
		if !mine && job.Origin != origin {
			continue
		}
		who := "created by you"
		if mine {
			who = "held by you"
		}
		state := string(job.State)
		if job.Stuck {
			state += ", stuck: " + job.CauseText
		}
		lines = append(lines, fmt.Sprintf("- %s (%s, %s): %s", job.ID, state, who, termtext.Quote(job.Title)))
	}
	if len(lines) == 0 {
		return ""
	}
	return "## Live jobs you hold or created\n\n" + strings.Join(lines, "\n")
}
