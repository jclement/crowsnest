// A Space's page body (DESIGN.md 12.12): its tab strip is its herdr tabs, same names, same order,
// and a tab opens as what is in it. A tab with an agent opens on Chat (its conversation, the
// message box, voice) with a Screen toggle for its live terminal; a tab of shells is a terminal;
// a split shows one pane at a time with a pane picker (herdr's layout is not drawn). A dialog on
// an agent's screen opens it on Screen with the dialog's buttons above.
import { MessagesSquare, Plus, SquareTerminal, X } from "lucide-react";
import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { terminalPaths } from "../../lib/api";
import { cn } from "../../lib/cn";
import { useAgentNames, useAgentScreen, useCloseTerminal, useFleet, useJobs, useProjects } from "../../lib/queries";
import { useOrchestrator } from "../../lib/conversation-queries";
import { tabName, type TabName } from "../../lib/tabNames";
import { herdrTone, tabAgent, tabState } from "../../lib/spaceTree";
import type { Agent, Pane, Tab } from "../../lib/types";
import { AgentConversation } from "../agent/AgentConversation";
import { AgentTerminal } from "../agent/AgentTerminal";
import { AgentIdentityButton } from "../agent/AgentIdentity";
import { DialogCard } from "../fleet/DialogCard";
import { TerminalPanel } from "../terminal/TerminalPanel";
import { Button } from "../ui/Button";
import { Sheet } from "../ui/Sheet";
import { useToast } from "../ui/toast-context";
import { EmptyState } from "../ui/EmptyState";
import { TabPanel, Tabs } from "../ui/Tabs";

const dotTone: Record<string, string> = {
  danger: "bg-status-blocked rotate-45 rounded-[1px] scale-90",
  accent: "bg-status-working rounded-full",
  success: "border-2 border-status-idle rounded-full",
  neutral: "bg-status-unknown rounded-full",
};

export function CloseTerminalSheet({ tab, onCancel, onClosed }: { tab: Tab; onCancel: () => void; onClosed: (tab: Tab) => void }) {
  const close = useCloseTerminal();
  const toast = useToast();
  const confirmClose = () => {
    if (!tab.panes[0] || close.isPending) return;
    close.mutate({ tabId: tab.id, paneId: tab.panes[0].id }, {
      onSuccess: () => {
        onClosed(tab);
        toast.show({ tone: "success", title: `Closed ${tab.label}` });
      },
    });
  };
  return (
    <Sheet open size="md" title={`Close ${tab.label} tab?`} onClose={() => { if (!close.isPending) onCancel(); }}>
      <div className="flex flex-col gap-4 p-4 text-sm text-body">
        <p>This closes the shell for everyone using this Space. Running commands may stop and unsaved work may be lost.</p>
        {tab.panes[0]?.cwd && <code className="break-all text-xs text-muted">{tab.panes[0].cwd}</code>}
        {close.isError && <p role="alert" className="text-danger">{close.error.message}</p>}
        <div className="flex justify-end gap-2">
          <Button disabled={close.isPending} onClick={onCancel}>Cancel</Button>
          <Button variant="danger" disabled={close.isPending} onClick={confirmClose}>{close.isPending ? "Closing…" : "Close terminal"}</Button>
        </div>
      </div>
    </Sheet>
  );
}

interface StripProps {
  /** Prefix for ids; unique on the page. */
  id: string;
  /** The strip's name, "Tabs in Crowsnest". */
  label: string;
  tabs: Tab[];
  /** The selected tab's id; "" when the page shows one of its own views (Changes, Details). */
  value: string;
  onChange: (tabId: string) => void;
  /** + Terminal, when the Space can have one (DESIGN.md 12.12). */
  onAddTerminal?: () => void;
  adding?: boolean;
  /** + Agent: start another agent in this Space's folder (StartAgentSheet). */
  onAddAgent?: () => void;
  /** crowsnest's own views (Jobs, Instructions, …), after a divider; picking one calls onChange with its value. */
  views?: Array<{ value: string; label: string }>;
}

/** The tab strip: herdr's tabs, each with its agent's state, then + Terminal. */
/** Names each tab as people say it (lib/tabNames.ts), from the jobs, the leads and the orchestrator. */
function useTabNames(): (tab: Tab) => TabName {
  const jobs = useJobs().data ?? [];
  const projects = useProjects().data?.projects ?? [];
  const orchestratorModel = useOrchestrator().data?.model;
  const names = useAgentNames().data;
  const leadModels = Object.fromEntries(projects.map((project) => [project.lead.name, project.lead.model]));
  return (tab) => tabName(tab, { jobs, leadModels, orchestratorModel, names });
}

export function SpaceTabStrip({ id, label, tabs, value, onChange, onAddTerminal, onAddAgent, adding, views = [] }: StripProps) {
  const listRef = useRef<HTMLDivElement>(null);
  const nameOf = useTabNames();
  const [closing, setClosing] = useState<Tab>();
  const focusTab = (tabId: string) => {
    const buttons = listRef.current?.parentElement?.querySelectorAll<HTMLButtonElement>("[data-tab-id]");
    Array.from(buttons ?? []).find((button) => button.dataset.tabId === tabId)?.focus();
  };
  const afterClose = (tab: Tab) => {
    setClosing(undefined);
    const index = tabs.findIndex(candidate => candidate.id === tab.id);
    const neighbour = tabs[index + 1] ?? tabs[index - 1];
    const next = value === tab.id ? neighbour?.id : value;
    if (next && next !== value) onChange(next);
    if (next) focusTab(next);
  };
  const order = [...tabs.map((tab) => tab.id), ...views.map((view) => view.value)];
  const onKeyDown = (event: KeyboardEvent) => {
    const step = event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
    if (!step || order.length === 0) return;
    event.preventDefault();
    const index = Math.max(0, order.indexOf(value));
    const next = order[(index + step + order.length) % order.length]!;
    onChange(next);
    focusTab(next);
  };
  const viewClass = (selected: boolean) =>
    cn(
      "inline-flex min-h-11 shrink-0 items-center whitespace-nowrap border-b-2 px-2 text-xs font-medium md:min-h-8",
      selected ? "border-accent text-heading" : "border-transparent text-muted hover:text-heading",
    );
  const addButton = onAddTerminal && (
    <button
      type="button"
      onClick={onAddTerminal}
      disabled={adding}
      aria-label="New terminal in this Space"
      title="Open a shell tab in this Space's folder"
      className="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center gap-1 rounded-md border border-dashed border-border px-2 text-xs text-muted hover:text-heading disabled:opacity-50 md:min-h-8 md:min-w-8"
    >
      <Plus className="h-3.5 w-3.5" aria-hidden />
      <span className="hidden sm:inline">Terminal</span>
    </button>
  );
  return (
    <div className="flex min-w-0 items-center gap-1 overflow-x-auto">
      <div ref={listRef} role="tablist" aria-label={label} onKeyDown={onKeyDown} className="flex shrink-0 items-center gap-1">
        {tabs.map((tab) => {
          const selected = tab.id === value;
          const state = tabState(tab);
          const name = nameOf(tab);
          const showRole = name.role && name.role.toLowerCase() !== name.title.toLowerCase();
          return (
            <div key={tab.id} role="presentation" className={cn(
              "inline-flex shrink-0 items-center rounded-md border text-xs font-medium",
              selected ? "border-accent bg-accent/10 text-heading" : "border-border text-muted hover:text-heading",
            )}>
              <button
                id={`${id}-tab-${tab.id}`}
                data-tab-id={tab.id}
                type="button"
                role="tab"
                aria-selected={selected}
                aria-controls={`${id}-panel`}
                tabIndex={selected || (!value && tab === tabs[0]) ? 0 : -1}
                title={`${name.hint}\n${state || "a terminal"}`}
                onClick={() => onChange(tab.id)}
                onKeyDown={(event) => {
                  if (event.key === "Delete" && tab.can_close) {
                    event.preventDefault();
                    setClosing(tab);
                  }
                }}
                className={cn("inline-flex min-h-11 min-w-11 items-center justify-center gap-1.5 whitespace-nowrap rounded-md pl-2.5 md:min-h-8", tab.can_close ? "pr-0.5" : "pr-2.5")}
              >
                {state ? <span aria-hidden className={cn("h-2 w-2 shrink-0", dotTone[herdrTone(state)])} /> : <SquareTerminal className="h-3.5 w-3.5" aria-hidden />}
                {name.title}
                {showRole && <span className="rounded bg-surface-sunken px-1 text-2xs font-normal text-muted">{name.role}</span>}
                {name.model && <span className="rounded border border-border px-1 font-mono text-2xs font-normal text-muted">{name.model}</span>}
                {state && <span className="sr-only">, {state}</span>}
              </button>
              {tab.can_close && (
                <button type="button" aria-label={`Close ${name.title} tab`} aria-haspopup="dialog"
                  title={`Close ${name.title} tab (Delete)`} onClick={() => setClosing(tab)}
                  className="inline-flex h-11 w-11 items-center justify-center rounded text-muted hover:bg-danger/10 hover:text-danger focus-visible:text-danger md:h-8 md:w-8">
                  <X className="h-3.5 w-3.5" aria-hidden />
                </button>
              )}
            </div>
          );
        })}
      </div>
      {closing && <CloseTerminalSheet tab={closing} onCancel={() => setClosing(undefined)} onClosed={afterClose} />}
      {addButton}
      {onAddAgent && (
        <button
          type="button"
          onClick={onAddAgent}
          aria-haspopup="dialog"
          aria-label="New agent in this Space"
          title="Start another agent in this Space's folder"
          className="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center gap-1 rounded-md border border-dashed border-border px-2 text-xs text-muted hover:text-heading md:min-h-8 md:min-w-8"
        >
          <Plus className="h-3.5 w-3.5" aria-hidden />
          <span className="hidden sm:inline">Agent</span>
        </button>
      )}
      {views.length > 0 && <span aria-hidden className="mx-1 h-5 w-px shrink-0 bg-border" />}
      {views.length > 0 && (
        <div role="tablist" aria-label={`${label}: crowsnest's views`} onKeyDown={onKeyDown} className="flex shrink-0 items-center gap-1">
        {views.map((view) => (
          <button
            key={view.value}
            id={`${id}-tab-${view.value}`}
            data-tab-id={view.value}
            type="button"
            role="tab"
            aria-selected={view.value === value}
            aria-controls={`${id}-panel`}
            tabIndex={view.value === value ? 0 : -1}
            onClick={() => onChange(view.value)}
            className={viewClass(view.value === value)}
          >
            {view.label}
          </button>
        ))}
        </div>
      )}
    </div>
  );
}

/** Which view an agent tab opens on, remembered per device. */
export type AgentView = "chat" | "screen";
const VIEW_KEY = "crowsnest-agent-view";

function rememberedView(): AgentView | null {
  try {
    const saved = localStorage.getItem(VIEW_KEY);
    return saved === "chat" || saved === "screen" ? saved : null;
  } catch {
    return null;
  }
}

function rememberView(view: AgentView) {
  try {
    localStorage.setItem(VIEW_KEY, view);
  } catch {
    // private mode: not remembered
  }
}

/** What an agent tab's Chat shows in place of its conversation (a lead's tab on its project's page
 * shows the lead's own chat); null keeps the plain conversation. openScreen switches the tab to Screen. */
export type ChatOverride = (agent: Agent, openScreen: () => void) => ReactNode | null;

/** The body of one herdr tab, inside the panel the strip controls. */
export function SpaceTabBody({ id, tab, view, empty, chat }: { id: string; tab: Tab | undefined; view?: AgentView; empty?: ReactNode; chat?: ChatOverride }) {
  const [picked, setPicked] = useState<string>("");
  if (!tab) return <>{empty}</>;
  const pane = tab.panes.find((candidate) => candidate.id === picked) ?? tabAgent(tab)?.pane ?? tab.panes[0];
  return (
    <TabPanel id={id} value={tab.id} className="flex min-h-0 flex-1 flex-col gap-2">
      {tab.panes.length > 1 && (
        <label className="flex items-center gap-2 text-xs text-muted">
          Pane
          <select
            value={pane?.id ?? ""}
            onChange={(event) => setPicked(event.target.value)}
            className="min-h-11 rounded border border-border bg-surface px-2 text-xs text-body md:min-h-8"
            aria-label={`Pane in ${tab.label}`}
          >
            {tab.panes.map((candidate, index) => (
              <option key={candidate.id} value={candidate.id}>
                {index + 1}: {candidate.agent ? candidate.agent.name || candidate.agent.kind : "shell"} · {candidate.cwd.split("/").pop()}
              </option>
            ))}
          </select>
        </label>
      )}
      {pane ? <PaneBody key={pane.id} pane={pane} label={tab.label} view={view} chat={chat} /> : <EmptyState icon={SquareTerminal} title="An empty tab" />}
    </TabPanel>
  );
}

function PaneBody({ pane, label, view, chat }: { pane: Pane; label: string; view?: AgentView; chat?: ChatOverride }) {
  const fleet = useFleet();
  const agent = pane.agent ? fleet.data?.agents.find((entry) => entry.pane_id === pane.id) : undefined;
  if (agent) return <AgentTab key={view ?? ""} agent={agent} view={view} chat={chat} />;
  // A plain shell (or an agent that exited: herdr's name follows the occupant).
  return (
    <div className="flex min-h-[28rem] flex-1 flex-col md:min-h-0">
      <TerminalPanel path={terminalPaths.pane(pane.id)} label={`Terminal ${label}`} fill="fixed" className="overflow-hidden rounded-md border border-border" />
    </div>
  );
}

/** An agent's tab: Chat, or its Screen; a dialog opens it on Screen with the dialog's buttons. */
function AgentTab({ agent, view: asked, chat }: { agent: Agent; view?: AgentView; chat?: ChatOverride }) {
  const screen = useAgentScreen(agent.pane_id);
  const [view, setView] = useState<AgentView>(() => asked ?? (agent.needs_you ? "screen" : (rememberedView() ?? (agent.has_transcript ? "chat" : "screen"))));
  const choose = (next: AgentView) => {
    setView(next);
    rememberView(next);
  };
  const dialog = !!screen.data && (screen.data.dialog.present || agent.needs_you);
  const tabsId = `agent-${agent.pane_id.replace(/[^a-zA-Z0-9]/g, "-")}`;
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      {dialog && screen.data && <DialogCard target={agent.pane_id} agentName={agent.name} screen={screen.data} onOpenTerminal={() => choose("screen")} />}
      <div className="flex flex-wrap items-center gap-2">
        <Tabs
          id={tabsId}
          label="Agent view"
          value={view}
          onChange={choose}
          className="w-full md:w-auto"
          items={[
            { value: "chat", label: "Chat", icon: MessagesSquare },
            { value: "screen", label: "Screen", icon: SquareTerminal },
          ]}
        />
        <span className="ml-auto">
          <AgentIdentityButton agent={agent.name} title={agent.name || agent.pane_id} />
        </span>
      </div>
      <TabPanel id={tabsId} value={view} className="flex min-h-[28rem] flex-1 flex-col rounded-md border border-border md:min-h-0">
        {view === "chat" ? (chat?.(agent, () => choose("screen")) ?? <AgentConversation agent={agent} />) : <AgentTerminal agent={agent} />}
      </TabPanel>
    </div>
  );
}
