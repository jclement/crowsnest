import { describe, expect, it } from "vitest";
import { filterRows, fleetTree, rowMeta, type TreeGroup } from "./fleetTree";
import { makeJob } from "./jobFixtures";
import type { AgentStatus, Fleet, Pane, Workspace } from "./types";

const projects = [
  { id: 1, slug: "tally", name: "Tally" },
  { id: 2, slug: "tallyho", name: "Tallyho" },
  { id: 3, slug: "gesture", name: "Tokengesture" },
];

function pane(id: string, name = "", status: AgentStatus = "working"): Pane {
  const agent = name
    ? { name, target: name, kind: "claude", status, title: "", has_dialog: false, has_transcript: false, interactive_ready: true }
    : null;
  return { id, cwd: `/work/${id}`, title: "", focused: false, agent_status: agent ? status : "unknown", agent };
}

/** A workspace with one tab per pane, labelled by the pairs. */
function workspace(number: number, label: string, tabs: [string, Pane][], checkout?: string): Workspace {
  return {
    id: `w${number}`,
    number,
    label,
    focused: false,
    agent_status: "unknown",
    worktree: checkout ? { repo_name: "r", repo_root: "/r", checkout_path: checkout, is_linked_worktree: true, repo_key: "k" } : undefined,
    tabs: tabs.map(([tab, only], i) => ({ id: `w${number}:t${i + 1}`, number: i + 1, label: tab, focused: false, agent_status: "unknown", panes: [only] })),
  };
}

function fleetOf(...workspaces: Workspace[]): Fleet {
  return { session: "s", herdr_version: "0", revision: 1, updated_at: "", workspaces, agents: [], counts: {} } as unknown as Fleet;
}

/** Each group as "label: row, row". */
function shape(groups: TreeGroup[]): string[] {
  return groups.map((group) =>
    group.kind === "workspace"
      ? `[${group.label}] ${group.workspace.tabs.flatMap((tab) => tab.panes.map((only) => only.id)).join(", ")}`
      : `${group.label}: ${group.rows.map((row) => [row.label, rowMeta(row)].filter(Boolean).join(" ")).join(", ")}`,
  );
}

const job = (id: string, project: number, paneId: string, title: string, rest = {}) =>
  makeJob({ id, project_id: project, pane_id: paneId, title, agent_name: id.replace("j_", "job-"), state: "running", stuck: false, ...rest });

describe("fleetTree", () => {
  it("is the orchestrator, unfiled work, each project with its lead and its work, then the human's own", () => {
    const fleet = fleetOf(
      workspace(1, "my notes", [["1", pane("w1:p1")]]),
      workspace(2, "orchestrator", [["orchestrator", pane("w2:p1", "orchestrator")]]),
      workspace(3, "Tallyho: Build", [["terminal", pane("w3:p1")], ["builder j_3", pane("w3:p2", "job-3")], ["reviewer j_5", pane("w3:p3", "job-5")]], "/private/tmp/wt3"),
      workspace(4, "Tallyho", [["tester j_4", pane("w4:p2", "job-4")], ["lead", pane("w4:p1", "lead-tallyho")], ["2", pane("w4:p3")]]),
      workspace(5, "Tidy up", [["builder j_6", pane("w5:p1", "job-6")]]),
    );
    const jobs = [
      job("j_3", 2, "w3:p2", "Build Tally Ho", { worktree_branch: "job/3", work_dir: "/tmp/wt3" }),
      job("j_4", 2, "w4:p2", "Test it"),
      job("j_5", 2, "w3:p3", "Review j_3", { review_of: "j_3" }),
      job("j_6", 0, "w5:p1", "Tidy up"),
    ];
    expect(shape(fleetTree(fleet, jobs, projects))).toEqual([
      "Orchestrator: Orchestrator",
      "Unfiled: Tidy up j_6 · running",
      "Tallyho: Lead, Build Tally Ho j_3 · running, Review j_3 j_5 · running, terminal, Test it j_4 · running, 2",
      "[my notes] w1:p1",
    ]);
  });

  it("puts the project, and the work, that waits on you first; the lead stays first in its project", () => {
    const fleet = fleetOf(
      workspace(1, "Tally", [["lead", pane("w1:p1", "lead-tally")]]),
      workspace(2, "Tokengesture", [["lead", pane("w2:p1", "lead-gesture")], ["builder j_1", pane("w2:p2", "job-1")], ["builder j_7", pane("w2:p3", "job-7", "blocked")]]),
    );
    const jobs = [job("j_1", 3, "w2:p2", "One"), job("j_7", 3, "w2:p3", "Fix the menu bar", { state: "needs_you" })];
    expect(shape(fleetTree(fleet, jobs, projects))).toEqual(["Tokengesture: Lead, Fix the menu bar j_7, One j_1 · running", "Tally: Lead"]);
  });

  it("lists projects in the projects' own order, not herdr's", () => {
    const fleet = fleetOf(
      workspace(1, "Tally", [["lead", pane("w1:p1", "lead-tally")]]),
      workspace(2, "Tokengesture", [["lead", pane("w2:p1", "lead-gesture")]]),
    );
    expect(shape(fleetTree(fleet, [], [projects[2]!, projects[0]!]))).toEqual(["Tokengesture: Lead", "Tally: Lead"]);
  });

  it("takes only the job's own pane from a workspace of the human's", () => {
    const fleet = fleetOf(workspace(1, "mine", [["1", pane("w1:p1", "my-agent")], ["builder j_1", pane("w1:p2", "job-1")], ["3", pane("w1:p3")]]));
    expect(shape(fleetTree(fleet, [job("j_1", 1, "w1:p2", "One")], projects))).toEqual(["Tally: One j_1 · running", "[mine] w1:p1, w1:p3"]);
  });

  it("does not file a pane under a job that has left it, or under an agent it does not hold", () => {
    const fleet = fleetOf(workspace(1, "mine", [["1", pane("w1:p1", "someone-else")], ["2", pane("w1:p2")], ["3", pane("w1:p3", "lead-unknown")]]));
    const jobs = [job("j_1", 1, "w1:p1", "Gone"), job("j_2", 1, "w1:p2", "Exited"), job("j_3", 1, "w1:p3", "Held", { agent_name: "lead-unknown" })];
    expect(shape(fleetTree(fleet, jobs, projects))).toEqual(["[mine] w1:p1, w1:p2, w1:p3"]);
  });

  it("is herdr's workspaces while jobs and projects load, and keeps an empty one", () => {
    const fleet = fleetOf(workspace(1, "Tally", [["lead", pane("w1:p1", "lead-tally")]]), workspace(2, "empty", []));
    expect(shape(fleetTree(fleet, [], []))).toEqual(["[Tally] w1:p1", "[empty] "]);
  });
});

describe("filterRows", () => {
  it("matches a title, a job id, an agent's name or the group itself", () => {
    const fleet = fleetOf(workspace(1, "Tally", [["lead", pane("w1:p1", "lead-tally")], ["builder j_1", pane("w1:p2", "job-1")]]));
    const [group] = fleetTree(fleet, [job("j_1", 1, "w1:p2", "Fix the menu bar")], projects);
    if (group?.kind !== "project") throw new Error("no project group");
    const labels = (query: string) => filterRows(group.label, group.rows, query).map((row) => row.label);
    expect(labels("menu")).toEqual(["Fix the menu bar"]);
    expect(labels("J_1")).toEqual(["Fix the menu bar"]);
    expect(labels("lead-t")).toEqual(["Lead"]);
    expect(labels("tally")).toEqual(["Lead", "Fix the menu bar"]);
    expect(labels("nope")).toEqual([]);
  });
});
