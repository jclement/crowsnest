// FleetTree: the fleet in the model's shape (lib/fleetTree.ts): the orchestrator, unfiled work,
// each project with its lead and its work, then the human's own workspaces as herdr has them, all
// collapsible, with a filter box. Among projects, and among a project's work, whatever waits on
// you sorts first. Selecting a pane calls onSelect with its id; the parent decides whether that
// opens a side panel or a sheet.
import { ChevronRight, Search, SearchX, Terminal as TerminalIcon, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { cn } from "../../lib/cn";
import { cleanTitle, cwdTail, filterFleet, needsYou, needsYouCount, sortFleet } from "../../lib/fleet";
import { filterRows, fleetTree, groupPanes, rowMeta, type TreeGroup, type TreeRow } from "../../lib/fleetTree";
import type { Job } from "../../lib/jobs";
import type { Project } from "../../lib/projects";
import type { Fleet, Pane, PaneAgent, Tab } from "../../lib/types";
import { Chip, StatusDot } from "../ui/Chip";
import { EmptyState } from "../ui/EmptyState";
import { HelpButton } from "../help/HelpButton";

interface FleetTreeProps {
  fleet: Fleet;
  /** What the panes work on; without them (still loading) the tree is herdr's workspaces. */
  jobs?: Job[];
  projects?: Pick<Project, "id" | "slug" | "name">[];
  selected?: string;
  onSelect: (paneId: string) => void;
}

const none: never[] = [];

export function FleetTree({ fleet, jobs = none, projects = none, selected, onSelect }: FleetTreeProps) {
  const [query, setQuery] = useState("");
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set());
  const groups = useMemo(() => filterGroups(fleetTree(fleet, jobs, projects), query), [fleet, jobs, projects, query]);
  const agents = fleet.agents;
  const urgent = needsYouCount(fleet);
  const filtering = query.trim() !== "";

  const toggle = (key: string) =>
    setCollapsed((current) => {
      const next = new Set(current);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });

  return (
    <div className="flex min-h-0 flex-col">
      <div className="sticky top-0 z-10 border-b border-border bg-surface/95 px-3 pb-2 pt-3 backdrop-blur">
        <FilterBox value={query} onChange={setQuery} />
        <p className="mt-1.5 flex flex-wrap items-center gap-x-2 text-2xs text-muted">
          <span>
            {agents.length} {agents.length === 1 ? "agent" : "agents"} in {fleet.workspaces.length}{" "}
            {fleet.workspaces.length === 1 ? "workspace" : "workspaces"}
          </span>
          {urgent > 0 && <span className="font-medium text-danger">{urgent} waiting on you</span>}
          <span className="ml-auto font-mono">herdr {fleet.herdr_version.replace(/-fake$/, " (demo)")}</span>
          <HelpButton topic="how-to/terminals" what="the Fleet and the terminals" />
        </p>
      </div>
      {groups.length === 0 ? (
        <EmptyState icon={SearchX} title="Nothing matches" className="h-auto py-10">
          No project, workspace or agent matches “{query.trim()}”.
        </EmptyState>
      ) : (
        <ul aria-label="Workspaces" className="flex flex-col pb-4">
          {groups.map((group) => (
            <Group
              key={group.key}
              group={group}
              open={filtering || !collapsed.has(group.key)}
              onToggle={() => toggle(group.key)}
              selected={selected}
              onSelect={onSelect}
              hideShells={filtering}
            />
          ))}
        </ul>
      )}
    </div>
  );
}

/** The groups a query leaves: rows by lib/fleetTree, the human's workspaces by lib/fleet. */
function filterGroups(groups: TreeGroup[], query: string): TreeGroup[] {
  return groups.flatMap((group): TreeGroup[] => {
    if (group.kind === "workspace") return filterFleet(sortFleet([group.workspace]), query).map((workspace) => ({ ...group, workspace }));
    const rows = filterRows(group.label, group.rows, query);
    return rows.length ? [{ ...group, rows }] : [];
  });
}

// ---- Filter ------------------------------------------------------------------

function FilterBox({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const inputRef = useRef<HTMLInputElement>(null);

  // "/" focuses the filter from anywhere on the page, as in Grafana and GitHub.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      if (event.key !== "/" || target?.closest("input, textarea, [contenteditable]")) return;
      event.preventDefault();
      inputRef.current?.focus();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  return (
    <div className="relative">
      <Search className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted" aria-hidden />
      <input
        ref={inputRef}
        type="search"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        onKeyDown={(event) => event.key === "Escape" && onChange("")}
        placeholder="Filter agents, workspaces, paths…"
        aria-label="Filter the fleet"
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
        className="h-11 w-full rounded border border-border-strong bg-surface pl-8 pr-10 text-sm text-heading placeholder:text-muted md:h-8 md:text-xs [&::-webkit-search-cancel-button]:hidden"
      />
      {value ? (
        <button
          type="button"
          onClick={() => onChange("")}
          aria-label="Clear filter"
          className="absolute right-0 top-0 inline-flex h-11 w-11 items-center justify-center text-muted hover:text-heading md:h-8 md:w-8"
        >
          <X className="h-4 w-4" aria-hidden />
        </button>
      ) : (
        <kbd className="pointer-events-none absolute right-2 top-1/2 hidden -translate-y-1/2 rounded border border-border px-1 font-mono text-2xs text-muted md:block">
          /
        </kbd>
      )}
    </div>
  );
}

// ---- Groups ------------------------------------------------------------------

interface GroupProps {
  selected?: string;
  onSelect: (paneId: string) => void;
  hideShells: boolean;
}

function Group({ group, open, onToggle, ...rest }: GroupProps & { group: TreeGroup; open: boolean; onToggle: () => void }) {
  const agents = groupPanes(group).flatMap((pane) => (pane.agent ? [pane.agent] : []));
  const urgent = agents.filter(needsYou).length;
  return (
    <li className="border-b border-border">
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        className="flex min-h-11 w-full items-center gap-2 bg-surface-raised px-2 text-left hover:bg-hover md:min-h-9"
      >
        <ChevronRight className={cn("h-4 w-4 shrink-0 text-muted transition-transform", open && "rotate-90")} aria-hidden />
        {group.kind === "workspace" && (
          <span className="inline-flex h-5 min-w-5 shrink-0 items-center justify-center rounded bg-surface-sunken px-1 font-mono text-2xs text-muted ring-1 ring-border">
            {group.workspace.number}
          </span>
        )}
        <span className="min-w-0 flex-1 truncate text-sm font-semibold text-heading md:text-xs">{group.label}</span>
        {urgent > 0 && <Chip tone="danger">{urgent} waiting on you</Chip>}
        <span className="shrink-0 text-2xs tabular-nums text-muted">
          {agents.length} {agents.length === 1 ? "agent" : "agents"}
        </span>
      </button>
      {open &&
        (group.kind === "workspace" ? (
          <ul aria-label={`Tabs in ${group.label}`}>
            {group.workspace.tabs.map((tab) => (
              <TabGroup key={tab.id} tab={tab} {...rest} />
            ))}
          </ul>
        ) : (
          <WorkRows label={`Agents in ${group.label}`} rows={group.rows} {...rest} />
        ))}
    </li>
  );
}

/** A group's rows: its standing agent, its work and its shells (also a project page's Work). */
export function WorkRows({
  label,
  rows,
  selected,
  onSelect,
  hideShells = false,
}: {
  label: string;
  rows: TreeRow[];
  selected?: string;
  onSelect: (paneId: string) => void;
  hideShells?: boolean;
}) {
  return (
    <ul aria-label={label}>
      {rows.map((row) => {
        const { pane } = row;
        if (!pane.agent && hideShells) return null;
        return (
          <li key={pane.id}>
            {pane.agent ? (
              <AgentRow
                agent={pane.agent}
                cwd={pane.cwd}
                label={row.label}
                meta={rowMeta(row)}
                selected={selected === pane.id}
                onSelect={() => onSelect(pane.id)}
              />
            ) : (
              <ShellRow pane={pane} tab={row.label} selected={selected === pane.id} onSelect={() => onSelect(pane.id)} />
            )}
          </li>
        );
      })}
    </ul>
  );
}

function TabGroup({ tab, selected, onSelect, hideShells }: GroupProps & { tab: Tab }) {
  const panes = hideShells ? tab.panes.filter((pane) => pane.agent) : tab.panes;
  if (panes.length === 0) return null;
  return (
    <li>
      <div className="flex h-6 items-center gap-1.5 pl-8 pr-3 text-2xs uppercase tracking-wide text-muted">
        <span className="font-mono">t{tab.number}</span>
        <span className="truncate font-medium normal-case tracking-normal">{tab.label}</span>
      </div>
      <ul aria-label={`Panes in ${tab.label}`}>
        {panes.map((pane) =>
          pane.agent ? (
            <li key={pane.id}>
              <AgentRow agent={pane.agent} cwd={pane.cwd} selected={selected === pane.id} onSelect={() => onSelect(pane.id)} />
            </li>
          ) : (
            <li key={pane.id}>
              <ShellRow pane={pane} selected={selected === pane.id} onSelect={() => onSelect(pane.id)} />
            </li>
          ),
        )}
      </ul>
    </li>
  );
}

// ---- Rows --------------------------------------------------------------------

/** One agent: state dot, what it is, its job and kind; the terminal title and cwd tail on the
 * second line, after the agent's own name when the first line shows something else. */
export function AgentRow({
  agent,
  cwd,
  label = agent.name,
  meta = "",
  selected,
  onSelect,
}: {
  agent: PaneAgent;
  cwd: string;
  label?: string;
  meta?: string;
  selected: boolean;
  onSelect: () => void;
}) {
  const urgent = needsYou(agent);
  const title = cleanTitle(agent.title);
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-current={selected ? "true" : undefined}
      data-needs-you={urgent || undefined}
      className={cn(
        "group relative flex min-h-13 w-full flex-col justify-center gap-0.5 py-1.5 pl-8 pr-3 text-left hover:bg-hover md:min-h-11",
        selected && "bg-selected hover:bg-selected",
      )}
    >
      <span
        aria-hidden
        className={cn(
          "absolute inset-y-1 left-0 w-0.5 rounded-r",
          selected ? "bg-accent" : urgent ? "bg-status-blocked" : "bg-transparent",
        )}
      />
      <span className="flex min-w-0 items-center gap-2">
        <StatusDot status={agent.status} />
        <span className="min-w-0 truncate text-sm font-medium text-heading md:text-xs" title={label}>
          {label}
        </span>
        {meta ? <span className="ml-auto shrink-0 whitespace-nowrap text-2xs text-muted">{meta}</span> : <Chip mono>{agent.kind}</Chip>}
        {urgent && <Chip tone="danger">waiting on you</Chip>}
      </span>
      <span className="flex min-w-0 items-center gap-2 pl-[18px] text-2xs text-muted">
        <span className="min-w-0 flex-1 truncate" title={agent.title}>
          {label.toLowerCase() !== agent.name.toLowerCase() && <span className="font-mono">{agent.name} · </span>}
          {title || <span className="italic">no title</span>}
        </span>
        <span className="max-w-[45%] shrink-0 truncate font-mono" title={cwd}>
          {cwdTail(cwd)}
        </span>
      </span>
    </button>
  );
}

/** A plain shell pane: one quiet line. Selecting it opens a terminal on the pane. */
function ShellRow({ pane, tab, selected, onSelect }: { pane: Pane; tab?: string; selected: boolean; onSelect: () => void }) {
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-current={selected ? "true" : undefined}
      className={cn(
        "relative flex min-h-11 w-full min-w-0 items-center gap-2 pl-8 pr-3 text-left text-2xs text-muted hover:bg-hover md:min-h-7",
        selected && "bg-selected hover:bg-selected",
      )}
    >
      <span aria-hidden className={cn("absolute inset-y-1 left-0 w-0.5 rounded-r", selected ? "bg-accent" : "bg-transparent")} />
      <TerminalIcon className="h-3 w-3 shrink-0 opacity-70" aria-hidden />
      {/* The name is the visible text plus the pane id and full path for a screen reader
          (an aria-label that did not contain the visible words failed axe, M9). */}
      <span>shell</span>
      <span className="sr-only">
        {" "}
        {pane.id} in {pane.cwd}
      </span>
      {tab && tab !== "shell" && <span className="min-w-0 truncate">{tab}</span>}
      <span aria-hidden className="ml-auto max-w-[60%] truncate font-mono" title={pane.cwd}>
        {cwdTail(pane.cwd)}
      </span>
    </button>
  );
}
