import { describe, expect, it } from "vitest";
import { makeBoard, makeJob } from "./jobFixtures";
import { actionFor, askedInProse, boardSections, cancelEffect, cardLine, childrenOf, jobAnswerText, ownershipChain, retryLabel, sectionOf, stateChip, type Job } from "./jobs";

describe("the board", () => {
  const now = new Date("2026-11-26T12:00:00Z");

  it("puts needs-you and stuck first, then running, then finished today, older last", () => {
    const sections = boardSections(makeBoard(now.getTime()), now);
    expect(sections.attention.map((job) => job.id)).toEqual(["j_4", "j_3"]); // needs-you before stuck
    expect(sections.running.map((job) => job.id)).toEqual(["j_2", "j_1"]); // same creation time: the newer id first
    expect(sections.today.map((job) => job.id)).toEqual(["j_5"]);
    expect(sections.older.map((job) => job.id)).toEqual(["j_6"]);
  });

  it("orders running jobs newest created first, whatever they did last", () => {
    const first = makeJob({ id: "j_7", created_at: "2026-11-26T09:00:00Z", last_activity_at: "2026-11-26T11:59:00Z" });
    const second = makeJob({ id: "j_8", created_at: "2026-11-26T10:00:00Z", last_activity_at: "2026-11-26T10:05:00Z" });
    expect(boardSections([first, second], now).running.map((job) => job.id)).toEqual(["j_8", "j_7"]);
  });

  it("keeps every section's order while the jobs in it are active", () => {
    // Two agents taking turns at tool calls: each call moved its job to the top before (the board
    // jumped under the human's finger). The order must not change at all.
    const board = [
      makeJob({ id: "j_7", created_at: "2026-11-26T09:00:00Z" }),
      makeJob({ id: "j_8", created_at: "2026-11-26T10:00:00Z" }),
      makeJob({ id: "j_9", created_at: "2026-11-26T10:00:00Z" }), // a tie: the id decides
      makeJob({ id: "j_10", state: "needs_you", created_at: "2026-11-26T10:30:00Z" }),
      makeJob({ id: "j_11", stuck: true, cause: "idle", created_at: "2026-11-26T08:00:00Z" }),
      makeJob({ id: "j_12", state: "needs_you", created_at: "2026-11-26T07:00:00Z" }),
    ];
    const order = (jobs: Job[]) => {
      const sections = boardSections(jobs, now);
      return { attention: sections.attention.map((job) => job.id), running: sections.running.map((job) => job.id) };
    };
    const before = order(board);
    expect(before).toEqual({ attention: ["j_12", "j_10", "j_11"], running: ["j_9", "j_8", "j_7"] });
    for (let minute = 0; minute < 30; minute++) {
      const busy = board[minute % board.length]!;
      busy.last_activity_at = new Date(now.getTime() + minute * 60_000).toISOString();
      busy.doing_now = `Bash: step ${minute}`;
      expect(order([...board].reverse())).toEqual(before); // and the API's own order does not matter
    }
  });

  it("orders needs-you before stuck, then by when each was created, not by its last activity", () => {
    const older = makeJob({ id: "j_a", stuck: true, cause: "idle", created_at: "2026-11-26T09:00:00Z", last_activity_at: "2026-11-26T11:00:00Z" });
    const newer = makeJob({ id: "j_b", stuck: true, cause: "idle", created_at: "2026-11-26T10:00:00Z", last_activity_at: "2026-11-26T10:00:00Z" });
    const asking = makeJob({ id: "j_c", state: "needs_you", created_at: "2026-11-26T11:00:00Z" });
    expect(boardSections([newer, older, asking], now).attention.map((job) => job.id)).toEqual(["j_c", "j_a", "j_b"]);
  });

  it("files a queued or blocked job with the running ones", () => {
    expect(sectionOf(makeJob({ state: "queued" }), now)).toBe("running");
    expect(sectionOf(makeJob({ state: "queued", cause: "approval" }), now)).toBe("attention");
    expect(sectionOf(makeJob({ state: "blocked" }), now)).toBe("running");
    expect(sectionOf(makeJob({ state: "cancelled", settled_at: "2026-11-26T08:00:00Z" }), now)).toBe("today");
  });
});

describe("card states", () => {
  it("labels a stuck running job Stuck and a finished one by its end", () => {
    expect(stateChip({ state: "running", stuck: true })).toEqual({ label: "Stuck", tone: "warning" });
    expect(stateChip({ state: "needs_you", stuck: false }).tone).toBe("danger");
    expect(stateChip({ state: "done", stuck: true }).label).toBe("Done");
  });

  it("says why, what it is doing, or how it ended", () => {
    expect(cardLine(makeJob({ stuck: true, cause: "limit", cause_text: "Hit a usage or rate limit", cause_detail: "resets at 2" }))).toBe("Hit a usage or rate limit: resets at 2");
    expect(cardLine(makeJob({ doing_now: "Running tests" }))).toBe("Running tests");
    expect(cardLine(makeJob({ state: "done", result_md: "# Fixed it\n\nmore" }))).toBe("Fixed it");
    // Said once, as the Landed card says it (R12 Opus P1).
    expect(cardLine(makeJob({ state: "done", land_state: "merged", land_detail: "Merged into main (merge commit, 1a2b3c4)" }))).toBe("Merged into main (merge commit, 1a2b3c4)");
    expect(cancelEffect(makeJob({ state: "queued", pane_id: "" }))).toBe("It has not started; it leaves the queue.");
    expect(cancelEffect(makeJob({ state: "running", pane_id: "w1:p1" }))).toContain("Esc is sent to the agent");
    expect(cardLine(makeJob({ state: "blocked", blocked_reason: "CI down" }))).toBe("Blocked: CI down");
  });

  it("picks the one action that fits each cause", () => {
    expect(actionFor({ state: "running", stuck: true, cause: "limit" })).toBe("retry");
    expect(actionFor({ state: "queued", stuck: false, cause: "approval" })).toBe("inbox");
    expect(actionFor({ state: "needs_you", stuck: false, cause: "dialog" })).toBe("terminal");
    expect(actionFor({ state: "running", stuck: true, cause: "unresponsive" })).toBe("nudge");
    expect(actionFor({ state: "needs_you", stuck: false, cause: "questions" })).toBe("inbox");
    expect(actionFor({ state: "running", stuck: true, cause: "exited" })).toBe("resume");
    expect(actionFor({ state: "done", stuck: false, cause: "" })).toBeNull();
  });

  it("counts down to a retry", () => {
    const now = Date.parse("2026-11-26T12:00:00Z");
    expect(retryLabel({ stuck: true, retry_at: "2026-11-26T12:04:00Z" }, now)).toBe("Retry in 4 min");
    expect(retryLabel({ stuck: true, retry_at: "2026-11-26T11:59:00Z" }, now)).toBe("Retrying now");
    expect(retryLabel({ stuck: false, retry_at: "2026-11-26T12:04:00Z" }, now)).toBe("");
  });
});

describe("jobAnswerText", () => {
  const base = { id: "q_8", title: "Ship v0.2 on Friday?", urgency: "normal", wait: false, answer_note: "", created_at: "2026-11-26T00:00:00Z" };
  it("shows a choice by its label, not its key (found by the M9 e2e suite)", () => {
    const options = [{ key: "fri", label: "Friday" }, { key: "mon", label: "Next Monday" }];
    expect(jobAnswerText({ ...base, kind: "choice", status: "answered", answer_value: "fri", options })).toBe("Friday");
    expect(jobAnswerText({ ...base, kind: "choice", status: "answered", answer_value: ["fri", "mon"], answer_note: "either", options })).toBe("Friday, Next Monday (note: either)");
  });
  it("words the other kinds as the Inbox does", () => {
    expect(jobAnswerText({ ...base, kind: "manual", status: "answered", answer_value: "Use SQLite", answer_note: "Use SQLite", options: [] })).toBe("Use SQLite");
    expect(jobAnswerText({ ...base, kind: "ack", status: "answered", answer_value: "ack", options: [] })).toBe("Acknowledged");
    expect(jobAnswerText({ ...base, kind: "choice", status: "expired", answer_value: null, options: [] })).toBe("expired with no answer");
    expect(jobAnswerText({ ...base, kind: "choice", status: "cancelled", answer_value: null, options: [] })).toBe("cancelled");
  });
});

describe("ownershipChain", () => {
  const base = { role: "builder", state: "running", created_at: "2026-11-26T00:00:00Z" } as const;
  const lead = { ...base, id: "j_1", role: "lead", title: "Plan" } as unknown as Job;
  const child = { ...base, id: "j_2", title: "Build", parent_id: "j_1" } as unknown as Job;
  const grandchild = { ...base, id: "j_3", role: "reviewer", title: "Review", parent_id: "j_2", created_at: "2026-11-26T01:00:00Z" } as unknown as Job;

  it("runs from the human through the project's lead and every ancestor to the job", () => {
    expect(ownershipChain(grandchild, [lead, child, grandchild], "Crowsnest").map((link) => link.label)).toEqual(["you", "lead Crowsnest", "lead j_1", "builder j_2", "reviewer j_3"]);
    expect(ownershipChain(lead, [lead], undefined).map((link) => link.label)).toEqual(["you", "orchestrator", "lead j_1"]);
  });

  it("lists a job's children", () => {
    expect(childrenOf(child, [lead, child, grandchild]).map((job) => job.id)).toEqual(["j_3"]);
  });
});

describe("askedInProse (R10 Fable F2, Opus F3)", () => {
  it("finds a question at the end of the message or on a line near it", () => {
    expect(askedInProse("I'm not sure how to proceed without changing herdr's event shape. Should I?")).toBe(true);
    expect(askedInProse("Two ways to go:\nShould I change the event shape?\nOr wait for herdr 0.9.")).toBe(true);
    expect(askedInProse("Done with the profile; nothing else to do.")).toBe(false);
    expect(askedInProse(undefined)).toBe(false);
  });
});
