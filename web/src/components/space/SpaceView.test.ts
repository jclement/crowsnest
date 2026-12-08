import { describe, expect, it } from "vitest";
import type { Tab, Workspace } from "../../lib/types";
import { defaultTab, homeWorkspace, spaceFolder } from "./SpaceView";

const shell = (id: string, label: string, cwd = "/home/me"): Tab =>
  ({ id, label, panes: [{ id: `${id}:p`, cwd }] }) as unknown as Tab;
const agentTab = (id: string, label: string, name: string): Tab =>
  ({ id, label, panes: [{ id: `${id}:p`, cwd: "/x", agent: { name, kind: "claude", status: "idle" } }] }) as unknown as Tab;
const space = (kind: Workspace["kind"], tabs: Tab[], extra: Partial<Workspace> = {}): Workspace =>
  ({ id: "w1", number: 1, label: "L", focused: false, agent_status: "idle", tabs, kind, ...extra }) as Workspace;

describe("a Space's own page", () => {
  it("opens Home on the orchestrator's tab, wherever it is", () => {
    const home = space("home", [shell("t1", "terminal"), agentTab("t2", "helper", "job-9"), agentTab("t3", "orchestrator", "orchestrator")]);
    expect(defaultTab(home)?.id).toBe("t3");
  });

  it("opens another Space on its first agent's tab, else its first tab", () => {
    expect(defaultTab(space("other", [shell("t1", "1"), agentTab("t2", "2", "")]))?.id).toBe("t2");
    expect(defaultTab(space("other", [shell("t1", "1"), shell("t2", "2")]))?.id).toBe("t1");
    expect(defaultTab(space("other", []))).toBeUndefined();
  });

  it("finds Home by its kind, never by its name", () => {
    expect(homeWorkspace([space("other", [], { label: "Home", id: "a" }), space("home", [], { label: "My desk", id: "b" })])?.id).toBe("b");
  });

  it("sits on its checkout, else its first pane's folder", () => {
    const worktree = { repo_name: "r", repo_root: "/r", checkout_path: "/r", is_linked_worktree: false, repo_key: "k" };
    expect(spaceFolder(space("other", [shell("t1", "1", "/elsewhere")], { worktree }))).toBe("/r");
    expect(spaceFolder(space("other", [shell("t1", "1", "/elsewhere")]))).toBe("/elsewhere");
    expect(spaceFolder(space("other", []))).toBe("");
  });
});
