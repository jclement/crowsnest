// One fact said one way (R11 Opus N-B3, Fable B1): every live count of jobs on every surface — the
// Jobs filter chips, Now's rows, the Projects list and its Unfiled line, a project's page, the
// palette, the board's slot line — is counted by one rule and said in one set of words. A job
// waiting to start is "queued", never "running"; what waits on the human is "need you".
//
// countOf mirrors the server's jobs.CountOf (internal/jobs/types.go); the server's counts
// (/projects, /now) are made by it, so the web app never counts a fleet differently.
import type { JobState } from "./jobs";

export type LiveCount = "needs_you" | "running" | "queued";

/** Which live count a job adds to: null for a settled one. */
export function countOf(job: { state: JobState; stuck?: boolean }): LiveCount | null {
  if (job.state === "done" || job.state === "failed" || job.state === "cancelled") return null;
  if (job.state === "needs_you" || job.stuck) return "needs_you";
  if (job.state === "queued") return "queued";
  return "running";
}

/** A surface's live counts. `queued` is absent from a server before R11. */
export interface LiveCounts {
  needs_you: number;
  running: number;
  queued?: number;
}

/** Counts a list of jobs by countOf. */
export function countJobs(jobs: { state: JobState; stuck?: boolean }[]): Required<LiveCounts> {
  const out = { needs_you: 0, running: 0, queued: 0 };
  for (const job of jobs) {
    const which = countOf(job);
    if (which) out[which] += 1;
  }
  return out;
}

/** The words for each count, in the order every surface shows them. */
export const countWords: Record<LiveCount, string> = { needs_you: "need you", running: "running", queued: "queued" };

/** "2 need you", "3 running", "4 queued": the parts that are not zero (all of them with zeros). */
export function countParts(counts: LiveCounts, { zeros = false }: { zeros?: boolean } = {}): { key: LiveCount; n: number; text: string }[] {
  const order: LiveCount[] = ["needs_you", "running", "queued"];
  return order
    .map((key) => ({ key, n: counts[key] ?? 0 }))
    .filter((part) => zeros || part.n > 0)
    .map((part) => ({ ...part, text: `${part.n} ${countWords[part.key]}` }));
}

/** "2 need you · 3 running · 4 queued"; `empty` when every count is zero. */
export function countsText(counts: LiveCounts, empty = "nothing live"): string {
  const parts = countParts(counts);
  return parts.length ? parts.map((part) => part.text).join(" · ") : empty;
}

/** Sums counts (the switcher's All). */
export function sumCounts<T extends LiveCounts & { total?: number }>(list: T[]): Required<LiveCounts> & { total: number } {
  return list.reduce(
    (sum, next) => ({ needs_you: sum.needs_you + next.needs_you, running: sum.running + next.running, queued: sum.queued + (next.queued ?? 0), total: sum.total + (next.total ?? 0) }),
    { needs_you: 0, running: 0, queued: 0, total: 0 },
  );
}
