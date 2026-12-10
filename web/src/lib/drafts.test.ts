import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { DRAFTS_KEY, flushDrafts, isSending, MAX_AGE_MS, MAX_DRAFT_CHARS, MAX_DRAFTS, readDraft, SAVE_DELAY_MS, startSend, useDraft, writeDraft } from "./drafts";

const saved = () => JSON.parse(localStorage.getItem(DRAFTS_KEY) ?? "{}") as Record<string, { text: string; at: number }>;

describe("the draft store", () => {
  beforeEach(() => void vi.useFakeTimers({ now: 1_000_000_000_000 }));
  afterEach(() => void vi.useRealTimers());

  it("shows typing at once and saves it after a pause", () => {
    writeDraft("orchestrator", "hel");
    writeDraft("orchestrator", "hello");
    expect(readDraft("orchestrator")).toBe("hello");
    expect(localStorage.getItem(DRAFTS_KEY)).toBeNull();
    vi.advanceTimersByTime(SAVE_DELAY_MS);
    expect(saved().orchestrator?.text).toBe("hello");
  });

  it("saves without waiting when the page is hidden or left", () => {
    writeDraft("orchestrator", "half");
    window.dispatchEvent(new Event("pagehide"));
    expect(saved().orchestrator?.text).toBe("half");
    writeDraft("orchestrator", "half a thought");
    vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
    document.dispatchEvent(new Event("visibilitychange"));
    expect(saved().orchestrator?.text).toBe("half a thought");
    vi.restoreAllMocks();
  });

  it("keeps each conversation's text to itself", () => {
    writeDraft("orchestrator", "for the orchestrator");
    writeDraft("lead-web", "for the lead");
    flushDrafts();
    expect(readDraft("orchestrator")).toBe("for the orchestrator");
    expect(readDraft("lead-web")).toBe("for the lead");
    expect(readDraft("job:j_1")).toBe("");
  });

  it("reads what an earlier page saved", () => {
    localStorage.setItem(DRAFTS_KEY, JSON.stringify({ "job:j_1": { text: "from before the reload", at: Date.now() } }));
    expect(readDraft("job:j_1")).toBe("from before the reload");
  });

  it("removes a delivered draft, keeping only what was added after it", () => {
    writeDraft("a", "yes");
    const settle = startSend("a", "yes");
    expect(isSending("a")).toBe(true);
    expect(saved().a).toMatchObject({ text: "yes", sending: true });
    settle(true);
    expect(isSending("a")).toBe(false);
    expect(localStorage.getItem(DRAFTS_KEY)).toBeNull();

    writeDraft("a", "yes");
    const more = startSend("a", "yes");
    writeDraft("a", "yes and more");
    more(true);
    expect(readDraft("a")).toBe("and more");
    expect(saved().a).not.toHaveProperty("sending");
  });

  it("leaves a rewritten draft, and a failed one, as they are", () => {
    writeDraft("a", "yes");
    const rewritten = startSend("a", "yes");
    writeDraft("a", "");
    writeDraft("a", "yes please");
    rewritten(true);
    expect(readDraft("a")).toBe("yes please");

    writeDraft("a", "yes");
    const longer = startSend("a", "yes");
    writeDraft("a", "yesterday");
    longer(true);
    expect(readDraft("a")).toBe("yesterday");

    const failed = startSend("a", "yesterday");
    failed(false);
    expect(readDraft("a")).toBe("yesterday");
    expect(saved().a).not.toHaveProperty("sending");
  });

  it("drops old drafts, the oldest past the limit, and ones too long to store", () => {
    writeDraft("old", "stale");
    flushDrafts();
    vi.advanceTimersByTime(MAX_AGE_MS + 1);
    expect(readDraft("old")).toBe("");
    for (let i = 0; i <= MAX_DRAFTS; i++) {
      writeDraft(`c${i}`, `text ${i}`);
      vi.advanceTimersByTime(1);
    }
    flushDrafts();
    expect(Object.keys(saved())).toHaveLength(MAX_DRAFTS);
    expect(saved().c0).toBeUndefined();
    expect(saved().old).toBeUndefined();
    const long = "x".repeat(MAX_DRAFT_CHARS + 1);
    writeDraft(`c${MAX_DRAFTS}`, long);
    flushDrafts();
    expect(saved()[`c${MAX_DRAFTS}`]).toBeUndefined();
    expect(readDraft(`c${MAX_DRAFTS}`)).toBe(long);
  });

  it("keeps the text in memory when storage refuses", () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("full");
    });
    writeDraft("a", "still here");
    flushDrafts();
    expect(readDraft("a")).toBe("still here");
    vi.restoreAllMocks();
  });

  it("follows another tab's save", () => {
    const { result } = renderHook(() => useDraft("a"));
    act(() => {
      localStorage.setItem(DRAFTS_KEY, JSON.stringify({ a: { text: "typed in the other tab", at: Date.now() } }));
      window.dispatchEvent(new StorageEvent("storage", { key: DRAFTS_KEY }));
    });
    expect(result.current[0]).toBe("typed in the other tab");
  });
});
