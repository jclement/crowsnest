// R11 lane A: one id, one title, one way to show a path (Opus F-new 1, F-new 2, O-F17; Fable F8, F9).
import { describe, expect, it } from "vitest";
import { approvalAsk, editFiles, type Approval } from "./approvals";
import { approvalLabel, kindLabel, type AttentionItem } from "./attention";
import { displayPath, shortPathsIn } from "./format";
import { agentLabel, waitOwnerText } from "./jobs";
import { contextChips } from "./questions";

describe("displayPath", () => {
  it("is relative inside the root, ~ for a home folder, and cut in the middle, never at the file name", () => {
    const root = "/private/tmp/claude-501/-Users-jsc-Work-crowsnest/abc/scratchpad/demo-src/mobile";
    expect(displayPath(`${root}/src/screens/InboxScreen.tsx`, root)).toBe("src/screens/InboxScreen.tsx");
    expect(displayPath(root, root)).toBe(".");
    expect(displayPath("/Users/jsc/Developer/acme-api/README.md")).toBe("~/Developer/acme-api/README.md");
    expect(displayPath("/home/crow/.zshrc")).toBe("~/.zshrc");
    const long = displayPath("/private/tmp/claude-501/-Users-jsc-Work-crowsnest/abc/scratchpad/demo-src/mobile/src/InboxScreen.tsx");
    expect(long.endsWith("src/InboxScreen.tsx")).toBe(true);
    expect(long.length).toBeLessThanOrEqual(48);
    expect(displayPath(undefined)).toBe("");
  });
});

describe("agentLabel and waitOwnerText", () => {
  it("says a job's worker as the job's id and keeps a standing agent's name", () => {
    expect(agentLabel("job-14")).toBe("j_14");
    expect(agentLabel("job-demo", "j_18")).toBe("j_18");
    expect(agentLabel("job-demo")).toBe("the agent");
    expect(agentLabel("orchestrator", "j_10")).toBe("orchestrator");
    expect(agentLabel("lead-website")).toBe("lead-website");
    expect(agentLabel(undefined)).toBe("the agent");
  });

  it("never says a job waits on its own pane's name", () => {
    expect(waitOwnerText({ id: "j_7", agent_name: "job-7", wait_owner: "job-7" })).toBe("its agent");
    expect(waitOwnerText({ id: "j_8", agent_name: "job-8", wait_owner: "job-3" })).toBe("j_3");
    expect(waitOwnerText({ id: "j_8", agent_name: "job-8", wait_owner: "you" })).toBe("you");
  });

  it("shows a question's worker context as a job id", () => {
    expect(contextChips({ repo: "crowsnest", worker: "job-11" })).toEqual([
      ["repo", "crowsnest"],
      ["worker", "j_11"],
    ]);
  });
});

describe("one approval, one set of words", () => {
  const approval = {
    id: "ap_5",
    summary: "WebFetch: https://example.com/docs",
    tool_name: "WebFetch",
    risk: "elevated",
    cwd: "/w/site",
    tool_input: { file_path: "/w/site/src/a.ts", old_string: "a", new_string: "b" },
  } as unknown as Approval;

  it("titles it Allow …? and labels it as the queue does", () => {
    expect(approvalAsk(approval)).toBe("Allow WebFetch: https://example.com/docs?");
    expect(approvalLabel({ risk: "elevated" })).toBe("blocking");
    expect(approvalLabel({ risk: "dangerous" })).toBe("dangerous");
    expect(approvalLabel({ risk: "low" })).toBe("approval");
    const item = { kind: "approval", label: "blocking", urgency: "blocking", approval } as unknown as AttentionItem;
    // Never "Approval (elevated)" or "Elevated": the label is the kind; the risk is its own chip.
    expect(kindLabel(item)).toBe("Blocking");
  });

  it("names an edited file relative to the call's directory", () => {
    expect(editFiles({ ...approval, tool_name: "Edit" } as Approval)[0]?.filename).toBe("src/a.ts");
  });
});

describe("shortPathsIn", () => {
  it("shortens every absolute path in a sentence and leaves the words alone", () => {
    expect(shortPathsIn("the main checkout (/Users/jsc/Work/website) has uncommitted changes (README.md); commit or stash them there first.")).toBe(
      "the main checkout (~/Work/website) has uncommitted changes (README.md); commit or stash them there first.",
    );
    expect(shortPathsIn("nothing here, a/b relative")).toBe("nothing here, a/b relative");
  });
});
