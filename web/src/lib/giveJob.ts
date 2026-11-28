// Giving a job, the parts the form, Now's job box and the palette share (R11):
//
// - submitKey: one Idempotency-Key per submit, the same for every retry and double tap of it, so
//   the server makes one job (Opus N-B4: a give that hung offline went through on reconnect, and
//   the person who pressed Esc and gave again paid for two). The key belongs to the text and
//   where it goes, not to the form, so closing the sheet mid-send and giving the same thing again
//   still names the first send.
// - the last project a job was given to (Fable F1, Opus F-new 3): Now's "For" and the "+" sheet
//   start on it, because most mornings it is one project.

/** How long a submit's key is reused for the same text and destination. */
export const SUBMIT_KEY_TTL_MS = 10 * 60_000;

const keys = new Map<string, { key: string; at: number }>();

/** A random id, without crypto.randomUUID (missing outside secure contexts: plain http on a LAN). */
export function randomKey(): string {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
}

/** The key for this submit: the earlier one when the same text went to the same place lately. */
export function submitKey(fingerprint: string, now: number = Date.now()): string {
  for (const [print, entry] of keys) if (now - entry.at > SUBMIT_KEY_TTL_MS) keys.delete(print);
  const known = keys.get(fingerprint);
  if (known) return known.key;
  const key = randomKey();
  keys.set(fingerprint, { key, at: now });
  return key;
}

/** Forgets a submit's key once its job is made and seen, so the same words later are a new job. */
export function forgetSubmitKey(fingerprint: string): void {
  keys.delete(fingerprint);
}

const LAST_PROJECT_KEY = "crowsnest-last-project";

/** The slug of the project the last job went to ("" for the orchestrator). */
export function lastProject(): string {
  try {
    return localStorage.getItem(LAST_PROJECT_KEY) ?? "";
  } catch {
    return "";
  }
}

/** Remembers where the last job went. */
export function rememberProject(slug: string): void {
  try {
    if (slug) localStorage.setItem(LAST_PROJECT_KEY, slug);
    else localStorage.removeItem(LAST_PROJECT_KEY);
  } catch {
    // Private mode: nothing is remembered.
  }
}
