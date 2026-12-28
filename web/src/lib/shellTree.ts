// The shell's tree (DESIGN.md 12.13): one machine, then Orchestrator, then Project › Worktree,
// then the herdr Spaces crowsnest did not make. Pure functions of the Space tree (lib/spaceTree.ts)
// and the attention queue. Tabs are never rows: they are the page's strip. A need climbs the whole
// path, so a blocked tab marks its worktree's row and its project's row too.
import type { AttentionItem } from "./attention";
import { herdrWord, spaceName, tabAgent, type HerdrWord, type SpaceNode, type SpaceTree, type TabTarget } from "./spaceTree";
import type { Fleet, Tab, Workspace } from "./types";

/** Where something needs the human: the herdr tabs, Spaces and projects on the path to each need. */
export interface NeedsIndex {
  tabs: Set<string>;
  workspaces: Set<string>;
  projects: Set<number>;
}

/** Every tab, Space and project that holds something in the queue, or an agent herdr reports blocked. */
export function needsIndex(items: AttentionItem[], fleet: Fleet | undefined): NeedsIndex {
  const index: NeedsIndex = { tabs: new Set(), workspaces: new Set(), projects: new Set() };
  const workspaces = fleet?.workspaces ?? [];
  const byId = new Map(workspaces.map((workspace) => [workspace.id, workspace]));
  const markSpace = (workspace: Workspace | undefined) => {
    for (let at = workspace, hops = 0; at && hops < 4; at = at.parent_id ? byId.get(at.parent_id) : undefined, hops++) {
      index.workspaces.add(at.id);
      if (at.project_id) index.projects.add(at.project_id);
    }
  };
  const markPane = (paneId: string) => {
    for (const workspace of workspaces)
      for (const tab of workspace.tabs)
        if (tab.panes.some((pane) => pane.id === paneId)) {
          index.tabs.add(tab.id);
          markSpace(workspace);
        }
  };
  for (const item of items) {
    if (item.project) index.projects.add(item.project.id);
    if (item.pane_id) markPane(item.pane_id);
    if (item.job?.pane_id) markPane(item.job.pane_id);
    if (item.job_id) markSpace(workspaces.find((workspace) => workspace.kind === "job" && workspace.job_id === item.job_id));
  }
  for (const agent of fleet?.agents ?? []) if (agent.needs_you) markPane(agent.pane_id);
  return index;
}

/** A Space's state for its glyph: needs you, else its agents' roll-up in herdr's words. */
export type Glyph = "needs" | HerdrWord;

export function spaceGlyph(workspace: Workspace | undefined, needs: NeedsIndex): Glyph {
  if (!workspace) return "unknown";
  if (needs.workspaces.has(workspace.id)) return "needs";
  return herdrWord(workspace.agent_status);
}

/** The tabs of a project's Space that are its lead: crowsnest's agent name, or herdr's tab name "lead". */
export function leadTabs(tabs: Tab[], slug: string): Tab[] {
  return tabs.filter((tab) => tabAgent(tab)?.agent.name === `lead-${slug}` || tab.label === "lead");
}

/** One worktree row: a job's Space (or another linked worktree herdr nests under the project). */
export interface WorktreeRow {
  id: string;
  /** What it is doing, short; never a bare job id. */
  title: string;
  /** The job id and full title, for a tooltip. */
  hint: string;
  glyph: Glyph;
  /** Its agent finished and nobody has looked since (herdr's "done"): never folded away. */
  finished: boolean;
  /** How many agents are in it: a builder's Space also holds its reviewers. */
  agents: number;
  to: TabTarget;
}

/** Worktree rows: the ones to look at, and the idle ones to fold. */
export interface Worktrees {
  live: WorktreeRow[];
  idle: WorktreeRow[];
}

/** One project row: its Space (when open), its worktrees, live first, the idle ones folded. */
export interface ProjectRow extends Worktrees {
  key: string;
  slug: string;
  name: string;
  glyph: Glyph;
  /** One short fact: "2 leads", "lead working", "closed". "" when there is nothing to say. */
  fact: string;
  /** More than one lead tab: a fault crowsnest reports (one lead per project). */
  duplicateLeads: boolean;
}

/** One Space crowsnest did not make, with the worktrees herdr groups under it. */
export interface OtherRow extends Worktrees {
  id: string;
  name: string;
  label: string;
  tabs: number;
  glyph: Glyph;
}

const TITLE_MAX = 34;

/** A title cut to fit a row, at a word where it can. */
export function shortTitle(title: string, max = TITLE_MAX): string {
  const clean = title.replace(/\s+/g, " ").trim();
  if (clean.length <= max) return clean;
  const cut = clean.slice(0, max - 1);
  // Cut at the last whole word: the one ending at the cut when a space follows it.
  const space = /\s/.test(clean[max - 1] ?? "") ? cut.length : cut.lastIndexOf(" ");
  return (space > max / 2 ? cut.slice(0, space) : cut).replace(/[\s,:;.-]+$/, "") + "…";
}

/** Where a worktree row opens: its job's page, else the Space's own. */
function worktreeTarget(node: SpaceNode): TabTarget {
  if (node.kind === "job" && node.workspace.job_id) return { to: "/jobs/$id", params: { id: node.workspace.job_id } };
  return { to: "/spaces/$id", params: { id: node.workspace.id } };
}

function worktreeRow(node: SpaceNode, needs: NeedsIndex): WorktreeRow {
  const jobId = node.workspace.job_id;
  const full = node.job?.title ?? spaceName(node);
  return {
    id: node.workspace.id,
    title: shortTitle(full),
    hint: jobId ? `${jobId} · ${full}` : node.workspace.label,
    glyph: spaceGlyph(node.workspace, needs),
    finished: node.workspace.agent_status === "done",
    agents: node.workspace.tabs.reduce((sum, tab) => sum + tab.panes.filter((pane) => pane.agent).length, 0),
    to: worktreeTarget(node),
  };
}

const toLookAt = (row: WorktreeRow) => row.finished || row.glyph === "needs" || row.glyph === "working" || row.glyph === "blocked";

function worktreesOf(nodes: SpaceNode[], needs: NeedsIndex): Worktrees {
  const rows = nodes.map((node) => worktreeRow(node, needs));
  return { live: rows.filter(toLookAt), idle: rows.filter((row) => !toLookAt(row)) };
}

/** The Spaces crowsnest did not make, in herdr's order. */
export function otherRows(tree: SpaceTree, needs: NeedsIndex): OtherRow[] {
  return tree.other.map((node) => ({
    id: node.workspace.id,
    name: spaceName(node),
    label: node.workspace.label,
    tabs: node.workspace.tabs.length,
    glyph: spaceGlyph(node.workspace, needs),
    ...worktreesOf(node.children, needs),
  }));
}

type RowProject = { id: number; slug: string; name: string; archived?: boolean; lead?: { state: string; running: boolean } };

/** Job Spaces herdr lists at the top (not nested under their project's), by project id; 0 for a job in no project. */
function looseJobs(tree: SpaceTree): Map<number, SpaceNode[]> {
  const loose = new Map<number, SpaceNode[]>();
  for (const node of tree.spaces) {
    if (node.kind !== "job") continue;
    const key = node.project?.id ?? 0;
    loose.set(key, [...(loose.get(key) ?? []), node]);
  }
  return loose;
}

/** The worktrees of no project (job Spaces of Home's jobs), shown under the Orchestrator. */
export function homeWorktrees(tree: SpaceTree, needs: NeedsIndex): WorktreeRow[] {
  const projectIds = new Set(tree.spaces.filter((node) => node.kind === "project" && node.project).map((node) => node.project!.id));
  const rows: WorktreeRow[] = [];
  for (const [id, nodes] of looseJobs(tree)) if (!projectIds.has(id) && !tree.closed.some((project) => project.id === id)) rows.push(...nodes.map((node) => worktreeRow(node, needs)));
  return rows;
}

/** The project rows, in the projects' own order (the human's), open or closed. An archived one shows only while a Space of its is still open. */
export function projectRows(tree: SpaceTree, projects: RowProject[], needs: NeedsIndex): ProjectRow[] {
  const byId = new Map(projects.map((project) => [project.id, project]));
  const loose = looseJobs(tree);
  const rows: ProjectRow[] = [];
  for (const node of tree.spaces) {
    if (node.kind !== "project" || !node.project) continue;
    const project = byId.get(node.project.id);
    const leads = leadTabs(node.workspace.tabs, node.project.slug);
    const glyph = needs.projects.has(node.project.id) ? "needs" : herdrWord(node.workspace.agent_status);
    const leadState = leads[0] ? herdrWord(tabAgent(leads[0])?.agent.status) : "unknown";
    rows.push({
      key: node.workspace.id,
      slug: node.project.slug,
      name: node.project.name,
      glyph,
      fact: project?.archived ? "archived, still open" : leads.length > 1 ? `${leads.length} leads` : leadState === "working" || leadState === "blocked" ? `lead ${leadState}` : leads.length === 0 ? "no lead" : "",
      duplicateLeads: leads.length > 1,
      ...worktreesOf([...node.children, ...(loose.get(node.project.id) ?? [])], needs),
    });
  }
  for (const closed of tree.closed) {
    const project = byId.get(closed.id);
    const open = loose.get(closed.id) ?? [];
    if (!project || (project.archived && open.length === 0)) continue;
    rows.push({
      key: `closed-${closed.id}`,
      slug: closed.slug,
      name: closed.name,
      glyph: needs.projects.has(closed.id) ? "needs" : "unknown",
      fact: project.archived ? "archived, still open" : "closed",
      duplicateLeads: false,
      ...worktreesOf(open, needs),
    });
  }
  // A Space whose project is not in the list yet goes last, in herdr's order.
  const place = new Map(projects.map((project, index) => [project.slug, index]));
  return rows.sort((a, b) => (place.get(a.slug) ?? projects.length) - (place.get(b.slug) ?? projects.length));
}
