// The hold itself: what presses and releases the push-to-talk machine, and which keys still reach
// whatever has focus. The focused element stands in for a terminal, which acts on every key that
// reaches it, default prevented or not.
import { fireEvent, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FIELD_HOLD_MS, RELEASE_DEBOUNCE_MS, untypeSpace, useHoldToTalk } from "./holdToTalk";
import type { PttState } from "./ptt";
import type { PushToTalk } from "./recorder";

const recording: PttState = { phase: "recording", mode: "hold", source: "key", pressedAt: 0, startedAt: 0 };

function fakePtt(state: PttState = { phase: "idle" }) {
  return { state, press: vi.fn(), release: vi.fn(), cancel: vi.fn(), sendNow: vi.fn(), dismiss: vi.fn() } satisfies PushToTalk;
}

let field: HTMLTextAreaElement;
let reached: string[];

beforeEach(() => {
  vi.useFakeTimers();
  field = document.createElement("textarea");
  document.body.appendChild(field);
  reached = [];
  for (const type of ["keydown", "keyup"] as const) field.addEventListener(type, (event) => reached.push(`${type} ${event.code}`));
});

afterEach(() => {
  field.remove();
  vi.useRealTimers();
});

const chord = (event: KeyboardEvent) => event.code === "Space" && event.altKey;
const down = (init: KeyboardEventInit = {}) => fireEvent.keyDown(field, { code: "Space", key: " ", ...init });
const up = (init: KeyboardEventInit = {}) => fireEvent.keyUp(field, { code: "Space", key: " ", ...init });
/** Lets a keyup become the release. */
const settle = () => vi.advanceTimersByTime(RELEASE_DEBOUNCE_MS);

describe("useHoldToTalk", () => {
  it("presses once, releases once, and an exclusive hold keeps its keys from the focused element", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, true, { starts: chord, exclusive: true }));
    expect(down({ altKey: true })).toBe(false); // default prevented
    down({ altKey: true, repeat: true });
    expect(ptt.press).toHaveBeenCalledTimes(1);
    expect(ptt.press).toHaveBeenCalledWith("key");
    up({ altKey: true });
    settle();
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
    settle();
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
    settle();
    expect(ptt.release).toHaveBeenCalledTimes(1);
    down({ altKey: true });
    rerender({ enabled: false });
    expect(ptt.release).toHaveBeenCalledTimes(2);
  });

  it("a held Space is one press and one release, whether its repeats set repeat or come as keyup and keydown", () => {
    const ptt = fakePtt();
    const plain = (event: KeyboardEvent) => event.code === "Space";
    renderHook(() => useHoldToTalk(ptt, true, { starts: plain }));
    down();
    vi.advanceTimersByTime(500); // the OS delay before the first repeat
    for (let i = 0; i < 5; i += 1) {
      down({ repeat: true });
      vi.advanceTimersByTime(30);
    }
    for (let i = 0; i < 5; i += 1) {
      expect(up()).toBe(false);
      vi.advanceTimersByTime(5);
      expect(down()).toBe(false); // repeat is not set on these
      vi.advanceTimersByTime(80);
    }
    expect(ptt.press).toHaveBeenCalledTimes(1);
    expect(ptt.release).not.toHaveBeenCalled();
    const liftedAt = performance.now();
    up();
    vi.advanceTimersByTime(RELEASE_DEBOUNCE_MS - 1);
    expect(ptt.release).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(ptt.release).toHaveBeenCalledTimes(1);
    expect(ptt.release).toHaveBeenCalledWith(liftedAt); // timed from the keyup, not the wait
    down(); // the next Space is a new hold
    expect(ptt.press).toHaveBeenCalledTimes(2);
  });

  it("a blur while a keyup is waiting releases once", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, true, { starts: chord }));
    down({ altKey: true });
    up({ altKey: true });
    fireEvent.blur(window);
    expect(ptt.release).toHaveBeenCalledTimes(1);
    settle();
    expect(ptt.release).toHaveBeenCalledTimes(1);
  });

  it("does nothing while off", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, false, { starts: chord, exclusive: true }));
    expect(down({ altKey: true })).toBe(true);
    expect(ptt.press).not.toHaveBeenCalled();
    expect(reached).toEqual(["keydown Space"]);
  });
});

// Plain Space in a text field: a tap types, a hold talks. jsdom has no default actions, so each
// test types the space itself the way a browser would after an unprevented keydown.
describe("useHoldToTalk with startsWhenHeld", () => {
  const held = (event: KeyboardEvent) => event.code === "Space" && !event.altKey && event.target === field;
  const never = () => false;
  /** A Space keydown that, unless prevented, types a space at the caret as a browser would. */
  const typeSpace = (init: KeyboardEventInit = {}) => {
    const typed = down(init);
    if (typed) field.setRangeText(" ", field.selectionStart ?? 0, field.selectionEnd ?? 0, "end");
    return typed;
  };
  const focusWith = (value: string, start = value.length, end = start) => {
    field.value = value;
    field.focus();
    field.setSelectionRange(start, end);
  };

  it("a tap types a space and does not talk", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, true, { starts: never, startsWhenHeld: held }));
    focusWith("hello");
    expect(typeSpace()).toBe(true);
    vi.advanceTimersByTime(FIELD_HOLD_MS - 50);
    up();
    vi.advanceTimersByTime(1000);
    expect(field.value).toBe("hello ");
    expect(ptt.press).not.toHaveBeenCalled();
  });

  it("a hold takes the typed space back, swallows the repeats, talks, and releases on keyup", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, true, { starts: never, startsWhenHeld: held }));
    focusWith("hello");
    const inputs: string[] = [];
    field.addEventListener("input", () => inputs.push(field.value));
    typeSpace();
    expect(field.value).toBe("hello ");
    // Auto-repeat before the threshold must not type.
    expect(typeSpace({ repeat: true })).toBe(false);
    expect(ptt.press).not.toHaveBeenCalled();
    vi.advanceTimersByTime(FIELD_HOLD_MS);
    expect(ptt.press).toHaveBeenCalledWith("key");
    expect(field.value).toBe("hello");
    expect(inputs).toEqual(["hello"]); // React's onChange hears the edit
    expect(field.selectionStart).toBe(5);
    expect(typeSpace({ repeat: true })).toBe(false);
    expect(field.value).toBe("hello");
    expect(up()).toBe(false);
    settle();
    expect(ptt.release).toHaveBeenCalledTimes(1);
    // Space types again afterwards.
    expect(typeSpace()).toBe(true);
    up();
    expect(field.value).toBe("hello ");
  });

  it("a space typed over a selection is put back as the selection", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, true, { starts: never, startsWhenHeld: held }));
    focusWith("say this now", 4, 8);
    typeSpace();
    expect(field.value).toBe("say   now");
    vi.advanceTimersByTime(FIELD_HOLD_MS);
    expect(field.value).toBe("say this now");
    expect([field.selectionStart, field.selectionEnd]).toEqual([4, 8]);
  });

  it("another key, a composition or focus leaving before the threshold keeps it a typed space", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, true, { starts: never, startsWhenHeld: held }));
    focusWith("a");
    typeSpace();
    fireEvent.keyDown(field, { code: "KeyB", key: "b" }); // rollover: "a b" typed fast
    vi.advanceTimersByTime(FIELD_HOLD_MS * 2);
    expect(field.value).toBe("a ");
    up();

    typeSpace();
    fireEvent.compositionStart(field);
    vi.advanceTimersByTime(FIELD_HOLD_MS * 2);
    up();

    typeSpace();
    fireEvent.blur(window);
    vi.advanceTimersByTime(FIELD_HOLD_MS * 2);
    up();

    expect(field.value).toBe("a   ");
    expect(ptt.press).not.toHaveBeenCalled();
  });

  it("composing (IME) and modified Spaces never start the timer", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, true, { starts: never, startsWhenHeld: held }));
    focusWith("");
    down({ isComposing: true });
    vi.advanceTimersByTime(FIELD_HOLD_MS * 2);
    down({ altKey: true });
    vi.advanceTimersByTime(FIELD_HOLD_MS * 2);
    expect(ptt.press).not.toHaveBeenCalled();
  });

  it("leaves the space typed when a press would not record", () => {
    const ptt = fakePtt({ phase: "review", text: "hi" });
    renderHook(() => useHoldToTalk(ptt, true, { starts: never, startsWhenHeld: held }));
    focusWith("a");
    typeSpace();
    vi.advanceTimersByTime(FIELD_HOLD_MS);
    expect(field.value).toBe("a ");
    expect(ptt.press).not.toHaveBeenCalled();
    expect(typeSpace({ repeat: true })).toBe(true);
  });

  it("an edit after the space leaves the text alone but still talks", () => {
    const ptt = fakePtt();
    renderHook(() => useHoldToTalk(ptt, true, { starts: never, startsWhenHeld: held }));
    focusWith("x");
    typeSpace();
    field.value = "changed";
    vi.advanceTimersByTime(FIELD_HOLD_MS);
    expect(field.value).toBe("changed");
    expect(ptt.press).toHaveBeenCalledTimes(1);
  });
});

describe("untypeSpace", () => {
  it("refuses a field that is not as the keystroke left it", () => {
    const box = document.createElement("input");
    box.value = "ab";
    expect(untypeSpace(box, { value: "ab", start: 2, end: 2 })).toBe(false);
    expect(box.value).toBe("ab");
  });
});
