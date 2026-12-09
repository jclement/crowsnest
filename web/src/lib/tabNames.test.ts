import { describe, expect, it } from "vitest";
import { modelWord, tabName } from "./tabNames";
import type { Tab } from "./types";

const tab = (label: string, agent?: { name: string; kind?: string }): Tab => ({
  id: "w1:t1",
  number: 1,
  label,
  focused: false,
  agent_status: "idle",
  panes: [
    {
      id: "w1:p1",
      cwd: "/w",
      title: "",
      focused: false,
      agent_status: "idle",
      agent: agent ? { name: agent.name, target: agent.name, kind: agent.kind ?? "claude", status: "idle", title: "", has_dialog: false, has_transcript: true, interactive_ready: true } : null,
    },
  ],
});

const jobs = [{ id: "j_137", title: "Build the new crowsnest shell (Claude Design's take)", role: "builder", engine: "claude", model: "claude-opus-5-5" }];

describe("tabName", () => {
  it("names a job's tab by what it does, with its role and model, and its id only in the tooltip", () => {
    const name = tabName(tab("builder j_137", { name: "job-137" }), { jobs });
    expect(name.title).toBe("Build the new crowsnest…");
    expect(name.title).not.toContain("j_137");
    expect(name).toMatchObject({ role: "builder", model: "opus" });
    expect(name.hint).toContain("j_137 · Build the new crowsnest shell");
    expect(name.hint).toContain('herdr tab "builder j_137"');
  });

  it("never shows a bare id for a job it does not know", () => {
    expect(tabName(tab("reviewer j_9"), { jobs: [] }).title).toBe("reviewer job");
  });

  it("says Lead and Orchestrator, with their models", () => {
    expect(tabName(tab("lead", { name: "lead-crowsnest" }), { jobs, leadModels: { "lead-crowsnest": "claude-sonnet-5-5" } })).toMatchObject({ title: "Lead", role: "lead", model: "sonnet" });
    expect(tabName(tab("orchestrator", { name: "orchestrator" }), { jobs, orchestratorModel: "" })).toMatchObject({ title: "Orchestrator", model: "claude" });
  });

  it("keeps herdr's name for anything else, with the agent's kind", () => {
    expect(tabName(tab("terminal"), { jobs })).toMatchObject({ title: "terminal", model: "", role: "" });
    expect(tabName(tab("1", { name: "", kind: "codex" }), { jobs })).toMatchObject({ title: "1", model: "codex" });
  });
});

describe("a given name", () => {
  it("comes first, with what the tab does still in the tooltip and the badges kept", () => {
    const name = tabName(tab("builder j_137", { name: "job-137" }), { jobs, names: { "job-137": "Ann" } });
    expect(name).toMatchObject({ title: "Ann", role: "builder", model: "opus" });
    expect(name.hint).toContain("Build the new crowsnest…");
    expect(tabName(tab("lead", { name: "lead-crowsnest" }), { jobs, names: { "lead-crowsnest": "Bob" } }).title).toBe("Bob");
    expect(tabName(tab("lead", { name: "lead-crowsnest" }), { jobs, names: {} }).title).toBe("Lead");
  });
});

describe("modelWord", () => {
  it("says a Claude model by its family, others whole, the engine when there is none", () => {
    expect(modelWord("claude-opus-5-5[1m]")).toBe("opus");
    expect(modelWord("gpt-5.6-luna", "codex")).toBe("gpt-5.6-luna");
    expect(modelWord("", "agy")).toBe("agy");
  });
});
