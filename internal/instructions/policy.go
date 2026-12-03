// Who may write which layer (DESIGN.md 21.3.1). This is the one place the agents' write policy
// lives: the agent socket, the MCP tools and the CLI all reach it through AgentWrite, and the
// human's own writes (the web app) never pass through it.
//
// crowsnest cannot verify that the human really said what an agent saves: an agent reports the
// human's words (human_said) and crowsnest records them, journals the write and shows it to the
// human as a notice with the diff. The policy narrows who can write at all; the notice is how
// the human catches a write they did not ask for.

package instructions

import "strconv"

// mayWrite reports whether agent may write the layer scope/key, as an error the agent can read.
//
//   - Job agents (builder, reviewer, any role) read only: they never write a layer.
//   - A standing agent writes its own standing instructions, never another agent's.
//   - Project guidance: the orchestrator may write any project's, a lead only its own project's,
//     each only on the human's instruction (the tool says so; crowsnest cannot check it).
//     Whether such a write should wait for the human's approval is an open question (q_40 on
//     j_71); when it is decided, it changes here.
//   - The global and role layers are the human's alone.
func mayWrite(agent Agent, scope, key string) error {
	switch agent.Kind {
	case KindOrchestrator, KindLead:
	case KindJob:
		return failure(ErrForbidden, "Job agents read guidance but never write it. If the human wants a rule kept, tell them "+
			"to save it in crowsnest's Instructions, or to tell the project's lead or the orchestrator.")
	default:
		return failure(ErrForbidden, "Only the orchestrator or a project's lead may write guidance, and this caller is "+
			"neither (no valid CROWSNEST_TOKEN came with the request).")
	}
	switch scope {
	case ScopeStanding:
		if key != agent.Subject {
			return failure(ErrForbidden, "You may change only your own standing instructions.")
		}
		return nil
	case ScopeProject:
		if agent.Kind == KindOrchestrator {
			return nil
		}
		if key != strconv.FormatInt(agent.ProjectID, 10) || agent.ProjectID == 0 {
			return failure(ErrForbidden, "A lead may change only its own project's guidance.")
		}
		return nil
	}
	return failure(ErrForbidden, "The global and role layers are the human's alone; agents write only standing instructions and project guidance.")
}
