// Landing, throttling, the pause, presence and the digest (DESIGN.md 6.11 to 6.14, 7.13): the
// TypeScript mirror of the Go shapes (internal/landing, internal/jobs/land.go, internal/pause,
// internal/throttle, internal/presence, internal/digest) and the pure helpers the views use.

/** One file the job's branch changed (internal/landing FileChange). */
export interface FileChange {
  path: string;
  old_path?: string;
  status: "added" | "modified" | "deleted" | "renamed" | "copied" | "type";
  added: number;
  deleted: number;
  binary: boolean;
  /** Reading-order group: schema, server, api, client, ui, tests, docs, config, churn. */
  group: string;
  churn: boolean;
}

export interface Commit {
  hash: string;
  subject: string;
  author: string;
  at: string;
}

/** What the branch holds against its base (internal/landing Produced). */
export interface Produced {
  branch: string;
  base: string;
  diff_base: string;
  head: string;
  ahead: number;
  behind: number;
  commits: Commit[];
  files: FileChange[];
  added: number;
  deleted: number;
  clean: boolean;
  dirty: string[];
  upstream?: string;
  pushed: boolean;
}

export type LandAction = "merge" | "pr" | "discard";
export const landActions: LandAction[] = ["merge", "pr", "discard"];
export const landLabels: Record<LandAction, string> = { merge: "Merge", pr: "Push and open PR", discard: "Discard" };

/**
 * What a Land action does, in two or three short lines for its confirmation (R10 Fable F9, Opus
 * polish: the server's full sentence, with absolute paths, pushed "Yes, merge" off a phone's
 * screen). The server's exact text stays one tap away under "Exactly what happens".
 */
export function confirmLines(action: LandAction, branch: string, base: string): string[] {
  const into = base || "its base";
  switch (action) {
    case "merge":
      return [`Merges ${branch} into ${into}.`, "Removes its worktree and deletes the branch.", "Refused, with nothing changed, if the main checkout has uncommitted changes or the merge conflicts."];
    case "pr":
      return [`Pushes ${branch} and opens a pull request into ${into}.`, "Removes the worktree; the branch stays for the pull request."];
    case "discard":
      return ["Throws the work away: removes the worktree and deletes the branch with its commits.", "This cannot be undone."];
  }
}

/** True when a refused Land names the main checkout's uncommitted changes (the way out is that checkout). */
export function refusedForDirtyCheckout(message: string): boolean {
  return /uncommitted changes/i.test(message) && /main checkout|checkout/i.test(message);
}

export interface LandOptions {
  state: "" | "merged" | "pr" | "discarded";
  detail: string;
  torn_down: boolean;
  base: string;
  branch: string;
  merge_mode: string;
  base_protected: boolean;
  allowed: Partial<Record<LandAction, boolean>>;
  why?: Partial<Record<LandAction, string>>;
  confirm: Record<LandAction, string>;
  request?: string;
  /** Why crowsnest's evidence does not support merging or pushing this revision (DESIGN.md 6.15):
   * stale, failed, missing, checking or needs_rebase. Land then needs an explicit override. */
  evidence?: "" | "stale" | "failed" | "missing" | "checking" | "needs_rebase";
  evidence_why?: string;
  /** The branch's commit as the Review tab read it; sent back so what lands is what was reviewed. */
  head?: string;
}

export interface ReviewRound {
  job_id: string;
  round: number;
  engine: string;
  state: string;
  verdict: "" | "approve" | "changes" | "error";
  findings: string;
}

/** GET /jobs/{id}/review. */
export interface ReviewView {
  job_id: string;
  produced: Produced | null;
  inspect_error?: string;
  result_md: string;
  walkthrough_md: string;
  verified: string[];
  not_verified: string[];
  reviews: ReviewRound[];
  land: LandOptions;
  /** Why nothing may write in the worktree now (its Space is closed, or reopened and a proof failed); Changes stay readable. */
  write_blocked?: string;
  /** The commit the latest review round looked at; absent when there was no review. */
  reviewed_commit?: string;
  /** Settings require every file viewed before Land: unsent diff comments are named in Land's confirmation. */
  require_viewed?: boolean;
}

/** GET /jobs/{id}/review/diff?path=. */
export interface FileDiffView {
  path: string;
  diff: string;
  binary: boolean;
  cut: boolean;
}

export interface LandResult {
  action: string;
  detail: string;
  torn_down: boolean;
  teardown_error?: string;
}

export interface SweepItem {
  job: { id: string; title: string; state: string; worktree_branch: string; work_dir: string; land_state: string; land_detail: string; changes_state?: string };
  age_seconds: number;
  dirty: boolean;
}

/** Tidy (DESIGN.md 6.11): what settled jobs leave behind, safe to remove or holding work. */
export type TidyAction = "close" | "remove" | "discard" | "archive";

export interface TidyLoss {
  commits: number;
  changed: number;
  untracked: number;
  questions: number;
  fix_job: boolean;
}

export interface TidyItem {
  job: SweepItem["job"] & { project_id: number };
  kind: "worktree" | "record";
  safe: boolean;
  loss: TidyLoss;
  loss_text?: string;
  space_open: boolean;
  note?: string;
  actions: TidyAction[];
  age_seconds: number;
}

export interface TidyView {
  safe: TidyItem[];
  work: TidyItem[];
}

export interface TidyOutcome {
  id: string;
  action: TidyAction;
  ok: boolean;
  error?: string;
}

/** What one safe item's press does, in words. */
export function tidyVerb(item: TidyItem): string {
  return item.kind === "record" ? "archive the record" : "remove the worktree (nothing to lose)";
}

/** A toast for a batch's outcomes: "3 done", or "2 done, 1 not: j_4: why". */
export function tidyOutcomeText(results: TidyOutcome[], done: string): { tone: "success" | "warning"; title: string; description?: string } {
  const failed = results.filter((result) => !result.ok);
  if (failed.length === 0) return { tone: "success", title: `${results.length} ${done}` };
  return { tone: "warning", title: `${results.length - failed.length} ${done}, ${failed.length} not`, description: failed.map((f) => `${f.id}: ${f.error}`).join("; ") };
}

/**
 * The sweep items the board counts as "to land": not those sent back with review comments, whose
 * worktree is the fix job's to change (R10 Opus B3: the board still said "2 to land" for a job
 * the detail and the card called Changes requested). The same exclusion as jobs.ts readyToLand.
 */
export function landable(items: SweepItem[] | undefined): SweepItem[] {
  return (items ?? []).filter((item) => !item.job.changes_state);
}

export interface QueueLine {
  running: number;
  limit: number;
  waiting: number;
  paused: boolean;
  load_hold?: string;
  load_per_core: number;
}

export interface PauseState {
  paused: boolean;
  by?: string;
  at?: string;
  until?: string;
  reason?: string;
  file: string;
  file_exists: boolean;
}

export interface ThrottleSettings {
  max_running: number;
  project_limits: Record<string, number> | null;
  load_per_core: number;
}

export interface HeavyOwner {
  pid: number;
  job?: string;
  command: string;
  dir: string;
  since: string;
  slot?: number;
}

export interface HeavyStatus {
  slots: number;
  running: HeavyOwner[];
  waiting: HeavyOwner[];
  deferred?: string;
}

export interface ThrottleView {
  settings: ThrottleSettings;
  defaults: ThrottleSettings;
  load: { per_core: number; threshold: number; holding: boolean; reason?: string; cores: number };
  queue?: QueueLine;
  heavy: HeavyStatus;
}

export type PresenceWord = "here" | "maybe" | "away";

export interface PresenceState {
  presence: PresenceWord;
  reason: string;
  browsers: number;
  dnd_until?: string;
}

export interface Digest {
  id: number;
  day: string;
  at: string;
  source: "orchestrator" | "crowsnest";
  body_md: string;
  question_id?: string;
}

export interface DigestSettings {
  enabled: boolean;
  at: string;
}

export interface DigestStart {
  day: string;
  source: "orchestrator" | "crowsnest";
  note: string;
}

// ---- Helpers --------------------------------------------------------------------------------

/** One line of a unified diff, classified for colour: only + and − lines are coloured. */
export interface UnifiedLine {
  kind: "add" | "del" | "hunk" | "meta" | "context";
  text: string;
  /** Line numbers in the old and new file ("" for the other side). */
  old: string;
  new: string;
}

/** Parses `git diff` output for one file. The file headers are dropped; hunks keep their @@. */
export function parseUnified(diff: string): UnifiedLine[] {
  const out: UnifiedLine[] = [];
  let oldLine = 0;
  let newLine = 0;
  let inHunk = false;
  for (const line of diff.split("\n")) {
    if (line.startsWith("@@")) {
      const match = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
      oldLine = match ? Number(match[1]) : 0;
      newLine = match ? Number(match[2]) : 0;
      inHunk = true;
      out.push({ kind: "hunk", text: line, old: "", new: "" });
      continue;
    }
    if (!inHunk) {
      if (/^(similarity|rename|new file|deleted file|old mode|new mode)/.test(line)) out.push({ kind: "meta", text: line, old: "", new: "" });
      continue;
    }
    if (line.startsWith("+")) out.push({ kind: "add", text: line.slice(1), old: "", new: String(newLine++) });
    else if (line.startsWith("-")) out.push({ kind: "del", text: line.slice(1), old: String(oldLine++), new: "" });
    else if (line.startsWith("\\")) out.push({ kind: "meta", text: line, old: "", new: "" });
    else if (line !== "" || out.length > 0) out.push({ kind: "context", text: line.slice(1), old: String(oldLine++), new: String(newLine++) });
  }
  for (let last = out.at(-1); last && last.kind === "context" && last.text === ""; last = out.at(-1)) out.pop();
  return out;
}

/** A file is big when collapsed by default and loaded only on request. */
export const BIG_FILE_LINES = 400;

/** "3 h", "2 d": a sweep row's age. */
export function ageText(seconds: number): string {
  if (seconds < 3600) return `${Math.max(1, Math.round(seconds / 60))} min`;
  if (seconds < 86400) return `${Math.round(seconds / 3600)} h`;
  return `${Math.round(seconds / 86400)} d`;
}

/** The pause banner's sentence. */
export function pauseLine(state: PauseState): string {
  if (!state.paused) return "";
  let line = "Automation paused";
  if (state.by) line += ` by ${state.by}`;
  if (state.at) line += ` at ${new Date(state.at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}`;
  if (state.until) line += `, resumes at ${new Date(state.until).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}`;
  if (state.reason) line += `: ${state.reason}`;
  return line;
}

/** The next local time for HH:MM (today, or tomorrow once passed), as an ISO string; "" for none. */
export function nextClock(text: string, now: Date = new Date()): string {
  const match = /^(\d{1,2}):(\d{2})$/.exec(text.trim());
  if (!match) return "";
  const hour = Number(match[1]);
  const minute = Number(match[2]);
  if (hour > 23 || minute > 59) return "";
  const at = new Date(now);
  at.setHours(hour, minute, 0, 0);
  if (at <= now) at.setDate(at.getDate() + 1);
  return at.toISOString();
}

/** "2 of 4 slots in use · 1 waiting for a slot" for the board's header. It counts agents holding a
 * slot (a job in review holds one too), not jobs "running": that word is lib/counts.ts's (R11 Opus
 * N-B3: "15 of 32 running" sat beside chips saying 59 and an API saying 12). */
export function queueText(line: QueueLine): string {
  let text = `${line.running} of ${line.limit} slots in use`;
  if (line.waiting > 0) text += ` · ${line.waiting} waiting for a slot`;
  if (line.paused) text += " · paused";
  else if (line.load_hold) text += " · busy machine";
  return text;
}

/** The verdict in words. */
export function verdictText(verdict: ReviewRound["verdict"]): string {
  switch (verdict) {
    case "approve":
      return "Approved";
    case "changes":
      return "Changes requested";
    case "error":
      return "Could not run";
    default:
      return "Reviewing";
  }
}
