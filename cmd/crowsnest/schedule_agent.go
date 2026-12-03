// Agent schedules (DESIGN.md 7.8): the agent socket's schedule_* routes reach the schedule
// service through scheduleProxy, which exists before the service does (the socket starts with
// the questions service, the schedule service later); and `crowsnest schedule`, the CLI over the
// same routes.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"

	"github.com/spf13/cobra"

	"github.com/jclement/crowsnest/internal/agentapi"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/schedule"
)

// scheduleProxy is the schedule service for the agent socket, filled in once it exists.
type scheduleProxy struct {
	service atomic.Pointer[schedule.Service]
	refs    *jobRefs
}

var errScheduleNotReady = errors.New("scheduled tasks are not ready yet; try again in a moment")

func (p *scheduleProxy) AgentList(ctx context.Context, actor schedule.Actor) schedule.View {
	if service := p.service.Load(); service != nil {
		return service.AgentList(ctx, actor)
	}
	return schedule.View{}
}

func (p *scheduleProxy) AgentCreate(ctx context.Context, actor schedule.Actor, input schedule.ScheduleInput) (schedule.TaskView, error) {
	if service := p.service.Load(); service != nil {
		return service.AgentCreate(ctx, actor, input)
	}
	return schedule.TaskView{}, errScheduleNotReady
}

func (p *scheduleProxy) AgentUpdate(ctx context.Context, actor schedule.Actor, name string, input schedule.ScheduleInput) (schedule.TaskView, error) {
	if service := p.service.Load(); service != nil {
		return service.AgentUpdate(ctx, actor, name, input)
	}
	return schedule.TaskView{}, errScheduleNotReady
}

func (p *scheduleProxy) AgentDelete(ctx context.Context, actor schedule.Actor, name string) error {
	if service := p.service.Load(); service != nil {
		return service.AgentDelete(ctx, actor, name)
	}
	return errScheduleNotReady
}

func (p *scheduleProxy) AgentDisable(ctx context.Context, actor schedule.Actor, name string) error {
	if service := p.service.Load(); service != nil {
		return service.AgentDisable(ctx, actor, name)
	}
	return errScheduleNotReady
}

// settled applies the human's answer to an agent schedule's approval question (the questions
// service's OnSettled). The schedule service's tick catches any answer this misses.
func (p *scheduleProxy) settled(ctx context.Context, question questions.Question) {
	if service := p.service.Load(); service != nil && schedule.IsApprovalQuestion(question) {
		go service.ApprovalSettled(context.WithoutCancel(ctx), question)
	}
}

// actorOf says which standing agent holds paneID: the orchestrator, or a project's lead (with
// its project). Anything else is no actor: job agents and stray panes schedule nothing.
func (p *scheduleProxy) actorOf(_ context.Context, paneID string) (schedule.Actor, bool) {
	if paneID == "" || p.refs == nil {
		return schedule.Actor{}, false
	}
	if orchestrator := p.refs.orchestrator; orchestrator != nil && orchestrator.Status().PaneID == paneID {
		return schedule.Actor{Subject: schedule.SubjectOrchestrator}, true
	}
	if p.refs.projects != nil {
		if project, ok := p.refs.projects.leadProjectInPane(paneID); ok {
			return schedule.Actor{Subject: projects.Subject(project.Slug), ProjectID: project.ID, ProjectDir: project.Dir}, true
		}
	}
	return schedule.Actor{}, false
}

// ---- crowsnest schedule ----------------------------------------------------------------------

// scheduleFlags are add's and edit's flags.
type scheduleFlags struct {
	every, after, at, as, project, body, bodyFile, dir, role, engine string
}

func (f *scheduleFlags) bind(command *cobra.Command) {
	flags := command.Flags()
	flags.StringVar(&f.every, "every", "", "cadence: 60m or more (2h, 1d, 7d), or once (with --at)")
	flags.StringVar(&f.after, "after", "", "not before this local time of day, HH:MM (\"-\" clears it on edit)")
	flags.StringVar(&f.at, "at", "", "--every once: the local date and time, \"YYYY-MM-DD HH:MM\"")
	flags.StringVar(&f.as, "as", "", "poke (default): a reason in your own next poke; job: start a crowsnest job")
	flags.StringVar(&f.project, "project", "", "orchestrator only: a project's short name or id (a lead's are always its own)")
	flags.StringVar(&f.body, "body", "", "what to do, or the job's brief (Markdown)")
	flags.StringVar(&f.bodyFile, "body-file", "", "read the body from this file (- for standard input)")
	flags.StringVar(&f.dir, "dir", "", "--as job: the directory the job runs in")
	flags.StringVar(&f.role, "role", "", "--as job: the job's role")
	flags.StringVar(&f.engine, "engine", "", "--as job: claude, codex or agy")
}

// readBody is --body or --body-file's contents ("" when neither was given).
func (f *scheduleFlags) readBody(stdin io.Reader) (string, error) {
	switch {
	case f.bodyFile == "":
		return f.body, nil
	case f.body != "":
		return "", errors.New("give --body or --body-file, not both")
	case f.bodyFile == "-":
		raw, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
		return string(raw), err
	}
	raw, err := os.ReadFile(f.bodyFile)
	return string(raw), err
}

func newScheduleCommand() *cobra.Command {
	command := &cobra.Command{Use: "schedule", Short: "List, add, change, switch off and remove scheduled tasks (the orchestrator and project leads; the agent socket)"}
	print := func(cmd *cobra.Command, text string, err error) error {
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), strings.TrimRight(text, "\n"))
		return err
	}
	var add, edit scheduleFlags
	addCommand := &cobra.Command{
		Use: "add <name>", Short: "Schedule a task; it runs at once, and the human is told", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := agentClient()
			if err != nil {
				return err
			}
			body, err := add.readBody(cmd.InOrStdin())
			if err != nil {
				return err
			}
			var projectID int64
			if add.project != "" {
				if projectID, err = client.ProjectID(cmd.Context(), add.project); err != nil {
					return err
				}
			}
			text, err := client.CreateSchedule(cmd.Context(), agentapi.ScheduleCreate{Name: args[0], Every: add.every, After: add.after, At: add.at,
				As: add.as, ProjectID: projectID, BodyMD: body, Dir: add.dir, Role: add.role, Engine: add.engine})
			return print(cmd, text, err)
		},
	}
	add.bind(addCommand)
	editCommand := &cobra.Command{
		Use: "edit <name>", Short: "Change a task you scheduled (only the flags given); it asks the human again", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := agentClient()
			if err != nil {
				return err
			}
			patch := agentapi.SchedulePatch{}
			for _, field := range []struct {
				flag string
				to   **string
			}{{"every", &patch.Every}, {"after", &patch.After}, {"at", &patch.At}, {"as", &patch.As}, {"dir", &patch.Dir}, {"role", &patch.Role}, {"engine", &patch.Engine}} {
				if cmd.Flags().Changed(field.flag) {
					value, _ := cmd.Flags().GetString(field.flag)
					if value == "-" {
						value = ""
					}
					*field.to = &value
				}
			}
			if edit.body != "" || edit.bodyFile != "" {
				body, err := edit.readBody(cmd.InOrStdin())
				if err != nil {
					return err
				}
				patch.BodyMD = &body
			}
			if edit.project != "" {
				id, err := client.ProjectID(cmd.Context(), edit.project)
				if err != nil {
					return err
				}
				patch.ProjectID = &id
			}
			text, err := client.UpdateSchedule(cmd.Context(), args[0], patch)
			return print(cmd, text, err)
		},
	}
	edit.bind(editCommand)
	command.AddCommand(&cobra.Command{
		Use: "list", Short: "List the scheduled tasks you can see, whose each is and its state", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := agentClient()
			if err != nil {
				return err
			}
			text, err := client.Schedules(cmd.Context())
			return print(cmd, text, err)
		},
	}, addCommand, editCommand, &cobra.Command{
		Use: "off <name>", Short: "Switch off a task you scheduled (only the human switches it on again)", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := agentClient()
			if err != nil {
				return err
			}
			text, err := client.DisableSchedule(cmd.Context(), args[0])
			return print(cmd, text, err)
		},
	}, &cobra.Command{
		Use: "rm <name>", Short: "Remove a task you scheduled", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := agentClient()
			if err != nil {
				return err
			}
			text, err := client.DeleteSchedule(cmd.Context(), args[0])
			return print(cmd, text, err)
		},
	})
	return command
}
