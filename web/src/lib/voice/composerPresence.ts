// Whether a chat's voice composer is on screen (DESIGN.md 13, 12.12). The composer's own hold to
// talk and Option+Space talk to the conversation it belongs to; while one is mounted, the
// orchestrator's chord elsewhere in the app (OrchestratorTalk) stands down. Chat was the only place
// with one; a lead's tab on its project's page has one too now.
import { useEffect, useSyncExternalStore } from "react";

let mounted = 0;
const listeners = new Set<() => void>();

function emit() {
  for (const listener of listeners) listener();
}

/** Marks a voice composer as on screen while the calling component is mounted. */
export function useClaimVoiceChord(active = true) {
  useEffect(() => {
    if (!active) return;
    mounted += 1;
    emit();
    return () => {
      mounted -= 1;
      emit();
    };
  }, [active]);
}

/** Whether any voice composer is on screen. */
export function useVoiceComposerOnScreen(): boolean {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => mounted > 0,
  );
}
