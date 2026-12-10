// AgentConversation: an agent's conversation in the Fleet panel (and later the Jobs view):
// Claude's transcript rendered as messages, with a composer to message the agent. Agents with no
// transcript (Codex, or a Claude whose session herdr has not detected) show their pane text
// instead; a Claude with a known session but no transcript yet (no prompt so far) is empty. The name and props are the slot M3 left; the body is the shared ConversationView.
import { chatStateOf } from "../../lib/conversation";
import { CHAT_ORCHESTRATOR, leadAgentName } from "../../lib/projects";
import type { Agent } from "../../lib/types";
import { ConversationView } from "../chat/ConversationView";

export interface AgentConversationProps {
  /** The agent whose conversation to show (its pane id is the API target). */
  agent: Agent;
}

/** The orchestrator and a lead keep one draft wherever they are talked to; any other agent's goes
 * with its pane and name, so a pane id used again does not inherit it. */
function draftKeyOf(agent: Agent): string {
  const standing = agent.name === CHAT_ORCHESTRATOR || agent.name?.startsWith(leadAgentName(""));
  return standing ? agent.name : `pane:${agent.pane_id}:${agent.name ?? ""}`;
}

export function AgentConversation({ agent }: AgentConversationProps) {
  return (
    <ConversationView
      target={agent.pane_id}
      draftKey={draftKeyOf(agent)}
      agentName={agent.name || agent.pane_id}
      state={chatStateOf(agent.status)}
      variant="embedded"
      paneFallback={agent.kind !== "claude" || !agent.session_id}
    />
  );
}
