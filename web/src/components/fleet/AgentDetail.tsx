// AgentDetail: everything about one agent. On desktop it is the right-hand panel of the Fleet
// view; on mobile it fills a Sheet (FleetView decides). From the top: who and where, the dialog
// card when the agent is asking something, the Conversation/Terminal toggle (slots that later
// milestones fill). The screen-text preview that used to sit below was removed: the Terminal tab shows the same thing live, and a dialog has its own card.
//
// Stopping it (Jeff, 2026-12-03: "how do you terminate an agent?") goes through whoever owns it:
// a job's agent by cancelling the job, a lead from its project, the orchestrator from Chat; any
// other agent (one started by hand, or left behind) is ended here (POST /agents/{target}/end).
import { Link } from "@tanstack/react-router";
import { CircleStop, MessagesSquare, SquareTerminal, X } from "lucide-react";
import { useState } from "react";
import { cleanTitle } from "../../lib/fleet";
import type { Job } from "../../lib/jobs";
import { slugOfLead } from "../../lib/projects";
import { useAgentScreen, useEndAgent, useJobAction } from "../../lib/queries";
import type { Agent, Tab, Workspace } from "../../lib/types";
import { AgentConversation } from "../agent/AgentConversation";
import { AgentTerminal } from "../agent/AgentTerminal";
import { Button, IconButton } from "../ui/Button";
import { Sheet } from "../ui/Sheet";
import { useToast } from "../ui/toast-context";
import { Chip, StatusChip, StatusDot } from "../ui/Chip";
import { TabPanel, Tabs } from "../ui/Tabs";
import { DialogCard } from "./DialogCard";

type DetailView = "conversation" | "terminal";

interface AgentDetailProps {
  agent: Agent;
  /** What the tree calls it (its job's title, "Lead"); its own name when absent. */
  heading?: string;
  workspace: Workspace;
  tab: Tab;
  /** Shown as a close button in the panel header; the mobile sheet has its own. */
  onClose?: () => void;
  /** Hide the name row (the mobile sheet shows it in its own header). */
  hideHeading?: boolean;
  /** Which tab to open on (the URL's &view=); by default Conversation when there is a transcript. */
  initialView?: DetailView;
  /** The job this agent works on, when it is a job's agent. */
  job?: Job;
}

export function AgentDetail({ agent, heading = agent.name, workspace, tab, onClose, hideHeading, initialView, job }: AgentDetailProps) {
  const target = agent.pane_id;
  const screen = useAgentScreen(target);
  const [view, setView] = useState<DetailView>(initialView ?? (agent.has_transcript ? "conversation" : "terminal"));
  const showDialog = !!screen.data && (screen.data.dialog.present || agent.needs_you);
  const tabsId = `agent-${target.replace(/[^a-zA-Z0-9]/g, "-")}`;

  return (
    <article aria-label={`Agent ${agent.name}`} className="flex flex-col gap-3 p-3 md:p-4">
      <header className="flex flex-col gap-1.5">
        {!hideHeading && (
          <div className="flex items-center gap-2">
            <StatusDot status={agent.status} />
            <h2 className="min-w-0 flex-1 truncate text-base font-semibold text-heading">{heading}</h2>
            {onClose && <IconButton icon={X} label="Close panel" title="Close this panel (the agent keeps running)" onClick={onClose} />}
          </div>
        )}
        <div className="flex flex-wrap items-center gap-1.5">
          <StatusChip status={agent.status} />
          <Chip mono>{agent.kind}</Chip>
          {heading !== agent.name && (
            <Chip mono title="Agent name">
              {agent.name}
            </Chip>
          )}
          <Chip mono title="Pane id">
            {agent.pane_id}
          </Chip>
          <span className="truncate text-2xs text-muted">
            {workspace.label} › {tab.label}
          </span>
        </div>
        {agent.title && (
          <p className="text-xs text-body" title="Terminal title">
            {cleanTitle(agent.title)}
          </p>
        )}
        <p className="break-all font-mono text-2xs text-muted" title="Working directory">
          {agent.cwd}
        </p>
        <StopAgent agent={agent} job={job} />
      </header>

      {showDialog && screen.data && (
        <DialogCard target={target} agentName={agent.name} screen={screen.data} onOpenTerminal={() => setView("terminal")} />
      )}

      <div className="flex flex-col gap-2">
        <Tabs
          id={tabsId}
          label="Agent view"
          value={view}
          onChange={setView}
          className="w-full md:w-auto md:self-start"
          items={[
            { value: "conversation", label: "Conversation", icon: MessagesSquare },
            { value: "terminal", label: "Terminal", icon: SquareTerminal },
          ]}
        />
        <TabPanel id={tabsId} value={view} className="rounded-md border border-border">
          {view === "conversation" ? <AgentConversation agent={agent} /> : <AgentTerminal agent={agent} />}
        </TabPanel>
      </div>

    </article>
  );
}

const settled = new Set(["done", "failed", "cancelled"]);

/** How to stop this agent: through its owner when it has one, else ended here (asked first). */
function StopAgent({ agent, job }: { agent: Agent; job?: Job }) {
  const [asking, setAsking] = useState(false);
  const end = useEndAgent(agent.pane_id);
  const cancel = useJobAction(job?.id ?? "");
  const toast = useToast();
  const lead = slugOfLead(agent.name);
  const liveJob = job && !settled.has(job.state) ? job : undefined;

  if (agent.name === "orchestrator") {
    return <p className="text-2xs text-muted">The orchestrator is restarted or stopped from Chat's menu.</p>;
  }
  if (lead) {
    return (
      <p className="text-2xs text-muted">
        A project's lead: stop it from{" "}
        <Link to="/projects/$slug" params={{ slug: lead }} className="inline-flex min-h-11 items-center text-accent underline md:min-h-0">
          its project
        </Link>{" "}
        (More, Stop lead).
      </p>
    );
  }
  const title = liveJob ? `Cancel ${liveJob.id}?` : `End ${agent.name}?`;
  const body = liveJob
    ? `The agent stops and the job is cancelled: "${liveJob.title || liveJob.id}". Its worktree and branch are kept.`
    : "Claude is asked to exit (Esc, /exit, then Ctrl+C if it lingers). The pane stays, at a shell; its conversation is kept in its transcript.";
  const pending = end.isPending || cancel.isPending;
  const confirm = () => {
    const done = { onSuccess: () => { setAsking(false); toast.show({ tone: "success", title: liveJob ? `${liveJob.id} cancelled` : `${agent.name} ended` }); }, onError: (error: Error) => toast.show({ tone: "danger", title: "Not stopped", description: error.message }) };
    if (liveJob) cancel.mutate("cancel", done);
    else end.mutate(undefined, done);
  };
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {liveJob && (
        <Link to="/jobs" search={{ job: liveJob.id }} className="inline-flex min-h-11 min-w-11 items-center justify-center px-1 text-2xs text-accent underline md:min-h-0">
          Open {liveJob.id}
        </Link>
      )}
      <Button compact variant="ghost" icon={CircleStop} onClick={() => setAsking(true)} disabled={pending}>
        {liveJob ? "Cancel job" : "End agent"}
      </Button>
      <Sheet open={asking} onClose={() => setAsking(false)} title={title} size="md">
        <div className="flex flex-col gap-4 p-4">
          <p className="text-sm text-body">{body}</p>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setAsking(false)}>
              Keep it
            </Button>
            <Button variant="danger" onClick={confirm} disabled={pending}>
              {pending ? "Stopping…" : liveJob ? "Cancel job" : "End agent"}
            </Button>
          </div>
        </div>
      </Sheet>
    </div>
  );
}
