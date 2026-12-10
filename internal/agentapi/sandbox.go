// The sandboxed worker's network verb (DESIGN.md 25.7): allow_host. A sandboxed agent asks for a
// host before sbx blocks it; crowsnest refuses a protected host, allows a pre-approved one and
// otherwise raises a card. The tool is offered only by an MCP server running inside a sandbox
// (CROWSNEST_SANDBOX=1 in its mcp.json), so agents on the host see the same tools as before.

package agentapi

import (
	"context"
	"net/http"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jclement/crowsnest/internal/jobs"
)

// AllowHostRequest is POST /api/v1/sandbox/allow-host.
type AllowHostRequest struct {
	Host   string `json:"host"`
	Reason string `json:"reason,omitempty"`
}

func (s *Server) handleAllowHost(w http.ResponseWriter, r *http.Request) {
	service := s.jobService(w)
	if service == nil {
		return
	}
	var input AllowHostRequest
	if !decodeBody(w, r, maxJobBody, &input) {
		return
	}
	caller := s.callerOf(r)
	if caller.JobID == "" {
		writeError(w, http.StatusForbidden, codeForbidden, "Only a sandboxed job's agent can ask for a host.")
		return
	}
	note, err := service.AskAllowHost(r.Context(), jobs.AgentCaller{PaneID: caller.PaneID, JobID: caller.JobID}, input.Host, input.Reason)
	if err != nil {
		s.writeJobError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"note": note})
}

// AllowHost asks crowsnest for a host from inside a sandbox.
func (c *Client) AllowHost(ctx context.Context, host, reason string) (string, error) {
	var out struct {
		Note string `json:"note"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/sandbox/allow-host", AllowHostRequest{Host: host, Reason: reason}, &out)
	return out.Note, err
}

// AllowHostArgs are allow_host's arguments.
type AllowHostArgs struct {
	Host   string `json:"host" jsonschema:"the host name your command needs, such as registry.npmjs.org (no scheme, no path)"`
	Reason string `json:"reason" jsonschema:"one sentence for the human: what needs it and why"`
}

const allowHostDescription = "You run in a sandbox whose network allows only known hosts. When a command gets 403 or \"Approval required\" from a host it needs, " +
	"or before you run one that needs a host, ask for it here. crowsnest asks the human (protected hosts are always refused) and sends you a " +
	"[crowsnest network] message when it is allowed: then retry. Do not try to change the sandbox's policy yourself."

func init() {
	registerTool("allow_host", func(server *mcp.Server, client *Client) {
		if os.Getenv("CROWSNEST_SANDBOX") != "1" {
			return
		}
		mcp.AddTool(server, &mcp.Tool{Name: "allow_host", Title: "Ask to reach a host from the sandbox", Description: allowHostDescription},
			func(ctx context.Context, _ *mcp.CallToolRequest, args AllowHostArgs) (*mcp.CallToolResult, any, error) {
				note, err := client.AllowHost(ctx, strings.TrimSpace(args.Host), args.Reason)
				if err != nil {
					return errorResult(toolError("The request failed", err)), nil, nil
				}
				return textResult(note), nil, nil
			})
	})
}
