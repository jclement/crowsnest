// The Chat view (DESIGN.md section 12): a standing agent's conversation, a sticky composer, its
// status chip (driven by `orchestrator` and `lead` events), and a menu with thinking, Restart and
// New conversation. When the agent needs the terminal (a start-up prompt) or is not running, a
// banner says why and links to its pane in Fleet. With voice on, the composer has the microphone
// (components/voice/VoiceComposer.tsx, prompting whoever Chat is talking to) and each reply's SAY
// caption a play button; the header's speak toggle is the master mute and each agent has its own
// "Speak" switch here.
//
// Chat talks to the orchestrator; a lead's chat is its tab on its project's page (DESIGN.md 12.12):
// the switcher in the header goes there, and /chat?target=lead-<slug> is redirected there (the
// router). With --no-orchestrator (status "disabled") Chat goes to the first running lead's. When the agent's Remote
// Control link is known the header has "Open in Claude" (DESIGN.md 7.10).
import { Navigate, useNavigate, useSearch } from "@tanstack/react-router";
import { MessageSquare } from "lucide-react";
import { useState } from "react";
import { ChatMenu } from "../components/chat/ChatMenu";
import { ChatStatusChip } from "../components/chat/ChatStatusChip";
import { OpenInClaude } from "../components/remote/OpenInClaude";
import { ConversationView } from "../components/chat/ConversationView";
import { AgentSpeakToggle } from "../components/voice/SpeakMode";
import { VoiceComposer } from "../components/voice/VoiceComposer";
import { EmptyState } from "../components/ui/EmptyState";
import { SkeletonRows } from "../components/ui/Skeleton";
import { chatStateOf, type OrchestratorStatus } from "../lib/conversation";
import { useOrchestrator } from "../lib/conversation-queries";
import { CHAT_ORCHESTRATOR as ORCHESTRATOR, defaultChatTarget as defaultTarget, leadAgentName, leadRunning, slugOfLead, type ProjectView } from "../lib/projects";
import { useMe, useProjects } from "../lib/queries";
import { ChatHeader, TerminalBanner } from "../components/chat/LeadChat";

export function ChatView() {
  const status = useOrchestrator();
  const projects = useProjects();
  const { target: wanted } = useSearch({ strict: false }) as { target?: string };
  const navigate = useNavigate();
  const [showThinking, setShowThinking] = useState(false);
  const voice = useMe().data?.features.voice ?? false;

  if (status.isPending || (status.data?.state === "disabled" && projects.isPending)) return <SkeletonRows rows={6} label="Loading the orchestrator" />;
  const live = (projects.data?.projects ?? []).filter((project) => !project.archived);
  const target = wanted ?? defaultTarget(status.data, live);
  const slug = slugOfLead(target);
  const choose = (next: string) => {
    const lead = slugOfLead(next);
    if (lead) void navigate({ to: "/projects/$slug", params: { slug: lead } });
    else void navigate({ to: "/chat", search: {} });
  };
  const switcher = <TargetSwitcher value={target} orchestrator={status.data} projects={live} onChange={choose} />;

  // A lead's chat is its tab on its project's page (DESIGN.md 12.12): old links land there.
  if (slug) return <Navigate to="/projects/$slug" params={{ slug }} replace />;
  if (status.isError) {
    return (
      <EmptyState icon={MessageSquare} title="No orchestrator">
        {status.error.message}
      </EmptyState>
    );
  }
  const orchestrator = status.data;
  const state = chatStateOf(orchestrator.state);
  const paneId = orchestrator.pane_id;
  const openTerminal = paneId ? () => void navigate({ to: "/agents", search: { agent: paneId, view: "terminal" } }) : undefined;

  return (
    <section aria-label="Chat with the orchestrator" className="flex min-w-0 flex-col md:h-full md:min-h-0">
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
          This server was started with --no-orchestrator. Project leads can still be chatted with (pick one above), and agents in the fleet messaged from Fleet.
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

/** Who Chat talks to: the orchestrator (unless it is off) or a project's lead. */
function TargetSwitcher({ value, orchestrator, projects, onChange }: { value: string; orchestrator?: OrchestratorStatus; projects: ProjectView[]; onChange: (target: string) => void }) {
  const showOrchestrator = !!orchestrator && orchestrator.state !== "disabled";
  if (projects.length === 0) return <h1 className="text-sm font-semibold text-heading">{showOrchestrator || value === ORCHESTRATOR ? "Orchestrator" : value}</h1>;
  return (
    <label className="flex min-w-0 items-center">
      <span className="sr-only">Chat with</span>
      <select
        value={value}
        onChange={(event) => onChange(event.target.value)}
        aria-label="Chat with"
        data-testid="chat-target"
        className="h-11 min-w-0 max-w-[14rem] truncate rounded border border-transparent bg-transparent pr-1 text-sm font-semibold text-heading hover:border-border-strong focus-visible:outline-2 focus-visible:outline-accent md:h-8"
      >
        {showOrchestrator && <option value={ORCHESTRATOR}>Orchestrator</option>}
        {projects.map((project) => (
          <option key={project.slug} value={leadAgentName(project.slug)}>
            {project.name} lead{leadRunning(project.lead) ? "" : " (off)"}
          </option>
        ))}
      </select>
    </label>
  );
}
