// Updating crowsnest from the app (DESIGN.md 16.1): the calls, which release the header's notice
// is about and whether this browser hid it, and waiting for the server to come back as the new
// version. components/system/UpdateNotice.tsx draws the notice and UpdateCard.tsx the card.
import type { QueryClient } from "@tanstack/react-query";
import { useQuery } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";
import { api, endpoints, queryKeys, type Health } from "./api";

/** The answer to "Check now": /health as it now stands, and when GitHub was last asked. */
export interface UpdateCheck extends Health {
  checked_at: string;
}

export const updateEndpoints = {
  apply: () => api<{ updated: boolean; version: string; restarting: boolean }>("/admin/update", { method: "POST", body: {} }),
  check: () => api<UpdateCheck>("/admin/update/check", { method: "POST", body: {} }),
};

/** How often a page left open looks at /health: the server itself asks GitHub once a day. */
const HEALTH_REFRESH_MS = 10 * 60_000;

/** /health, kept fresh enough that a page left open for days hears of a release. */
export function useHealth() {
  return useQuery({ queryKey: queryKeys.health, queryFn: endpoints.health, staleTime: 60_000, refetchInterval: HEALTH_REFRESH_MS });
}

/** Asks the server to check now, and shows everything that reads /health the answer. */
export async function checkForUpdates(queryClient: QueryClient): Promise<UpdateCheck> {
  const result = await updateEndpoints.check();
  queryClient.setQueryData<Health>(queryKeys.health, result);
  return result;
}

/** What a check found, in one sentence. */
export function checkSummary(health: Health): string {
  return health.update_available && health.latest_version
    ? `crowsnest ${health.latest_version} is available.`
    : `crowsnest ${health.version} is up to date.`;
}

/** The same version, with or without its "v". */
export function sameVersion(a: string | undefined, b: string | undefined): boolean {
  return !!a && !!b && a.replace(/^v/, "") === b.replace(/^v/, "");
}

// ---- The header notice -------------------------------------------------------------------------

/** localStorage key: the release whose header notice this browser hid. */
export const HIDDEN_UPDATE_KEY = "crowsnest-update-hidden";

const listeners = new Set<() => void>();
/** The choice while storage is refused (private browsing): it lasts until the page closes. */
let unsaved: string | null = null;

function hiddenUpdate(): string | null {
  try {
    return localStorage.getItem(HIDDEN_UPDATE_KEY) ?? unsaved;
  } catch {
    return unsaved;
  }
}

/** Hides the header's notice for this release in this browser; null shows it again. */
export function hideUpdate(version: string | null) {
  unsaved = version;
  try {
    if (version === null) localStorage.removeItem(HIDDEN_UPDATE_KEY);
    else localStorage.setItem(HIDDEN_UPDATE_KEY, version);
  } catch {
    // Kept in `unsaved`.
  }
  listeners.forEach((listener) => listener());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  window.addEventListener("storage", listener); // hidden in another tab
  return () => {
    listeners.delete(listener);
    window.removeEventListener("storage", listener);
  };
}

/** The release whose header notice this browser hid, if any. */
export function useHiddenUpdate(): string | null {
  return useSyncExternalStore(subscribe, hiddenUpdate);
}

/** The release the header's notice is about, or null for no notice. */
export function noticeVersion(health: Health | undefined, hidden: string | null): string | null {
  if (!health?.update_available || !health.latest_version) return null;
  return sameVersion(health.latest_version, hidden ?? undefined) ? null : health.latest_version;
}

// ---- Waiting for the restart -------------------------------------------------------------------

/** How long the page waits for the new version before it says something is wrong. */
export const RESTART_TIMEOUT_MS = 90_000;
const RESTART_POLL_MS = 1_000;
/** One look at /health: a request stuck on a server that is going away must not stall the wait. */
const PROBE_TIMEOUT_MS = 5_000;

interface WaitOptions {
  probe?: () => Promise<Health>;
  sleep?: (ms: number) => Promise<void>;
  now?: () => number;
}

/**
 * Polls /health until it reports `version`, and returns that answer; null when it has not within
 * RESTART_TIMEOUT_MS. No answer, or the old version's, means "not yet".
 */
export async function waitForVersion(version: string, options: WaitOptions = {}): Promise<Health | null> {
  const probe = options.probe ?? (() => api<Health>("/health", { signal: AbortSignal.timeout(PROBE_TIMEOUT_MS) }));
  const sleep = options.sleep ?? ((ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms)));
  const now = options.now ?? Date.now;
  const deadline = now() + RESTART_TIMEOUT_MS;
  while (now() < deadline) {
    const health = await probe().catch(() => null);
    if (health && sameVersion(health.version, version)) return health;
    await sleep(RESTART_POLL_MS);
  }
  return null;
}
