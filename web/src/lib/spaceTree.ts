// The Space tree (DESIGN.md 12.12): herdr's Spaces in herdr's order, each with what it is in
// crowsnest's model (the server's `kind`, `project_id`, `job_id`) and nested as herdr groups them
// (`parent_id`: a job's worktree under its project's Space). Pure functions of the fleet, the
// projects and the jobs; the Projects list draws it and a Space page reads one node of it.
import type { AgentStatus, Fleet, Pane, PaneAgent, SpaceKind, Tab, Workspace } from "./types";

type TreeProject = { id: number; slug: string; name: string };
type TreeJob = { id: string; title: string; project_id?: number | null; pane_id?: string };

/** One Space, its children (the job Spaces herdr groups under it) and what it stands for. */
export interface SpaceNode {
  workspace: Workspace;
  kind: SpaceKind;
  project?: TreeProject;
  job?: TreeJob;
  children: SpaceNode[];
}

export interface SpaceTree {
  /** Home, the projects' Spaces and the job Spaces at the top, in herdr's order. */
  spaces: SpaceNode[];
  /** The projects that have no Space open, in the projects' own order. */
  closed: TreeProject[];
  /** Spaces crowsnest did not make, in herdr's order. */
  other: SpaceNode[];
}

/**
 * Whether herdr's grouping holds here. Home and a project's own Space are always rows of their
 * own (a project's folder may itself be a worktree), and a project's job is the project's even
 * when the Space open on its repository is one the human made.
 */
function nests(node: SpaceNode, parent: SpaceNode): boolean {
  if (node.kind === "home" || node.kind === "project") return false;
  // Home's and a job's rows are leaves: what herdr groups under them gets a row of its own.
  if (parent.kind === "home" || parent.kind === "job") return false;
  return !(parent.kind === "other" && node.kind === "job" && node.project);
}

/** The Space tree. A Space naming a project or job that is not in the lists still shows, by herdr's name. */
export function spaceTree(fleet: Fleet | undefined, projects: TreeProject[], jobs: TreeJob[]): SpaceTree {
  const workspaces = fleet?.workspaces ?? [];
  const byProject = new Map(projects.map((project) => [project.id, project]));
  const byJob = new Map(jobs.map((job) => [job.id, job]));
  const nodes = new Map<string, SpaceNode>();
  for (const workspace of workspaces) {
    const kind = workspace.kind ?? "other";
    nodes.set(workspace.id, {
      workspace,
      kind,
      project: kind === "project" || kind === "job" ? byProject.get(workspace.project_id ?? 0) : undefined,
      job: kind === "job" && workspace.job_id ? byJob.get(workspace.job_id) : undefined,
      children: [],
    });
  }
  const top: SpaceNode[] = [];
  for (const workspace of workspaces) {
    const node = nodes.get(workspace.id)!;
    const parent = workspace.parent_id ? nodes.get(workspace.parent_id) : undefined;
    if (parent && parent !== node && nests(node, parent)) parent.children.push(node);
    else top.push(node);
  }
  const open = new Set(top.filter((node) => node.kind === "project" && node.project).map((node) => node.project!.id));
  return {
    spaces: top.filter((node) => node.kind !== "other"),
    closed: projects.filter((project) => !open.has(project.id)),
    other: top.filter((node) => node.kind === "other"),
  };
}

/** The Space a project's page shows: its own, the first in herdr's order. */
export function projectSpace(fleet: Fleet | undefined, projectId: number): Workspace | undefined {
  return fleet?.workspaces.find((workspace) => workspace.kind === "project" && workspace.project_id === projectId);
}

/**
 * What a job's page shows (DESIGN.md 12.12): the Space of its own worktree, or the one its agent
 * works in when that is a job's Space (a reviewer or a fix job beside its builder); a job without
 * a worktree of its own is a tab in its project's Space, and its page is that tab alone.
 */
export function jobSpace(fleet: Fleet | undefined, job: { id: string; pane_id?: string }): { workspace: Workspace; tabs: Tab[] } | undefined {
  if (!fleet) return undefined;
  const own = fleet.workspaces.find((workspace) => workspace.kind === "job" && workspace.job_id === job.id);
  if (own) return { workspace: own, tabs: own.tabs };
  if (!job.pane_id) return undefined;
  for (const workspace of fleet.workspaces)
    for (const tab of workspace.tabs)
      if (tab.panes.some((pane) => pane.id === job.pane_id)) return { workspace, tabs: workspace.kind === "job" ? workspace.tabs : [tab] };
  return undefined;
}

/** The tab holding a pane, "" when none. */
export function tabOfPane(tabs: Tab[], paneId: string | undefined): string {
  if (!paneId) return "";
  return tabs.find((tab) => tab.panes.some((pane) => pane.id === paneId))?.id ?? "";
}

/** The agent of a tab: the first pane with one (a split of shells has none). */
export function tabAgent(tab: Tab): { pane: Pane; agent: PaneAgent } | undefined {
  const pane = tab.panes.find((candidate) => candidate.agent);
  return pane?.agent ? { pane, agent: pane.agent } : undefined;
}

/** herdr's state in crowsnest's words (DESIGN.md 12.12): idle and done both read "ready". */
export type HerdrWord = "blocked" | "working" | "ready" | "unknown";

export function herdrWord(status: AgentStatus | undefined, hasDialog = false): HerdrWord {
  if (hasDialog || status === "blocked") return "blocked";
  if (status === "working") return "working";
  if (status === "idle" || status === "done") return "ready";
  return "unknown";
}

/** The chip tone for a herdr state. */
export function herdrTone(word: HerdrWord): "danger" | "accent" | "success" | "neutral" {
  return word === "blocked" ? "danger" : word === "working" ? "accent" : word === "ready" ? "success" : "neutral";
}

/** A tab's state: its agent's (with a dialog on screen as blocked), else herdr's roll-up; "" for a shell. */
export function tabState(tab: Tab): HerdrWord | "" {
  const found = tabAgent(tab);
  if (found) return herdrWord(found.agent.status, found.agent.has_dialog);
  return "";
}

/** A Space's name: Home; a project's; a job Space's without its project's prefix (the nesting shows the project). */
export function spaceName(node: SpaceNode): string {
  if (node.kind === "home") return "Home";
  if (node.kind === "project" && node.project) return node.project.name;
  if (node.kind === "job" && node.job) return `${node.job.id} ${node.job.title}`;
  if (node.kind === "job" && node.project && node.workspace.label.startsWith(`${node.project.name}: `))
    return node.workspace.label.slice(node.project.name.length + 2);
  return node.workspace.label;
}

/** Where a link goes, as the router takes it. */
export interface TabTarget {
  to: string;
  params?: Record<string, string>;
  search?: Record<string, string>;
}

/** Where a tab opens: its Space's page on that tab (DESIGN.md 12.12). */
export type TabLink = (tab: Tab) => TabTarget;

/** Where each tab of a Space opens. */
export function tabLinkFor(node: SpaceNode): TabLink {
  return (tab): TabTarget => {
    if (node.kind === "project" && node.project) return { to: "/projects/$slug", params: { slug: node.project.slug }, search: { tab: tab.id } };
    if (node.kind === "job" && node.workspace.job_id) return { to: "/jobs", search: { job: node.workspace.job_id, tab: tab.id } };
    if (node.kind === "home") return { to: "/home", search: { tab: tab.id } };
    return { to: "/spaces/$id", params: { id: node.workspace.id }, search: { tab: tab.id } };
  };
}


/** Which view an agent's tab opens on, from a link's ?view= (the old Agents view's words too). */
export function agentViewOf(value: unknown): "chat" | "screen" | undefined {
  if (value === "chat" || value === "conversation") return "chat";
  if (value === "screen" || value === "terminal") return "screen";
  return undefined;
}

/**
 * Where a pane opens now that the Space tree is the session (DESIGN.md 12.12): the page of the
 * Space it is in, on its tab: a job's page when the pane is a job's (or its Space is), its
 * project's, Home, or the Space's own. Old /agents?agent=<pane> links land there. A pane herdr
 * does not have: the Projects list.
 */
export function paneTarget(
  fleet: Fleet | undefined,
  projects: TreeProject[],
  jobs: TreeJob[],
  paneId: string,
  view?: "chat" | "screen",
): TabTarget {
  const workspace = fleet?.workspaces.find((candidate) => candidate.tabs.some((tab) => tab.panes.some((pane) => pane.id === paneId)));
  if (!workspace) return { to: "/projects" };
  const tab = workspace.tabs.find((candidate) => candidate.panes.some((pane) => pane.id === paneId))!;
  const search: Record<string, string> = { tab: tab.id, ...(view ? { view } : {}) };
  const job = jobs.find((candidate) => candidate.pane_id === paneId)?.id ?? (workspace.kind === "job" ? workspace.job_id : undefined);
  if (job) return { to: "/jobs", search: { job, ...search } };
  const project = workspace.kind === "project" ? projects.find((candidate) => candidate.id === workspace.project_id) : undefined;
  if (project) return { to: "/projects/$slug", params: { slug: project.slug }, search };
  if (workspace.kind === "home") return { to: "/home", search };
  return { to: "/spaces/$id", params: { id: workspace.id }, search };
}
