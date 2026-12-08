import { describe, expect, it } from "vitest";
import { herdrWord, jobSpace, tabLinkFor, projectSpace, spaceName, spaceTree, tabAgent, tabOfPane, tabState, paneTarget, agentViewOf } from "./spaceTree";
import type { AgentStatus, Fleet, Pane, SpaceKind, Workspace } from "./types";

const projects = [
  { id: 3, slug: "crowsnest", name: "Crowsnest" },
  { id: 4, slug: "hereish", name: "Hereish" },
  { id: 5, slug: "tallyho", name: "Tallyho" },
];
const jobs = [
  { id: "j_125", title: "Design v4", project_id: 3, pane_id: "w3:p1" },
  { id: "j_126", title: "Review it", project_id: 3, pane_id: "w3:p3" },
  { id: "j_95", title: "No worktree", project_id: 4, pane_id: "w4:p2" },
];

function pane(id: string, name = "", status: AgentStatus = "working", dialog = false): Pane {
  const agent = name ? { name, target: name, kind: "claude", status, title: "", has_dialog: dialog, has_transcript: true, interactive_ready: true } : null;
  return { id, cwd: `/work/${id}`, title: "", focused: false, agent_status: agent ? status : "unknown", agent };
}

function space(id: string, label: string, kind: SpaceKind | undefined, extra: Partial<Workspace>, tabs: [string, Pane[]][]): Workspace {
  return {
    id,
    number: Number(id.slice(1)),
    label,
    focused: false,
    agent_status: "unknown",
    kind,
    ...extra,
    tabs: tabs.map(([tab, panes], i) => ({ id: `${id}:t${i + 1}`, number: i + 1, label: tab, focused: false, agent_status: "unknown", panes })),
  };
}

const fleet = {
  workspaces: [
    space("w1", "orchestrator", "home", {}, [["orchestrator", [pane("w1:p1", "orchestrator", "idle")]], ["terminal", [pane("w1:p2")]]]),
    space("w2", "Crowsnest", "project", { project_id: 3 }, [["lead", [pane("w2:p1", "lead-crowsnest", "done")]], ["terminal", [pane("w2:p2")]]]),
    space("w3", "Crowsnest: Design v4", "job", { project_id: 3, job_id: "j_125", parent_id: "w2" }, [
      ["builder j_125", [pane("w3:p1", "job-125")]],
      ["terminal", [pane("w3:p2")]],
      ["reviewer j_126", [pane("w3:p3", "job-126", "idle", true)]],
    ]),
    space("w4", "Hereish", "project", { project_id: 4 }, [["lead", [pane("w4:p1", "lead-hereish", "idle")]], ["builder j_95", [pane("w4:p2", "job-95")]]]),
    space("w5", "Terminal", undefined, {}, [["1", [pane("w5:p1"), pane("w5:p2", "", "unknown")]]]),
    space("w6", "Crowsnest: gone", "job", { project_id: 3, job_id: "j_1", parent_id: "w2" }, []),
  ],
  agents: [],
} as unknown as Fleet;

describe("spaceTree", () => {
  it("lists herdr's Spaces in herdr's order, jobs under their project, the rest apart", () => {
    const tree = spaceTree(fleet, projects, jobs);
    expect(tree.spaces.map((node) => [node.kind, node.workspace.id, node.children.map((child) => child.workspace.id)])).toEqual([
      ["home", "w1", []],
      ["project", "w2", ["w3", "w6"]],
      ["project", "w4", []],
    ]);
    expect(tree.other.map((node) => node.workspace.label)).toEqual(["Terminal"]);
    expect(tree.closed.map((project) => project.slug)).toEqual(["tallyho"]);
    const [design, gone] = tree.spaces[1]!.children;
    expect(design!.job?.title).toBe("Design v4");
    expect(spaceName(design!)).toBe("j_125 Design v4");
    expect(spaceName(gone!)).toBe("gone"); // a job no longer listed: herdr's name, without its project
    expect(spaceName(tree.spaces[1]!)).toBe("Crowsnest");
  });

  it("is empty without a fleet, every project closed", () => {
    expect(spaceTree(undefined, projects, jobs)).toEqual({ spaces: [], closed: projects, other: [] });
  });
});

describe("a Space's page", () => {
  it("finds a project's Space and a job's", () => {
    expect(projectSpace(fleet, 3)?.id).toBe("w2");
    expect(projectSpace(fleet, 5)).toBeUndefined();
    // Its own worktree Space, all of its tabs.
    expect(jobSpace(fleet, jobs[0]!)?.tabs.map((tab) => tab.label)).toEqual(["builder j_125", "terminal", "reviewer j_126"]);
    // A reviewer beside the builder: the builder's Space.
    expect(jobSpace(fleet, jobs[1]!)?.workspace.id).toBe("w3");
    // No worktree: its tab in the project's Space, alone.
    expect(jobSpace(fleet, jobs[2]!)?.tabs.map((tab) => tab.label)).toEqual(["builder j_95"]);
    expect(jobSpace(fleet, { id: "j_9" })).toBeUndefined();
  });

  it("knows a tab's agent and state in herdr's words", () => {
    const tabs = fleet.workspaces[2]!.tabs;
    expect(tabOfPane(tabs, "w3:p3")).toBe("w3:t3");
    expect(tabOfPane(tabs, "nope")).toBe("");
    expect(tabAgent(tabs[0]!)?.agent.name).toBe("job-125");
    expect(tabAgent(tabs[1]!)).toBeUndefined();
    expect(tabs.map(tabState)).toEqual(["working", "", "blocked"]);
    expect([herdrWord("idle"), herdrWord("done"), herdrWord("working"), herdrWord("blocked"), herdrWord("unknown"), herdrWord("idle", true)]).toEqual([
      "ready",
      "ready",
      "working",
      "blocked",
      "unknown",
      "blocked",
    ]);
  });
});

describe("tabLinkFor", () => {
  it("opens a tab on its Space's page", () => {
    const tree = spaceTree(fleet, projects, jobs);
    const [home, crowsnest] = tree.spaces;
    const design = crowsnest!.children[0]!;
    expect(tabLinkFor(crowsnest!)(crowsnest!.workspace.tabs[1]!)).toEqual({ to: "/projects/$slug", params: { slug: "crowsnest" }, search: { tab: "w2:t2" } });
    expect(tabLinkFor(design)(design.workspace.tabs[0]!)).toEqual({ to: "/jobs", search: { job: "j_125", tab: "w3:t1" } });
    expect(tabLinkFor(home!)(home!.workspace.tabs[0]!)).toEqual({ to: "/home", search: { tab: "w1:t1" } });
    const other = tree.other[0]!;
    expect(tabLinkFor(other)(other.workspace.tabs[0]!)).toEqual({ to: "/spaces/$id", params: { id: other.workspace.id }, search: { tab: other.workspace.tabs[0]!.id } });
  });
});

describe("paneTarget", () => {
  it("opens a pane on the page of its Space, on its tab", () => {
    const tree = spaceTree(fleet, projects, jobs);
    const [home, crowsnest] = tree.spaces;
    const design = crowsnest!.children[0]!;
    const paneOf = (node: typeof home) => node!.workspace.tabs[0]!.panes[0]!.id;
    expect(paneTarget(fleet, projects, jobs, paneOf(home), "screen")).toEqual({ to: "/home", search: { tab: home!.workspace.tabs[0]!.id, view: "screen" } });
    expect(paneTarget(fleet, projects, jobs, paneOf(crowsnest))).toEqual({ to: "/projects/$slug", params: { slug: "crowsnest" }, search: { tab: crowsnest!.workspace.tabs[0]!.id } });
    expect(paneTarget(fleet, projects, jobs, paneOf(design)).search).toMatchObject({ job: "j_125", tab: design.workspace.tabs[0]!.id });
    const other = tree.other[0]!;
    expect(paneTarget(fleet, projects, jobs, paneOf(other))).toEqual({ to: "/spaces/$id", params: { id: other.workspace.id }, search: { tab: other.workspace.tabs[0]!.id } });
    expect(paneTarget(fleet, projects, jobs, "nowhere")).toEqual({ to: "/projects" });
  });

  it("reads the old Agents view's words for a view", () => {
    expect(agentViewOf("terminal")).toBe("screen");
    expect(agentViewOf("conversation")).toBe("chat");
    expect(agentViewOf("screen")).toBe("screen");
    expect(agentViewOf("x")).toBeUndefined();
  });
});
