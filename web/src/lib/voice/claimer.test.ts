import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { LineClaimer, type BidChannel } from "./claimer";
import { BID_WINDOW_MS, MAX_REMEMBERED, RANK_STEP_MS } from "./claims";

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

/** Runs claims (which wait on timers) to their answers. */
async function settle(claims: Promise<boolean>[]): Promise<boolean[]> {
  const all = Promise.all(claims);
  await vi.advanceTimersByTimeAsync(2_000);
  return all;
}

/** The browser's lock manager, as far as ifAvailable goes: one for all of a test's pages. */
function fakeLocks() {
  const held = new Set<string>();
  const request = async (name: string, _options: unknown, callback: (lock: Lock | null) => unknown) => {
    if (held.has(name)) return callback(null);
    held.add(name);
    try {
      return await callback({ name, mode: "exclusive" });
    } finally {
      held.delete(name);
    }
  };
  return { held, locks: { request } as unknown as Pick<LockManager, "request"> };
}

/** Channels joined to each other, as BroadcastChannels of one name are: none hears itself. */
function fakeChannels(count: number): BidChannel[] {
  const channels: BidChannel[] = [];
  for (let i = 0; i < count; i++) {
    const own: BidChannel = {
      onmessage: null,
      postMessage: (data) => {
        for (const other of channels) if (other !== own) setTimeout(() => other.onmessage?.({ data } as MessageEvent), 1);
      },
    };
    channels.push(own);
  }
  return channels;
}

describe("claiming with Web Locks", () => {
  it("exactly one page wins a line, the better ranked one even when it asks last", async () => {
    const { locks } = fakeLocks();
    const [worse, better] = [new LineClaimer({ locks }), new LineClaimer({ locks })];
    expect(await settle([worse.claim("k", 2), better.claim("k", 1)])).toEqual([false, true]);
  });

  it("exactly one of equal pages wins", async () => {
    const { locks } = fakeLocks();
    const won = await settle([1, 2, 3].map(() => new LineClaimer({ locks }).claim("k", 1)));
    expect(won.filter(Boolean)).toHaveLength(1);
  });

  it("a page that asks long afterwards still loses; another line is free", async () => {
    const { locks } = fakeLocks();
    const [first, late] = [new LineClaimer({ locks }), new LineClaimer({ locks })];
    expect(await settle([first.claim("k", 1)])).toEqual([true]);
    await vi.advanceTimersByTimeAsync(10 * 60_000);
    expect(await settle([late.claim("k", 0), late.claim("other", 0)])).toEqual([false, true]);
  });

  it("holds a bounded number of locks, letting the oldest go", async () => {
    const { locks, held } = fakeLocks();
    const page = new LineClaimer({ locks });
    await settle(Array.from({ length: MAX_REMEMBERED + 2 }, (_, i) => page.claim(`k${i}`, 0)));
    expect(held.size).toBe(MAX_REMEMBERED);
    expect(held.has("crowsnest-say:k0")).toBe(false);
  });

  it("speaks when the browser refuses locks altogether", async () => {
    const locks = { request: () => Promise.reject(new DOMException("no", "SecurityError")) } as unknown as Pick<LockManager, "request">;
    expect(await settle([new LineClaimer({ locks }).claim("k", 1)])).toEqual([true]);
  });
});

describe("claiming over a BroadcastChannel", () => {
  it("exactly one page wins, the better ranked one", async () => {
    const pages = fakeChannels(3).map((channel) => new LineClaimer({ channel }));
    expect(await settle(pages.map((page, i) => page.claim("k", 3 - i)))).toEqual([false, false, true]);
  });

  it("exactly one of equal pages wins, the same one every time", async () => {
    const pages = fakeChannels(3).map((channel) => new LineClaimer({ channel }));
    const first = await settle(pages.map((page) => page.claim("k1", 1)));
    expect(first.filter(Boolean)).toHaveLength(1);
    expect(await settle(pages.map((page) => page.claim("k2", 1)))).toEqual(first);
  });

  it("a page that gets the line during the window has its say; one after it loses, however good", async () => {
    const [first, second, late] = fakeChannels(3).map((channel) => new LineClaimer({ channel })) as [LineClaimer, LineClaimer, LineClaimer];
    const one = first.claim("k", 2);
    await vi.advanceTimersByTimeAsync(BID_WINDOW_MS / 2);
    const two = second.claim("k", 1);
    expect(await settle([one, two])).toEqual([false, true]);
    expect(await settle([late.claim("k", 0)])).toEqual([false]);
  });
});

describe("with neither", () => {
  it("every page speaks, at once", async () => {
    const started = Date.now();
    expect(await new LineClaimer({}).claim("k", 4)).toBe(true);
    expect(Date.now() - started).toBeLessThan(RANK_STEP_MS);
  });
});
