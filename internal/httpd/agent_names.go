// Agents' names (DESIGN.md 12.13): GET /agent-names lists them, PUT /agent-names/{agent} {name}
// names one (an empty name takes it away). The browser shows a name as its agent's tab and chat
// title and finds it in ⌘K; the voice service says it first in the agent's spoken lines; and a
// message to the orchestrator that mentions a name gets a note saying who that is.

package httpd

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jclement/crowsnest/internal/agentnames"
	"github.com/jclement/crowsnest/internal/orch"
)

// AgentNamesResponse is GET /agent-names and the answer to a PUT.
type AgentNamesResponse struct {
	Names map[string]string `json:"names"`
}

func (s *Server) registerAgentNameRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/agent-names", s.requireAuth(http.HandlerFunc(s.handleAgentNames)))
	mux.Handle("PUT /api/v1/agent-names/{agent}", s.requireAuth(http.HandlerFunc(s.handleSetAgentName)))
}

func (s *Server) handleAgentNames(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, AgentNamesResponse{Names: agentnames.All(r.Context(), s.deps.AgentNames)})
}

func (s *Server) handleSetAgentName(w http.ResponseWriter, r *http.Request) {
	if s.deps.AgentNames == nil {
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "Agents cannot be named on this server.")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, codeValidation, `Send JSON like {"name":"Bob"}; an empty name takes it away.`)
		return
	}
	names, err := agentnames.Set(r.Context(), s.deps.AgentNames, r.PathValue("agent"), body.Name)
	if errors.Is(err, agentnames.ErrInvalid) {
		writeError(w, http.StatusBadRequest, codeValidation, err.Error())
		return
	}
	if err != nil {
		s.internalError(w, r, "naming an agent", err)
		return
	}
	writeData(w, http.StatusOK, AgentNamesResponse{Names: names})
}

// withAgentNames adds, to a message for the orchestrator that mentions an agent by the name the
// human gave it, a note saying who that is (and to ask which, when the name is shared).
func (s *Server) withAgentNames(r *http.Request, target, text string) string {
	if target != orch.Name || s.deps.AgentNames == nil {
		return text
	}
	note := agentnames.Mentions(text, agentnames.All(r.Context(), s.deps.AgentNames))
	if note == "" {
		return text
	}
	return text + "\n\n" + note
}
