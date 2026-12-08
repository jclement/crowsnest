// The one attention queue (DESIGN.md 22): the server builds it (internal/attention) and every
// surface renders from it: the nav badge and the tab title (counts.total), the needs-you tray,
// the command palette's "Needs you" group, the Inbox's Open list and the Now view. Nothing in the
// web app counts "what needs you" by itself any more. The `attention` event carries the whole
// snapshot, so the cache is written, not refetched (lib/live.ts).
//
// Also here: the Now view's rows and "since you left", with this browser's id (kept in
// localStorage, so the phone and the desktop each have their own "since").
import type { Approval } from "./approvals";
import { nextStep, type Job } from "./jobs";
import type { Question } from "./questions";
import type { Agent } from "./types";

export type AttentionKind = "approval" | "question" | "dialog" | "job" | "agent" | "limit" | "wait";
export type Urgency = "blocking" | "can_wait";
/**
 * The queue's word for an item (internal/attention LabelOf, R8): "blocking" only when work has
 * stopped and no approval rule could have answered it; a dangerous approval its own; a routine
 * approval (a rule could have allowed it) "approval"; the rest "can_wait".
 */
export type AttentionLabel = "dangerous" | "blocking" | "approval" | "can_wait";

export interface ProjectRef {
  id: number;
  slug: string;
  name: string;
}

export interface AttentionAction {
  kind: "decide" | "answer" | "dialog" | "terminal" | "nudge" | "retry" | "restart" | "open" | "land";
  label: string;
}

export interface StandingAgent {
  name: string;
  label: string;
  project_id: number;
  pane_id: string;
  state: string;
  detail?: string;
}

/** One thing waiting on the human (internal/attention.Item). */
export interface AttentionItem {
  id: string;
  kind: AttentionKind;
  urgency: Urgency;
  /** Absent from a server before R8: labelOf falls back to the urgency. */
  label?: AttentionLabel;
  rank: number;
  since: string;
  title: string;
  detail?: string;
  /** The jobs blocked only until this land, in a sentence (j_114). */
  waiting?: string;
  project: ProjectRef | null;
  job_id?: string;
  job_title?: string;
  agent?: string;
  pane_id?: string;
  action: AttentionAction;
  snoozed_until?: string;
  approval?: Approval;
  question?: Question;
  dialog_agent?: Agent;
  job?: Job;
  standing?: StandingAgent;
  /** A fleet usage limit (DESIGN.md 6.17). */
  limit?: import("./accept").FleetLimit;
}

export interface AttentionCounts {
  total: number;
  /** Dangerous and blocking items: work stopped and only the human can move it. */
  blocking: number;
  /** Routine approvals, a tap a rule could have saved (R8). Absent before R8. */
  approval?: number;
  can_wait: number;
  snoozed: number;
  by_project: Record<string, number>;
}

export interface AttentionSnapshot {
  items: AttentionItem[];
  counts: AttentionCounts;
  revision: number;
  at: string;
  partial?: string[];
}

export const emptyCounts: AttentionCounts = { total: 0, blocking: 0, approval: 0, can_wait: 0, snoozed: 0, by_project: {} };

/** An item's label: the server's, or its urgency's from a server before R8. */
export function labelOf(item: Pick<AttentionItem, "label" | "urgency">): AttentionLabel {
  return item.label ?? (item.urgency === "blocking" ? "blocking" : "can_wait");
}

/** True for the labels that mean work has stopped and only the human can move it. */
export function isBlocking(item: Pick<AttentionItem, "label" | "urgency">): boolean {
  const label = labelOf(item);
  return label === "blocking" || label === "dangerous";
}

/** The label in words and its tone, the same on every surface. */
export const labelWords: Record<AttentionLabel, { text: string; tone: "danger" | "warning" | "neutral" }> = {
  dangerous: { text: "Dangerous", tone: "danger" },
  blocking: { text: "Blocking", tone: "danger" },
  approval: { text: "Approval", tone: "warning" },
  can_wait: { text: "Can wait", tone: "neutral" },
};

/** An approval's label when no queue item is at hand (the server's LabelOf decides it otherwise):
 * dangerous, blocking for an elevated call (a rule allows those only when opted in), approval for a
 * routine one. */
export function approvalLabel(approval: { risk: "low" | "elevated" | "dangerous" }): AttentionLabel {
  return approval.risk === "dangerous" ? "dangerous" : approval.risk === "elevated" ? "blocking" : "approval";
}

/** The chip tone of an item's label: danger for dangerous and blocking, warning for a routine approval. */
export function labelTone(item: Pick<AttentionItem, "label" | "urgency">): "danger" | "warning" | "neutral" {
  return labelWords[labelOf(item)].tone;
}

/**
 * The item's kind for a row's meta line after its label, or null when it only repeats the label
 * ("Dangerous · Dangerous approval", "Approval · Approval": R10 Fable F7, Opus F2). "Check failed"
 * or "Ready to land" add something and stay.
 */
export function kindAfterLabel(item: AttentionItem): string | null {
  const kind = kindLabel(item);
  const label = labelWords[labelOf(item)].text.toLowerCase();
  if (kind.toLowerCase().includes(label)) return null;
  if (item.kind === "approval" || item.kind === "question") return null;
  return kind;
}

/** "16 need you: 4 blocking, 3 approvals, 9 can wait." without the parts that are zero (the total aside). */
export function countsSentence(counts: AttentionCounts): string {
  if (counts.total === 0) return "Nothing needs you.";
  const parts = [`${counts.blocking} blocking`];
  if (counts.approval) parts.push(`${counts.approval} ${counts.approval === 1 ? "approval" : "approvals"}`);
  parts.push(`${counts.can_wait} can wait`);
  return `${counts.total} need you: ${parts.join(", ")}.`;
}

/** True when data has the shape of a snapshot (the `attention` event's payload). */
export function isSnapshot(data: unknown): data is AttentionSnapshot {
  const candidate = data as Partial<AttentionSnapshot> | null;
  return !!candidate && Array.isArray(candidate.items) && !!candidate.counts && typeof candidate.revision === "number";
}

/** The items not snoozed, in the server's order. */
export function activeItems(snapshot: AttentionSnapshot | undefined): AttentionItem[] {
  return (snapshot?.items ?? []).filter((item) => !item.snoozed_until);
}

/** The items snoozed for now. */
export function snoozedItems(snapshot: AttentionSnapshot | undefined): AttentionItem[] {
  return (snapshot?.items ?? []).filter((item) => !!item.snoozed_until);
}

/** "Crowsnest · Upgrade the Postgres driver": where an item belongs, for a second line. */
export function whereLine(item: AttentionItem): string {
  const parts = [item.project?.name ?? "Unfiled"];
  if (item.job_title && item.job_title !== item.title) parts.push(item.job_title);
  return parts.join(" · ");
}

/** The words for an item's kind on a row. */
export function kindLabel(item: AttentionItem): string {
  switch (item.kind) {
    case "approval":
      // The label is the approval's kind: Dangerous, Blocking or Approval, with the risk as its own
      // chip where the call is shown (R11 Opus F-new 1).
      return labelWords[labelOf(item)].text;
    case "question":
      return isBlocking(item) ? "Blocking question" : "Question";
    case "dialog":
      return "Terminal dialog";
    case "agent":
      return item.standing?.name === "orchestrator" ? "Orchestrator" : "Lead";
    case "job":
      // A finished job is said as its board chip says it, so the queue never reads "Ready to land"
      // beside a header saying "Changes requested" (R11 Opus N-B2).
      if (item.job?.state === "done") return nextStep(item.job).label;
      if (item.action.kind === "land") return "Reviewer objects";
      if (item.job?.state === "failed") return "Failed job";
      if (item.job?.state === "queued") return "Waiting to start";
      if (item.job?.cause === "check") return "Check failed";
      if (item.job?.cause === "budget") return "Budget reached";
      if (item.job?.cause === "spinning") return "Spinning";
      if (item.job?.accept_state === "needs_rebase") return "Needs rebase";
      if (item.job?.accept_state === "stale" || item.job?.accept_state === "failed") return "Evidence stale";
      return item.job?.stuck ? "Stuck job" : "Job needs you";
    case "limit":
      return "Usage limit";
    case "wait":
      return "No owner";
  }
}

/**
 * Where an item opens in full: its decision packet (`/decide`, routes/DecideView.tsx) for
 * approvals, questions and dialogs; the job for a job; the agent's terminal for a standing agent.
 */
export function itemLink(item: AttentionItem): { to: string; search: Record<string, string> } {
  switch (item.kind) {
    case "approval":
    case "question":
    case "dialog":
      return { to: "/decide", search: { item: item.id } };
    case "job":
    case "wait":
      return { to: "/jobs", search: { job: item.job_id ?? "" } };
    case "limit":
      return { to: "/jobs", search: {} };
    case "agent":
      return { to: "/agents", search: item.pane_id ? { agent: item.pane_id, view: "terminal" } : {} };
  }
}

/** Markdown reduced to plain text for a one- or three-line preview (R4 Fable 3.3). */
export function plainPreview(markdown: string): string {
  return markdown
    .replace(/```[\s\S]*?```/g, " ")
    .replace(/`([^`]*)`/g, "$1")
    .replace(/!\[[^\]]*\]\([^)]*\)/g, "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/(\*\*|__|\*|_|~~)(\S[^*_~]*?)\1/g, "$2")
    .replace(/^#{1,6}\s+/gm, "")
    .replace(/^\s*[-*+>]\s+/gm, "")
    .replace(/\s+/g, " ")
    .trim();
}

// ---- The Now view ----------------------------------------------------------------------------

export interface RowCounts {
  running: number;
  /** Waiting for a slot: not running (R10 Opus B4). Absent from a server before R10. */
  queued?: number;
  waiting: number;
  done_today: number;
  failed_today: number;
}

export interface NowRow {
  kind: "project" | "unfiled" | "orchestrator";
  project?: ProjectRef;
  lead?: { name: string; state: string; detail?: string; pane_id?: string };
  owner: string;
  doing: string;
  counts: RowCounts;
  spend_today_usd: number | null;
  last_activity_at?: string;
}

export interface NowResponse {
  rows: NowRow[];
  counts: AttentionCounts;
}

export interface SinceEvent {
  kind: "done" | "failed" | "cancelled" | "asked" | "answered" | "published";
  at: string;
  title: string;
  detail?: string;
  project: ProjectRef | null;
  job_id?: string;
  ref?: string;
}

export interface SinceResponse {
  since: string;
  first: boolean;
  events: SinceEvent[];
  counts: Record<string, number>;
}

const BROWSER_KEY = "crowsnest-browser";

/** This browser's id: random, kept in localStorage, sent with "since you left" calls. */
export function browserId(): string {
  try {
    let id = localStorage.getItem(BROWSER_KEY);
    if (!id || !/^[A-Za-z0-9_-]{8,64}$/.test(id)) {
      const bytes = new Uint8Array(12);
      crypto.getRandomValues(bytes);
      id = "b" + Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
      localStorage.setItem(BROWSER_KEY, id);
    }
    return id;
  } catch {
    return "b-private-mode";
  }
}

// ---- Since you left, folded (R11 Fable F12, Opus polish) ------------------------------------

const ANSWERED_HERE_KEY = "crowsnest-answered-here";
const ANSWERED_HERE_MAX = 200;

/** Notes that this browser answered a question, so Since you left does not report it back. */
export function rememberAnsweredHere(questionId: string): void {
  try {
    const list = answeredHere();
    if (list.has(questionId)) return;
    const next = [...list, questionId].slice(-ANSWERED_HERE_MAX);
    localStorage.setItem(ANSWERED_HERE_KEY, JSON.stringify(next));
  } catch {
    // Private mode: nothing is remembered.
  }
}

/** The questions this browser answered. */
export function answeredHere(): Set<string> {
  try {
    const parsed: unknown = JSON.parse(localStorage.getItem(ANSWERED_HERE_KEY) ?? "[]");
    return new Set(Array.isArray(parsed) ? parsed.filter((id): id is string => typeof id === "string") : []);
  } catch {
    return new Set();
  }
}

/** A Since you left row: an event, and whether an answer's delivery went wrong. */
export interface SinceRow extends SinceEvent {
  /** The answer did not reach the agent (held, uncertain, not delivered): its reason leads. */
  trouble: boolean;
}

/** Receipts that need a look: anything but received, or typed and not yet seen. */
const TROUBLE = /^(held|delivery uncertain|not delivered|stored)/;

/**
 * The events worth reading: a question still open is in Needs you, not here; an answered question
 * is one row, not "Asked" and then "Answered"; and an answer given in this browser is left out,
 * unless it did not reach the agent (then its reason is the news).
 */
export function sinceRows(events: SinceEvent[], openItemIds: Set<string>, here: Set<string>): SinceRow[] {
  const answered = new Set(events.filter((event) => event.kind === "answered" && event.ref).map((event) => event.ref));
  const rows: SinceRow[] = [];
  for (const event of events) {
    const trouble = event.kind === "answered" && TROUBLE.test(event.detail ?? "");
    if (event.kind === "asked" && event.ref && (openItemIds.has(`question:${event.ref}`) || answered.has(event.ref))) continue;
    if (event.kind === "answered" && event.ref && here.has(event.ref) && !trouble) continue;
    rows.push({ ...event, trouble });
  }
  return rows;
}
