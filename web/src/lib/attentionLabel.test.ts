// The queue's label on the web side (R8): the server's when it sends one, else its urgency's (a
// server before R8), the words every surface shows, and Now's and the Inbox's sentence.
import { describe, expect, it } from "vitest";
import { countsSentence, emptyCounts, isBlocking, labelOf, labelWords, sinceRows } from "./attention";

describe("the queue's label", () => {
  it("takes the server's label, and falls back to the urgency", () => {
    expect(labelOf({ urgency: "blocking", label: "approval" })).toBe("approval");
    expect(labelOf({ urgency: "blocking" })).toBe("blocking");
    expect(labelOf({ urgency: "can_wait" })).toBe("can_wait");
  });

  it("counts dangerous and blocking as blocking, a routine approval not", () => {
    expect(isBlocking({ urgency: "blocking", label: "dangerous" })).toBe(true);
    expect(isBlocking({ urgency: "blocking", label: "blocking" })).toBe(true);
    expect(isBlocking({ urgency: "blocking", label: "approval" })).toBe(false);
    expect(isBlocking({ urgency: "can_wait", label: "can_wait" })).toBe(false);
  });

  it("has the same words everywhere", () => {
    expect(Object.values(labelWords).map((word) => word.text)).toEqual(["Dangerous", "Blocking", "Approval", "Can wait"]);
  });

  it("says the counts in a sentence, leaving out approvals when there are none", () => {
    expect(countsSentence(emptyCounts)).toBe("Nothing needs you.");
    expect(countsSentence({ ...emptyCounts, total: 16, blocking: 4, approval: 3, can_wait: 9 })).toBe("16 need you: 4 blocking, 3 approvals, 9 can wait.");
    expect(countsSentence({ ...emptyCounts, total: 5, blocking: 1, approval: 1, can_wait: 3 })).toBe("5 need you: 1 blocking, 1 approval, 3 can wait.");
    expect(countsSentence({ ...emptyCounts, total: 2, blocking: 1, can_wait: 1 })).toBe("2 need you: 1 blocking, 1 can wait.");
  });
});

describe("sinceRows (R11 Fable F12)", () => {
  const base = { at: "2026-11-28T10:00:00Z", project: null };
  const events = [
    { ...base, kind: "asked" as const, title: "Keep it in SQLite?", ref: "q_1" },
    { ...base, kind: "answered" as const, title: "Keep it in SQLite?", ref: "q_1", detail: "received by the agent" },
    { ...base, kind: "asked" as const, title: "Ship Friday?", ref: "q_2" },
    { ...base, kind: "answered" as const, title: "Ship Friday?", ref: "q_2", detail: "held: the agent could not take it yet" },
    { ...base, kind: "asked" as const, title: "Still open?", ref: "q_3" },
    { ...base, kind: "done" as const, title: "Round prices", job_id: "j_25" },
  ];
  it("folds Asked into Answered, leaves out what this browser answered unless it went wrong", () => {
    const rows = sinceRows(events, new Set(["question:q_3"]), new Set(["q_1", "q_2"]));
    expect(rows.map((row) => `${row.kind}:${row.ref ?? row.job_id}:${row.trouble}`)).toEqual(["answered:q_2:true", "done:j_25:false"]);
  });
  it("keeps another browser's answers, one row each", () => {
    const rows = sinceRows(events, new Set(), new Set());
    expect(rows.map((row) => `${row.kind}:${row.ref ?? row.job_id}`)).toEqual(["answered:q_1", "answered:q_2", "asked:q_3", "done:j_25"]);
  });
});
