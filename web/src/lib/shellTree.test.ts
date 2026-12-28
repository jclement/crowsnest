import { describe, expect, it } from "vitest";
import type { AttentionItem } from "./attention";
import { homeWorktrees, needsIndex, otherRows, projectRows, shortTitle } from "./shellTree";
import { spaceTree } from "./spaceTree";
import type { Fleet, Tab, Workspace } from "./types";

const tab = (id: string, label: string, agent?: { name: string; status?: "working" | "idle" | "blocked" }): Tab => ({
  id,
  number: 1,
  label,
  focused: false,
  agent_status: agent?.status ?? "unknown",
  panes: [
    {
      id: `${id}:p`,
      cwd: "/w",
      title: "",
      focused: false,
      agent_status: agent?.status ?? "unknown",
      agent: agent ? { name: agent.name, target: agent.name, kind: "claude", status: agent.status ?? "idle", title: "", has_dialog: false, has_transcript: true, interactive_ready: true } : null,
    },
  ],
});

const space = (id: string, extra: Partial<Workspace>): Workspace => ({ id, number: 1, label: id, focused: false, agent_status: "idle", tabs: [], ...extra });

const fleet = (workspaces: Workspace[]): Fleet =>
  ({ session: "s", herdr_version: "", revision: 1, updated_at: "", workspaces, agents: [], counts: {} as Fleet["counts"] }) as Fleet;

const projects = [
  { id: 1, slug: "crowsnest", name: "Crowsnest" },
  { id: 2, slug: "hereish", name: "Hereish" },
  { id: 3, slug: "old", name: "Old", archived: true },
];

const workspaces = [
  space("w1", { kind: "home", tabs: [tab("w1:t1", "orchestrator", { name: "orchestrator" })] }),
  space("w2", { kind: "project", project_id: 1, tabs: [tab("w2:t1", "lead", { name: "lead-crowsnest", status: "working" }), tab("w2:t2", "terminal")] }),
  space("w3", { kind: "job", project_id: 1, job_id: "j_7", parent_id: "w2", agent_status: "working", tabs: [tab("w3:t1", "builder j_7", { name: "job-7", status: "working" })] }),
  space("w4", { kind: "job", project_id: 1, job_id: "j_8", parent_id: "w2", agent_status: "idle", tabs: [tab("w4:t1", "builder j_8", { name: "job-8" })] }),
  space("w5", { kind: "project", project_id: 2, tabs: [tab("w5:t1", "lead", { name: "lead-hereish" }), tab("w5:t2", "lead")] }),
  space("w6", { kind: "job", job_id: "j_9", tabs: [tab("w6:t1", "builder j_9", { name: "job-9" })] }),
  space("w7", { kind: "other", label: "notes", tabs: [tab("w7:t1", "1")] }),
];

const jobs = [
  { id: "j_7", title: "Design v4: make crowsnest mirror herdr in every view it has", project_id: 1 },
  { id: "j_8", title: "Fix the tree", project_id: 1 },
  { id: "j_9", title: "Tidy home", project_id: null },
];

describe("the shell's tree", () => {
  const f = fleet(workspaces);
  const tree = spaceTree(f, projects, jobs);

  it("is Project › Worktree: live worktrees shown by what they do, idle ones folded, archived projects left out", () => {
    const rows = projectRows(tree, projects, needsIndex([], f));
    expect(rows.map((row) => row.name)).toEqual(["Crowsnest", "Hereish"]);
    const crowsnest = rows[0]!;
    expect(crowsnest.fact).toBe("lead working");
    expect(crowsnest.live.map((row) => row.title)).toEqual(["Design v4: make crowsnest mirror…"]);
    expect(crowsnest.live[0]!.hint).toBe("j_7 · Design v4: make crowsnest mirror herdr in every view it has");
    expect(crowsnest.live[0]!.to).toEqual({ to: "/jobs/$id", params: { id: "j_7" } });
    expect(crowsnest.idle.map((row) => row.title)).toEqual(["Fix the tree"]);
  });

  it("nests worktrees under a Space crowsnest did not make, with how many agents each holds", () => {
    const mine = fleet([
      space("w1", { label: "api", tabs: [tab("w1:t1", "1")] }),
      space("w2", { label: "PR 12", parent_id: "w1", agent_status: "working", tabs: [tab("w2:t1", "builder", { name: "b", status: "working" }), tab("w2:t2", "reviewer", { name: "r" })] }),
      space("w3", { label: "PR 13", parent_id: "w1", tabs: [tab("w3:t1", "1")] }),
    ]);
    const [row] = otherRows(spaceTree(mine, projects, jobs), needsIndex([], mine));
    expect(row!.live.map((child) => [child.title, child.agents])).toEqual([["PR 12", 2]]);
    expect(row!.idle.map((child) => child.title)).toEqual(["PR 13"]);
  });

  it("does not fold a worktree whose agent finished and was not looked at since", () => {
    const done = fleet(workspaces.map((ws) => (ws.id === "w4" ? { ...ws, agent_status: "done" as const } : ws)));
    const [crowsnest] = projectRows(spaceTree(done, projects, jobs), projects, needsIndex([], done));
    expect(crowsnest!.live.map((row) => row.id)).toEqual(["w3", "w4"]);
    expect(crowsnest!.idle).toEqual([]);
  });

  it("keeps a project and its jobs in place when the Space on the repository is one the human made", () => {
    const f2 = fleet([
      space("o", { label: "repo", tabs: [] }),
      space("p", { kind: "project", project_id: 1, parent_id: "o", tabs: [] }),
      space("j", { kind: "job", project_id: 1, job_id: "j_7", parent_id: "o", agent_status: "working", tabs: [] }),
    ]);
    const rows = projectRows(spaceTree(f2, projects, jobs), projects, needsIndex([], f2));
    expect(rows[0]!.key).toBe("p");
    expect(rows[0]!.live.map((row) => row.id)).toEqual(["j"]);
  });

  it("gives a worktree herdr groups under Home or a job's Space a row of its own", () => {
    const f3 = fleet([space("h", { kind: "home" }), space("j", { kind: "job", job_id: "j_9" }), space("a", { label: "a", parent_id: "h" }), space("b", { label: "b", parent_id: "j" })]);
    expect(otherRows(spaceTree(f3, projects, jobs), needsIndex([], f3)).map((row) => row.name)).toEqual(["a", "b"]);
  });

  it("shows an archived project only while a Space of it is still open", () => {
    const open = fleet([...workspaces, space("w8", { kind: "project", project_id: 3, tabs: [tab("w8:t1", "lead", { name: "lead-old" })] })]);
    const row = projectRows(spaceTree(open, projects, jobs), projects, needsIndex([], open)).find((entry) => entry.slug === "old");
    expect(row?.fact).toBe("archived, still open");
  });

  it("keeps the projects' own order, not herdr's, closed ones included", () => {
    const ordered = [{ id: 4, slug: "closed", name: "Closed" }, projects[1]!, projects[0]!];
    const rows = projectRows(spaceTree(f, ordered, jobs), ordered, needsIndex([], f));
    expect(rows.map((row) => row.name)).toEqual(["Closed", "Hereish", "Crowsnest"]);
  });

  it("flags two lead tabs in one project as a fault", () => {
    const rows = projectRows(tree, projects, needsIndex([], f));
    expect(rows[1]).toMatchObject({ name: "Hereish", fact: "2 leads", duplicateLeads: true });
  });

  it("puts the worktrees of no project under the orchestrator", () => {
    expect(homeWorktrees(tree, needsIndex([], f)).map((row) => row.title)).toEqual(["Tidy home"]);
  });

  it("lets a need climb the path: the tab, its worktree, and its project", () => {
    const item = { id: "dialog:w4:t1:p", pane_id: "w4:t1:p", project: null } as unknown as AttentionItem;
    const needs = needsIndex([item], f);
    expect([...needs.tabs]).toEqual(["w4:t1"]);
    expect([...needs.workspaces].sort()).toEqual(["w2", "w4"]);
    expect([...needs.projects]).toEqual([1]);
    const crowsnest = projectRows(tree, projects, needs)[0]!;
    expect(crowsnest.glyph).toBe("needs");
    // A worktree that needs you is never folded away.
    expect(crowsnest.live.map((row) => row.title)).toContain("Fix the tree");
  });
});

describe("shortTitle", () => {
  it("cuts at a word and keeps short titles whole", () => {
    expect(shortTitle("Fix the tree")).toBe("Fix the tree");
    expect(shortTitle("Build the new crowsnest shell (Claude Design's take, chosen by Jeff)", 30)).toBe("Build the new crowsnest shell…");
  });
});
