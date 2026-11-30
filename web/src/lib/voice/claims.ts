// Which page of this browser speaks a line (DESIGN.md 13.5): pure rules, no browser APIs. Every
// open page gets every `say` event and shares the speak switches (localStorage), so without a
// claim two tabs speak the same line over each other. Each page that wants a line claims it, and
// exactly one claim wins; lib/voice/claimer.ts makes the claims with Web Locks or a
// BroadcastChannel. Playing something from a click (player.playNow) is never claimed.

/** The parts of a `say` event that say which announcement it is. */
export interface Announcement {
  kind?: string;
  text_id?: string;
  pane_id?: string;
  /** When the server published it (RFC 3339, to the nanosecond). */
  at?: string;
}

/**
 * The key one announcement is claimed and remembered under, or null when it has none. The text id
 * alone is not enough: the server gives a sentence the same id every time it is said within the
 * hour (internal/voice/texts.go), and "Tests pass." said again later must be heard again. The
 * publish time tells the two apart, and is the same on every page and in any replay.
 */
export function announcementKey(event: Announcement): string | null {
  const id = event.text_id ?? (event.at ? event.pane_id : undefined);
  return id === undefined ? null : `${event.kind ?? ""}:${id}@${event.at ?? ""}`;
}

/** How many announcements a page remembers. Agents say a few lines a minute. */
export const MAX_REMEMBERED = 64;

/** Adds key to the remembered ones (oldest first), or returns null when it is already there. */
export function remember(keys: readonly string[], key: string): string[] | null {
  return keys.includes(key) ? null : [...keys, key].slice(-MAX_REMEMBERED);
}

// ---- Who should speak -------------------------------------------------------------------------

/** What makes one page a better speaker than another. */
export interface PageState {
  /** It is playing a line: the next one belongs in its queue, or the two would overlap. */
  speaking: boolean;
  /** Its audio is probably unlocked; a page nobody has touched would only show Play. */
  ready: boolean;
  visible: boolean;
}

/** A page's rank as a speaker: the lowest should win. */
export function pageRank(page: PageState): number {
  if (page.speaking) return 0;
  return 1 + (page.ready ? 0 : 2) + (page.visible ? 0 : 1);
}

/** The head start each rank has over the next: longer than one event takes to reach every page. */
export const RANK_STEP_MS = 80;

/**
 * How long a page waits before it asks for the line's lock. `tie` (0 to 1) is the page's own and
 * never changes, so of two equal pages the same one tends to win every line.
 */
export function claimDelay(rank: number, tie: number): number {
  return (rank + tie / 2) * RANK_STEP_MS;
}

// ---- Bids, where there are no locks --------------------------------------------------------------

/** One page's claim on a line, broadcast to the others. */
export interface Bid {
  key: string;
  page: string;
  rank: number;
}

/** The rank of "I have won this line": it beats every bid. */
export const WON = -1;

/** How long a page listens for better bids before it takes the line. */
export const BID_WINDOW_MS = 250;

/** Whether bid a beats bid b: the lower rank, then the lower page id, so two pages always agree. */
export function beats(a: Bid, b: Bid): boolean {
  return a.rank !== b.rank ? a.rank < b.rank : a.page < b.page;
}

/** Whether a message from the channel is a bid. */
export function isBid(data: unknown): data is Bid {
  if (!data || typeof data !== "object") return false;
  const bid = data as Partial<Bid>;
  return typeof bid.key === "string" && typeof bid.page === "string" && typeof bid.rank === "number";
}
