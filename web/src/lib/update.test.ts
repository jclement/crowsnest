import { afterEach, describe, expect, it, vi } from "vitest";
import type { Health } from "./api";
import { HIDDEN_UPDATE_KEY, RESTART_TIMEOUT_MS, checkSummary, hideUpdate, noticeVersion, sameVersion, waitForVersion } from "./update";

const health = (overrides: Partial<Health> = {}): Health => ({ status: "ok", version: "v1.0.0", update_available: false, ...overrides });
const newer = health({ update_available: true, latest_version: "v1.1.0" });

describe("noticeVersion", () => {
  it("is the newer release, until that release is hidden", () => {
    expect(noticeVersion(undefined, null)).toBeNull();
    expect(noticeVersion(health(), null)).toBeNull();
    expect(noticeVersion(newer, null)).toBe("v1.1.0");
    expect(noticeVersion(newer, "v1.1.0")).toBeNull();
  });

  it("shows again for the next release", () => {
    expect(noticeVersion(health({ update_available: true, latest_version: "v1.2.0" }), "v1.1.0")).toBe("v1.2.0");
  });
});

describe("hideUpdate", () => {
  afterEach(() => hideUpdate(null));

  it("keeps the release in this browser, and null forgets it", () => {
    hideUpdate("v1.1.0");
    expect(localStorage.getItem(HIDDEN_UPDATE_KEY)).toBe("v1.1.0");
    hideUpdate(null);
    expect(localStorage.getItem(HIDDEN_UPDATE_KEY)).toBeNull();
  });
});

describe("checkSummary and sameVersion", () => {
  it("say what a check found", () => {
    expect(checkSummary(newer)).toBe("crowsnest v1.1.0 is available.");
    expect(checkSummary(health())).toBe("crowsnest v1.0.0 is up to date.");
  });

  it("ignore a leading v, and never match a missing version", () => {
    expect(sameVersion("v1.1.0", "1.1.0")).toBe(true);
    expect(sameVersion("v1.1.0", "v1.1.1")).toBe(false);
    expect(sameVersion(undefined, undefined)).toBe(false);
  });
});

describe("waitForVersion", () => {
  /** A clock that moves only when the wait sleeps. */
  function fakeClock() {
    let time = 0;
    return { now: () => time, sleep: (ms: number) => ((time += ms), Promise.resolve()) };
  }

  it("waits past the old version and a server that does not answer", async () => {
    const probe = vi
      .fn<() => Promise<Health>>()
      .mockResolvedValueOnce(health())
      .mockRejectedValueOnce(new Error("refused"))
      .mockResolvedValueOnce(health({ version: "v1.1.0" }));
    await expect(waitForVersion("1.1.0", { probe, ...fakeClock() })).resolves.toMatchObject({ version: "v1.1.0" });
    expect(probe).toHaveBeenCalledTimes(3);
  });

  it("gives up when the new version never answers", async () => {
    const clock = fakeClock();
    await expect(waitForVersion("v1.1.0", { probe: () => Promise.resolve(health()), ...clock })).resolves.toBeNull();
    expect(clock.now()).toBe(RESTART_TIMEOUT_MS);
  });
});
