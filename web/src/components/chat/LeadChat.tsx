// A project lead's chat (DESIGN.md 21.2, 12.12): its conversation with the header Chat had (state,
// Changes, Open in Claude, speak, the menu with thinking, Restart and New conversation), or Start
// lead while it is off. It is the Chat of the lead's tab on its project's page; /chat?target=lead-x
// goes there. ChatHeader and TerminalBanner are Chat's too.
import { Link, useNavigate } from "@tanstack/react-router";
import { FileDiff, MessageSquare, Play, SquareTerminal } from "lucide-react";
import type { ReactNode } from "react";
import { chatStateOf } from "../../lib/conversation";
import { leadAgentName, leadRunning, type ProjectView } from "../../lib/projects";
import { useLeadAction } from "../../lib/queries";
import { HelpButton } from "../help/HelpButton";
import { OpenInClaude } from "../remote/OpenInClaude";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { EmptyState } from "../ui/EmptyState";
import { SkeletonRows } from "../ui/Skeleton";
import { useToast } from "../ui/toast-context";
import { AgentSpeakToggle } from "../voice/SpeakMode";
import { VoiceComposer } from "../voice/VoiceComposer";
import { ChatMenu } from "./ChatMenu";
import { ChatStatusChip } from "./ChatStatusChip";
import { ConversationView } from "./ConversationView";

interface LeadChatProps {
  slug: string;
  project?: ProjectView;
  pending: boolean;
  /** What heads it: Chat's switcher, or the lead's name on its project's page. */
  switcher: ReactNode;
  voice: boolean;
  showThinking: boolean;
  onToggleThinking: () => void;
  /** Shows the lead's screen; by default the Space page of its pane, on Screen. */
  onOpenTerminal?: () => void;
}

/** A project lead's conversation, or Start lead while it is off. */
export function LeadChat({ slug, project, pending, switcher, voice, showThinking, onToggleThinking, onOpenTerminal }: LeadChatProps) {
  const navigate = useNavigate();
  const start = useLeadAction(slug);
  const toast = useToast();
  if (!project) {
    if (pending) return <SkeletonRows rows={6} label="Loading the lead" />;
    return (
      <section aria-label="Chat" className="flex min-w-0 flex-col">
        <ChatHeader switcher={switcher} />
        <EmptyState icon={MessageSquare} title="No such project">
          There is no project {slug} (or it is archived). Pick another above.
        </EmptyState>
      </section>
    );
  }
  const lead = project.lead;
  const running = leadRunning(lead);
  const state = running ? chatStateOf(lead.state) : "off";
  const paneId = running ? lead.pane_id : "";
  const openTerminal = paneId ? (onOpenTerminal ?? (() => void navigate({ to: "/agents", search: { agent: paneId, view: "terminal" } }))) : undefined;
  const agent = leadAgentName(project.slug);
  const name = `${project.name}'s lead`;
  const startLead = () =>
    start.mutate("start", {
      onSuccess: () => toast.show({ tone: "success", title: `${project.name}: lead started` }),
      onError: (error) => toast.show({ tone: "danger", title: "The lead did not start", description: error.message }),
    });
  return (
    <section aria-label={`Chat with ${name}`} className="flex min-w-0 flex-col md:h-full md:min-h-0">
      <ChatHeader
        switcher={switcher}
        changes={<ChangesLink search={{ project: project.slug }} />}
        state={<ChatStatusChip state={state} hint={running ? undefined : "The lead is not running; start it to talk to it"} />}
        sessionId={running ? lead.session_id : ""}
        remote={running ? <OpenInClaude status={lead} noFallback /> : null}
        speak={voice ? <AgentSpeakToggle agent={agent} name={name} /> : null}
        menu={<ChatMenu model={lead.model} showThinking={showThinking} onToggleThinking={onToggleThinking} canRelaunch={running} lead={project} />}
      />
      {running && <OpenInClaude status={lead} fallbackOnly className="border-b border-border px-3 py-0.5" />}
      {lead.detail && (state === "needs_terminal" || state === "failed") && <TerminalBanner state={state} detail={lead.detail} openTerminal={openTerminal} />}
      {!running ? (
        <EmptyState
          icon={MessageSquare}
          title={`${name} is off`}
          action={
            <Button variant="primary" icon={Play} onClick={startLead} disabled={start.isPending}>
              {start.isPending ? "Starting…" : "Start lead"}
            </Button>
          }
        >
          Start it to talk to it here. Its conversation is kept between starts.
        </EmptyState>
      ) : paneId ? (
        <ConversationView
          key={paneId}
          target={paneId}
          draftKey={agent}
          agentName={name}
          state={state}
          variant="page"
          showThinking={showThinking}
          onOpenTerminal={openTerminal}
          paneFallback={false}
          renderComposer={voice ? (props) => <VoiceComposer {...props} /> : undefined}
          playTarget={voice ? paneId : undefined}
          speaker={agent}
        />
      ) : (
        <EmptyState icon={MessageSquare} title={`Starting ${name}`}>
          {lead.detail ?? "Crowsnest is starting Claude for the project."}
        </EmptyState>
      )}
    </section>
  );
}

export function ChatHeader({
  switcher,
  state,
  sessionId,
  remote,
  speak,
  menu,
  changes,
}: {
  changes?: ReactNode;
  switcher: ReactNode;
  state?: ReactNode;
  sessionId?: string;
  remote?: ReactNode;
  speak?: ReactNode;
  menu?: ReactNode;
}) {
  return (
    <header className="sticky top-0 z-10 flex min-h-11 shrink-0 flex-wrap items-center gap-x-2 border-b border-border bg-surface-raised px-3 md:static">
      {switcher}
      {state}
      {sessionId && (
        <span className="hidden min-w-0 truncate font-mono text-2xs text-muted sm:inline" title="Claude session id">
          {sessionId.slice(0, 8)}
        </span>
      )}
      <div className="ml-auto flex items-center gap-1.5">
        {changes}
        {remote}
        {speak}
        {speak && <HelpButton topic="how-to/voice#speak-mode-vs-the-mic" what="speak mode and the mic" inline={false} />}
        {menu}
      </div>
    </header>
  );
}

/** The lead's diff (its main checkout: uncommitted work and commits since its base), full screen. */
function ChangesLink({ search }: { search: { project: string } }) {
  return (
    <Link to="/diff" search={search} className="inline-flex min-h-11 items-center gap-1 rounded px-2 text-xs text-body hover:bg-hover hover:text-heading md:min-h-8">
      <FileDiff className="h-4 w-4" aria-hidden />
      Changes
    </Link>
  );
}

export function TerminalBanner({ state, detail, openTerminal }: { state: string; detail: string; openTerminal?: () => void }) {
  return (
    <Banner
      tone={state === "failed" ? "danger" : "warning"}
      role="alert"
      action={
        openTerminal && (
          <Button compact icon={SquareTerminal} onClick={openTerminal}>
            Open terminal
          </Button>
        )
      }
    >
      {detail}
    </Banner>
  );
}
