// A lead manages its jobs (j_66, DESIGN.md 21.2.1):
//
//	POST /api/v1/jobs/{id}/manage {action, reason, engine?}   cancel | close | retry_review | recheck
//
// Who may is decided from the caller's token (jobs.Service.Manage): a project's lead for its own
// project's jobs, the orchestrator for any; a job's own agent and a caller with no token, never.
// Nothing here lands: merging, pushing and discarding stay the human's (job_land only asks).

package agentapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jclement/crowsnest/internal/jobs"
)

// ManageArgs are job_manage's arguments.
type ManageArgs struct {
	JobID  string `json:"job_id" jsonschema:"the job to act on (j_<n>): one in your project (a lead) or any (the orchestrator)"`
	Action string `json:"action" jsonschema:"cancel (stop a live job; its worktree is kept), close (settle a job held after its review or check: merged work is recorded and torn down, anything else cancelled with its branch kept for the human), retry_review (run its review again, now) or recheck (run crowsnest's check again)"`
	Reason string `json:"reason" jsonschema:"why, in a sentence: it goes on the job's timeline for the human"`
	Engine string `json:"engine,omitempty" jsonschema:"retry_review only: the reviewer's engine (claude, codex or agy); empty keeps the job's own"`
}

func init() {
	registerTool("job_manage", func(server *mcp.Server, client *Client) {
		mcp.AddTool(server, &mcp.Tool{Name: "job_manage", Title: "Manage a job you own",
			Description: "For a project's lead (its own project's jobs) and the orchestrator: cancel a stuck job, close one held after its review or check, " +
				"run its review again (optionally with another reviewer engine), or run its check again. A job's own agent cannot. " +
				"This never lands work: merging, pushing and discarding stay the human's (job_land only asks). Every action is on the job's timeline with your reason."},
			func(ctx context.Context, _ *mcp.CallToolRequest, args ManageArgs) (*mcp.CallToolResult, any, error) {
				result, err := client.ManageJob(ctx, strings.TrimSpace(args.JobID), jobs.ManageInput{Action: args.Action, Reason: args.Reason, Engine: args.Engine})
				if err != nil {
					return errorResult(toolError("Nothing was done", err)), nil, nil
				}
				return textResult(fmt.Sprintf("Job %s is now %s. %s", result.Job.ID, result.Job.State, result.Did)), nil, nil
			})
	})
}

func (s *Server) handleJobManage(w http.ResponseWriter, r *http.Request) {
	service := s.jobService(w)
	if service == nil {
		return
	}
	var input jobs.ManageInput
	if !decodeBody(w, r, maxJobBody, &input) {
		return
	}
	caller := s.callerOf(r)
	if caller.PaneID == "" {
		writeError(w, http.StatusForbidden, codeForbidden, "Only a project's lead or the orchestrator may manage jobs (no valid CROWSNEST_TOKEN came with this request).")
		return
	}
	result, err := service.Manage(r.Context(), r.PathValue("id"), caller, input)
	if err != nil {
		s.writeJobError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, result)
}

// ManageJob asks crowsnest to act on a job (a lead's or the orchestrator's own token decides).
func (c *Client) ManageJob(ctx context.Context, id string, input jobs.ManageInput) (jobs.ManageResult, error) {
	var out jobs.ManageResult
	err := c.do(ctx, http.MethodPost, jobPath(id, "/manage"), input, &out)
	return out, err
}
