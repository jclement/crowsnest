// Scheduled tasks for agents (DESIGN.md 7.8, "Agent schedules"): the orchestrator and project
// leads list, add, change, switch off and remove app schedules, behind the schedule_* MCP tools
// and `crowsnest schedule`. The caller's token decides who it is (ServerOptions.ScheduleActor
// resolves its pane to the orchestrator or a project's lead); nothing in a request names the
// caller. A job agent, or a caller without a token, gets nothing. internal/schedule (agent.go)
// owns the rules: scope, ownership, limits and approval.
//
//	GET    /api/v1/schedules                 {text}: the tasks the caller may see
//	POST   /api/v1/schedules                 a new schedule (ScheduleCreate) → {text, task}
//	PATCH  /api/v1/schedules/{name}          change the fields given (SchedulePatch) → {text, task}
//	DELETE /api/v1/schedules/{name}          remove one the caller made
//	POST   /api/v1/schedules/{name}/disable  switch off one the caller made

package agentapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jclement/crowsnest/internal/ratelimit"
	"github.com/jclement/crowsnest/internal/schedule"
	"github.com/jclement/crowsnest/internal/termtext"
)

// ScheduleManager is what the socket needs of the schedule service (*schedule.Service).
type ScheduleManager interface {
	AgentList(ctx context.Context, actor schedule.Actor) schedule.View
	AgentCreate(ctx context.Context, actor schedule.Actor, input schedule.ScheduleInput) (schedule.TaskView, error)
	AgentUpdate(ctx context.Context, actor schedule.Actor, name string, input schedule.ScheduleInput) (schedule.TaskView, error)
	AgentDelete(ctx context.Context, actor schedule.Actor, name string) error
	AgentDisable(ctx context.Context, actor schedule.Actor, name string) error
}

// Schedule writes are few: a handful at once, then one a minute (each asks the human).
const (
	scheduleBurst  = 5
	scheduleRefill = time.Minute
	maxScheduleReq = 256 << 10 // a 64 KB body, JSON-escaped
)

// scheduleRoutes holds the schedule routes' own state, so Server needs no field for them.
type scheduleRoutes struct {
	s       *Server
	manager ScheduleManager
	actorOf func(ctx context.Context, paneID string) (schedule.Actor, bool)
	writes  *ratelimit.Limiter
}

func (s *Server) registerScheduleRoutes(mux *http.ServeMux, opts ServerOptions) {
	routes := &scheduleRoutes{s: s, manager: opts.Schedules, actorOf: opts.ScheduleActor, writes: ratelimit.New(scheduleBurst, scheduleRefill, opts.Now)}
	mux.HandleFunc("GET /api/v1/schedules", routes.list)
	mux.HandleFunc("POST /api/v1/schedules", routes.create)
	mux.HandleFunc("PATCH /api/v1/schedules/{name}", routes.patch)
	mux.HandleFunc("DELETE /api/v1/schedules/{name}", routes.remove)
	mux.HandleFunc("POST /api/v1/schedules/{name}/disable", routes.disable)
}

// actor identifies the caller from its token: the orchestrator or a project's lead. ok is false
// when a refusal was written.
func (r *scheduleRoutes) actor(w http.ResponseWriter, req *http.Request) (schedule.Actor, bool) {
	if r.manager == nil || r.actorOf == nil {
		writeError(w, http.StatusServiceUnavailable, "UNAVAILABLE", "Scheduled tasks are not available on this crowsnest.")
		return schedule.Actor{}, false
	}
	caller := r.s.callerOf(req)
	switch {
	case caller.PaneID == "":
		writeError(w, http.StatusForbidden, codeForbidden, "Only the orchestrator and project leads can schedule tasks (no valid CROWSNEST_TOKEN came with this request).")
		return schedule.Actor{}, false
	case caller.JobID != "":
		writeError(w, http.StatusForbidden, codeForbidden, "Job agents cannot schedule tasks. If something should recur, say so in your result; the orchestrator or your project's lead can schedule it.")
		return schedule.Actor{}, false
	}
	actor, ok := r.actorOf(req.Context(), caller.PaneID)
	if !ok || actor.Subject == "" {
		writeError(w, http.StatusForbidden, codeForbidden, "Only the orchestrator and project leads can schedule tasks, and crowsnest cannot tell that you are either.")
		return schedule.Actor{}, false
	}
	actor.PaneID = caller.PaneID
	return actor, true
}

// ScheduleResponse is a schedule route's answer: the text for the agent, and the task changed.
type ScheduleResponse struct {
	Text string             `json:"text"`
	Task *schedule.TaskView `json:"task,omitempty"`
}

func (r *scheduleRoutes) list(w http.ResponseWriter, req *http.Request) {
	actor, ok := r.actor(w, req)
	if !ok {
		return
	}
	writeData(w, http.StatusOK, ScheduleResponse{Text: ScheduleText(actor, r.manager.AgentList(req.Context(), actor))})
}

// ScheduleCreate is POST /api/v1/schedules: an app schedule's fields (schedule.ScheduleInput).
type ScheduleCreate = schedule.ScheduleInput

func (r *scheduleRoutes) create(w http.ResponseWriter, req *http.Request) {
	actor, ok := r.actor(w, req)
	if !ok || !r.allow(w, actor) {
		return
	}
	var input ScheduleCreate
	if !decodeBody(w, req, maxScheduleReq, &input) {
		return
	}
	task, err := r.manager.AgentCreate(req.Context(), actor, input)
	r.answer(w, req, http.StatusCreated, task, err, "Made")
}

// SchedulePatch is PATCH /api/v1/schedules/{name}: the fields to change; a field left out keeps
// its value, and "" clears an optional one (after, at, dir, role, engine).
type SchedulePatch struct {
	Every     *string `json:"every,omitempty"`
	After     *string `json:"after,omitempty"`
	At        *string `json:"at,omitempty"`
	As        *string `json:"as,omitempty"`
	ProjectID *int64  `json:"project_id,omitempty"`
	BodyMD    *string `json:"body_md,omitempty"`
	Dir       *string `json:"dir,omitempty"`
	Role      *string `json:"role,omitempty"`
	Engine    *string `json:"engine,omitempty"`
}

func (p SchedulePatch) apply(row schedule.TaskView) schedule.ScheduleInput {
	input := schedule.ScheduleInput{Name: row.Name, Every: row.Every, After: row.After, At: row.At, As: string(row.As),
		ProjectID: row.ProjectID, BodyMD: row.BodyMD, Dir: row.Dir, Role: row.Role, Engine: row.Engine}
	for _, field := range []struct {
		from *string
		to   *string
	}{{p.Every, &input.Every}, {p.After, &input.After}, {p.At, &input.At}, {p.As, &input.As}, {p.BodyMD, &input.BodyMD},
		{p.Dir, &input.Dir}, {p.Role, &input.Role}, {p.Engine, &input.Engine}} {
		if field.from != nil {
			*field.to = *field.from
		}
	}
	if p.ProjectID != nil {
		input.ProjectID = *p.ProjectID
	}
	return input
}

func (r *scheduleRoutes) patch(w http.ResponseWriter, req *http.Request) {
	actor, ok := r.actor(w, req)
	if !ok || !r.allow(w, actor) {
		return
	}
	var patch SchedulePatch
	if !decodeBody(w, req, maxScheduleReq, &patch) {
		return
	}
	name := req.PathValue("name")
	var current *schedule.TaskView
	for _, row := range r.manager.AgentList(req.Context(), actor).Tasks {
		if row.Name == name && !row.Shadowed {
			current = &row
			break
		}
	}
	if current == nil {
		r.answer(w, req, 0, schedule.TaskView{}, schedule.ErrNoTask, "")
		return
	}
	task, err := r.manager.AgentUpdate(req.Context(), actor, name, patch.apply(*current))
	r.answer(w, req, http.StatusOK, task, err, "Changed")
}

func (r *scheduleRoutes) remove(w http.ResponseWriter, req *http.Request) {
	actor, ok := r.actor(w, req)
	if !ok {
		return
	}
	name := req.PathValue("name")
	if err := r.manager.AgentDelete(req.Context(), actor, name); err != nil {
		r.answer(w, req, 0, schedule.TaskView{}, err, "")
		return
	}
	writeData(w, http.StatusOK, ScheduleResponse{Text: "Removed scheduled task " + name + ". Its run history stays in the Schedule view."})
}

func (r *scheduleRoutes) disable(w http.ResponseWriter, req *http.Request) {
	actor, ok := r.actor(w, req)
	if !ok {
		return
	}
	name := req.PathValue("name")
	if err := r.manager.AgentDisable(req.Context(), actor, name); err != nil {
		r.answer(w, req, 0, schedule.TaskView{}, err, "")
		return
	}
	writeData(w, http.StatusOK, ScheduleResponse{Text: "Switched off scheduled task " + name + ". Only the human switches it back on."})
}

func (r *scheduleRoutes) allow(w http.ResponseWriter, actor schedule.Actor) bool {
	if ok, retry := r.writes.Allow(actor.PaneID); !ok {
		writeQuota(w, retry, "Too many schedule changes in a short time; each one notifies the human. Wait, then make the change you need in one go.")
		return false
	}
	return true
}

// answer writes the result of a create or change, or maps the service's error.
func (r *scheduleRoutes) answer(w http.ResponseWriter, req *http.Request, status int, task schedule.TaskView, err error, verb string) {
	var invalid *schedule.ValidationError
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, codeValidation, invalid.Message)
	case errors.Is(err, schedule.ErrNotYours):
		writeError(w, http.StatusForbidden, codeForbidden, err.Error())
	case errors.Is(err, schedule.ErrNoTask):
		writeError(w, http.StatusNotFound, codeNotFound, "No scheduled task "+req.PathValue("name")+" that you can see; schedule_list shows them.")
	case errors.Is(err, schedule.ErrReadOnly):
		writeError(w, http.StatusConflict, codeConflict, "That name is a task file's: only the human changes task files.")
	case errors.Is(err, schedule.ErrNameTaken):
		writeError(w, http.StatusConflict, codeConflict, "A scheduled task already has that name; pick another.")
	case errors.Is(err, schedule.ErrNoAppSchedules):
		writeError(w, http.StatusServiceUnavailable, "UNAVAILABLE", err.Error())
	case err != nil:
		r.s.logger.Error("a schedule request failed", "path", req.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, codeInternal, "crowsnest failed to change the schedule; its log has the detail.")
	default:
		text := fmt.Sprintf("%s scheduled task %s: %s, %s.", verb, task.Name, task.Schedule, targetText(task))
		switch task.Approval {
		case "pending":
			text += " It does not run until the human approves it"
			if task.QuestionID != "" {
				text += " (question " + task.QuestionID + " is in their inbox; the answer is typed back to you)"
			}
			text += "."
		case "denied":
			text += " The human did not approve an earlier version, so it stays off; only the human can approve it."
		case "approved":
			if task.Enabled {
				text += " It runs on that schedule without asking; the human is told and may switch it off, edit or remove it."
			} else {
				text += " It is switched off, so it does not run; only the human switches it back on."
			}
		}
		writeData(w, status, ScheduleResponse{Text: text, Task: &task})
	}
}

func targetText(task schedule.TaskView) string {
	switch task.Target {
	case schedule.TargetJob:
		if task.Dir != "" {
			return "starts a job in " + task.Dir
		}
		return "starts a job"
	case schedule.TargetLead:
		return "pokes the lead of " + orWord(task.Project, fmt.Sprint(task.ProjectID))
	}
	return "pokes the orchestrator"
}

func orWord(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ScheduleText renders the view for an agent: each task, whose it is, and its state.
func ScheduleText(actor schedule.Actor, view schedule.View) string {
	if len(view.Tasks) == 0 {
		return "No scheduled tasks you can see. Add one with schedule_create.\n"
	}
	var out strings.Builder
	out.WriteString("# Scheduled tasks\n\n")
	mine := 0
	for _, task := range view.Tasks {
		owner := "the human's"
		switch {
		case task.Origin != schedule.OriginApp:
			owner = "a task file (the human's)"
		case task.CreatedBy == actor.Subject:
			owner, mine = "yours", mine+1
		case task.CreatedBy != "":
			owner = task.CreatedBy + "'s"
		}
		state := "on"
		if !task.Enabled {
			state = "off"
		}
		switch {
		case task.Shadowed:
			state = "shadowed by a task file: never runs"
		case task.Approval == "pending":
			state += ", waiting for the human's approval"
			if task.QuestionID != "" {
				state += " (" + task.QuestionID + ")"
			}
		case task.Approval == "denied":
			state += ", not approved by the human: it does not run, and only the human can approve it"
		}
		fmt.Fprintf(&out, "- **%s** (%s): %s, %s; %s — %s\n", task.Name, owner, task.Schedule, targetText(task), state, termtext.Quote(task.Title))
		if task.LastRunAt != nil || task.NextDueAt != nil {
			out.WriteString("  ")
			if task.LastRunAt != nil {
				fmt.Fprintf(&out, "last run %s (%s); ", task.LastRunAt.Local().Format("2006-01-02 15:04"), termtext.Clean(task.LastOutcome))
			}
			if task.NextDueAt != nil {
				fmt.Fprintf(&out, "next %s", task.NextDueAt.Local().Format("2006-01-02 15:04"))
			}
			out.WriteString("\n")
		}
	}
	fmt.Fprintf(&out, "\nYou have %d of your own (schedule_update, schedule_disable and schedule_delete work on those only).\n", mine)
	return out.String()
}

// ---- Client ----------------------------------------------------------------------------------

// Schedules is schedule_list.
func (c *Client) Schedules(ctx context.Context) (string, error) {
	var out ScheduleResponse
	err := c.do(ctx, http.MethodGet, "/api/v1/schedules", nil, &out)
	return out.Text, err
}

// CreateSchedule is schedule_create.
func (c *Client) CreateSchedule(ctx context.Context, input ScheduleCreate) (string, error) {
	var out ScheduleResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/schedules", input, &out)
	return out.Text, err
}

// UpdateSchedule is schedule_update.
func (c *Client) UpdateSchedule(ctx context.Context, name string, patch SchedulePatch) (string, error) {
	var out ScheduleResponse
	err := c.do(ctx, http.MethodPatch, "/api/v1/schedules/"+url.PathEscape(name), patch, &out)
	return out.Text, err
}

// DeleteSchedule is schedule_delete.
func (c *Client) DeleteSchedule(ctx context.Context, name string) (string, error) {
	var out ScheduleResponse
	err := c.do(ctx, http.MethodDelete, "/api/v1/schedules/"+url.PathEscape(name), nil, &out)
	return out.Text, err
}

// DisableSchedule is schedule_disable.
func (c *Client) DisableSchedule(ctx context.Context, name string) (string, error) {
	var out ScheduleResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/schedules/"+url.PathEscape(name)+"/disable", nil, &out)
	return out.Text, err
}

// ---- MCP tools -------------------------------------------------------------------------------

// ScheduleArgs are schedule_create's and schedule_update's arguments. For an update, a field
// left empty keeps its value (clear one with "-").
type ScheduleArgs struct {
	Name    string `json:"name" jsonschema:"the task's name: lower-case letters, digits, - and _ (it cannot be renamed later)"`
	Every   string `json:"every,omitempty" jsonschema:"the cadence: 60m or more (90m, 2h, 4h), days (1d, 7d), or once (then give at). poke and change are not available to agents"`
	After   string `json:"after,omitempty" jsonschema:"optional, HH:MM local: not before this time of day (every: 1d with after: 09:00 is daily at nine)"`
	At      string `json:"at,omitempty" jsonschema:"every: once only: the local date and time to run, YYYY-MM-DD HH:MM"`
	As      string `json:"as,omitempty" jsonschema:"poke (default): a reason line in your own next poke telling you to do the body; job: start a crowsnest job with the body as its brief"`
	Project string `json:"project,omitempty" jsonschema:"orchestrator only: a project's short name or id, so a poke goes to that project's lead or a job joins that project. A lead's schedules are always its own project's"`
	Body    string `json:"body,omitempty" jsonschema:"what to do when it is due (a poke) or the job's brief (a job), in Markdown; first line is its title"`
	Dir     string `json:"dir,omitempty" jsonschema:"as: job only: absolute directory the job runs in (a lead: inside its project; empty means the project's directory)"`
	Role    string `json:"role,omitempty" jsonschema:"as: job only: the job's role (builder, reviewer, …)"`
	Engine  string `json:"engine,omitempty" jsonschema:"as: job only: claude, codex or agy (empty: the default)"`
}

// ScheduleNameArgs name one task.
type ScheduleNameArgs struct {
	Name string `json:"name" jsonschema:"the task's name, as schedule_list shows it"`
}

const (
	scheduleRules = " Orchestrator and project leads only (a lead only within its own project). At most 10 of your own; none more often than every 60 minutes. " +
		"A new or changed schedule runs without the human's approval: crowsnest tells them, and they may switch it off, edit or remove it. Your edit never switches back on a schedule that was switched off."
	scheduleListDescription   = "List the scheduled tasks you can see (the orchestrator: all; a lead: its project's), whose each is, its cadence, state, approval, last run and next time."
	scheduleCreateDescription = "Schedule recurring (or one-off) work: a poke to yourself telling you to do something, or a crowsnest job started with a brief." + scheduleRules
	scheduleUpdateDescription = "Change a scheduled task you made: give its name and only the fields to change (\"-\" clears after, at, dir, role or engine). The change applies at once and the human is told." + scheduleRules
	scheduleDeleteDescription = "Remove a scheduled task you made. No approval needed. You cannot remove the human's schedules or task files."
	scheduleOffDescription    = "Switch off a scheduled task you made, keeping it (no approval needed). Only the human switches it back on."
)

// resolveProject turns a project's short name or id into its id (0 for none).
func resolveProject(ctx context.Context, client *Client, ref string) (int64, error) {
	if strings.TrimSpace(ref) == "" {
		return 0, nil
	}
	return client.ProjectID(ctx, strings.TrimSpace(ref))
}

// clearable is an update's field: "" keeps it (nil), "-" clears it.
func clearable(value string) *string {
	switch strings.TrimSpace(value) {
	case "":
		return nil
	case "-":
		empty := ""
		return &empty
	}
	return &value
}

func init() {
	registerTool("schedule_list", func(server *mcp.Server, client *Client) {
		mcp.AddTool(server, &mcp.Tool{Name: "schedule_list", Title: "List scheduled tasks", Description: scheduleListDescription, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
				text, err := client.Schedules(ctx)
				if err != nil {
					return errorResult(toolError("The schedule could not be read", err)), nil, nil
				}
				return textResult(text), nil, nil
			})
	})
	registerTool("schedule_create", func(server *mcp.Server, client *Client) {
		mcp.AddTool(server, &mcp.Tool{Name: "schedule_create", Title: "Schedule a task", Description: scheduleCreateDescription},
			func(ctx context.Context, _ *mcp.CallToolRequest, args ScheduleArgs) (*mcp.CallToolResult, any, error) {
				projectID, err := resolveProject(ctx, client, args.Project)
				if err != nil {
					return errorResult(toolError("No such project", err)), nil, nil
				}
				text, err := client.CreateSchedule(ctx, ScheduleCreate{Name: args.Name, Every: args.Every, After: args.After, At: args.At, As: args.As,
					ProjectID: projectID, BodyMD: args.Body, Dir: args.Dir, Role: args.Role, Engine: args.Engine})
				if err != nil {
					return errorResult(toolError("The task was not scheduled", err)), nil, nil
				}
				return textResult(text), nil, nil
			})
	})
	registerTool("schedule_update", func(server *mcp.Server, client *Client) {
		mcp.AddTool(server, &mcp.Tool{Name: "schedule_update", Title: "Change a scheduled task", Description: scheduleUpdateDescription},
			func(ctx context.Context, _ *mcp.CallToolRequest, args ScheduleArgs) (*mcp.CallToolResult, any, error) {
				patch := SchedulePatch{Every: clearable(args.Every), After: clearable(args.After), At: clearable(args.At), As: clearable(args.As),
					BodyMD: clearable(args.Body), Dir: clearable(args.Dir), Role: clearable(args.Role), Engine: clearable(args.Engine)}
				if strings.TrimSpace(args.Project) != "" {
					projectID, err := resolveProject(ctx, client, args.Project)
					if err != nil {
						return errorResult(toolError("No such project", err)), nil, nil
					}
					patch.ProjectID = &projectID
				}
				text, err := client.UpdateSchedule(ctx, args.Name, patch)
				if err != nil {
					return errorResult(toolError("The task was not changed", err)), nil, nil
				}
				return textResult(text), nil, nil
			})
	})
	registerTool("schedule_delete", func(server *mcp.Server, client *Client) {
		mcp.AddTool(server, &mcp.Tool{Name: "schedule_delete", Title: "Remove a scheduled task", Description: scheduleDeleteDescription,
			Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(true)}},
			func(ctx context.Context, _ *mcp.CallToolRequest, args ScheduleNameArgs) (*mcp.CallToolResult, any, error) {
				text, err := client.DeleteSchedule(ctx, args.Name)
				if err != nil {
					return errorResult(toolError("The task was not removed", err)), nil, nil
				}
				return textResult(text), nil, nil
			})
	})
	registerTool("schedule_disable", func(server *mcp.Server, client *Client) {
		mcp.AddTool(server, &mcp.Tool{Name: "schedule_disable", Title: "Switch off a scheduled task", Description: scheduleOffDescription},
			func(ctx context.Context, _ *mcp.CallToolRequest, args ScheduleNameArgs) (*mcp.CallToolResult, any, error) {
				text, err := client.DisableSchedule(ctx, args.Name)
				if err != nil {
					return errorResult(toolError("The task was not switched off", err)), nil, nil
				}
				return textResult(text), nil, nil
			})
	})
}
