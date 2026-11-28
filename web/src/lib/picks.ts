// The options ticked on a multi-select question, shared by the decision screen's list and its
// answer bar (R11 Fable F3: the four options were listed twice, once as "If you choose" and once
// as checkboxes in the fixed footer, and the footer took 600 of 750 px). The list in the page is
// now the checkboxes; the footer keeps only Submit, with the count. Kept per question in memory.
import { useCallback, useSyncExternalStore } from "react";

const picks = new Map<string, string[]>();
const listeners = new Set<() => void>();
const none: string[] = [];

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** The keys ticked on a question, and a toggle for one. */
export function usePicks(questionId: string): [string[], (key: string) => void] {
  const picked = useSyncExternalStore(subscribe, () => picks.get(questionId) ?? none);
  const toggle = useCallback(
    (key: string) => {
      const current = picks.get(questionId) ?? none;
      picks.set(questionId, current.includes(key) ? current.filter((candidate) => candidate !== key) : [...current, key]);
      for (const listener of listeners) listener();
    },
    [questionId],
  );
  return [picked, toggle];
}

/** Forgets a question's ticks (after it is answered). */
export function clearPicks(questionId: string): void {
  picks.delete(questionId);
  for (const listener of listeners) listener();
}
