// Claims a spoken line for this page, so one browser speaks it once. The rules (which page should
// win, what a line's key is) are lib/voice/claims.ts; this class only asks the browser.
//
// - Web Locks: the page waits its rank's delay, then takes the line's lock if it is free, and
//   keeps it. A page that gets round to it late (hidden tabs' timers are slowed) finds it taken.
//   The lock is kept rather than written down in localStorage because one page's localStorage
//   writes may reach another after the lock does.
// - BroadcastChannel, where there are no locks (they need HTTPS or localhost; a plain-http
//   address on the LAN has none): every page broadcasts a bid, listens for a moment, and takes the
//   line if it heard no better one. The winner answers later bids, so a late page loses.
// - Neither: every page speaks, as before.
import { beats, BID_WINDOW_MS, claimDelay, isBid, MAX_REMEMBERED, WON, type Bid } from "./claims";

/** The part of BroadcastChannel a claimer uses. */
export interface BidChannel {
  onmessage: ((event: MessageEvent) => void) | null;
  postMessage(message: unknown): void;
}

/** What the browser offers; tests pass their own. */
export interface ClaimTools {
  locks?: Pick<LockManager, "request">;
  channel?: BidChannel;
}

const NAME = "crowsnest-say";

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

export class LineClaimer {
  // Not crypto.randomUUID: it needs a secure context, and the channel is for pages without one.
  private readonly tie = Math.random();
  private readonly page = `${this.tie}-${Math.random()}`;
  /** Lets go of each lock this page holds, oldest first. */
  private readonly releases: (() => void)[] = [];
  /** The best bid heard from another page, and whether this page won, by key (oldest first). */
  private readonly heard = new Map<string, Bid>();
  private readonly won = new Set<string>();

  constructor(private readonly tools: ClaimTools) {
    if (!tools.locks && tools.channel) tools.channel.onmessage = (event) => this.onBid(event.data);
  }

  /** Whether this page, ranked `rank`, is the one that speaks the line. Ask once per line. */
  claim(key: string, rank: number): Promise<boolean> {
    if (this.tools.locks) return this.claimLock(this.tools.locks, key, rank);
    if (this.tools.channel) return this.claimByBid(this.tools.channel, key, rank);
    return Promise.resolve(true);
  }

  private async claimLock(locks: Pick<LockManager, "request">, key: string, rank: number): Promise<boolean> {
    await sleep(claimDelay(rank, this.tie));
    return new Promise((resolve) => {
      locks
        .request(`${NAME}:${key}`, { ifAvailable: true }, (lock) => {
          resolve(lock !== null);
          // The lock is held until this promise settles: until the page closes, or has won
          // MAX_REMEMBERED lines since.
          if (lock) return new Promise<void>((release) => this.hold(release));
        })
        // Locks refused altogether: better spoken twice than not at all.
        .catch(() => resolve(true));
    });
  }

  private hold(release: () => void): void {
    this.releases.push(release);
    if (this.releases.length > MAX_REMEMBERED) this.releases.shift()?.();
  }

  private async claimByBid(channel: BidChannel, key: string, rank: number): Promise<boolean> {
    const mine: Bid = { key, page: this.page, rank };
    channel.postMessage(mine);
    await sleep(BID_WINDOW_MS);
    const best = this.heard.get(key);
    if (best && beats(best, mine)) return false;
    this.won.add(key);
    trim(this.won);
    channel.postMessage({ ...mine, rank: WON });
    return true;
  }

  private onBid(data: unknown): void {
    if (!isBid(data)) return;
    // Another page's win is never answered, or two winners would answer each other for ever.
    if (this.won.has(data.key) && data.rank !== WON) {
      this.tools.channel?.postMessage({ key: data.key, page: this.page, rank: WON });
      return;
    }
    const best = this.heard.get(data.key);
    if (!best || beats(data, best)) this.heard.set(data.key, data);
    trim(this.heard);
  }
}

/** Forgets the oldest key past MAX_REMEMBERED. */
function trim(keys: Map<string, unknown> | Set<string>): void {
  if (keys.size <= MAX_REMEMBERED) return;
  const oldest = keys.keys().next();
  if (!oldest.done) keys.delete(oldest.value);
}

/** What this browser has to claim lines with. */
function browserTools(): ClaimTools {
  // Typed as always there, but absent outside a secure context, in old browsers and in jsdom.
  const locks = typeof navigator === "undefined" ? undefined : (navigator.locks as LockManager | undefined);
  if (locks) return { locks };
  try {
    return { channel: new BroadcastChannel(NAME) };
  } catch {
    return {};
  }
}

/** The page's one claimer. Made at load, so its channel hears bids before this page's first line. */
export const claimer = new LineClaimer(browserTools());
