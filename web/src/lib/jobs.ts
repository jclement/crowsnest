// Jobs (DESIGN.md section 6, the Jobs rows of 10 and 12): the TypeScript mirror of the Go shapes
// in internal/jobs/types.go, and the pure helpers the Jobs view uses: board sections and their
// order, state labels and tones, and which one action fits a stuck job.
import type { ChipTone } from "../components/ui/Chip";
import type { AcceptState, BudgetView, Evidence, Receipt } from "./accept";
import type { SpendSummary, SpendTurn } from "./spend";
import { withoutVerdict } from "./protocol";

export type JobState = "queued" | "running" | "needs_you" | "blocked" | "in_review" | "done" | "failed" | "cancelled";

export type JobCause =
  | ""
  | "questions"
  | "dialog"
  | "unresponsive"
  | "permissions"
  | "limit"
  | "server_error"
  | "auth"
  | "silent"
  | "idle"
  | "exited"
  | "launch"
  | "config"
  | "approval"
  | "approval-tool"
  | "held"
  | "review"
  | "check"
  | "budget"
  | "spinning";

/** A job as GET /jobs and GET /jobs/{id} return it. */
export interface Job {
  id: string;
  title: string;
  brief_md: string;
  done_when: string;
  role: string;
  /** The project it belongs to; 0 is Unfiled (DESIGN.md 21.1). Optional in fixtures. */
  project_id?: number;
  dir: string;
  worktree_branch: string;
  work_dir: string;
  engine: string;
  model: string;
  parent_id?: string;
  state: JobState;
  stuck: boolean;
  cause: JobCause;
  cause_text: string;
  cause_detail: string;
  blocked_reason: string;
  waiting: boolean;
  progress: string;
  doing_now: string;
  last_tool: string;
  result_md: string;
  verified: string[];
  not_verified: string[];
  fail_reason: string;
  pane_id: string;
  agent_name: string;
  claude_session_id: string;
  created_at: string;
  started_at: string | null;
  settled_at: string | null;
  last_activity_at: string | null;
  nudges: number;
  restarts: number;
  retry_at: string | null;
  retry_count: number;
  open_questions: number;
  isolate: boolean;
  /** The agent runs in its project's Docker sandbox (DESIGN.md 25). */
  sandbox?: boolean;
  sandbox_name?: string;
  /** Who created it: "" the human, "agent" a job agent, "orchestrator" (R2-H1). Optional in fixtures. */
  origin?: string;
  /** What the job's agent has used (7.11); absent on a server that measures nothing. */
  spend?: SpendSummary;
  // Landing and review (DESIGN.md 6.7, 6.11). Optional in fixtures.
  base_branch?: string;
  walkthrough_md?: string;
  reviewer?: string;
  review_of?: string;
  review_round?: number;
  review_verdict?: "" | "approve" | "changes" | "error";
  review_md?: string;
  land_state?: "" | "merged" | "pr" | "discarded";
  land_detail?: string;
  landed_at?: string | null;
  torn_down_at?: string | null;
  land_request?: string;
  /** Why a land the human allowed did not happen ("Allowed, but not merged: …"); cleared by a new request or a land. */
  land_refused?: string;
  start_anyway?: boolean;
  // Acceptance, budgets and wake-ups (DESIGN.md 6.15 to 6.18). Optional in fixtures.
  accept_state?: AcceptState;
  accept_detail?: string;
  check_rounds?: number;
  no_commits_reason?: string;
  fix_of?: string;
  budget?: BudgetView;
  turns?: number;
  /** Who owns the wait, and what ends it, in words. */
  wait_owner?: string;
  wake?: string;
  wake_kind?: "" | "time" | "job" | "human";
  wake_at?: string | null;
  wake_job?: string;
  rechecks?: number;
  /** What the agent said when it last ended a turn. */
  last_message?: string;
  last_message_at?: string | null;
  /**
   * The human's request for changes on a finished job (R9-C1): "requested" while a fix job makes
   * them, "fix_failed" when it did not finish, "made" when it did; Land refuses all three until
   * the human accepts the changes or sets the request aside. fix_job is the fix job working now.
   */
  changes_state?: ChangesState;
  fix_job?: string;
  /** The job's holds, strongest first (DESIGN.md 6.20); the chip shows the first (R9-C10). */
  holds?: Hold[];
  /** What waits to be typed to the agent: findings, or the human's comments (R9-C3). */
  feedback?: WaitingFeedback[];
  /** Why it waits on you and what each choice does (internal/jobs/heldfor.go, j_114); absent when it does not. */
  held_for_you?: HeldFor | null;
}

/** Why a job waits on the human, and each choice with what it does (j_114). */
export interface HeldFor {
  why: string;
  choices: { label: string; does: string }[];
}

export type ChangesState = "" | "requested" | "fix_failed" | "made";

/** Hold kinds, strongest first (internal/jobs/holdset.go holdOrder). */
export type HoldKind = "approval" | "checking" | "reviewing" | "budget" | "check" | "review" | "approval_tool" | "questions" | "usage_limit";

export interface Hold {
  kind: HoldKind;
  lift: "human" | "crowsnest";
  why: string;
  since?: string;
  from?: string;
}

export interface WaitingFeedback {
  kind: "check" | "review" | "comments";
  count?: number;
  sending: boolean;
  since: string;
}

export interface JobEvent {
  id: number;
  at: string;
  kind: string;
  summary: string;
  detail?: Record<string, unknown>;
}

export interface JobQuestion {
  id: string;
  title: string;
  kind: string;
  status: string;
  urgency: string;
  wait: boolean;
  answer_value: unknown;
  answer_note: string;
  created_at: string;
  /** The choices (key and label), so an answer shows by its label. Empty for ack, manual, notice. */
  options: Array<{ key: string; label: string }>;
  /** The answer's journey to the agent (6.19). */
  receipt?: Receipt;
}

export interface JobDetail extends Job {
  timeline: JobEvent[];
  questions: JobQuestion[];
  /** The latest model calls, oldest first, for the Spend chart. */
  spend_turns?: SpendTurn[];
  /** crowsnest's latest check (6.15). */
  evidence?: Evidence;
}

/** The `job` SSE event's data. */
export interface JobEventData {
  id: string;
  state: JobState;
  stuck: boolean;
  cause: JobCause;
  title: string;
  change: string;
}

export interface CreateJobRequest {
  brief: string;
  dir?: string;
  role?: string;
  done_when?: string;
  engine?: string;
  model?: string;
  /** Uploads (a_…) given with the job: copied into its inbox and listed in its brief (8.6). */
  attachments?: string[];
  /** The project it is for (21.1); its defaults fill the fields left unset. */
  project_id?: number;
  /** With a project: "lead" (no directory; the project's lead holds it) or "job" (a job agent). */
  to?: "lead" | "job";
  /** false: no worktree of its own (+ Agent in a Space works in that Space's folder). */
  isolate?: boolean;
  /** "off": this job runs on the Mac even in a sandboxed project (the human's choice only). */
  sandbox?: "off";
  expected_sandbox?: boolean;
}

export interface RoleInfo {
  name: string;
  summary: string;
  custom: boolean;
}

export interface DirEntry {
  path: string;
  label: string;
  source: "remembered" | "workspace";
}

// ---- Labels --------------------------------------------------------------------------------

export const stateLabels: Record<JobState, string> = {
  queued: "Queued",
  running: "Running",
  needs_you: "Needs you",
  blocked: "Blocked",
  in_review: "In review",
  done: "Done",
  failed: "Failed",
  cancelled: "Cancelled",
};

/** The chip for a job: a stuck running job shows "Stuck" in warning colours. */
export function stateChip(job: Pick<Job, "state" | "stuck"> & { accept_state?: AcceptState }): { label: string; tone: ChipTone } {
  if (job.stuck && !isFinished(job.state)) return { label: "Stuck", tone: "warning" };
  if (job.state === "in_review" && job.accept_state === "checking") return { label: "Checking", tone: "accent" };
  const tones: Record<JobState, ChipTone> = {
    queued: "neutral",
    running: "accent",
    needs_you: "danger",
    blocked: "warning",
    in_review: "accent",
    done: "success",
    failed: "danger",
    cancelled: "neutral",
  };
  return { label: stateLabels[job.state], tone: tones[job.state] };
}

// ---- The one chip: what happens next, and who owns it ---------------------------------------

/** Who moves a job on from where it is (the chip's title says so in words). */
export type NextOwner = "you" | "agent" | "crowsnest" | "reviewer" | "nobody";

/** A job's one chip on a card (R8): what happens next, in words, its tone and who owns it. */
export interface NextStep {
  label: string;
  tone: ChipTone;
  owner: NextOwner;
}

const ownerWords: Record<NextOwner, string> = {
  you: "Waiting on you",
  agent: "The agent has it",
  crowsnest: "crowsnest has it",
  reviewer: "A reviewer has it",
  nobody: "Nothing left to do",
};

/** The chip's title: who owns the next step. */
export function nextOwnerText(owner: NextOwner): string {
  return ownerWords[owner];
}

/** The fields nextStep reads: the job's state and everything that qualifies it. */
export type NextStepInput = Pick<Job, "state" | "stuck" | "cause" | "cause_detail" | "worktree_branch"> &
  Partial<Pick<Job, "accept_state" | "land_state" | "torn_down_at" | "review_of" | "wake_kind" | "changes_state" | "fix_job" | "holds">>;

// The hold reasons a queued, held job carries (internal/jobs/holds.go and holdset.go).
const PAUSED_HOLD = "crowsnest's automation is paused";
const LIMIT_HOLD = "usage limit: ";
const CEILING_HOLD = "spend ceiling: ";
const LOAD_HOLD = "waiting:";
const HUMAN_HOLD = "held: ";

/**
 * The one chip a job card shows (R8: "one chip that says what happens next and who owns it"),
 * derived from the job's state, cause, crowsnest's acceptance check, its landing and its wait.
 * The job's detail keeps the full facts (state, the acceptance chip, the cause in words); a card
 * needs only this. Every combination the API can produce maps to a label (lib/jobs.test.ts walks
 * them all).
 */
export function nextStep(job: NextStepInput): NextStep {
  switch (job.state) {
    case "cancelled":
      return { label: "Cancelled", tone: "neutral", owner: "nobody" };
    case "failed":
      return { label: "Failed", tone: "danger", owner: "you" };
    case "done":
      return finishedStep(job);
  }
  // A live job's strongest hold decides what happens next before anything its state says (R9-C10):
  // a blocked job whose timer is due still waits for the usage limit to reset, a running job
  // whose tool call waits for approval waits on you.
  const strongest = job.holds?.[0];
  const held = strongest ? holdStep(job, strongest.kind) : null;
  if (held) return held;
  switch (job.state) {
    case "queued":
      return queuedStep(job);
    case "in_review":
      return job.accept_state === "checking" ? { label: "Checking", tone: "accent", owner: "crowsnest" } : { label: "In review", tone: "accent", owner: "reviewer" };
    case "needs_you":
      return needsYouStep(job);
    case "blocked":
      if (job.wake_kind === "human") return { label: "Waiting on you", tone: "danger", owner: "you" };
      if (job.wake_kind === "job") return { label: "Waiting on a job", tone: "warning", owner: "agent" };
      if (job.wake_kind === "time") return { label: "Waiting", tone: "neutral", owner: "crowsnest" };
      return { label: "Blocked", tone: "warning", owner: "agent" };
    case "running":
      return runningStep(job);
  }
}

/** The chip a live job's strongest hold gives (the holds are internal/jobs/holdset.go's, in its order). */
export function holdStep(job: NextStepInput, kind: HoldKind): NextStep {
  switch (kind) {
    case "approval":
      return { label: "Approve to start", tone: "danger", owner: "you" };
    case "checking":
      return { label: "Checking", tone: "accent", owner: "crowsnest" };
    case "reviewing":
      return { label: "In review", tone: "accent", owner: "reviewer" };
    case "budget":
      return { label: "Held: budget", tone: "danger", owner: "you" };
    case "check":
      return { label: "Check failed", tone: "danger", owner: "you" };
    case "review":
      return job.worktree_branch && !job.review_of ? { label: "Review objects", tone: "danger", owner: "you" } : { label: "Waiting on you", tone: "danger", owner: "you" };
    case "approval_tool":
    case "questions":
      return { label: "Waiting on you", tone: "danger", owner: "you" };
    case "usage_limit":
      return { label: "Held: usage limit", tone: "neutral", owner: "crowsnest" };
  }
}

function finishedStep(job: NextStepInput): NextStep {
  if (job.land_state === "merged") return { label: "Merged", tone: "success", owner: "nobody" };
  if (job.land_state === "pr") return { label: "PR open", tone: "success", owner: "nobody" };
  if (job.land_state === "discarded") return job.accept_state === "no_changes" ? { label: "Closed", tone: "neutral", owner: "nobody" } : { label: "Discarded", tone: "neutral", owner: "nobody" };
  if (!job.worktree_branch || job.review_of || job.torn_down_at) return { label: "Done", tone: "success", owner: "nobody" };
  // No code changes (j_114): a result to read, not a merge request.
  if (job.accept_state === "no_changes") return { label: "Done: no code changes", tone: "success", owner: "nobody" };
  // The human's request for changes holds it from landing (R9-C1), whatever its old evidence says.
  if (job.changes_state === "requested") return { label: "Changes requested", tone: "warning", owner: "agent" };
  if (job.changes_state === "fix_failed") return { label: "Fix failed", tone: "danger", owner: "you" };
  if (job.changes_state === "made" && (!job.accept_state || job.accept_state === "accepted" || job.accept_state === "unverified"))
    return { label: "Review the changes", tone: "warning", owner: "you" };
  switch (job.accept_state) {
    case "needs_rebase":
      return { label: "Needs rebase", tone: "warning", owner: "you" };
    case "stale":
      return { label: "Re-check to land", tone: "warning", owner: "you" };
    case "failed":
      return { label: "Check failed", tone: "danger", owner: "you" };
    case "checking":
      return { label: "Checking", tone: "accent", owner: "crowsnest" };
    case "unverified":
      // The project has no check: say so on the chip itself (R10 Opus F15).
      return { label: "Ready to land (not checked)", tone: "warning", owner: "you" };
    default:
      return { label: "Ready to land", tone: "success", owner: "you" };
  }
}

function queuedStep(job: NextStepInput): NextStep {
  if (job.cause === "approval") return { label: "Approve to start", tone: "danger", owner: "you" };
  if (job.cause !== "held") return { label: "Queued", tone: "neutral", owner: "crowsnest" };
  const why = job.cause_detail;
  if (why.startsWith(PAUSED_HOLD)) return { label: "Held: paused", tone: "neutral", owner: "you" };
  if (why.startsWith(LIMIT_HOLD)) return { label: "Held: usage limit", tone: "neutral", owner: "crowsnest" };
  if (why.startsWith(CEILING_HOLD)) return { label: "Held: spend ceiling", tone: "warning", owner: "you" };
  if (why.startsWith(LOAD_HOLD)) return { label: "Held: machine busy", tone: "neutral", owner: "crowsnest" };
  if (why.startsWith(HUMAN_HOLD)) return { label: "Held for you", tone: "danger", owner: "you" };
  return { label: "Waiting for a slot", tone: "neutral", owner: "crowsnest" };
}

function needsYouStep(job: NextStepInput): NextStep {
  switch (job.cause) {
    case "budget":
      return { label: "Held: budget", tone: "danger", owner: "you" };
    case "check":
      return { label: "Check failed", tone: "danger", owner: "you" };
    case "review":
      return job.worktree_branch && !job.review_of ? { label: "Review objects", tone: "danger", owner: "you" } : { label: "Waiting on you", tone: "danger", owner: "you" };
    default:
      return { label: "Waiting on you", tone: "danger", owner: "you" };
  }
}

function runningStep(job: NextStepInput): NextStep {
  if (job.cause === "approval-tool" || job.cause === "approval" || job.cause === "questions" || job.cause === "dialog") return { label: "Waiting on you", tone: "danger", owner: "you" };
  if (job.stuck) {
    switch (job.cause) {
      case "limit":
        return /usage limit/.test(job.cause_detail) ? { label: "Held: usage limit", tone: "neutral", owner: "crowsnest" } : { label: "Retrying", tone: "warning", owner: "crowsnest" };
      case "server_error":
      case "exited":
        return { label: "Retrying", tone: "warning", owner: "crowsnest" };
      case "budget":
        return { label: "Held: budget", tone: "danger", owner: "you" };
      case "auth":
      case "config":
      case "launch":
      case "permissions":
        return { label: "Waiting on you", tone: "danger", owner: "you" };
      default:
        return { label: "Stuck", tone: "warning", owner: "crowsnest" };
    }
  }
  if (job.accept_state === "failed") return { label: "Fixing check", tone: "warning", owner: "agent" };
  if (job.accept_state === "checking") return { label: "Checking", tone: "accent", owner: "crowsnest" };
  return { label: "Running", tone: "accent", owner: "agent" };
}

export function isFinished(state: JobState): boolean {
  return state === "done" || state === "failed" || state === "cancelled";
}

// ---- The board -----------------------------------------------------------------------------

export type BoardSection = "attention" | "running" | "today" | "older";

export const sectionLabels: Record<BoardSection, string> = {
  attention: "Needs you or stuck",
  running: "In progress",
  today: "Finished today",
  older: "Older",
};

/** Which section of the board a job sits in (DESIGN.md 12: needs-you and stuck first, then
 * running, then finished today; older finished ones behind a toggle). */
export function sectionOf(job: Job, now: Date = new Date()): BoardSection {
  if (isFinished(job.state)) {
    const settled = new Date(job.settled_at ?? job.created_at);
    return sameDay(settled, now) ? "today" : "older";
  }
  // A job an agent asked for that waits on the human's approval needs them as much as needs_you.
  if (job.state === "needs_you" || job.stuck || job.cause === "approval" || (job.state === "blocked" && job.wake_kind === "human")) return "attention";
  return "running";
}

function sameDay(a: Date, b: Date): boolean {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
}

/** Groups and orders the board. The order inside a section never follows activity: a tool call
 * moved a running job to the top, and with two agents working the rows swapped under the human's
 * finger. Attention: needs-you before stuck, then oldest created first; running: newest created
 * first; finished: newest settled first. Ties fall to the id, so equal times keep one order too.
 * A job moves section when its state changes, and only then. */
export function boardSections(jobs: Job[], now: Date = new Date()): Record<BoardSection, Job[]> {
  const sections: Record<BoardSection, Job[]> = { attention: [], running: [], today: [], older: [] };
  for (const job of jobs) sections[sectionOf(job, now)].push(job);
  const time = (iso: string | null | undefined) => (iso ? Date.parse(iso) : 0);
  const byId = (a: Job, b: Job) => jobNumber(a.id) - jobNumber(b.id);
  sections.attention.sort((a, b) => {
    if ((a.state === "needs_you") !== (b.state === "needs_you")) return a.state === "needs_you" ? -1 : 1;
    return time(a.created_at) - time(b.created_at) || byId(a, b);
  });
  sections.running.sort((a, b) => time(b.created_at) - time(a.created_at) || byId(b, a));
  const settled = (a: Job, b: Job) => time(b.settled_at ?? b.created_at) - time(a.settled_at ?? a.created_at) || byId(b, a);
  sections.today.sort(settled);
  sections.older.sort(settled);
  return sections;
}

/** j_12 → 12, for a tie-break that orders j_9 before j_10. */
function jobNumber(id: string): number {
  return Number(id.replace(/^j_/, "")) || 0;
}

// ---- Stuck: the one action that fits ---------------------------------------------------------

export type JobAction = "terminal" | "retry" | "nudge" | "inbox" | "resume" | "start" | "review" | "recheck" | "budget";

/** The one action that fits why a job is stuck or needs Jeff, or null when none is needed. */
export function actionFor(job: Pick<Job, "state" | "stuck" | "cause">): JobAction | null {
  if (isFinished(job.state)) return null;
  switch (job.cause) {
    case "dialog":
    case "auth":
    case "config":
    case "launch":
    case "silent":
    case "spinning":
      return "terminal";
    case "limit":
    case "server_error":
      return "retry";
    case "unresponsive":
    case "idle":
    case "permissions":
      return "nudge";
    case "questions":
    case "approval":
    case "approval-tool":
      return "inbox";
    case "exited":
      return "resume";
    case "held":
      return "start";
    case "review":
      return "review";
    case "check":
      return "recheck";
    case "budget":
      return "budget";
    default:
      return null;
  }
}

/** The manual section that explains a job's cause (the "?" on its stuck or needs-you banner). */
export function causeHelpTopic(cause: string | undefined): string {
  switch (cause) {
    case "held":
      return "concepts/jobs#held";
    case "budget":
      return "concepts/budgets-limits-pause#budget-states";
    case "check":
      return "concepts/acceptance#what-happens-at-done";
    case "review":
      return "concepts/acceptance#the-review-gate";
    case "questions":
    case "approval":
    case "approval-tool":
    case "dialog":
      return "concepts/questions-approvals-dialogs";
    default:
      return "concepts/supervisor#stuck-causes";
  }
}

export const actionLabels: Record<JobAction, string> = {
  terminal: "Open terminal",
  retry: "Retry now",
  nudge: "Nudge",
  inbox: "Answer in Inbox",
  resume: "Restart agent",
  start: "Start anyway",
  review: "Open the review",
  recheck: "Run the check again",
  budget: "Decide on the budget",
};

/** "Retry in 4 min" for a scheduled retry, or "" when none is due. */
export function retryLabel(job: Pick<Job, "retry_at" | "stuck">, now: number = Date.now()): string {
  if (!job.stuck || !job.retry_at) return "";
  const seconds = Math.round((Date.parse(job.retry_at) - now) / 1000);
  if (seconds <= 0) return "Retrying now";
  if (seconds < 60) return `Retry in ${seconds} s`;
  if (seconds < 3600) return `Retry in ${Math.round(seconds / 60)} min`;
  return `Retry in ${Math.round(seconds / 3600)} h`;
}

/** The answer of a job question in words. */
/**
 * A settled question of a job in a few words, worded as the Inbox words it (lib/questions.ts):
 * the chosen options by label, the note after them; a manual answer is its note.
 */
export function jobAnswerText(question: JobQuestion): string {
  switch (question.status) {
    case "answered":
      break;
    case "expired":
      return "expired with no answer";
    default:
      return question.status;
  }
  if (question.kind === "manual") return question.answer_note;
  const keys = Array.isArray(question.answer_value) ? question.answer_value.map(String) : question.answer_value ? [String(question.answer_value)] : [];
  const fixed: Record<string, string> = { ack: "Acknowledged", notice: "Dismissed" };
  const value = fixed[question.kind] ?? keys.map((key) => question.options?.find((option) => option.key === key)?.label ?? key).join(", ");
  return question.answer_note ? `${value} (note: ${question.answer_note})` : value;
}

/** What cancelling does, for its confirmation: a queued job has no agent to stop (R12 Opus F1). */
export function cancelEffect(job: Pick<Job, "state" | "pane_id">): string {
  return job.state === "queued" && !job.pane_id ? "It has not started; it leaves the queue." : "Esc is sent to the agent; its pane stays open.";
}

/** A card's second line: why it is stuck, else what it is doing, else how it ended. */
export function cardLine(job: Job): string {
  if (job.state === "failed") return job.fail_reason;
  if (job.state === "done" && job.land_state) return landedLine(job.land_state, job.land_detail);
  if (job.state === "done") return firstLine(withoutVerdict(job.result_md));
  if (job.state === "in_review" && job.accept_state === "checking") return job.accept_detail || "crowsnest is running the check";
  if (job.state === "in_review") return `In review, round ${job.review_round ?? 1}`;
  if (job.state === "blocked") return `Blocked: ${job.blocked_reason}${job.wake ? ` (${job.wake})` : ""}`;
  if ((job.stuck || job.state === "needs_you" || job.cause === "approval" || job.cause === "held") && job.cause_text)
    return job.cause_text + (job.cause_detail ? `: ${job.cause_detail}` : "");
  return job.doing_now;
}

function firstLine(markdown: string): string {
  return markdown.split("\n").find((line) => line.trim())?.replace(/^[#>*\-\s]+/, "") ?? "";
}

// ---- Ownership (DESIGN.md 22.4) ------------------------------------------------------------

/** One link of a job's chain of ownership. */
export interface ChainLink {
  label: string;
  /** The job this link is, when it is one (it opens on a click). */
  jobId?: string;
}

/**
 * Who a job answers to, from the human down (R4 Fable 1.7: "you → lead Crowsnest → builder j_12"):
 * the human, then the standing agent that owns the project (its lead) or the orchestrator, then
 * each ancestor job, then this one. `projectName` names the job's project (none: unfiled work).
 */
export function ownershipChain(job: Job, all: Job[], projectName?: string): ChainLink[] {
  const ancestors: Job[] = [];
  const byId = new Map(all.map((entry) => [entry.id, entry]));
  let parent = job.parent_id ? byId.get(job.parent_id) : undefined;
  while (parent && ancestors.length < 8 && !ancestors.includes(parent)) {
    ancestors.unshift(parent);
    parent = parent.parent_id ? byId.get(parent.parent_id) : undefined;
  }
  const owner = projectName ? `lead ${projectName}` : "orchestrator";
  const chain: ChainLink[] = [{ label: "you" }, { label: owner }];
  for (const ancestor of [...ancestors, job]) chain.push({ label: `${ancestor.role} ${ancestor.id}`, jobId: ancestor.id });
  return chain;
}

/** The jobs a job delegated, oldest first. */
export function childrenOf(job: Job, all: Job[]): Job[] {
  return all.filter((entry) => entry.parent_id === job.id).sort((a, b) => a.created_at.localeCompare(b.created_at));
}

/** A landed job's state in words. */
export function landedWord(state: string): string {
  switch (state) {
    case "merged":
      return "Merged";
    case "pr":
      return "Pull request";
    case "discarded":
      return "Discarded";
    default:
      return state;
  }
}

/**
 * A landed job in one line, without saying it twice (R11 Fable polish: "Merged: Merged into
 * main"): the server's detail when it already starts with the word, else "<Word>: <detail>".
 */
export function landedLine(state: string, detail?: string): string {
  const word = landedWord(state);
  if (!detail) return word;
  return detail.toLowerCase().startsWith(word.toLowerCase()) ? detail : `${word}: ${detail}`;
}

/** True when the job has a worktree whose Review tab is worth showing. */
export function hasReview(job: Pick<Job, "worktree_branch" | "review_of">): boolean {
  return !!job.worktree_branch && !job.review_of;
}

/**
 * A job that ended without a result (failed or cancelled) whose agent, worktree and branch are
 * still there: crowsnest never removes unfinished work, so it waits for the human's Discard.
 */
export function keepsUnfinishedWork(job: Pick<Job, "state" | "worktree_branch" | "review_of" | "land_state" | "torn_down_at">): boolean {
  return (job.state === "failed" || job.state === "cancelled") && hasReview(job) && !job.land_state && !job.torn_down_at;
}

/**
 * True when an agent's last message asks something in prose (a question mark ends its last
 * sentence, or a line near its end): a stuck job that did this "said why", so the answer is a
 * reply from the human, not another nudge (R10 Fable F2, Opus F3).
 */
export function askedInProse(message: string | undefined): boolean {
  if (!message) return false;
  const tail = message.trim().slice(-400);
  return tail.endsWith("?") || tail.split("\n").some((line) => /\?\s*$/.test(line.trim()) && line.trim().length > 8);
}

/** True when a finished job's worktree still waits to be landed or discarded. */
export function readyToLand(job: Pick<Job, "worktree_branch" | "review_of" | "state" | "land_state" | "torn_down_at" | "cause" | "changes_state" | "accept_state">): boolean {
  // Requested changes hold it from landing until the human accepts them (R9-C1); a job with no
  // code changes has nothing to land (j_114).
  if (!hasReview(job) || job.torn_down_at || job.land_state || job.changes_state || job.accept_state === "no_changes") return false;
  return job.state === "done" || (job.state === "needs_you" && job.cause === "review");
}

// ---- Names ---------------------------------------------------------------------------------

/**
 * What a person calls the agent in a pane, outside Agents and the Terminal (R11 Opus F-new 2,
 * Fable F9): a job's worker is its job's id ("j_14"), never its pane's name ("job-14"); a standing
 * agent keeps its name (the orchestrator, a lead). `jobId` is the job the pane holds, when known.
 */
export function agentLabel(name: string | undefined, jobId?: string): string {
  if (jobId && (!name || /^job-/.test(name))) return jobId;
  const numbered = name?.match(/^job-(\d+)$/);
  if (numbered) return `j_${numbered[1]}`;
  if (!name || /^job-/.test(name)) return "the agent";
  return name;
}

/** "Waits on its agent: …" when a job waits on its own agent, never "Waits on job-7" on job j_7. */
export function waitOwnerText(job: Pick<Job, "id" | "agent_name"> & { wait_owner?: string }): string {
  const owner = job.wait_owner ?? "";
  if (!owner) return "";
  if (owner === job.agent_name || /^job-/.test(owner)) return owner === job.agent_name ? "its agent" : agentLabel(owner);
  return owner;
}

/** Who a queued job waits for, in words (R11 Opus F-new 5): "Waits for Mobile's lead: it takes the job when it is free". */
export function queuedFor(job: Job, projectName?: string): string {
  const owner = job.wait_owner === "the project's lead" && projectName ? `${projectName}'s lead` : job.wait_owner;
  return `Waits for ${owner}: ${job.wake}`;
}
