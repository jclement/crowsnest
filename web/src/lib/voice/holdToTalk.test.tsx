// The hold itself: what presses and releases the push-to-talk machine, and which keys still reach
// whatever has focus. The focused element stands in for a terminal, which acts on every key that
// reaches it, default prevented or not.
import { fireEvent, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useHoldToTalk } from "./holdToTalk";
import type { PttState } from "./ptt";
import type { PushToTalk } from "./recorder";

const recording: PttState = { phase: "recording", mode: "hold", source: "key", pressedAt: 0, startedAt: 0 };

function fakePtt(state: PttState = { phase: "idle" }) {
  return { state, press: vi.fn(), release: vi.fn(), cancel: vi.fn(), sendNow: vi.fn(), dismiss: vi.fn() } satisfies PushToTalk;
}

let field: HTMLTextAreaElement;
let reached: string[];

beforeEach(() => {
  field = document.createElement("textarea");
  document.body.appendChild(field);
  reached = [];
  for (const type of ["keydown", "keyup"] as const) field.addEventListener(type, (event) => reached.push(`${type} ${event.code}`));
});

afterEach(() => field.remove());

const chord = (event: KeyboardEvent) => event.code === "Space" && event.altKey;
const down = (init: KeyboardEventInit = {}) => fireEvent.keyDown(field, { code: "Space", key: " ", ...init });
const up = (init: KeyboardEventInit = {}) => fireEvent.keyUp(field, { code: "Space", key: " ", ...init });

describe("useHoldToTalk", () => {
  it("presses once, releases once, and an exclusive hold keeps its keys from the focused element", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, true, { starts: chord, exclusive: true }));
    expect(down({ altKey: true })).toBe(false); // default prevented
    down({ altKey: true, repeat: true });
    expect(ptt.press).toHaveBeenCalledTimes(1);
    expect(ptt.press).toHaveBeenCalledWith("key");
    up({ altKey: true });
    expect(ptt.release).toHaveBeenCalledTimes(1);
    expect(reached).toEqual([]);
  });

  it("swallows the plain Spaces that repeat when the modifier is let go first, then lets Space type again", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, true, { starts: chord, exclusive: true }));
    down({ altKey: true });
    expect(down({ repeat: true })).toBe(false);
    expect(ptt.release).not.toHaveBeenCalled();
    up();
    expect(ptt.release).toHaveBeenCalledTimes(1);
    expect(reached).toEqual([]);
    expect(down()).toBe(true);
    expect(reached).toEqual(["keydown Space"]);
  });

  it("without exclusive prevents the default but lets the key through", () => {
    renderHook(() => useHoldToTalk(fakePtt(), true, { starts: chord }));
    expect(down({ altKey: true })).toBe(false);
    expect(reached).toEqual(["keydown Space"]);
  });

  it("Escape cancels a recording without reaching the focused element, and is its own key otherwise", () => {
    const busy = fakePtt(recording);
    const first = renderHook(() => useHoldToTalk(busy, true, { starts: chord, exclusive: true }));
    fireEvent.keyDown(field, { code: "Escape", key: "Escape" });
    expect(busy.cancel).toHaveBeenCalledTimes(1);
    expect(reached).toEqual([]);
    first.unmount();

    const idle = fakePtt();
    renderHook(() => useHoldToTalk(idle, true, { starts: chord, exclusive: true }));
    fireEvent.keyDown(field, { code: "Escape", key: "Escape" });
    expect(idle.cancel).not.toHaveBeenCalled();
    expect(reached).toEqual(["keydown Escape"]);
  });

  it("a blur, or being switched off mid-hold, ends the hold as a release", () => {
    const ptt = fakePtt();
    const { rerender } = renderHook(({ enabled }) => useHoldToTalk(ptt, enabled, { starts: chord }), { initialProps: { enabled: true } });
    down({ altKey: true });
    fireEvent.blur(window);
    expect(ptt.release).toHaveBeenCalledTimes(1);
    up();
    expect(ptt.release).toHaveBeenCalledTimes(1);
    down({ altKey: true });
    rerender({ enabled: false });
    expect(ptt.release).toHaveBeenCalledTimes(2);
  });

  it("does nothing while off", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, false, { starts: chord, exclusive: true }));
    expect(down({ altKey: true })).toBe(true);
    expect(ptt.press).not.toHaveBeenCalled();
    expect(reached).toEqual(["keydown Space"]);
  });
});
