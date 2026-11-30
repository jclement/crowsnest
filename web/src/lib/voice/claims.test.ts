import { describe, expect, it } from "vitest";
import { announcementKey, beats, claimDelay, isBid, MAX_REMEMBERED, pageRank, remember, WON, type Bid } from "./claims";

describe("an announcement's key", () => {
  const event = { kind: "speak", text_id: "t_1", pane_id: "w1:p1", at: "2026-11-30T10:00:00.000000001Z" };

  it("is the same for every page and any replay", () => {
    expect(announcementKey({ ...event })).toBe(announcementKey(event));
  });

  it("differs when the same sentence, and so the same text id, is said again", () => {
    expect(announcementKey({ ...event, at: "2026-11-30T10:00:00.000000002Z" })).not.toBe(announcementKey(event));
  });

  it("is the text id alone without a time, and a chime's pane and time", () => {
    expect(announcementKey({ kind: "speak", text_id: "t_1" })).not.toBeNull();
    const chime = { kind: "chime", pane_id: "w1:p1", at: "10:00" };
    expect(announcementKey(chime)).not.toBe(announcementKey({ ...chime, at: "10:01" }));
  });

  it("is null when nothing tells the event from another", () => {
    expect(announcementKey({ kind: "chime", pane_id: "w1:p1" })).toBeNull();
  });
});

describe("remembering announcements", () => {
  it("refuses one it has, and forgets the oldest past the cap", () => {
    expect(remember(["a"], "a")).toBeNull();
    let keys: string[] = [];
    for (let i = 0; i <= MAX_REMEMBERED; i++) keys = remember(keys, `k${i}`) ?? keys;
    expect(keys).toHaveLength(MAX_REMEMBERED);
    expect(keys[0]).toBe("k1");
  });
});

describe("which page should speak", () => {
  const page = (speaking: boolean, ready: boolean, visible: boolean) => pageRank({ speaking, ready, visible });

  it("is the one speaking, then one whose audio is unlocked, a visible one first", () => {
    const ranks = [page(true, true, false), page(false, true, true), page(false, true, false), page(false, false, true), page(false, false, false)];
    expect(ranks).toEqual([0, 1, 2, 3, 4]);
  });

  it("a better rank always claims first, whatever the tie-break", () => {
    for (let rank = 0; rank < 4; rank++) expect(claimDelay(rank, 1)).toBeLessThan(claimDelay(rank + 1, 0));
  });
});

describe("bids", () => {
  const bid = (page: string, rank: number): Bid => ({ key: "k", page, rank });

  it("the lower rank wins, then the lower page id, and only one of two can win", () => {
    expect(beats(bid("b", 1), bid("a", 2))).toBe(true);
    expect(beats(bid("a", 1), bid("b", 1))).toBe(true);
    expect(beats(bid("b", 1), bid("a", 1))).toBe(false);
  });

  it("a line already won beats any bid", () => {
    expect(beats(bid("z", WON), bid("a", 0))).toBe(true);
  });

  it("anything else on the channel is ignored", () => {
    expect(isBid(bid("a", 1))).toBe(true);
    for (const other of [null, "x", {}, { key: "k", page: "a" }]) expect(isBid(other)).toBe(false);
  });
});
