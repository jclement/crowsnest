// The link keeps its usual navigation. The adjacent button also reaches the
// right-click actions on touch screens and when using a keyboard.
import { useNavigate } from "@tanstack/react-router";
import { FileDiff, MoreHorizontal, Play, Plus, Square, SquareArrowOutUpRight, SquareTerminal, X } from "lucide-react";
import { createContext, useContext, useRef, useState, type ReactNode } from "react";
import { leadRunning, type ProjectView } from "../../lib/projects";
import { useAddTerminal } from "../../lib/queries";
import type { Job } from "../../lib/jobs";
import type { Tab, Workspace } from "../../lib/types";
import { JobContextMenu } from "../jobs/JobContextMenu";
import { useLeadControls } from "../projects/useLeadControls";
import { useProjectActions } from "../projects/ProjectActions";
import { CloseTerminalSheet } from "../space/SpaceTabs";
import { ContextMenu, useContextMenu, type MenuEntry, type Point } from "../ui/Menu";
import { useToast } from "../ui/toast-context";

const ExplorerContext = createContext<{ spaces: Workspace[]; jobs: Job[] }>({ spaces: [], jobs: [] });

export function ExplorerData({ spaces = [], jobs = [], children }: { spaces?: Workspace[]; jobs?: Job[]; children: ReactNode }) {
  return <ExplorerContext value={{ spaces, jobs }}>{children}</ExplorerContext>;
}

interface Row {
  name: string;
  spaceId?: string;
  project?: ProjectView;
}

export function ExplorerRow({ children, ...row }: Row & { children: ReactNode }) {
  const menu = useContextMenu();
  const opener = useRef<HTMLElement | null>(null);
  const open = (target: HTMLElement) => {
    const rect = target.getBoundingClientRect();
    opener.current = target;
    menu.openAt({ x: rect.left, y: rect.bottom });
  };
  const close = () => {
    menu.close();
    opener.current?.focus({ preventScroll: true });
  };
  if (!row.spaceId && !row.project) return children;
  return (
    <>
      <div
        data-open={!!menu.at}
        className="group flex min-w-0 items-center rounded data-[open=true]:bg-selected"
        onContextMenu={event => {
          menu.onContextMenu(event);
          if (!event.defaultPrevented) return;
          opener.current = (event.target as Element).closest("a,button");
        }}
        onKeyDown={event => {
          if (event.key !== "ContextMenu" && !(event.shiftKey && event.key === "F10")) return;
          event.preventDefault();
          open(event.target as HTMLElement);
        }}
      >
        <div className="min-w-0 flex-1">{children}</div>
        <button
          type="button"
          aria-label={row.name + " actions"}
          title={row.name + " actions"}
          aria-haspopup="menu"
          aria-expanded={!!menu.at}
          onPointerDown={event => { if (menu.at) event.stopPropagation(); }}
          onClick={event => menu.at ? close() : open(event.currentTarget)}
          className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded text-muted hover:bg-hover hover:text-heading md:h-7 md:w-6 md:pointer-fine:opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 aria-expanded:text-accent aria-expanded:opacity-100"
        >
          <MoreHorizontal className="h-4 w-4" aria-hidden />
        </button>
      </div>
      {menu.used && <RowActions {...row} at={menu.at} onClose={close} />}
    </>
  );
}

interface MenuProps {
  at: Point | null;
  onClose: () => void;
}

// Mount only on first use. Sheets and pending actions outlive the menu.
function RowActions({ name, spaceId, project, at, onClose }: Row & MenuProps) {
  const navigate = useNavigate();
  const toast = useToast();
  const { spaces, jobs } = useContext(ExplorerContext);
  const space = spaces.find(space => space.id === spaceId);
  const job = jobs.find(job => job.id === space?.job_id);
  const terminal = useAddTerminal(spaceId ?? "");
  const [closing, setClosing] = useState<Tab>();
  const openSpace = (tab?: string) => {
    const search = { tab };
    if (project) void navigate({ to: "/projects/$slug", params: { slug: project.slug }, search });
    else if (space?.kind === "home") void navigate({ to: "/home", search });
    else if (space?.job_id) void navigate({ to: "/jobs/$id", params: { id: space.job_id }, search });
    else if (space) void navigate({ to: "/spaces/$id", params: { id: space.id }, search });
  };
  const items: MenuEntry[] = [];
  if (space) {
    items.push({
      icon: SquareTerminal,
      label: terminal.isPending ? "Opening terminal…" : "Open terminal",
      onSelect: () => {
        if (terminal.isPending) return;
        terminal.mutate(undefined, {
          onSuccess: result => openSpace(result.tab_id),
          onError: error => toast.show({ tone: "danger", title: "No terminal opened", description: error.message }),
        });
      },
    });
    for (const tab of space.tabs) {
      if (!tab.can_close || tab.panes.length !== 1 || tab.panes[0]?.agent) continue;
      const duplicate = space.tabs.some(other => other.id !== tab.id && other.label === tab.label);
      const label = "Close " + tab.label + (duplicate ? " (#" + tab.number + ")" : "");
      items.push({ icon: X, label, onSelect: () => setClosing(tab) });
    }
  }
  if (!job && !project) items.push({ icon: SquareArrowOutUpRight, label: "Open space", onSelect: () => openSpace() });
  return (
    <>
      {project ? (
        <ProjectMenu project={project} items={items} at={at} onClose={onClose} />
      ) : job ? (
        <JobContextMenu job={job} at={at} onOpen={() => openSpace()} onClose={onClose} extra={items} />
      ) : at && (
        <ContextMenu label={name + " actions"} at={at} items={items} onClose={onClose} />
      )}
      {closing && <CloseTerminalSheet tab={closing} onCancel={() => setClosing(undefined)} onClosed={() => setClosing(undefined)} />}
    </>
  );
}

function ProjectMenu({ project, items, at, onClose }: MenuProps & { project: ProjectView; items: MenuEntry[] }) {
  const actions = useProjectActions(project);
  const lead = useLeadControls(project);
  const navigate = useNavigate();
  // An archived project takes no work: only its Space's own actions, while one is still open.
  const work: MenuEntry[] = [
    { icon: Plus, label: "New job", onSelect: () => void navigate({ to: "/jobs", search: { project: project.slug, new: true } }) },
    { icon: FileDiff, label: "Changes", onSelect: () => void navigate({ to: "/diff", search: { project: project.slug } }) },
    leadRunning(project.lead)
      ? { icon: Square, label: "Stop lead", onSelect: () => lead.setConfirming("stop") }
      : { icon: Play, label: "Start lead", onSelect: () => { if (!lead.action.isPending) lead.run("start"); } },
  ];
  const entries: MenuEntry[] = [...items, ...(project.archived ? [] : work), ...actions.items];
  return (
    <>
      {at && <ContextMenu at={at} label={project.name + " actions"} items={entries} onClose={onClose} />}
      {lead.confirmation}
      {actions.sheets}
    </>
  );
}
