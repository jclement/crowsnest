// The Agents tree (DESIGN.md 12): the fleet in the model's shape, and the same names the herdr
// session has (internal/layout): the Orchestrator, unfiled work, each project with its lead and
// its work, then the workspaces that are none of crowsnest's. A pure function of the fleet, the
// jobs and the projects; FleetTree and a project's Work card both draw its rows.
import { needsYou } from "./fleet";
import { stateChip, type Job } from "./jobs";
import { slugOfLead, type Project } from "./projects";
import type { Fleet, Pane, Tab, Workspace } from "./types";

type TreeProject = Pick<Project, "id" | "slug" | "name">;

/** One pane in a group: what it is, in words, and the job it works on. */
export interface TreeRow {
  pane: Pane;
  tab: Tab;
  /** "Orchestrator", "Lead", a job's title, or an agent's own name. */
  label: string;
  /** The job whose agent this is. */
  job?: Job;
}

export type TreeGroup =
  | { kind: "orchestrator" | "unfiled" | "project"; key: string; label: string; projectId?: number; rows: TreeRow[] }
  /** A workspace of the human's own, with its tabs as herdr has them. */
  | { kind: "workspace"; key: string; label: string; workspace: Workspace };

type GroupRef = { kind: "orchestrator" | "unfiled" } | { kind: "project"; project: TreeProject };

interface Placed extends TreeRow {
  ref: GroupRef;
  /** Where the row goes in its group: 0 the standing agent, 1 work, 2 the rest. */
  rank: number;
  /** The job whose work it is part of (a reviewer or a shell goes with its builder). */
  unit: number;
}

const jobNumber = (id: string) => Number(id.replace(/^j_/, "")) || 0;

/** A job's agent in a pane: the newest job there, unless the pane holds an agent of another name. */
function jobsByPane(jobs: Job[]): Map<string, Job> {
  const byPane = new Map<string, Job>();
  for (const job of jobs) {
    if (!job.pane_id || job.agent_name === "orchestrator" || slugOfLead(job.agent_name)) continue;
    const other = byPane.get(job.pane_id);
    if (!other || jobNumber(other.id) < jobNumber(job.id)) byPane.set(job.pane_id, job);
  }
  return byPane;
}

/**
 * Groups the fleet's panes by what they work on. A pane with the orchestrator, a lead or a job's
 * agent goes with it. Any other pane goes with its workspace when that is the orchestrator's, a
 * project's own (its lead is in it, or it has the project's name and the project's work) or a
 * job's worktree; a workspace of the human's that a job only joined keeps its other panes.
 */
export function fleetTree(fleet: Fleet, jobs: Job[], projects: TreeProject[]): TreeGroup[] {
  const jobAt = jobsByPane(jobs);
  const byId = new Map(projects.map((project) => [project.id, project]));
  const groups = new Map<string, { group: Exclude<TreeGroup, { kind: "workspace" }>; rows: Placed[]; first: number }>();
  const foreign: { workspace: Workspace; number: number }[] = [];

  const refOf = (job: Job): GroupRef => {
    const project = byId.get(job.project_id ?? 0);
    return project ? { kind: "project", project } : { kind: "unfiled" };
  };
  const add = (row: Placed, number: number) => {
    const key = row.ref.kind === "project" ? `project:${row.ref.project.id}` : row.ref.kind;
    let entry = groups.get(key);
    if (!entry) {
      const group =
        row.ref.kind === "project"
          ? { kind: row.ref.kind, key, label: row.ref.project.name, projectId: row.ref.project.id, rows: [] }
          : { kind: row.ref.kind, key, label: row.ref.kind === "orchestrator" ? "Orchestrator" : "Unfiled", rows: [] };
      entry = { group, rows: [], first: number };
      groups.set(key, entry);
    }
    entry.first = Math.min(entry.first, number);
    entry.rows.push(row);
  };

  for (const workspace of fleet.workspaces) {
    const owned: Placed[] = [];
    const rest: { pane: Pane; tab: Tab }[] = [];
    for (const tab of workspace.tabs)
      for (const pane of tab.panes) {
        const name = pane.agent?.name ?? "";
        const slug = slugOfLead(name);
        const lead = slug ? projects.find((project) => project.slug === slug) : undefined;
        const job = jobAt.get(pane.id);
        if (name === "orchestrator") owned.push({ pane, tab, label: "Orchestrator", ref: { kind: "orchestrator" }, rank: 0, unit: 0 });
        else if (lead) owned.push({ pane, tab, label: "Lead", ref: { kind: "project", project: lead }, rank: 0, unit: 0 });
        else if (job && pane.agent && (!name || name === job.agent_name))
          owned.push({ pane, tab, label: job.title || job.id, job, ref: refOf(job), rank: 1, unit: jobNumber(job.review_of || job.fix_of || job.id) });
        else rest.push({ pane, tab });
      }
    const home = homeOf(workspace, owned, jobs, refOf);
    for (const row of owned) add(row, workspace.number);
    if (!home) {
      const panes = new Set(rest.map((entry) => entry.pane.id));
      const tabs = workspace.tabs.flatMap((tab) => {
        const kept = tab.panes.filter((pane) => panes.has(pane.id));
        return kept.length ? [{ ...tab, panes: kept }] : [];
      });
      if (tabs.length || owned.length === 0) foreign.push({ workspace: { ...workspace, tabs }, number: workspace.number });
      continue;
    }
    for (const { pane, tab } of rest)
      add({ pane, tab, label: pane.agent ? pane.agent.name || pane.id : tab.label, ref: home.ref, rank: home.unit ? 1 : 2, unit: home.unit }, workspace.number);
  }

  const urgent = (rows: { pane: Pane }[]) => (rows.some((row) => needsYou(row.pane.agent)) ? 0 : 1);
  const fixed = { orchestrator: 0, unfiled: 1, project: 2 } as const;
  // Projects go in the human's order, the ones waiting on you first.
  const place = new Map(projects.map((project, index) => [project.id, index]));
  const placeOf = (group: TreeGroup) => (group.kind === "project" ? (place.get(group.projectId ?? 0) ?? projects.length) : 0);
  const sorted = [...groups.values()].sort(
    (a, b) =>
      fixed[a.group.kind] - fixed[b.group.kind] ||
      (a.group.kind === "project" ? urgent(a.rows) - urgent(b.rows) : 0) ||
      placeOf(a.group) - placeOf(b.group) ||
      a.first - b.first,
  );
  return [
    ...sorted.map(({ group, rows }) => ({ ...group, rows: sortRows(rows) })),
    ...foreign
      .sort((a, b) => urgent(a.workspace.tabs.flatMap(panesOf)) - urgent(b.workspace.tabs.flatMap(panesOf)) || a.number - b.number)
      .map(({ workspace }) => ({ kind: "workspace" as const, key: workspace.id, label: workspace.label, workspace })),
  ];
}

function panesOf(tab: Tab): { pane: Pane }[] {
  return tab.panes.map((pane) => ({ pane }));
}

/** macOS names one folder two ways: /tmp and /private/tmp. */
function realPath(path: string): string {
  return path.replace(/^\/private(?=\/)/, "");
}

/** The group a workspace's other panes go with, and the job they are beside (0: none), or null. */
function homeOf(workspace: Workspace, owned: Placed[], jobs: Job[], refOf: (job: Job) => GroupRef): { ref: GroupRef; unit: number } | null {
  const standing = owned.find((row) => row.rank === 0);
  if (standing) return { ref: standing.ref, unit: 0 };
  if (workspace.worktree?.is_linked_worktree) {
    const checkout = realPath(workspace.worktree.checkout_path);
    const job = jobs.find((entry) => entry.worktree_branch && realPath(entry.work_dir) === checkout && !entry.review_of && !entry.fix_of);
    if (job) return { ref: refOf(job), unit: jobNumber(job.id) };
  }
  const named = owned.find((row) => row.ref.kind === "project" && row.ref.project.name === workspace.label);
  return named ? { ref: named.ref, unit: 0 } : null;
}

/** The standing agent, then the work (what waits on you first, else by job; a job's agents and
 * shells together), then the rest: agents before shells. */
function sortRows(rows: Placed[]): TreeRow[] {
  const waiting = new Set(rows.filter((row) => needsYou(row.pane.agent)).map((row) => row.unit));
  const order = (row: Placed) => [
    row.rank,
    row.rank === 1 && waiting.has(row.unit) ? 0 : 1,
    row.rank === 1 ? row.unit : 0,
    row.pane.agent ? 0 : 1,
    row.job ? jobNumber(row.job.id) : 0,
  ];
  return [...rows]
    .sort((a, b) => {
      const [x, y] = [order(a), order(b)];
      return x.map((value, i) => value - y[i]!).find((difference) => difference !== 0) ?? 0;
    })
    .map(({ pane, tab, label, job }) => ({ pane, tab, label, job }));
}

/** "j_3 · running", or the id alone when a chip beside it says what the job waits on. */
export function rowMeta(row: TreeRow): string {
  if (!row.job) return "";
  return needsYou(row.pane.agent) ? row.job.id : `${row.job.id} · ${stateChip(row.job).label.toLowerCase()}`;
}

/** Every pane of a group, whatever its kind. */
export function groupPanes(group: TreeGroup): Pane[] {
  return group.kind === "workspace" ? group.workspace.tabs.flatMap((tab) => tab.panes) : group.rows.map((row) => row.pane);
}

/** The rows that match a filter (a group whose own name matches keeps them all). Human
 * workspaces are filtered by lib/fleet's filterFleet. */
export function filterRows(label: string, rows: TreeRow[], rawQuery: string): TreeRow[] {
  const query = rawQuery.trim().toLowerCase();
  if (!query || label.toLowerCase().includes(query)) return rows;
  return rows.filter(({ pane, tab, label: name, job }) =>
    [name, tab.label, job?.id, pane.id, pane.cwd, pane.agent?.name, pane.agent?.kind, pane.agent?.status, pane.agent?.title].some((field) =>
      field?.toLowerCase().includes(query),
    ),
  );
}
