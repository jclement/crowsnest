// Holding a key to talk (DESIGN.md 13.1, 13.6): the listeners that turn a key's down and up into
// the push-to-talk machine's press and release. Chat (Space) and the orchestrator chord share it;
// what starts a hold is theirs to say (talkKeys.ts).
import { useEffect, useRef } from "react";
import type { PushToTalk } from "./recorder";

interface HoldOptions {
  /** Whether this key press starts a hold. Its default action is prevented either way. */
  starts: (event: KeyboardEvent) => boolean;
  /**
   * Keep the keys it takes from everything under the window. xterm acts on a key even when its
   * default is prevented, so the chord would otherwise also be typed into the pane, and an Escape
   * that cancels a recording would interrupt the agent there.
   */
  exclusive?: boolean;
}

/**
 * Records while the key is held and ends the recording on release. Once a hold has started, every
 * Space until its keyup is swallowed: key auto-repeat, and the plain Spaces that follow when the
 * chord's modifier is let go first, which would be typed into a field or press a button. Escape
 * cancels. If the window loses focus or the page is hidden while the key is down (the keyup would
 * never arrive), the recording ends there as if released.
 */
export function useHoldToTalk(ptt: PushToTalk, enabled: boolean, options: HoldOptions) {
  const latest = useRef({ ptt, options });
  useEffect(() => {
    latest.current = { ptt, options };
  });
  useEffect(() => {
    if (!enabled) return;
    let holding = false;
    const take = (event: KeyboardEvent) => {
      event.preventDefault();
      if (latest.current.options.exclusive) event.stopPropagation();
    };
    const endHold = () => {
      if (!holding) return;
      holding = false;
      latest.current.ptt.release();
    };
    const down = (event: KeyboardEvent) => {
      const { ptt: talk, options: rules } = latest.current;
      if (event.key === "Escape" && (talk.state.phase === "recording" || talk.state.phase === "starting")) {
        if (rules.exclusive) take(event);
        talk.cancel();
        return;
      }
      if (holding && event.code === "Space") {
        take(event);
        return;
      }
      if (!rules.starts(event)) return;
      take(event);
      if (event.repeat) return;
      holding = true;
      talk.press("key");
    };
    const up = (event: KeyboardEvent) => {
      if (event.code !== "Space" || !holding) return;
      take(event);
      endHold();
    };
    const hidden = () => {
      if (document.visibilityState === "hidden") endHold();
    };
    window.addEventListener("keydown", down, true);
    window.addEventListener("keyup", up, true);
    window.addEventListener("blur", endHold);
    document.addEventListener("visibilitychange", hidden);
    return () => {
      window.removeEventListener("keydown", down, true);
      window.removeEventListener("keyup", up, true);
      window.removeEventListener("blur", endHold);
      document.removeEventListener("visibilitychange", hidden);
      endHold();
    };
  }, [enabled]);
}
