// The orchestrator's chat (DESIGN.md 12.13): the Chat of the orchestrator's tab on Home, with its
// status chip (driven by `orchestrator` events), a menu with thinking, Restart and New conversation,
// voice when it is on, and "Open in Claude" when its Remote Control link is known (DESIGN.md 7.10).
// When it needs the terminal (a start-up prompt) or is not running, a banner says why and its
// Screen is one press away.
import { MessageSquare } from "lucide-react";
import { useState } from "react";
import { ChatMenu } from "./ChatMenu";
import { ChatStatusChip } from "./ChatStatusChip";
import { OpenInClaude } from "../remote/OpenInClaude";
import { ConversationView } from "./ConversationView";
import { AgentSpeakToggle } from "../voice/SpeakMode";
import { VoiceComposer } from "../voice/VoiceComposer";
import { EmptyState } from "../ui/EmptyState";
import { SkeletonRows } from "../ui/Skeleton";
import { chatStateOf } from "../../lib/conversation";
import { useOrchestrator } from "../../lib/conversation-queries";
import { CHAT_ORCHESTRATOR as ORCHESTRATOR } from "../../lib/projects";
import { useAgentNames, useMe } from "../../lib/queries";
import { ChatHeader, TerminalBanner } from "./LeadChat";

export function OrchestratorChat({ onOpenTerminal }: { onOpenTerminal?: () => void }) {
  const status = useOrchestrator();
  const [showThinking, setShowThinking] = useState(false);
  const voice = useMe().data?.features.voice ?? false;
  const given = useAgentNames().data?.[ORCHESTRATOR];
  if (status.isPending) return <SkeletonRows rows={6} label="Loading the orchestrator" />;
  if (status.isError) {
    return (
      <EmptyState icon={MessageSquare} title="No orchestrator">
        {status.error.message}
      </EmptyState>
    );
  }
  const switcher = <h3 className="text-sm font-semibold text-heading">{given ?? "Orchestrator"}</h3>;
  const orchestrator = status.data;
  const state = chatStateOf(orchestrator.state);
  const paneId = orchestrator.pane_id;
  const openTerminal = onOpenTerminal;

  return (
    <section aria-label="Chat with the orchestrator" className="flex min-h-0 min-w-0 flex-1 flex-col">
      <ChatHeader
        switcher={switcher}
        state={<ChatStatusChip state={state} />}
        sessionId={orchestrator.session_id}
        remote={orchestrator.state !== "disabled" ? <OpenInClaude status={orchestrator} noFallback /> : null}
        speak={voice && orchestrator.state !== "disabled" ? <AgentSpeakToggle agent={ORCHESTRATOR} name="the orchestrator" /> : null}
        menu={
          <ChatMenu model={orchestrator.model} showThinking={showThinking} onToggleThinking={() => setShowThinking((value) => !value)} canRelaunch={orchestrator.state !== "disabled"} />
        }
      />
      {orchestrator.state !== "disabled" && <OpenInClaude status={orchestrator} fallbackOnly className="border-b border-border px-3 py-0.5" />}
      {orchestrator.detail && (state === "needs_terminal" || state === "failed") && <TerminalBanner state={state} detail={orchestrator.detail} openTerminal={openTerminal} />}
      {orchestrator.state === "disabled" ? (
        <EmptyState icon={MessageSquare} title="The orchestrator is off">
          This server was started with --no-orchestrator. Project leads can still be chatted with on their projects' pages.
        </EmptyState>
      ) : paneId ? (
        <ConversationView
          target={ORCHESTRATOR}
          agentName="the orchestrator"
          state={state}
          variant="page"
          showThinking={showThinking}
          onOpenTerminal={openTerminal}
          paneFallback={false}
          renderComposer={voice ? (props) => <VoiceComposer {...props} /> : undefined}
          playTarget={voice ? ORCHESTRATOR : undefined}
          speaker={ORCHESTRATOR}
        />
      ) : (
        <EmptyState icon={MessageSquare} title="Starting the orchestrator">
          {orchestrator.detail ?? "Crowsnest is starting Claude in your herdr session."}
        </EmptyState>
      )}
    </section>
  );
}
