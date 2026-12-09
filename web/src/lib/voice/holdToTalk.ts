// Holding a key to talk (DESIGN.md 13.1, 13.6): the listeners that turn a key's down and up into
// the push-to-talk machine's press and release. Chat (Space) and the orchestrator chord share it;
// what starts a hold is theirs to say (talkKeys.ts).
import { useEffect, useRef } from "react";
import type { PushToTalk } from "./recorder";

/**
 * How long plain Space must stay down in a text field before it talks instead of typing. A typed
 * space is down for well under 150 ms; macOS's default key-repeat delay is longer than this, so
 * the hold starts on the timer rather than on whatever the OS repeat setting happens to be.
 */
export const FIELD_HOLD_MS = 350;

/**
 * How long a keyup waits for the key to come straight back down before it ends the hold. Some
 * systems (X11-style auto-repeat, remote desktops, key remappers) send each repeat of a held key
 * as a keyup and a fresh keydown a moment apart, not as a keydown with `repeat` set: without the
 * wait, a held Space would let go and press again on every repeat.
 */
export const RELEASE_DEBOUNCE_MS = 100;

interface HoldOptions {
  /** Whether this key press starts a hold. Its default action is prevented either way. */
  starts: (event: KeyboardEvent) => boolean;
  /**
   * Keep the keys it takes from everything under the window. xterm acts on a key even when its
   * default is prevented, so the chord would otherwise also be typed into the pane, and an Escape
   * that cancels a recording would interrupt the agent there.
   */
  exclusive?: boolean;
  /**
   * Whether this key press starts a hold only once it has been held for FIELD_HOLD_MS: plain Space
   * in a text field, which must still type a space when tapped. Until then it types as usual; its
   * auto-repeat is held back, and once the hold starts the space it typed is taken out again.
   */
  startsWhenHeld?: (event: KeyboardEvent) => boolean;
}

/** A text field whose typed space can be taken back. */
type Field = HTMLInputElement | HTMLTextAreaElement;

/** A Space that went down in a text field and may yet become a hold. */
interface Pending {
  field: Field;
  timer: ReturnType<typeof setTimeout>;
  /** The field before the space went in: its value and selection. */
  value: string;
  start: number;
  end: number;
}

function isField(target: EventTarget | null): target is Field {
  return target instanceof HTMLTextAreaElement || (target instanceof HTMLInputElement && typeof target.selectionStart === "number");
}

/**
 * Takes back the space a held Space typed, putting back whatever it replaced, but only if the
 * field is exactly as that keystroke left it. Through execCommand where the browser has it, so
 * undo history and React's onChange both see an ordinary edit; else by setting the value and
 * firing input, as React's own test utilities do.
 */
export function untypeSpace(field: Field, before: { value: string; start: number; end: number }): boolean {
  const { value, start, end } = before;
  const replaced = value.slice(start, end);
  if (field.value !== value.slice(0, start) + " " + value.slice(end)) return false;
  field.setSelectionRange(start, start + 1);
  let done: boolean;
  try {
    done = document.activeElement === field && document.execCommand(replaced ? "insertText" : "delete", false, replaced);
  } catch {
    done = false;
  }
  if (!done || field.value !== value) {
    const setter = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), "value")?.set;
    if (setter) setter.call(field, value);
    else field.value = value;
    field.dispatchEvent(new Event("input", { bubbles: true }));
  }
  field.setSelectionRange(start, end);
  return true;
}

/**
 * Records while the key is held and ends the recording on release (a keyup the key does not come
 * straight back from, RELEASE_DEBOUNCE_MS). Once a hold has started, every Space until then is
 * swallowed: key auto-repeat, and the plain Spaces that follow when the
 * chord's modifier is let go first, which would be typed into a field or press a button. Escape
 * cancels. If the window loses focus or the page is hidden while the key is down (the keyup would
 * never arrive), the recording ends there as if released.
 *
 * startsWhenHeld keys type first and talk only once held (FIELD_HOLD_MS): any other key, a
 * modifier, IME composition, a keyup or losing focus before then leaves it a typed space.
 */
export function useHoldToTalk(ptt: PushToTalk, enabled: boolean, options: HoldOptions) {
  const latest = useRef({ ptt, options });
  useEffect(() => {
    latest.current = { ptt, options };
  });
  useEffect(() => {
    if (!enabled) return;
    let holding = false;
    let pending: Pending | null = null;
    /** A keyup waiting out RELEASE_DEBOUNCE_MS: its timer, and when the key came up. */
    let releasing: { timer: ReturnType<typeof setTimeout>; at: number } | null = null;
    const take = (event: KeyboardEvent) => {
      event.preventDefault();
      if (latest.current.options.exclusive) event.stopPropagation();
    };
    const keepHold = () => {
      if (!releasing) return;
      clearTimeout(releasing.timer);
      releasing = null;
    };
    const endHold = () => {
      if (!holding) return;
      // The hold ended when the key came up, not when the wait for it to return ran out.
      const at = releasing?.at;
      keepHold();
      holding = false;
      latest.current.ptt.release(at);
    };
    const dropPending = () => {
      if (!pending) return;
      clearTimeout(pending.timer);
      pending = null;
    };
    const beginHeld = () => {
      if (!pending) return;
      const before = pending;
      pending = null;
      // A press only records from idle or after an error. Otherwise (the Send now / Cancel
      // review, an upload, a locked recording) the held Space is just typing.
      const phase = latest.current.ptt.state.phase;
      if (phase !== "idle" && phase !== "error") return;
      untypeSpace(before.field, before);
      holding = true;
      latest.current.ptt.press("key");
    };
    const down = (event: KeyboardEvent) => {
      const { ptt: talk, options: rules } = latest.current;
      if (event.key === "Escape" && (talk.state.phase === "recording" || talk.state.phase === "starting")) {
        if (rules.exclusive) take(event);
        talk.cancel();
        return;
      }
      if (holding && event.code === "Space") {
        keepHold();
        take(event);
        return;
      }
      if (pending) {
        // Space still down, not yet a hold: its auto-repeat would type more spaces, so it is held
        // back; anything else means typing went on (a fast "a b" rolls over Space), so it stays a space.
        if (event.code === "Space" && event.repeat && !event.isComposing) {
          take(event);
          return;
        }
        dropPending();
      }
      if (rules.starts(event)) {
        take(event);
        if (event.repeat) return;
        holding = true;
        talk.press("key");
        return;
      }
      if (event.repeat || event.isComposing || !rules.startsWhenHeld?.(event) || !isField(event.target)) return;
      const field = event.target;
      pending = {
        field,
        value: field.value,
        start: field.selectionStart ?? field.value.length,
        end: field.selectionEnd ?? field.value.length,
        timer: setTimeout(beginHeld, FIELD_HOLD_MS),
      };
    };
    const up = (event: KeyboardEvent) => {
      if (event.code !== "Space") return;
      if (pending) {
        dropPending();
        return;
      }
      if (!holding) return;
      take(event);
      keepHold();
      releasing = { at: performance.now(), timer: setTimeout(endHold, RELEASE_DEBOUNCE_MS) };
    };
    const lost = () => {
      dropPending();
      endHold();
    };
    const hidden = () => {
      if (document.visibilityState === "hidden") lost();
    };
    window.addEventListener("keydown", down, true);
    window.addEventListener("keyup", up, true);
    window.addEventListener("blur", lost);
    // Focus leaving the field (a click elsewhere) before the hold starts leaves the space typed.
    window.addEventListener("focusout", dropPending, true);
    document.addEventListener("compositionstart", dropPending, true);
    document.addEventListener("visibilitychange", hidden);
    return () => {
      window.removeEventListener("keydown", down, true);
      window.removeEventListener("keyup", up, true);
      window.removeEventListener("blur", lost);
      window.removeEventListener("focusout", dropPending, true);
      document.removeEventListener("compositionstart", dropPending, true);
      document.removeEventListener("visibilitychange", hidden);
      dropPending();
      endHold();
    };
  }, [enabled]);
}
