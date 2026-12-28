// A Space's own page (DESIGN.md 12.12) for a Space that is neither a project's nor a job's: Home,
// the orchestrator's Space, and the Spaces crowsnest did not make (Other spaces). Its tab strip is
// its herdr tabs with + Terminal; a tab opens below as what is in it. Home opens on the
// orchestrator's tab, whose Chat is the orchestrator's own chat; Home's header has Jobs (the
// board's Home jobs). crowsnest never renames,
// moves or closes an Other Space; its header offers Make a project when it sits on a folder (not
// a worktree): New project, filled in from it, and the Space becomes the project's own.
import { useNavigate } from "@tanstack/react-router";
import { FolderPlus, Home as HomeIcon, ListTodo, SquareTerminal } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useTerminalPopup } from "../../lib/globalTerminal";
import { useAddTerminal, useFleet, usePageTitle } from "../../lib/queries";
import { herdrTone, herdrWord, tabAgent } from "../../lib/spaceTree";
import type { Tab, Workspace } from "../../lib/types";
import { Button } from "../ui/Button";
import { Chip } from "../ui/Chip";
import { EmptyState } from "../ui/EmptyState";
import { SkeletonRows } from "../ui/Skeleton";
import { useToast } from "../ui/toast-context";
import { PathText } from "../ui/PathText";
import { SpaceTabBody, SpaceTabStrip, type AgentView, type ChatOverride } from "./SpaceTabs";
import { NewProjectSheet } from "../projects/ProjectSheets";
import { OrchestratorChat } from "../chat/OrchestratorChat";
import { StartAgentSheet } from "./StartAgentSheet";
import { WorktreeCard } from "./WorktreeCard";

/** Which Space: Home, or one by its herdr id. */
export type SpaceRef = { home: true } | { id: string };

/** Home's Space in the fleet, if open. */
export function homeWorkspace(workspaces: Workspace[] | undefined): Workspace | undefined {
  return workspaces?.find((workspace) => workspace.kind === "home");
}

/** The tab a Space opens on when none is asked for: Home's orchestrator, else the first agent's, else the first. */
export function defaultTab(workspace: Workspace): Tab | undefined {
  const tabs = workspace.tabs;
  if (workspace.kind === "home") {
    const orchestrator = tabs.find((tab) => tabAgent(tab)?.agent.name === "orchestrator");
    if (orchestrator) return orchestrator;
  }
  return tabs.find((tab) => tabAgent(tab)) ?? tabs[0];
}

/** The folder a Space sits on: its checkout, else its first pane's. "" when herdr shows none. */
export function spaceFolder(workspace: Workspace): string {
  if (workspace.worktree?.checkout_path) return workspace.worktree.checkout_path;
  return workspace.tabs[0]?.panes[0]?.cwd ?? "";
}

export function SpaceView({ space, tab, view, actions }: { space: SpaceRef; tab?: string; view?: AgentView; actions?: (workspace: Workspace) => ReactNode }) {
  const fleet = useFleet();
  const home = "home" in space;
  const workspace = home ? homeWorkspace(fleet.data?.workspaces) : fleet.data?.workspaces.find((candidate) => candidate.id === space.id);
  if (!fleet.data) return <SkeletonRows rows={6} label="Loading the Space" />;
  if (!workspace) {
    return home ? (
      <div className="flex min-h-full flex-col gap-2 p-3 md:h-full md:min-h-0 md:p-4">
        <EmptyState icon={HomeIcon} title="Home is not open in herdr">
          Home opens when the orchestrator starts: its tab is the orchestrator, and + Terminal opens a shell in your home folder.
        </EmptyState>
        <div className="flex min-h-[28rem] flex-1 flex-col rounded-md border border-border md:min-h-0">
          <OrchestratorChat />
        </div>
      </div>
    ) : (
      <EmptyState icon={SquareTerminal} title="This Space is not open in herdr">
        It was closed, or herdr restarted. The Projects list shows the Spaces that are open.
      </EmptyState>
    );
  }
  return <Open key={workspace.id} workspace={workspace} home={home} tab={tab} view={view} actions={actions} />;
}

function Open({ workspace, home, tab, view, actions }: { workspace: Workspace; home: boolean; tab?: string; view?: AgentView; actions?: (workspace: Workspace) => ReactNode }) {
  const navigate = useNavigate();
  const toast = useToast();
  const terminal = useAddTerminal(workspace.id);
  const [starting, setStarting] = useState(false);
  const [selected, setSelected] = useState(tab ?? "");
  const [asked, setAsked] = useState(tab);
  if (asked !== tab) {
    setAsked(tab);
    setSelected(tab ?? "");
  }
  const open = workspace.tabs.find((candidate) => candidate.id === selected) ?? defaultTab(workspace);
  // A pane has one controller. Detach the underlying Home shell while the
  // popup may reuse it, then reconnect when the popup goes away.
  const popup = useTerminalPopup();
  const coveredShell = home && popup && open?.can_close;
  const name = home ? "Home" : workspace.label;
  const state = herdrWord(workspace.agent_status);
  const id = `space-${workspace.id.replace(/[^a-zA-Z0-9]/g, "-")}`;
  const pick = (next: string) => {
    setSelected(next);
    const search = next ? { tab: next } : {};
    if (home) void navigate({ to: "/home", search, replace: true });
    else void navigate({ to: "/spaces/$id", params: { id: workspace.id }, search, replace: true });
  };
  usePageTitle(home ? "Orchestrator" : name);
  const folder = spaceFolder(workspace);
  // The orchestrator's tab chats with the orchestrator's own chat (status, menu, voice).
  const chat: ChatOverride | undefined = home ? (agent, openScreen) => (agent.name === "orchestrator" ? <OrchestratorChat onOpenTerminal={openScreen} /> : null) : undefined;
  return (
    <article aria-label={name} className="flex min-h-full flex-col gap-3 p-3 md:h-full md:min-h-0 md:p-4">
      <header className="flex flex-col gap-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="min-w-0 break-words text-base font-semibold text-heading">{name}</h2>
          {state !== "unknown" && <Chip tone={herdrTone(state)}>{home ? `orchestrator ${state}` : state}</Chip>}
          <span className="ml-auto flex flex-wrap gap-1">
            {workspace.kind === "other" && folder && !workspace.worktree?.is_linked_worktree && <MakeProject workspace={workspace} folder={folder} />}
            {home && (
              <Button compact variant="ghost" icon={ListTodo} onClick={() => void navigate({ to: "/jobs", search: { project: "unfiled" } })}>
                Jobs
              </Button>
            )}
            {actions?.(workspace)}
          </span>
        </div>
        {home ? (
          <p className="text-2xs text-muted">The orchestrator&apos;s Space in herdr, and the jobs that are in no project.</p>
        ) : (
          folder && (
            <p className="text-2xs text-muted">
              <PathText path={folder} />
            </p>
          )
        )}
      </header>
      {!home && <WorktreeCard workspace={workspace} />}
      {!home && <StartAgentSheet open={starting} onClose={() => setStarting(false)} dir={spaceFolder(workspace)} where={name} />}
      <section aria-label={`${name}'s tabs`} className="flex min-h-0 flex-1 flex-col gap-2">
        <SpaceTabStrip
          id={id}
          label={`Tabs in ${name}`}
          tabs={workspace.tabs}
          value={open?.id ?? ""}
          onChange={pick}
          adding={terminal.isPending}
          onAddAgent={!home && spaceFolder(workspace) ? () => setStarting(true) : undefined}
          onAddTerminal={() =>
            terminal.mutate(undefined, {
              onSuccess: (opened) => pick(opened.tab_id),
              onError: (error: Error) => toast.show({ tone: "danger", title: "No terminal opened", description: error.message }),
            })
          }
        />
        {!coveredShell && <SpaceTabBody key={open?.id ?? ""} id={id} tab={open} view={open?.id === tab ? view : undefined} chat={chat} empty={<p className="text-2xs text-muted">This Space has no tabs.</p>} />}
      </section>
    </article>
  );
}

/** Make a project from an Other Space on a folder: New project, filled in, taking the Space over. */
function MakeProject({ workspace, folder }: { workspace: Workspace; folder: string }) {
  const [open, setOpen] = useState(false);
  const navigate = useNavigate();
  return (
    <>
      <Button compact variant="primary" icon={FolderPlus} onClick={() => setOpen(true)} aria-haspopup="dialog">
        Make a project
      </Button>
      <NewProjectSheet
        open={open}
        onClose={() => setOpen(false)}
        space={{ workspaceId: workspace.id, dir: folder, name: workspace.label }}
        onCreated={(project) => void navigate({ to: "/projects/$slug", params: { slug: project.slug } })}
        onUnarchived={(slug) => void navigate({ to: "/projects/$slug", params: { slug } })}
      />
    </>
  );
}
