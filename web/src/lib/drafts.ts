// Unsent text in a message box, kept per conversation: switching view, agent or browser tab, and
// reloading, must not lose a half-written message. One localStorage entry holds every draft, keyed
// by the conversation ("orchestrator", "lead-<slug>", "job:<id>"…), so no box shows another's.
// Typing is saved after a short pause, and at once when the page is hidden or left; sending
// clears. Old drafts and the ones past the limits are pruned, so the entry cannot grow for ever.
// A send can take half a minute (the server waits for the agent to take it), so it is marked: the
// box does not send again meanwhile, however often it is left and reopened, and after a reload it
// says the text may already have gone.
// Text only: attached files are not kept.
import { useCallback, useSyncExternalStore } from "react";

export const DRAFTS_KEY = "crowsnest-drafts";
/** How long after the last keystroke the text is written to storage. */
export const SAVE_DELAY_MS = 300;
/** A draft untouched for this long is dropped. */
export const MAX_AGE_MS = 14 * 24 * 60 * 60_000;
/** At most this many conversations keep a draft; the least recently typed go first. */
export const MAX_DRAFTS = 30;
/** A longer text is not stored: restoring a cut-off one and sending it would be worse. */
export const MAX_DRAFT_CHARS = 100_000;

interface Entry {
  text: string;
  /** When it was last typed in (ms since the epoch). */
  at: number;
  /** It was on its way to the server when this was written. */
  sending?: true;
}

type Stored = Record<string, Entry>;

// Typed and not yet written; "" is a draft to remove. Read before storage, so the box shows what
// was typed while the save waits, and keeps it where the browser refuses storage.
const unsaved = new Map<string, Entry>();
// The sends this page is waiting on. `rewritten`: the box has since held something that does not
// start with what was sent, so nothing in it is taken for the sent text.
const inFlight = new Map<string, { text: string; rewritten: boolean }>();
const listeners = new Set<() => void>();
let timer: ReturnType<typeof setTimeout> | undefined;
let parsedRaw = "";
let parsed: Stored = {};

function stored(): Stored {
  let raw: string;
  try {
    raw = localStorage.getItem(DRAFTS_KEY) ?? "";
  } catch {
    return {};
  }
  if (raw === parsedRaw) return parsed;
  parsedRaw = raw;
  parsed = {};
  try {
    const value: unknown = JSON.parse(raw || "{}");
    if (value && typeof value === "object") {
      for (const [key, entry] of Object.entries(value as Record<string, Partial<Entry> | null>)) {
        if (typeof entry?.text !== "string" || typeof entry.at !== "number") continue;
        parsed[key] = { text: entry.text, at: entry.at, ...(entry.sending === true ? { sending: true as const } : {}) };
      }
    }
  } catch {
    // Not ours or damaged: start again; the next save replaces it.
  }
  return parsed;
}

function emit(): void {
  for (const listener of listeners) listener();
}

function entryOf(key: string): Entry | undefined {
  const entry = unsaved.get(key) ?? stored()[key];
  return entry && Date.now() - entry.at <= MAX_AGE_MS ? entry : undefined;
}

/** The draft of a conversation, "" when it has none. */
export function readDraft(key: string): string {
  return entryOf(key)?.text ?? "";
}

/** Replaces a conversation's draft; it is saved after SAVE_DELAY_MS without another change. */
export function writeDraft(key: string, text: string): void {
  const send = inFlight.get(key);
  if (send && !text.startsWith(send.text)) send.rewritten = true;
  unsaved.set(key, { text, at: Date.now(), ...(send ? { sending: true as const } : {}) });
  clearTimeout(timer);
  timer = setTimeout(flushDrafts, SAVE_DELAY_MS);
  emit();
}

/** Writes what is waiting to storage, and prunes. */
export function flushDrafts(): void {
  clearTimeout(timer);
  if (unsaved.size === 0) return;
  const now = Date.now();
  const entries = Object.entries({ ...stored(), ...Object.fromEntries(unsaved) })
    .filter(([, entry]) => entry.text !== "" && entry.text.length <= MAX_DRAFT_CHARS && now - entry.at <= MAX_AGE_MS)
    .sort(([, a], [, b]) => b.at - a.at)
    .slice(0, MAX_DRAFTS);
  try {
    if (entries.length > 0) localStorage.setItem(DRAFTS_KEY, JSON.stringify(Object.fromEntries(entries)));
    else localStorage.removeItem(DRAFTS_KEY);
  } catch {
    return; // refused or full: it stays in memory until the page goes
  }
  // A text too long to store stays in memory, so the box does not fall back to an older one.
  for (const [key, entry] of unsaved) if (entry.text.length <= MAX_DRAFT_CHARS) unsaved.delete(key);
}

/** Whether a send from this conversation is still waiting for the server. */
export function isSending(key: string): boolean {
  return inFlight.has(key);
}

/**
 * Marks `sent` as on its way and saves. Call the returned function with the outcome: delivered,
 * it takes the sent text out of the draft (what was added after it stays); not, the draft stays
 * as it is. It works when the box that sent has since gone and another shows the draft.
 */
export function startSend(key: string, sent: string): (delivered: boolean) => void {
  const send = { text: sent, rewritten: false };
  inFlight.set(key, send);
  const draft = readDraft(key);
  if (draft) writeDraft(key, draft);
  flushDrafts();
  emit();
  return (delivered) => {
    if (inFlight.get(key) !== send) return;
    inFlight.delete(key);
    const current = readDraft(key);
    const rest = current.slice(sent.length);
    // Added to, not rewritten: "yes" sent must not cut the front off "yesterday".
    const added = !send.rewritten && current.startsWith(sent) && (rest === "" || /^\s/.test(rest));
    if (current) writeDraft(key, delivered && added ? rest.trimStart() : current);
    flushDrafts();
    emit();
  };
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

/** Whether a conversation's send is still waiting (see isSending). */
export function useSendingDraft(key: string): boolean {
  return useSyncExternalStore(subscribe, () => isSending(key));
}

/** Whether the page closed while this draft was being sent: it may already have arrived. */
export function useInterruptedSend(key: string): boolean {
  return useSyncExternalStore(subscribe, () => !isSending(key) && entryOf(key)?.sending === true);
}

type SetText = (next: string | ((current: string) => string)) => void;

/** A conversation's draft and its setter, shaped like useState's. */
export function useDraft(key: string): [string, SetText] {
  const text = useSyncExternalStore(subscribe, () => readDraft(key));
  const setText = useCallback<SetText>((next) => writeDraft(key, typeof next === "function" ? next(readDraft(key)) : next), [key]);
  return [text, setText];
}

/** Test hook: forgets everything, stored and waiting. */
export function resetDraftsForTests(): void {
  clearTimeout(timer);
  unsaved.clear();
  inFlight.clear();
  try {
    localStorage.removeItem(DRAFTS_KEY);
  } catch {
    // ignore
  }
  emit();
}

if (typeof window !== "undefined") {
  // A tab switched away from, closed or reloaded may never run the timer (iOS Safari discards
  // background tabs without a word), so it saves as it is hidden.
  window.addEventListener("pagehide", flushDrafts);
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "hidden") flushDrafts();
  });
  // Another tab saved: show it here, unless this one has newer typing of its own.
  window.addEventListener("storage", (event) => {
    if (event.key === DRAFTS_KEY || event.key === null) emit();
  });
}
