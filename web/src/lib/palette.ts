// The command palette's model (DESIGN.md 12, "Command palette"): what it offers, as plain data,
// and how a query ranks it. Nothing here touches React, the network or the router: items carry a
// PaletteCommand (a description of what to do) and components/palette/run.ts carries it out. That
// keeps item building, ranking, the "Give job" rules and the recents list testable on their own.
//
// Sources are the queries the app already keeps live through the event stream (jobs, open
// questions, the fleet, the orchestrator's status), so the palette never asks the server to search.
import { requester, riskLabels, type Approval } from "./approvals";
import { approvalLabel, isBlocking, itemLink, kindLabel, labelOf, labelWords, whereLine, type AttentionItem } from "./attention";
import { chipText } from "./spend";
import { countParts } from "./counts";
import { fuzzyMatch, PERFECT_CHAR_SCORE, queryTokens } from "./fuzzy";
import { relaunchConfirmations } from "./conversation";
import { cwdTail, cleanTitle } from "./fleet";
import { cancelEffect, cardLine, isFinished, nextStep, stateLabels, type Job } from "./jobs";
import { kindLabels, type Question } from "./questions";
import type { Page } from "./pages";
import { leadAgentName, leadChip, leadRunning, type ProjectView } from "./projects";
import type { SearchHit } from "./manual";
import { settingsGroups, settingsKeywords, type SettingsSectionId } from "./settingsSections";
import type { ThemeChoice } from "./theme";
import type { AgentStatus, Fleet } from "./types";
import { paneTarget, tabAgent } from "./spaceTree";
import { shortTitle } from "./shellTree";
import { tabName } from "./tabNames";
import type { ChipTone } from "../components/ui/Chip";

// ---- Commands -------------------------------------------------------------------------------

export type ViewPath = "/" | "/home" | "/jobs" | "/projects" | "/inbox" | "/decide" | "/agents" | "/terminal" | "/system" | "/settings" | "/help" | "/diff" | "/pages";
/** The sheets the palette (and the manual's "open" buttons) can open. */
/** Where a palette row can go: a view, or one thing's page. */
export type NavigateTo = ViewPath | `/projects/${string}` | `/jobs/${string}` | `/spaces/${string}` | `/help/${string}` | `/pages/${string}`;

export const PALETTE_SHEETS = ["appearance", "journal", "notifications", "shortcuts", "voice", "schedule", "spend", "instructions", "settings", "digests", "worktrees", "limits", "pause"] as const;
export type PaletteSheet = (typeof PALETTE_SHEETS)[number];

/** What running an item does. components/palette/run.ts is the one place that does it. */
export type PaletteCommand =
  | { kind: "navigate"; to: NavigateTo; search?: Record<string, string>; hash?: string }
  /** A job for a project's lead (to: "lead"). */
  | { kind: "projectJob"; projectId: number; name: string; text: string }
  | { kind: "leadAction"; slug: string; name: string; action: "start" | "stop" }
  | { kind: "giveJob"; brief: string; open: boolean }
  /** The full form with the text in it, for a project when one was named. Nothing is given yet. */
  | { kind: "jobForm"; brief: string; project?: string }
  | { kind: "ask"; text: string; open?: boolean }
  | { kind: "jobAction"; id: string; action: "nudge" | "resume" | "cancel" }
  | { kind: "snooze"; id: string; title: string }
  /** Allow once or deny a pending tool call (R10 O-F10). Only a low-risk one is allowed here. */
  | { kind: "decide"; approvalId: string; decision: "allow" | "deny"; label: string }
  /** Do not disturb until an ISO time; "" turns it off. */
  | { kind: "dnd"; until: string; label: string }
  | { kind: "jobMessage"; id: string; text: string }
  | { kind: "answer"; questionId: string; value?: string; label: string }
  | { kind: "poke" }
  | { kind: "compact" }
  | { kind: "resume" }
  | { kind: "digestNow" }
  | { kind: "relaunch"; action: "restart" | "new" }
  | { kind: "pushTest" }
  | { kind: "connect" }
  | { kind: "checkUpdates" }
  | { kind: "theme"; choice: ThemeChoice }
  /** Switch to a named theme (src/themes); "next" cycles. */
  | { kind: "themeName"; id: string | "next" }
  | { kind: "signOut" }
  | { kind: "sheet"; sheet: PaletteSheet }
  | { kind: "speak"; on: boolean }
  /** Not an effect: the palette asks first, then runs `command`. */
  | { kind: "confirm"; confirm: ConfirmSpec }
  /** Not an effect: the palette asks for a line of text, then runs `command` with it. */
  | { kind: "input"; input: InputSpec };

export interface ConfirmSpec {
  title: string;
  body: string;
  confirmLabel: string;
  cancelLabel: string;
  command: PaletteCommand;
}

export interface InputSpec {
  title: string;
  placeholder: string;
  /** The command the typed text completes. */
  target: { kind: "jobMessage"; id: string } | { kind: "projectJob"; projectId: number; name: string };
}

/** The command an input level runs with the text that was typed. */
export function completeInput(input: InputSpec, text: string): PaletteCommand {
  if (input.target.kind === "projectJob") return { kind: "projectJob", projectId: input.target.projectId, name: input.target.name, text };
  return { kind: "jobMessage", id: input.target.id, text };
}

// ---- Items ----------------------------------------------------------------------------------

export type PaletteGroupId = "verbs" | "recent" | "do" | "needs" | "jobs" | "projects" | "pages" | "navigate" | "agents" | "actions" | "manual";

export const groupLabels: Record<PaletteGroupId, string> = {
  verbs: "Do it",
  recent: "Recent",
  do: "Do",
  needs: "Needs you",
  jobs: "Jobs",
  projects: "Projects",
  pages: "Pages",
  navigate: "Go to",
  agents: "Agents and panes",
  actions: "Actions",
  manual: "Manual",
};

/** Icons by name, so this file stays free of React; the component maps them to lucide icons. */
export type PaletteIcon =
  | "now"
  | "jobs"
  | "pages"
  | "chat"
  | "inbox"
  | "fleet"
  | "terminal"
  | "send"
  | "form"
  | "job"
  | "question"
  | "dialog"
  | "approval"
  | "agent"
  | "pane"
  | "poke"
  | "restart"
  | "new"
  | "bell"
  | "journal"
  | "schedule"
  | "spend"
  | "compact"
  | "keyboard"
  | "theme-system"
  | "theme-light"
  | "theme-dark"
  | "palette-theme"
  | "signout"
  | "speak"
  | "voice"
  | "project"
  | "instructions"
  | "pause"
  | "digest"
  | "worktrees"
  | "system"
  | "settings"
  | "help";

/** A secondary action of an item: reached with → (or the row's chevron), or ⌘Enter for the first. */
export interface PaletteAction {
  id: string;
  label: string;
  command: PaletteCommand;
  danger?: boolean;
  /** Other words that find it among the actions ("message" finds Reply). */
  keywords?: string[];
}

export interface PaletteItem {
  /** Stable across refetches: the selection and the recents list follow it. */
  id: string;
  group: PaletteGroupId;
  title: string;
  subtitle?: string;
  /** Searched but not shown: ids, states, agents, directories. */
  keywords?: string[];
  icon: PaletteIcon;
  chip?: { label: string; tone: ChipTone };
  status?: AgentStatus;
  /** Enter. */
  command: PaletteCommand;
  /** A word for what Enter does ("Open", "Give"), shown on the selected row. */
  verb: string;
  actions?: PaletteAction[];
  /** ⌘Enter (Ctrl+Enter): the obvious second thing. Without one, ⌘Enter opens the actions. */
  alt?: PaletteAction;
}

export interface PaletteSources {
  jobs?: Job[];
  /**
   * The attention queue's unsnoozed items, in the server's order (DESIGN.md 22): the "Needs you"
   * group is exactly what the badge counts.
   */
  attention?: AttentionItem[];
  fleet?: Fleet;
  /** The orchestrator's model, for its tab's badge. */
  orchestratorModel?: string;
  /** The names given to agents (DESIGN.md 12.13): an agent is found and shown by its name. */
  agentNames?: Record<string, string>;
  /** There is an orchestrator to poke, restart or start afresh (it is not disabled). */
  orchestrator: boolean;
  /** Login is on, so Sign out means something. */
  auth: boolean;
  theme: ThemeChoice;
  /** The named theme in use (src/themes), and the themes to offer. */
  themeName?: string;
  themes?: Array<{ id: string; name: string; description: string }>;
  /** Speak mode, when the voice build that owns it is present: null leaves the action out. */
  speak: { on: boolean } | null;
  /** A voice settings sheet exists to open. */
  connect?: boolean;
  voiceSettings: boolean;
  /** The projects (archived ones are left out of the palette). */
  projects?: ProjectView[];
  /** What agents published, newest first. */
  pages?: Page[];
  /** Whether the automation is paused (DESIGN.md 6.13): Pause or Resume is offered. */
  paused?: boolean;
  /** Do not disturb is on (DESIGN.md 6.14): its switch is offered either way (R10 O-F10). */
  dnd?: boolean;
  /** Now, for the Do not disturb times; tests pass a fixed one. */
  now?: Date;
}

const views: Array<{ to: ViewPath; label: string; icon: PaletteIcon; keywords: string[]; key: string; search?: Record<string, string> }> = [
  // The orchestrator's page, Home (DESIGN.md 12.13): its chat is the old Chat view.
  { to: "/home", label: "Orchestrator", icon: "chat", keywords: ["home", "chat", "conversation", "orchestrator"], key: "h" },
  { to: "/jobs", label: "Jobs", icon: "jobs", keywords: ["board"], key: "j" },
  { to: "/projects", label: "Projects", icon: "project", keywords: ["leads", "repos", "directories"], key: "p" },
  { to: "/inbox", label: "Needs you", icon: "inbox", keywords: ["inbox", "questions", "dialogs", "answer", "attention"], key: "i" },
  { to: "/pages", label: "Pages", icon: "pages", keywords: ["published", "reports", "documents", "mock-ups", "read"], key: "r" },
  // herdr's own TUI for the whole session; Projects is the Space tree (DESIGN.md 12.12).
  { to: "/agents", search: { session: "true" }, label: "Session terminal", icon: "fleet", keywords: ["agents", "fleet", "terminal", "workspaces", "panes", "herdr", "tui", "session"], key: "a" },
  // A plain shell on this machine (More → Terminal), not an agent's pane.
  { to: "/terminal", label: "Terminal", icon: "terminal", keywords: ["shell", "bash", "zsh", "console", "command line", "home"], key: "t" },
  { to: "/help", label: "Help", icon: "help", keywords: ["manual", "docs", "documentation", "guide", "how", "concepts"], key: "m" },
  // R10 F-F8: Settings is a view with a g key, under More and on the rail, not only in the account menu.
  { to: "/settings", label: "Settings", icon: "settings", keywords: ["preferences", "model", "poke", "engine", "permission", "configuration"], key: "s" },
];

const sectionsWithOwnRow = new Set<SettingsSectionId>(["appearance", "notifications", "instructions", "voice"]);

/** Do not disturb from the palette (R10 O-F10): off when on; for an hour or until 8:00 when off. */
function dndItems(sources: PaletteSources): PaletteItem[] {
  const base = { group: "actions" as const, icon: "bell" as const, verb: "Run", keywords: ["dnd", "quiet", "mute", "notifications", "do not disturb"] };
  if (sources.dnd) return [{ ...base, id: "dnd:off", title: "Do not disturb: turn off", command: { kind: "dnd", until: "", label: "Do not disturb is off" } }];
  const now = sources.now ?? new Date();
  const hour = new Date(now.getTime() + 3_600_000);
  const morning = new Date(now);
  morning.setHours(8, 0, 0, 0);
  if (morning <= now) morning.setDate(morning.getDate() + 1);
  return [
    { ...base, id: "dnd:hour", title: "Do not disturb for an hour", command: { kind: "dnd", until: hour.toISOString(), label: "Do not disturb for an hour" } },
    { ...base, id: "dnd:morning", title: "Do not disturb until 8:00", command: { kind: "dnd", until: morning.toISOString(), label: "Do not disturb until 8:00" } },
  ];
}

/** The g-sequence for each view (g j, g c, …), for the shortcuts sheet and lib/hotkeys.ts. */
export const viewKeys: Array<{ key: string; to: ViewPath; label: string; search?: Record<string, string> }> = views.map(({ key, to, label, search }) => ({ key, to, label, search }));

const themeLabels: Record<ThemeChoice, string> = { system: "System", light: "Light", dark: "Dark" };

/** The wording JobDetail's cancel asks with, so cancelling from the palette asks the same. */
export function cancelConfirmation(job: Pick<Job, "id" | "state" | "pane_id">): ConfirmSpec {
  const { id } = job;
  return {
    title: `Cancel ${id}?`,
    body: cancelEffect(job),
    confirmLabel: "Cancel the job",
    cancelLabel: "Keep it",
    command: { kind: "jobAction", id, action: "cancel" },
  };
}

function relaunch(action: "restart" | "new"): PaletteCommand {
  const words = relaunchConfirmations[action];
  return {
    kind: "confirm",
    confirm: { title: words.title, body: words.body, confirmLabel: words.button, cancelLabel: "Cancel", command: { kind: "relaunch", action } },
  };
}

function jobItem(job: Job): PaletteItem {
  const open: PaletteCommand = { kind: "navigate", to: "/jobs", search: { job: job.id } };
  const actions: PaletteAction[] = [{ id: "open", label: "Open job", command: open }];
  if (!isFinished(job.state)) {
    if (job.stuck) actions.push({ id: "resume", label: "Get it moving (retry, restart or nudge)", command: { kind: "jobAction", id: job.id, action: "resume" } });
    actions.push({ id: "nudge", label: "Nudge", command: { kind: "jobAction", id: job.id, action: "nudge" } });
    if (job.pane_id) {
      actions.push({
        id: "message",
        label: "Reply to its agent…",
        keywords: ["message", "send", "tell"],
        command: { kind: "input", input: { title: `Reply to ${job.id}`, placeholder: "What should the agent hear?", target: { kind: "jobMessage", id: job.id } } },
      });
    }
    actions.push({ id: "cancel", label: "Cancel job…", danger: true, command: { kind: "confirm", confirm: cancelConfirmation(job) } });
  }
  if (readyToLand(job)) {
    // Not from here (R12-C1): a merge is confirmed beside the commit, the check and the files it
    // merges, and only the Review tab's Land card shows them and pins that commit.
    actions.push({ id: "merge", label: "Review and merge…", command: { kind: "navigate", to: "/jobs", search: { job: job.id, tab: "review" } } });
  }
  return {
    id: `job:${job.id}`,
    group: "jobs",
    title: job.title || job.id,
    subtitle: [job.id, chipText(job.spend)?.text ?? "", cardLine(job)].filter(Boolean).join(" · "),
    keywords: [job.id, stateLabels[job.state], job.agent_name, job.dir, job.work_dir, job.role, job.engine, job.stuck ? "stuck" : ""].filter(Boolean),
    icon: "job",
    chip: nextStep(job),
    command: open,
    verb: "Open",
    actions,
  };
}

function questionItem(question: Question, where?: AttentionItem): PaletteItem {
  const open: PaletteCommand = { kind: "navigate", to: "/inbox", search: { q: question.id } };
  const actions: PaletteAction[] = [{ id: "open", label: "Open in Inbox", command: open }];
  if ((question.kind === "confirm" || question.kind === "choice") && !question.multi) {
    for (const option of question.options) {
      const recommended = question.recommend === option.key ? " (recommended)" : "";
      actions.push({
        id: `answer:${option.key}`,
        label: `Answer: ${option.label}${recommended}`,
        command: { kind: "answer", questionId: question.id, value: option.key, label: option.label },
      });
    }
  } else if (question.kind === "ack") {
    actions.push({ id: "answer:ack", label: "Acknowledge", command: { kind: "answer", questionId: question.id, label: "Acknowledged" } });
  } else if (question.kind === "notice") {
    actions.push({ id: "answer:dismiss", label: "Dismiss", command: { kind: "answer", questionId: question.id, label: "Dismissed" } });
  }
  if (where) actions.push(snoozeAction(where));
  return {
    id: `q:${question.id}`,
    group: "needs",
    title: question.title,
    subtitle: [where ? whereLine(where) : "", question.id, kindLabels[question.kind]].filter(Boolean).join(" · "),
    keywords: [question.id, question.kind, question.urgency, question.job_id ?? "", "question"].filter(Boolean),
    icon: "question",
    chip: question.urgency === "blocking" ? { label: "Blocking", tone: "danger" } : question.multi ? { label: "Pick several", tone: "neutral" } : undefined,
    command: open,
    verb: "Open",
    actions,
  };
}

/** A pending approval: opened in the Inbox, where its card answers it (the palette allows nothing
 * itself: a dangerous call needs the card's second confirmation). */
function approvalItem(approval: Approval, where?: AttentionItem): PaletteItem {
  const open: PaletteCommand = { kind: "navigate", to: "/inbox", search: { q: `approval:${approval.id}` } };
  return {
    id: `approval:${approval.id}`,
    group: "needs",
    title: approval.summary,
    // The queue's label as the chip, the risk in words beside the job (R11 Opus F-new 1, Fable polish:
    // the palette was a third vocabulary); the job's id, never its pane's name (F-new 2).
    subtitle: [where ? whereLine(where) : requester(approval), approval.risk !== "dangerous" ? riskLabels[approval.risk] : ""].filter(Boolean).join(" · "),
    keywords: [approval.id, approval.tool_name, approval.risk, approval.job_id ?? "", "approval", "permission", "allow"].filter(Boolean),
    icon: "approval",
    chip: { label: labelWords[where ? labelOf(where) : approvalLabel(approval)].text, tone: labelWords[where ? labelOf(where) : approvalLabel(approval)].tone },
    command: open,
    verb: "Open",
    actions: where ? [...approvalActions(approval, open), snoozeAction(where)] : approvalActions(approval, open),
  };
}

/** Snooze an item of the queue for ten minutes (R11 F-new 6: Snooze is a palette verb too). */
function snoozeAction(entry: AttentionItem): PaletteAction {
  return { id: "snooze", label: "Snooze 10 min", command: { kind: "snooze", id: entry.id, title: entry.title } };
}

/**
 * An approval's actions (R10 O-F10): Allow once and Deny from the palette. Only a low-risk call is
 * allowed here. An elevated one goes to its card (R12-C2): elevated is exactly the unknown, long
 * and obscured calls, whose summary leaves out the arguments or the end of the command being
 * allowed; the card shows the whole call, with its hidden characters. A dangerous call is only
 * answered on its card too, after a second confirmation.
 */
function approvalActions(approval: Approval, open: PaletteCommand): PaletteAction[] {
  const actions: PaletteAction[] = [{ id: "open", label: "Answer in Inbox", command: open }];
  const allow: PaletteCommand = { kind: "decide", approvalId: approval.id, decision: "allow", label: "Allowed" };
  if (approval.risk === "low") actions.push({ id: "allow", label: "Allow once", command: allow });
  else if (approval.risk === "elevated") actions.push({ id: "allow", label: "Read it all, then allow…", command: open });
  actions.push({ id: "deny", label: "Deny", danger: true, command: { kind: "decide", approvalId: approval.id, decision: "deny", label: "Denied" } });
  return actions;
}

/** True when a job is finished, accepted and waiting to be merged (nextStep says Ready to land). */
function readyToLand(job: Job): boolean {
  return job.state === "done" && !!job.worktree_branch && !job.torn_down_at && nextStep(job).label.startsWith("Ready to land");
}

/** Where a pane's page is, as a palette command: its worktree's page, its project's, Home, or its Space's (DESIGN.md 12.13). */
function paneCommand(fleet: Fleet, projects: ProjectView[], jobs: Job[], paneId: string, view?: "chat" | "screen"): PaletteCommand {
  const target = paneTarget(fleet, projects, jobs, paneId, view);
  const search = target.search ?? {};
  if (target.to === "/jobs" && search.job) {
    const { job, ...rest } = search;
    return { kind: "navigate", to: `/jobs/${job}`, search: rest };
  }
  const to = target.to.replace("$slug", target.params?.slug ?? "").replace("$id", target.params?.id ?? "");
  return { kind: "navigate", to: to as `/projects/${string}`, search };
}

/**
 * Every agent and shell, by the name its tab has on its page (lib/tabNames.ts): "Lead ·
 * Crowsnest", a job's title, "terminal · Home". Enter opens it on its page (Chat for an agent with
 * a conversation), ⌘Enter on its Screen. herdr's names, the job id, role and model are keywords.
 */
function fleetItems(fleet: Fleet | undefined, projects: ProjectView[], jobs: Job[], orchestratorModel?: string, names?: Record<string, string>): PaletteItem[] {
  if (!fleet) return [];
  const items: PaletteItem[] = [];
  const leadModels = Object.fromEntries(projects.map((project) => [project.lead.name, project.lead.model]));
  const context = { jobs, leadModels, orchestratorModel, names };
  for (const workspace of fleet.workspaces) {
    const project = projects.find((candidate) => candidate.id === workspace.project_id);
    const where = workspace.kind === "home" ? "Home" : (project?.name ?? workspace.label);
    for (const tab of workspace.tabs) {
      const name = tabName(tab, context);
      const found = tabAgent(tab);
      if (found) {
        const agent = fleet.agents.find((entry) => entry.pane_id === found.pane.id);
        const chat = paneCommand(fleet, projects, jobs, found.pane.id, "chat");
        const screen = paneCommand(fleet, projects, jobs, found.pane.id, "screen");
        const actions: PaletteAction[] = [];
        if (agent?.has_transcript) actions.push({ id: "conversation", label: "Open conversation", command: chat });
        actions.push({ id: "terminal", label: "Open terminal", command: screen });
        items.push({
          id: `agent:${found.pane.id}`,
          group: "agents",
          // A given name with where it works ("Bob · Crowsnest"); a lead by its project.
          title: names?.[found.agent.name] || name.title === "Lead" ? `${name.title} · ${where}` : name.title,
          subtitle: [where !== name.title ? where : "", name.role, name.model, cleanTitle(found.agent.title)].filter(Boolean).join(" · "),
          keywords: [found.pane.id, found.agent.name, found.agent.status, found.agent.kind, tab.label, workspace.label, name.hint, name.role, name.model, "agent"],
          icon: "agent",
          status: found.agent.status,
          command: agent?.has_transcript ? chat : screen,
          verb: agent?.has_transcript ? "Chat" : "Screen",
          actions,
          alt: agent?.has_transcript ? actions[1] : undefined,
        });
      }
      // Shells: a tab of its own, or beside an agent in a split.
      for (const pane of tab.panes.filter((candidate) => !candidate.agent))
        items.push({
          id: `pane:${pane.id}`,
          group: "agents",
          title: `${tab.label} · ${where}`,
          subtitle: `Shell ${pane.id} · ${cwdTail(pane.cwd)}`,
          keywords: [pane.id, workspace.label, tab.label, pane.cwd, "pane", "shell", "terminal"],
          icon: "pane",
          command: paneCommand(fleet, projects, jobs, pane.id),
          verb: "Terminal",
        });
    }
  }
  return items;
}

/** A worktree (a job's Space) and the Spaces crowsnest did not make: open its page. */
function spaceItems(fleet: Fleet | undefined, projects: ProjectView[], jobs: Job[]): PaletteItem[] {
  if (!fleet) return [];
  const items: PaletteItem[] = [];
  for (const workspace of fleet.workspaces) {
    if (workspace.kind === "job" && workspace.job_id) {
      const job = jobs.find((candidate) => candidate.id === workspace.job_id);
      const project = projects.find((candidate) => candidate.id === workspace.project_id);
      items.push({
        id: `worktree:${workspace.id}`,
        group: "projects",
        title: job ? shortTitle(job.title, 48) : workspace.label,
        subtitle: ["Worktree", project?.name ?? "Home", workspace.worktree?.checkout_path ? cwdTail(workspace.worktree.checkout_path) : ""].filter(Boolean).join(" · "),
        keywords: [workspace.job_id, workspace.label, job?.title ?? "", "worktree", "branch", job?.worktree_branch ?? ""],
        icon: "project",
        command: { kind: "navigate", to: `/jobs/${workspace.job_id}` },
        verb: "Open",
      });
    } else if ((workspace.kind ?? "other") === "other")
      items.push({
        id: `space:${workspace.id}`,
        group: "projects",
        title: workspace.label,
        subtitle: "herdr Space",
        keywords: [workspace.id, "space", "herdr"],
        icon: "project",
        command: { kind: "navigate", to: `/spaces/${workspace.id}` },
        verb: "Open",
      });
  }
  return items;
}

/** "Changes: <job>" for each job with a checkout still there, and "Changes: <project>" for each
 * project's main checkout: the diff viewer full screen (DESIGN.md 6.21). */
export function changesItems(jobs: Job[], projects: ProjectView[]): PaletteItem[] {
  const items: PaletteItem[] = [];
  for (const job of jobs) {
    if ((!job.worktree_branch && !job.work_dir && !job.dir) || job.torn_down_at || job.review_of || job.role === "reviewer") continue;
    items.push({
      id: `changes:${job.id}`,
      group: "jobs",
      title: `Changes: ${job.title || job.id}`,
      subtitle: [job.id, "diff", job.worktree_branch ?? ""].filter(Boolean).join(" · "),
      keywords: [job.id, "diff", "changes", "review", job.worktree_branch ?? ""].filter(Boolean),
      icon: "job",
      command: { kind: "navigate", to: "/diff", search: { job: job.id } },
      verb: "Open",
    });
  }
  for (const project of projects) {
    items.push({
      id: `changes:project:${project.slug}`,
      group: "projects",
      title: `Changes: ${project.name}`,
      subtitle: [project.slug, "the main checkout's diff"].join(" · "),
      keywords: [project.slug, "diff", "changes", "uncommitted", "lead"],
      icon: "project",
      command: { kind: "navigate", to: "/diff", search: { project: project.slug } },
      verb: "Open",
    });
  }
  return items;
}

/** "Page: <title>" for each page, found by typing: the reader. */
export function pageItems(pages: Page[]): PaletteItem[] {
  return pages.map((page) => ({
    id: `page:${page.id}`,
    group: "pages",
    title: page.title,
    subtitle: ["page", page.job_id, page.name].filter(Boolean).join(" · "),
    keywords: [page.id, page.job_id, page.name, "page", "published"].filter(Boolean),
    icon: "pages",
    command: { kind: "navigate", to: `/pages/${page.id}` },
    verb: "Read",
  }));
}

/** A project: open it; give its lead a job; chat with its lead; start or stop the lead. */
export function projectItem(project: ProjectView): PaletteItem {
  const open: PaletteCommand = { kind: "navigate", to: `/projects/${project.slug}` };
  const running = leadRunning(project.lead);
  const chat: PaletteAction = { id: "chat", label: "Chat with its lead", command: { kind: "navigate", to: `/projects/${project.slug}`, search: { view: "chat" } } };
  const give: PaletteAction = {
    id: "job",
    label: `Give a job to ${project.name}'s lead…`,
    command: { kind: "input", input: { title: `Job for ${project.name}`, placeholder: "What needs doing?", target: { kind: "projectJob", projectId: project.id, name: project.name } } },
  };
  const actions: PaletteAction[] = [
    { id: "open", label: "Open project", command: open },
    give,
    chat,
    running
      ? { id: "stop", label: "Stop its lead", command: { kind: "leadAction", slug: project.slug, name: project.name, action: "stop" } }
      : { id: "start", label: "Start its lead", command: { kind: "leadAction", slug: project.slug, name: project.name, action: "start" } },
    { id: "board", label: "Its jobs on the board", command: { kind: "navigate", to: "/jobs", search: { project: project.slug } } },
  ];
  const counts = countParts(project.counts).map((part) => part.text);
  return {
    id: `project:${project.slug}`,
    group: "projects",
    title: project.name,
    subtitle: [project.slug, cwdTail(project.dir), ...counts].filter(Boolean).join(" · "),
    keywords: [project.slug, project.dir, leadAgentName(project.slug), "project", "lead", project.description].filter(Boolean),
    icon: "project",
    chip: leadChip(project.lead),
    command: open,
    verb: "Open",
    actions,
    alt: give,
  };
}

/**
 * "Chat with <name>'s lead": the lead's conversation in one Enter, so "chat website" or
 * "website chat" opens it without finding the project and its actions first. It is found by
 * typing (or from Recent), never listed before a query, and the project's own row stays first
 * for its name alone: "Website" starts its title, here the name is a later word.
 */
export function leadChatItem(project: ProjectView): PaletteItem {
  const agent = leadAgentName(project.slug);
  return {
    id: `chat:lead:${project.slug}`,
    group: "projects",
    title: `Chat with ${project.name}'s lead`,
    subtitle: agent,
    keywords: [project.slug, agent, "lead", "talk", "conversation"],
    icon: "chat",
    chip: leadChip(project.lead),
    command: { kind: "navigate", to: `/projects/${project.slug}`, search: { view: "chat" } },
    verb: "Chat",
  };
}

/** One attention item as a palette row: questions and approvals keep their own actions. */
function needsItem(entry: AttentionItem): PaletteItem | null {
  if (entry.kind === "approval" && entry.approval) return approvalItem(entry.approval, entry);
  if (entry.kind === "question" && entry.question) return questionItem(entry.question, entry);
  const link = itemLink(entry);
  const open: PaletteCommand = { kind: "navigate", to: link.to as ViewPath, search: link.search };
  const actions: PaletteAction[] = [{ id: "open", label: entry.action.label, command: open }];
  if (entry.kind === "dialog" && entry.pane_id) {
    actions.push({ id: "terminal", label: "Open its terminal", command: { kind: "navigate", to: "/agents", search: { agent: entry.pane_id, view: "terminal" } } });
  }
  actions.push(snoozeAction(entry));
  return {
    id: entry.kind === "dialog" ? entry.id : `need:${entry.id}`,
    group: "needs",
    title: entry.title,
    subtitle: [whereLine(entry), entry.detail ?? ""].filter(Boolean).join(" · "),
    keywords: [entry.id, entry.kind, entry.job_id ?? "", entry.agent ?? "", entry.project?.slug ?? "", kindLabel(entry)].filter(Boolean),
    icon: entry.kind === "job" ? "jobs" : "dialog",
    chip: { label: kindLabel(entry), tone: isBlocking(entry) ? "danger" : "warning" },
    command: open,
    verb: "Open",
    actions,
  };
}

/** Everything the palette can offer apart from the query's own Give job and Ask items. */
export function buildItems(sources: PaletteSources): PaletteItem[] {
  const items: PaletteItem[] = [];
  // Needs you: the attention queue, in its order, so the group is exactly what the badge counts.
  for (const entry of sources.attention ?? []) {
    const item = needsItem(entry);
    if (item) items.push(item);
  }
  for (const view of views) {
    items.push({
      id: `nav:${view.to}`,
      group: "navigate",
      title: view.label,
      keywords: view.keywords,
      icon: view.icon,
      command: { kind: "navigate", to: view.to, ...(view.search ? { search: view.search } : {}) },
      verb: "Go",
    });
  }
  const sheet = (id: PaletteSheet, title: string, icon: PaletteIcon, keywords: string[]): PaletteItem => ({
    id: `sheet:${id}`,
    group: "navigate",
    title,
    keywords,
    icon,
    command: { kind: "sheet", sheet: id },
    verb: "Open",
  });
  items.push({
    id: "nav:new-project",
    group: "navigate",
    title: "New project in…",
    subtitle: "Browse for its folder",
    keywords: ["create", "add", "project", "folder", "directory", "repo", "browse"],
    icon: "project",
    command: { kind: "navigate", to: "/projects", search: { new: "browse" } },
    verb: "Open",
  });
  items.push(sheet("notifications", "Notifications", "bell", ["push", "devices", "settings"]));
  items.push(sheet("journal", "Journal", "journal", ["pokes", "history", "log"]));
  items.push(sheet("schedule", "Schedule", "schedule", ["scheduled", "tasks", "cron", "periodic", "every"]));
  items.push(sheet("spend", "Spend", "spend", ["cost", "tokens", "usage", "money", "budget", "price"]));
  items.push(sheet("instructions", "Instructions", "instructions", ["settings", "roles", "global", "layers", "prompt", "claude.md", "agents.md"]));
  items.push(sheet("shortcuts", "Keyboard shortcuts", "keyboard", ["help", "keys", "?"]));
  items.push(...dndItems(sources));
  // Each section of Settings is its own row (R10 F-F4), so "tailnet" or "backup" finds its section
  // rather than offering a job named after the search.
  for (const group of settingsGroups()) {
    for (const section of group.sections) {
      // Appearance, Notifications, Instructions and Voice already have rows of their own.
      if (sectionsWithOwnRow.has(section.id) && (section.id !== "voice" || sources.voiceSettings)) continue;
      items.push({
        id: `settings:${section.id}`,
        group: "navigate",
        title: `Settings: ${section.title}`,
        keywords: ["settings", ...(settingsKeywords[section.id] ?? [])],
        icon: "settings",
        command: { kind: "navigate", to: "/settings", hash: section.id },
        verb: "Open",
      });
    }
  }
  items.push({
    id: "nav:/system",
    group: "navigate",
    title: "System",
    keywords: ["doctor", "health", "versions", "diagnostics", "check", "status", "cpu", "memory"],
    icon: "system",
    command: { kind: "navigate", to: "/system" },
    verb: "Go",
  });
  if (sources.voiceSettings) items.push(sheet("voice", "Voice settings", "voice", ["talk", "speak", "elevenlabs", "microphone"]));
  items.push(sheet("appearance", "Appearance", "palette-theme", ["theme", "colours", "colors", "dark", "light", "gallery", "skin"]));
  for (const theme of sources.themes ?? []) {
    items.push({
      id: `theme-name:${theme.id}`,
      group: "navigate",
      title: `Theme: ${theme.name}`,
      subtitle: sources.themeName === theme.id ? "Current" : undefined,
      keywords: ["appearance", "colour", "color", "skin", theme.id],
      icon: "palette-theme",
      command: { kind: "themeName", id: theme.id },
      verb: "Switch",
    });
  }
  if ((sources.themes?.length ?? 0) > 1) {
    items.push({ id: "theme-name:next", group: "navigate", title: "Next theme", subtitle: "T", keywords: ["appearance", "cycle", "theme"], icon: "palette-theme", command: { kind: "themeName", id: "next" }, verb: "Switch" });
  }
  for (const choice of ["system", "light", "dark"] as const) {
    items.push({
      id: `theme:${choice}`,
      group: "navigate",
      title: `Mode: ${themeLabels[choice]}`,
      subtitle: sources.theme === choice ? "Current" : undefined,
      keywords: ["appearance", "colour", "color", "mode", "theme", "dark", "light"],
      icon: `theme-${choice}`,
      command: { kind: "theme", choice },
      verb: "Switch",
    });
  }
  if (sources.auth) {
    items.push({ id: "signout", group: "navigate", title: "Sign out", keywords: ["log out", "logout"], icon: "signout", command: { kind: "signOut" }, verb: "Sign out" });
  }

  const jobs = [...(sources.jobs ?? [])].sort((a, b) => jobRank(a) - jobRank(b) || (b.last_activity_at ?? b.created_at).localeCompare(a.last_activity_at ?? a.created_at));
  items.push(...jobs.map(jobItem));
  const live = (sources.projects ?? []).filter((project) => !project.archived);
  items.push(...live.map(projectItem));
  items.push(...live.map(leadChatItem));
  items.push(...pageItems(sources.pages ?? []));
  items.push(...changesItems(jobs, (sources.projects ?? []).filter((project) => !project.archived)));
  items.push(...spaceItems(sources.fleet, live, jobs));
  items.push(...fleetItems(sources.fleet, live, jobs, sources.orchestratorModel, sources.agentNames));

  if (sources.orchestrator) {
    items.push({ id: "action:poke", group: "actions", title: "Poke now", subtitle: "Poke the orchestrator if anything is due", keywords: ["orchestrator", "wake"], icon: "poke", command: { kind: "poke" }, verb: "Poke" });
    items.push({ id: "action:compact", group: "actions", title: "Compact now", subtitle: "Shorten the orchestrator's context, keeping open work", keywords: ["orchestrator", "context", "tokens", "summarise"], icon: "compact", command: { kind: "compact" }, verb: "Compact" });
    items.push({ id: "action:new", group: "actions", title: "New conversation", subtitle: "Start the orchestrator afresh", keywords: ["orchestrator", "reset", "clear"], icon: "new", command: relaunch("new"), verb: "Start" });
    items.push({ id: "action:restart", group: "actions", title: "Restart orchestrator", subtitle: "Same conversation, Claude started again", keywords: ["orchestrator", "reboot"], icon: "restart", command: relaunch("restart"), verb: "Restart" });
  }
  if (sources.speak) {
    const on = sources.speak.on;
    items.push({
      id: "action:speak",
      group: "actions",
      title: `Speak replies: ${on ? "on" : "off"}`,
      subtitle: on ? "Turn spoken replies off" : "Turn spoken replies on",
      keywords: ["talk", "voice", "audio", "speak mode"],
      icon: "speak",
      command: { kind: "speak", on: !on },
      verb: on ? "Turn off" : "Turn on",
    });
  }
  items.push({ id: "action:pushtest", group: "actions", title: "Send test notification", subtitle: "To every device with notifications on", keywords: ["push", "notify", "bell"], icon: "bell", command: { kind: "pushTest" }, verb: "Send" });
  items.push(
    sources.paused
      ? { id: "action:pause", group: "actions", title: "Resume automation", subtitle: "Pokes, nudges, scheduled tasks and new starts again", keywords: ["pause", "resume", "unpause"], icon: "pause", command: { kind: "resume" }, verb: "Resume" }
      : { id: "action:pause", group: "actions", title: "Pause automation…", subtitle: "Agents keep running; crowsnest stops acting by itself", keywords: ["pause", "stop", "quiet", "hold"], icon: "pause", command: { kind: "sheet", sheet: "pause" }, verb: "Pause" },
  );
  if (sources.connect) items.push({ id: "action:connect", group: "actions", title: "Connect computer", keywords: ["ports", "devtun", "op", "ssh", "preview"], icon: "system", command: { kind: "connect" }, verb: "Connect" });
  items.push({ id: "action:updates", group: "actions", title: "Check for updates", subtitle: "Ask GitHub for a newer crowsnest", keywords: ["update", "upgrade", "version", "release"], icon: "system", command: { kind: "checkUpdates" }, verb: "Check" });
  items.push({ id: "action:digest", group: "actions", title: "Digest now", subtitle: "Write today's digest into the Inbox", keywords: ["summary", "daily", "report"], icon: "digest", command: { kind: "digestNow" }, verb: "Write" });
  items.push({ id: "sheet:digests", group: "actions", title: "Digests", subtitle: "Past daily digests", keywords: ["summary", "daily", "history"], icon: "digest", command: { kind: "sheet", sheet: "digests" }, verb: "Open" });
  items.push({ id: "sheet:worktrees", group: "actions", title: "Tidy", subtitle: "What finished jobs left behind: worktrees, Spaces and records", keywords: ["tidy", "clean", "cleanup", "sweep", "worktrees", "land", "discard", "archive", "branches"], icon: "worktrees", command: { kind: "sheet", sheet: "worktrees" }, verb: "Open" });
  items.push({ id: "sheet:limits", group: "actions", title: "Limits", subtitle: "Running-job limit, load hold, heavy slots", keywords: ["throttle", "slots", "load", "heavy", "queue"], icon: "schedule", command: { kind: "sheet", sheet: "limits" }, verb: "Open" });
  items.push({ id: "action:jobform", group: "actions", title: "New job form", subtitle: "The full form: directory, role, done when", keywords: ["give", "create", "job"], icon: "form", command: { kind: "jobForm", brief: "" }, verb: "Open" });
  return items;
}

/** Jobs that need Jeff first, then live ones, then finished. */
function jobRank(job: Job): number {
  if (isFinished(job.state)) return 2;
  if (job.stuck || job.state === "needs_you" || job.state === "blocked") return 0;
  return 1;
}

// ---- The query ------------------------------------------------------------------------------

export interface ParsedQuery {
  /** "job" when the query starts with ">", "job " or "give ": only Give job is offered. */
  mode: "all" | "job";
  /** The query without its prefix, trimmed. */
  text: string;
  /** "@website …": the project the job goes to (its slug, as typed), else undefined. */
  project?: string;
}

/**
 * Reads a query: a leading ">", "job " or "give " (R10 O-B9: "give fix the typo" gave a job named
 * "give fix the typo") asks for a job; a leading "@<slug> " aims it at a project (R10 F-F4).
 */
export function parseQuery(raw: string): ParsedQuery {
  let leading = raw.trimStart();
  let project: string | undefined;
  const at = /^@([\w.-]+)(\s+|$)/.exec(leading);
  if (at) {
    project = (at[1] ?? "").toLowerCase();
    leading = leading.slice(at[0].length);
  }
  const withProject = (parsed: ParsedQuery): ParsedQuery => (project === undefined ? parsed : { ...parsed, project, mode: "job" });
  if (leading.startsWith(">")) return withProject({ mode: "job", text: leading.slice(1).trim() });
  const prefix = /^(job|give(\s+(a\s+)?job)?)\s+/i.exec(leading);
  if (prefix && !GIVE_AGAIN.test(leading.trim())) return withProject({ mode: "job", text: leading.slice(prefix[0].length).trim() });
  return withProject({ mode: "all", text: project === undefined ? raw.trim() : leading.trim() });
}

/** "give it again", "give j_9 again": a failed job's button by name, not a brief ("it again"). */
const GIVE_AGAIN = /^give(\s+\S+)?\s+again$/i;

/** "cancel j_999", "resume j_4 now": an action word and the job, question or approval it is for. */
const ACTION_ON_ID = /^(nudge|cancel|stop|reply|message|merge|land|snooze|resume|retry|restart|dismiss|allow|deny)\s+((?:j|q|ap)_\d+)(?:\s|$)/i;

/**
 * True when a query is too little to be a job on its own (R12 Opus M2: Enter on "resume",
 * "cancel j_999" or "give it again" started a paid job). Enter then opens the full form with the
 * text in it, whatever the prefix; giving it takes the form's own button.
 */
function notABrief(text: string): boolean {
  return queryTokens(text).length <= SEARCH_WORDS || ACTION_ON_ID.test(text) || GIVE_AGAIN.test(text);
}

/** The project "@name" means: that slug exactly, else the first one it starts. */
function projectNamed(projects: ProjectView[], name: string): ProjectView | undefined {
  return projects.find((project) => project.slug === name) ?? projects.find((project) => project.slug.startsWith(name));
}

/** What the Do items need besides the query: the projects to aim a job at, and the keys hint. */
export interface DoContext {
  projects?: ProjectView[];
  /** A keyboard is in use: the hint names ⌘Enter. A touch screen gets no key hints (R10 F-F3). */
  keys?: boolean;
}

/** The Give job and Ask items a query makes. */
export function doItems(parsed: ParsedQuery, context: DoContext = {}): PaletteItem[] {
  const text = parsed.text;
  if (!text) return [];
  const short = text.length > 80 ? `${text.slice(0, 79)}…` : text;
  const form: PaletteAction = { id: "form", label: "Open the full form (directory, role, done when)…", command: { kind: "jobForm", brief: text } };
  const askAndOpen: PaletteAction = { id: "chat", label: "Send and open Chat", command: { kind: "ask", text, open: true } };
  const projects = context.projects ?? [];
  const toLead = (project: ProjectView): PaletteCommand => ({ kind: "projectJob", projectId: project.id, name: project.name, text });
  // Routing is the one decision made every time (R10 F-F4): each project is one of the row's
  // actions, and "@slug" at the start aims Enter itself at that project's lead.
  const target = parsed.project === undefined ? undefined : projectNamed(projects, parsed.project);
  // A name that is no project is a typo, never a job for the orchestrator (R12 Opus M2).
  if (parsed.project !== undefined && !target) {
    return [{ id: "do:no-project", group: "do", title: `No project called @${parsed.project}`, subtitle: "Nothing is given. Open Projects to see their names", icon: "project", command: { kind: "navigate", to: "/projects" }, verb: "Open" }];
  }
  if (notABrief(text)) {
    const toForm: PaletteCommand = target ? { kind: "jobForm", brief: text, project: target.slug } : { kind: "jobForm", brief: text };
    const formRow: PaletteItem = {
      id: "do:form",
      group: "do",
      title: `Write a job${target ? ` for ${target.name}` : ""}: ${short}`,
      subtitle: "Opens the full form; nothing is given yet",
      icon: "send",
      command: toForm,
      verb: "Open",
    };
    return parsed.mode === "all" ? [formRow, askItem(text, short, askAndOpen)] : [formRow];
  }
  const perProject: PaletteAction[] = projects.map((project) => ({ id: `project:${project.slug}`, label: `Give it to ${project.name}'s lead`, command: toLead(project) }));
  const hint = context.keys === false ? "" : " · ⌘Enter for the full form";
  const items: PaletteItem[] = [
    target
      ? {
          id: "do:job",
          group: "do",
          title: `Give job to ${target.name}: ${short}`,
          subtitle: `To ${target.name}'s lead`,
          icon: "send",
          command: toLead(target),
          verb: "Give",
          actions: [{ id: `project:${target.slug}`, label: `Give it to ${target.name}'s lead`, command: toLead(target) }, form],
          alt: form,
        }
      : {
          id: "do:job",
          group: "do",
          title: `Give job: ${short}`,
          subtitle: `To the orchestrator${projects.length > 0 ? " (or @project first)" : ""}${hint}`,
          icon: "send",
          command: { kind: "giveJob", brief: text, open: false },
          verb: "Give",
          actions: [...perProject, form, { id: "open", label: "Give job and open it", command: { kind: "giveJob", brief: text, open: true } }],
          alt: form,
        },
  ];
  if (parsed.mode === "all") items.push(askItem(text, short, askAndOpen));
  return items;
}

/** The row that sends the text to the orchestrator as a Chat prompt. */
function askItem(text: string, short: string, askAndOpen: PaletteAction): PaletteItem {
  return {
    id: "do:ask",
    group: "do",
    title: `Send to orchestrator: ${short}`,
    subtitle: "A Chat prompt",
    icon: "chat",
    command: { kind: "ask", text },
    verb: "Send",
    actions: [askAndOpen],
    alt: askAndOpen,
  };
}

/** The row for "cancel j_999" when there is no j_999: it says so, and is what Enter lands on. */
function missingIdItem(items: PaletteItem[], text: string): PaletteItem | null {
  const id = ACTION_ON_ID.exec(text)?.[2]?.toLowerCase();
  if (!id || items.some((item) => item.keywords?.includes(id))) return null;
  const to = id.startsWith("j_") ? "/jobs" : "/inbox";
  return { id: "do:missing", group: "do", title: `There is no ${id} here`, subtitle: `Nothing is done. Opens ${to === "/jobs" ? "Jobs" : "the Inbox"}`, icon: "job", command: { kind: "navigate", to }, verb: "Open" };
}

// ---- Ranking --------------------------------------------------------------------------------

export interface RankedItem {
  item: PaletteItem;
  score: number;
  titlePositions: number[];
  subtitlePositions: number[];
}

export interface PaletteGroup {
  id: PaletteGroupId;
  label: string;
  items: RankedItem[];
}

const GROUP_LIMIT = 8;
const JOB_GROUP_LIMIT = 10;
const RECENT_LIMIT = 5;
const RECENT_BOOST = 8;
/** Field weights: a hit in the title counts in full, elsewhere for less. */
const SUBTITLE_WEIGHT = 0.6;
const KEYWORD_WEIGHT = 0.8;
/**
 * How good the best match must be (score per query character, against a perfect word-start run)
 * for it to come before Give job. Below this the query reads as a new job, not a search.
 */
export const STRONG_MATCH = 0.75;
/** A longer query is more likely to be a sentence: it needs a better match to outrank Give job. */
export const STRONG_MATCH_LONG = 0.9;
/** Up to this many words a query is read as a search: Give job and Send come last. */
export const SEARCH_WORDS = 2;
/**
 * The least a word of the query must score where it matched (field weight included). Below this
 * it is letters scattered through a subtitle or keyword, which reads as noise rather than a hit;
 * title abbreviations ("kbd" for Keyboard shortcuts) score 0.8 and up.
 */
export const MIN_TOKEN_QUALITY = 0.5;

/** Scores one item: every token must hit the title, the subtitle or a keyword. */
export function scoreItem(tokens: string[], item: PaletteItem): Omit<RankedItem, "item"> | null {
  let score = 0;
  const titlePositions = new Set<number>();
  const subtitlePositions = new Set<number>();
  for (const token of tokens) {
    let best = -Infinity;
    let bestTitle: number[] | null = null;
    let bestSubtitle: number[] | null = null;
    const title = fuzzyMatch(token, item.title);
    if (title && title.score > best) {
      best = title.score;
      bestTitle = title.positions;
      bestSubtitle = null;
    }
    const subtitle = item.subtitle ? fuzzyMatch(token, item.subtitle) : null;
    if (subtitle && subtitle.score * SUBTITLE_WEIGHT > best) {
      best = subtitle.score * SUBTITLE_WEIGHT;
      bestTitle = null;
      bestSubtitle = subtitle.positions;
    }
    for (const keyword of item.keywords ?? []) {
      const hit = fuzzyMatch(token, keyword);
      if (hit && hit.score * KEYWORD_WEIGHT > best) {
        best = hit.score * KEYWORD_WEIGHT;
        bestTitle = null;
        bestSubtitle = null;
      }
    }
    if (best === -Infinity || matchQuality(best, [token]) < MIN_TOKEN_QUALITY) return null;
    score += best;
    for (const position of bestTitle ?? []) titlePositions.add(position);
    for (const position of bestSubtitle ?? []) subtitlePositions.add(position);
  }
  const sorted = (set: Set<number>) => [...set].sort((a, b) => a - b);
  return { score, titlePositions: sorted(titlePositions), subtitlePositions: sorted(subtitlePositions) };
}

/** How good a score is for a query: 1 is a perfect word-start run of every character. */
export function matchQuality(score: number, tokens: string[]): number {
  const length = tokens.reduce((sum, token) => sum + token.length, 0);
  return length === 0 ? 0 : score / (length * PERFECT_CHAR_SCORE);
}

const emptyOrder: PaletteGroupId[] = ["recent", "needs", "navigate", "jobs", "projects", "actions"];

/**
 * The groups to show for a query. With no query: recent items, what needs Jeff, the views,
 * jobs that need attention or are running, and the actions. With one: every item that matches,
 * grouped, groups ordered by their best match, and Give job / Send to orchestrator placed first
 * unless something matches strongly (then second, so Enter does the obvious thing either way).
 */
/** The verbs a query may start with, and the action id each runs on a row (R11 F-new 6). */
const VERBS: Record<string, { action: string; label: string }> = {
  nudge: { action: "nudge", label: "Nudge" },
  cancel: { action: "cancel", label: "Cancel" },
  stop: { action: "cancel", label: "Cancel" },
  reply: { action: "message", label: "Reply to" },
  message: { action: "message", label: "Reply to" },
  merge: { action: "merge", label: "Merge" },
  land: { action: "merge", label: "Merge" },
  snooze: { action: "snooze", label: "Snooze" },
};

/** How many rows a bare verb lists. */
const VERB_LIMIT = 6;

/**
 * "nudge", "cancel j_22", "snooze npm test", "merge rounding": a verb, then optionally what it is
 * for (an id, or words of the title). The rows that offer that action, as rows of their own whose
 * Enter does it (a cancel or a merge still asks first). Null when the query does not start with a
 * verb or nothing offers it.
 */
export function verbRows(items: PaletteItem[], text: string): RankedItem[] | null {
  const match = /^(\w+)(?:\s+(.*))?$/.exec(text.trim().toLowerCase());
  const verb = match ? VERBS[match[1] ?? ""] : undefined;
  if (!verb) return null;
  const rest = (match?.[2] ?? "").trim();
  // "stop lead" is the lead's own action, not "cancel a job with lead in it" (R12 Opus F1).
  if (match?.[1] === "stop" && /^lead\b/.test(rest)) return null;
  const tokens = rest ? queryTokens(rest) : [];
  const namesId = /^(j|q|ap)_\d+$/.test(rest);
  const rows: RankedItem[] = [];
  for (const [index, item] of items.entries()) {
    const action = item.actions?.find((candidate) => candidate.id === verb.action);
    if (!action) continue;
    let score = 1 - index * 1e-6;
    if (tokens.length === 0 && verb.action === "nudge") {
      // A bare "nudge" is for what is stuck; a job waiting on the human has nothing to be told.
      if (item.keywords?.includes("stuck")) score += 1;
      else if (item.keywords?.includes(stateLabels.needs_you)) continue;
    }
    if (tokens.length > 0) {
      const exactId = item.keywords?.some((keyword) => keyword.toLowerCase() === rest);
      // An id is that one thing: "nudge j_2" must never act on j_22 because its letters match.
      if (namesId && !exactId) continue;
      const scored = exactId ? { score: 100 } : scoreItem(tokens, item);
      if (!scored) continue;
      score = scored.score;
    }
    const id = item.keywords?.find((keyword) => /^(j|q|ap)_\d+$/.test(keyword));
    rows.push({
      item: { id: `verb:${verb.action}:${item.id}`, group: "verbs", title: `${verb.label} ${id ? id + ": " : ""}${item.title}`, subtitle: action.label, icon: item.icon, chip: item.chip, command: action.command, verb: verb.label.split(" ")[0] ?? verb.label },
      score,
      titlePositions: [],
      subtitlePositions: [],
    });
  }
  if (rows.length === 0) return null;
  rows.sort((a, b) => b.score - a.score);
  return rows.slice(0, VERB_LIMIT);
}

/** Commands come before live items when both match well (R11 F6): the order within a tier. */
const groupTier: Record<PaletteGroupId, number> = { verbs: 0, actions: 1, navigate: 1, recent: 2, needs: 2, jobs: 2, projects: 2, pages: 2, agents: 2, do: 3, manual: 4 };

/** True when a group's best row is a strong match for the query, not letters scattered about. */
function strongGroup(group: PaletteGroup, tokens: string[]): boolean {
  return matchQuality(group.items[0]?.score ?? 0, tokens) >= STRONG_MATCH;
}

/**
 * True when a short query (three words or fewer) matches something the app has strongly: then a
 * question-like start ("do not disturb") is a search, and the manual does not lead. A longer
 * question ("how do I land a job") stays a question, whatever its words also match.
 */
export function hasStrongMatch(groups: PaletteGroup[], rawQuery: string): boolean {
  const tokens = queryTokens(parseQuery(rawQuery).text);
  if (tokens.length > SEARCH_WORDS + 1) return false;
  return groups.some((group) => group.id === "verbs" || (group.id !== "do" && group.id !== "manual" && strongGroup(group, tokens)));
}

export function rankItems(items: PaletteItem[], rawQuery: string, recents: readonly string[], context: DoContext = {}): PaletteGroup[] {
  const parsed = parseQuery(rawQuery);
  const plain = (item: PaletteItem): RankedItem => ({ item, score: 0, titlePositions: [], subtitlePositions: [] });

  if (parsed.mode === "job") {
    const made = doItems(parsed, context);
    return made.length > 0 ? [{ id: "do", label: groupLabels.do, items: made.map(plain) }] : [];
  }

  if (!parsed.text) {
    const byId = new Map(items.map((item) => [item.id, item]));
    const recent = recents.map((id) => byId.get(id)).filter((item): item is PaletteItem => !!item).slice(0, RECENT_LIMIT);
    const taken = new Set(recent.map((item) => item.id));
    const groups: PaletteGroup[] = [];
    for (const id of emptyOrder) {
      let members: PaletteItem[];
      if (id === "recent") members = recent;
      else if (id === "jobs") members = items.filter((item) => item.group === "jobs" && !taken.has(item.id) && !item.id.startsWith("changes:") && liveJob(item)).slice(0, 6);
      else if (id === "navigate") members = items.filter((item) => item.group === "navigate" && item.id.startsWith("nav:") && !taken.has(item.id));
      // The diff views ("Changes: …") and the leads' chats are found by typing (or from Recent),
      // not listed before a query.
      else members = items.filter((item) => item.group === id && !taken.has(item.id) && !item.id.startsWith("changes:") && !item.id.startsWith("chat:") && !item.id.startsWith("worktree:") && !item.id.startsWith("space:")).slice(0, GROUP_LIMIT);
      if (members.length > 0) groups.push({ id, label: groupLabels[id], items: members.map(plain) });
    }
    return groups;
  }

  const tokens = queryTokens(parsed.text);
  const recentSet = new Set(recents);
  const byGroup = new Map<PaletteGroupId, RankedItem[]>();
  for (const [index, item] of items.entries()) {
    const scored = scoreItem(tokens, item);
    if (!scored) continue;
    const ranked: RankedItem = { item, ...scored, score: scored.score + (recentSet.has(item.id) ? RECENT_BOOST : 0) - index * 1e-6 };
    const list = byGroup.get(item.group) ?? [];
    list.push(ranked);
    byGroup.set(item.group, list);
  }
  const groups: PaletteGroup[] = [];
  const verbs = verbRows(items, parsed.text);
  if (verbs) groups.push({ id: "verbs", label: groupLabels.verbs, items: verbs });
  for (const [id, list] of byGroup) {
    list.sort((a, b) => b.score - a.score);
    groups.push({ id, label: groupLabels[id], items: capGroup(list, id === "jobs" ? JOB_GROUP_LIMIT : GROUP_LIMIT) });
  }
  // R11 (Fable F6, Opus F-new 6): strong matches first, then weak ones; within each, a verb, then
  // commands (actions, views, Settings), then live items (needs, jobs, projects); the manual is
  // added after all of them (withManual). Score orders groups of the same tier.
  const rank = (group: PaletteGroup) => (group.id === "verbs" || strongGroup(group, tokens) ? 0 : 10) + groupTier[group.id];
  groups.sort((a, b) => rank(a) - rank(b) || (b.items[0]?.score ?? 0) - (a.items[0]?.score ?? 0));

  const made = doItems(parsed, context);
  // Give job and Send are catch-alls, first only when asked for (">", "give", "@project": mode
  // "job" above) or when nothing at all matches. A word or two is a search (R10 F-F4: "tailnet",
  // "nudge" or "deny" gave a paid job named after the search): they come last, Send before Give.
  // From three words a query may be a brief: Give job follows the strong matches and comes before
  // the weak ones, so a sentence nothing matches well still leads with it.
  // Whatever the order, the Give row of a query too short to be a brief only opens the form
  // (notABrief, R12 Opus M2), and it stays ahead of Send when nothing else matches.
  if (made.length === 0) return groups;
  const missing = missingIdItem(items, parsed.text);
  if (missing) return [{ id: "do", label: groupLabels.do, items: [missing, ...made].map(plain) }];
  if (groups.length === 0) return [{ id: "do", label: groupLabels.do, items: made.map(plain) }];
  if (notABrief(parsed.text) || verbs) {
    made.reverse();
    groups.push({ id: "do", label: groupLabels.do, items: made.map(plain) });
    return groups;
  }
  const doGroup: PaletteGroup = { id: "do", label: groupLabels.do, items: made.map(plain) };
  const strongCount = groups.filter((group) => group.id === "verbs" || strongGroup(group, tokens)).length;
  groups.splice(strongCount, 0, doGroup);
  return groups;
}

/**
 * The first `limit` rows of a sorted group, where the leads' chat rows only take the places the
 * other rows leave free: with many projects, "lead" must still show the projects themselves.
 */
function capGroup(list: RankedItem[], limit: number): RankedItem[] {
  const isChat = (row: RankedItem) => row.item.id.startsWith("chat:lead:");
  const others = list.filter((row) => !isChat(row)).slice(0, limit);
  const kept = new Set([...others, ...list.filter(isChat).slice(0, limit - others.length)]);
  return list.filter((row) => kept.has(row));
}

function liveJob(item: PaletteItem): boolean {
  const label = item.chip?.label;
  return label !== undefined && !["Done", "Failed", "Cancelled"].includes(label);
}

// ---- The manual ------------------------------------------------------------------------------

const MANUAL_LIMIT = 5;

/** A manual section as a palette row: Enter opens the Help view at that heading. */
export function manualItem(hit: SearchHit): PaletteItem {
  const to = hit.pageId === "README" ? "/help" : (`/help/${hit.pageId}` as const);
  return {
    id: `manual:${hit.pageId}#${hit.slug}`,
    group: "manual",
    title: hit.slug ? hit.heading : hit.pageTitle,
    subtitle: hit.slug ? `${hit.pageTitle} · ${hit.snippet}` : hit.snippet,
    icon: "help",
    command: { kind: "navigate", to, hash: hit.slug || undefined },
    verb: "Read",
  };
}

/**
 * The palette's groups with the manual's matches added: first when the query reads as a question
 * ("how do I land", "what is a lead?"), so Enter opens the answer; otherwise last, after
 * everything the app itself has.
 */
export function withManual(groups: PaletteGroup[], hits: SearchHit[], question: boolean): PaletteGroup[] {
  if (hits.length === 0) return groups;
  const group: PaletteGroup = {
    id: "manual",
    label: groupLabels.manual,
    items: hits.slice(0, MANUAL_LIMIT).map((hit) => ({ item: manualItem(hit), score: hit.score, titlePositions: [], subtitlePositions: [] })),
  };
  return question ? [group, ...groups] : [...groups, group];
}

/** The rows in display order. */
export function flatten(groups: PaletteGroup[]): RankedItem[] {
  return groups.flatMap((group) => group.items);
}

/**
 * Where the selection goes when the rows change under it (live data, a new query): it stays on
 * the same item if that item is still there, else at the same row index (clamped), so a job
 * appearing above it never moves the highlight to another item.
 */
export function keepSelection(rows: readonly { item: { id: string } }[], selectedId: string | null, previousIndex: number): number {
  if (rows.length === 0) return -1;
  if (selectedId) {
    const index = rows.findIndex((row) => row.item.id === selectedId);
    if (index >= 0) return index;
  }
  return Math.min(Math.max(previousIndex, 0), rows.length - 1);
}

// ---- Recents --------------------------------------------------------------------------------

export const RECENTS_KEY = "crowsnest-palette-recent";
const RECENTS_MAX = 12;

/** Items worth remembering: Give job and Ask texts are one-offs, and answers are done once. */
export function rememberable(itemId: string): boolean {
  return !itemId.startsWith("do:") && !itemId.startsWith("q:") && !itemId.startsWith("dialog:") && !itemId.startsWith("approval:") && !itemId.startsWith("need:");
}

export function pushRecent(recents: readonly string[], itemId: string): string[] {
  if (!rememberable(itemId)) return [...recents];
  return [itemId, ...recents.filter((id) => id !== itemId)].slice(0, RECENTS_MAX);
}

export function loadRecents(storage: Pick<Storage, "getItem"> | undefined = safeStorage()): string[] {
  try {
    const parsed: unknown = JSON.parse(storage?.getItem(RECENTS_KEY) ?? "[]");
    return Array.isArray(parsed) ? parsed.filter((id): id is string => typeof id === "string").slice(0, RECENTS_MAX) : [];
  } catch {
    return [];
  }
}

export function saveRecents(recents: readonly string[], storage: Pick<Storage, "setItem"> | undefined = safeStorage()): void {
  try {
    storage?.setItem(RECENTS_KEY, JSON.stringify(recents));
  } catch {
    /* storage blocked: recents last for this page only */
  }
}

function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage === "undefined" ? undefined : localStorage;
  } catch {
    return undefined;
  }
}
