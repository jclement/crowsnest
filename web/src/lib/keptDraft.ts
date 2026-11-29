// The job being written, kept for the browser tab (R12 Opus M4): the form says "your text is
// kept", and closing its sheet, changing view or a failed send must not make that untrue. There is
// one draft, shared by Now's job box and the New job sheets, because they are one box in several
// places: two can be on screen at once ("+" opens over Now), and giving the job in one must empty
// the other, or the same job is given twice. Files are not kept.
import { useCallback, useSyncExternalStore } from "react";

export interface KeptDraft {
  brief: string;
  doneWhen: string;
}

export const emptyDraft: KeptDraft = { brief: "", doneWhen: "" };

export const DRAFT_KEY = "crowsnest-job-draft";

// Where the draft lives when the browser refuses sessionStorage: until the page is reloaded.
let fallback = "";
const listeners = new Set<() => void>();

function readRaw(): string {
  try {
    return sessionStorage.getItem(DRAFT_KEY) ?? fallback;
  } catch {
    return fallback;
  }
}

function parse(raw: string): KeptDraft {
  if (!raw) return emptyDraft;
  try {
    const value = JSON.parse(raw) as Partial<KeptDraft>;
    return { brief: typeof value.brief === "string" ? value.brief : "", doneWhen: typeof value.doneWhen === "string" ? value.doneWhen : "" };
  } catch {
    return emptyDraft;
  }
}

/** The draft as it is now. */
export function readDraft(): KeptDraft {
  return parse(readRaw());
}

/** Replaces the draft, in every form that shows it. An empty one is removed. */
export function writeDraft(draft: KeptDraft): void {
  const raw = draft.brief || draft.doneWhen ? JSON.stringify(draft) : "";
  fallback = "";
  try {
    if (raw) sessionStorage.setItem(DRAFT_KEY, raw);
    else sessionStorage.removeItem(DRAFT_KEY);
  } catch {
    fallback = raw;
  }
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

type Update = (change: (current: KeptDraft) => KeptDraft) => void;

/** The kept draft and its updater, shaped like useState's. */
export function useKeptDraft(): [KeptDraft, Update] {
  // The raw string is the snapshot: equal text is the same value, so nothing re-renders for it.
  const raw = useSyncExternalStore(subscribe, readRaw);
  const update = useCallback<Update>((change) => writeDraft(change(readDraft())), []);
  return [parse(raw), update];
}
