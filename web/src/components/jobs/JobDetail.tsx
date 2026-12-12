// JobDetail: one job in full (DESIGN.md 12): what it is and where it runs, why it is stuck and
// the one action that fits, the result with what was verified and what was not, its questions
// (answerable right here with the Inbox's components), a message box to its agent, the
// timeline, its estimated spend. Its page is its Space (DESIGN.md 12.12): the tab strip is the herdr
// tabs of its worktree's Space (or its own tab, for a job without a worktree), each agent tab on
// Chat with a Screen toggle, and the header adds crowsnest's own views, Changes and Details.
import { useNavigate, Link } from "@tanstack/react-router";
import { ApiError } from "../../lib/api";
import { Ban, CheckCircle2, FileDiff, CircleSlash, FolderGit2, GitCompareArrows, MessageSquare, Play, RefreshCw, SquareTerminal, Zap } from "lucide-react";
import { useState } from "react";
import { relativeTime, shortPath } from "../../lib/format";
import { actionFor, actionLabels, askedInProse, cancelEffect, causeHelpTopic, childrenOf, hasReview, isFinished, jobAnswerText, keepsUnfinishedWork, nextStep, ownershipChain, readyToLand, retryLabel, type JobDetail as Detail, type JobEvent } from "../../lib/jobs";
import { useAddTerminal, useAttention, useAttentionAction, useFleet, useJob, useJobAction, useJobGuard, useJobs, usePageTitle, useProjects, useStartAnyway } from "../../lib/queries";
import { shortTitle } from "../../lib/shellTree";
import { offerJobDraft } from "../../lib/jobDraft";
import { NewJobForm } from "./NewJobForm";
import { Sheet } from "../ui/Sheet";
import { ReviewPanel } from "./ReviewPanel";
import { useComments } from "../../lib/comments-queries";
import { EmbeddedDiff } from "../changes/JobChanges";
import { BudgetCard, ChangesCard, EvidenceCard, LastMessage, WaitLine } from "./AcceptPanels";
import { acceptChip } from "../../lib/accept";
import { withoutVerdict } from "../../lib/protocol";
import { JobRulesCard } from "../approvals/JobRulesCard";
import { AgentInstructionsCard } from "../instructions/AgentInstructionsCard";
import { QuestionDetail } from "../inbox/QuestionDetail";
import { JobFiles, JobMessageBox } from "./JobMessageBox";
import { RescuePanel } from "./RescuePanel";
import { HeldForYouCard } from "./HeldForYou";
import { EngineNote } from "./EngineNote";
import { Markdown } from "../Markdown";
import { SpendSection } from "../spend/SpendSection";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Chip } from "../ui/Chip";
import { SkeletonRows } from "../ui/Skeleton";
import { PagesCard, PublishedLine } from "../pages/PageList";
import { TabPanel, Tabs } from "../ui/Tabs";
import { jobSpace, tabOfPane } from "../../lib/spaceTree";
import { Preview } from "../Connect";
import { SpaceTabBody, SpaceTabStrip, type AgentView } from "../space/SpaceTabs";
import { StartAgentSheet } from "../space/StartAgentSheet";
import { useToast } from "../ui/toast-context";
import { HelpButton } from "../help/HelpButton";

/** What the page shows: crowsnest's Changes or Details, a herdr tab (`tab:<id>`), or "agent", the
 * tab of the job's own agent (Details while it has none). */
type DetailTab = "details" | "changes" | "agent" | `tab:${string}`;

export function JobDetail({ id, asked, view }: { id: string; asked?: string; view?: AgentView }) {
  const query = useJob(id);
  // Decided once per job, when it first loads, and then only by the person: recomputing it moved
  // you off Review as Land (or a send-back) ended "ready", hiding the Landed card (R12 M1).
  // A link that asks for Review (the palette's "Review and merge") is followed once, in place.
  const [shown, setShown] = useState<{ id: string; asked?: string; tab: DetailTab; view?: AgentView } | null>(null);
  if (query.isPending) return <SkeletonRows rows={8} label="Loading the job" />;
  if (query.isError) {
    // No such job: Retry cannot help, the board can (R10, Fable polish).
    const missing = query.error instanceof ApiError && query.error.status === 404;
    const action = missing ? (
      <Link to="/jobs" className="inline-flex min-h-11 items-center text-xs font-medium text-accent hover:underline md:min-h-0">
        Back to Jobs
      </Link>
    ) : (
      <Button compact icon={RefreshCw} onClick={() => void query.refetch()}>
        Retry
      </Button>
    );
    return (
      <Banner tone="danger" role="alert" action={action}>
        {missing ? `There is no job ${id}.` : `Could not load ${id}: ${query.error.message}`}
      </Banner>
    );
  }
  const job = query.data;
  const settled = shown?.id === id && (!asked || shown.asked === asked);
  const current = settled ? shown : { id, asked, tab: askedTab(job, asked) ?? openingTab(job), view };
  if (current !== shown) setShown(current);
  return <JobView job={job} tab={current.tab} setTab={(tab) => setShown({ id, asked, tab })} view={current.view} />;
}

/** A link's ?tab=: review (the palette's "Review and merge") is Changes; conversation and terminal
 * (the old tabs' names) its agent's tab; anything else a herdr tab. */
function askedTab(job: Detail, asked: string | undefined): DetailTab | undefined {
  if (!asked) return undefined;
  if (asked === "review") return hasReview(job) ? "changes" : undefined;
  if (asked === "conversation" || asked === "terminal") return "agent";
  return `tab:${asked}`;
}

/** Where a job opens: on Changes when its diff waits for a person (R11 Fable F2) or it has landed
 * (the Landed card is there), else on Details, where why it waits and the one action that fits
 * are; its agent's tab is one press away in the strip. */
function openingTab(job: Detail): DetailTab {
  const review = readyToLand(job) || job.changes_state === "made" || (hasReview(job) && !!job.land_state);
  return review ? "changes" : "details";
}

/** The job's header and tabs; the Review (or Land) tab counts the diff comments waiting to be sent. */
function JobView({ job, tab, setTab, view: askedView }: { job: Detail; tab: DetailTab; setTab: (tab: DetailTab) => void; view?: AgentView }) {
  const drafts = useComments({ kind: "job", id: job.id }, hasReview(job) && !job.land_state && !job.torn_down_at).data?.drafts ?? 0;
  const fleet = useFleet();
  const toast = useToast();
  const [agentView, setAgentView] = useState<AgentView | undefined>(askedView);
  const space = jobSpace(fleet.data, job);
  const agentTab = space ? tabOfPane(space.tabs, job.pane_id) : "";
  const terminal = useAddTerminal(space?.workspace.id ?? "");
  const [starting, setStarting] = useState(false);
  // + Agent works in the worktree's folder: its tab opens in the worktree's Space.
  const agentDir = space?.workspace.kind === "job" ? (space.workspace.worktree?.checkout_path || job.work_dir || "") : "";
  // One name whatever the state (R10 Fable "one tab, three names", Opus F21): the state is the
  // header's chip; only the comments waiting to be sent are counted here.
  const changes = hasReview(job) || hasChanges(job);
  const changesLabel = drafts > 0 ? `Changes · ${drafts}` : "Changes";
  const shown: DetailTab = tab === "agent" ? (agentTab ? `tab:${agentTab}` : "details") : tab === "changes" && !changes ? "details" : tab;
  const herdrTab = shown.startsWith("tab:") ? space?.tabs.find((candidate) => `tab:${candidate.id}` === shown) : undefined;
  // A tab that is not open (closed, or the agent gone): Details.
  const view = herdrTab ? shown : shown.startsWith("tab:") ? "details" : shown;
  const id = `job-${job.id}`;
  const pick = (next: DetailTab) => {
    setAgentView(undefined);
    setTab(next);
  };
  // + Terminal: a shell in the job's worktree, opened (or an idle one reused) and then shown.
  const addTerminal = () =>
    terminal.mutate(undefined, {
      onSuccess: (opened) => pick(`tab:${opened.tab_id}`),
      onError: (error: Error) => toast.show({ tone: "danger", title: "No terminal opened", description: error.message }),
    });
  return (
    <article aria-label={job.title} className="flex min-h-full flex-col gap-3 p-3 md:h-full md:min-h-0 md:p-4">
      <JobHeader job={job} />
      {job.dir && <Preview job={job} />}
      <div className="flex flex-wrap items-center gap-2">
        {space && (
          <SpaceTabStrip
            id={id}
            label={`Tabs in ${job.id}'s Space`}
            tabs={space.tabs}
            value={herdrTab?.id ?? ""}
            onChange={(tabId) => pick(`tab:${tabId}`)}
            onAddTerminal={space.workspace.kind === "job" ? addTerminal : undefined}
            onAddAgent={agentDir ? () => setStarting(true) : undefined}
            adding={terminal.isPending}
          />
        )}
        <Tabs<"changes" | "details">
          id={id}
          label="Job views"
          className="ml-auto max-w-full overflow-x-auto"
          value={herdrTab ? ("" as "details") : (view as "changes" | "details")}
          onChange={pick}
          items={[...(changes ? [{ value: "changes" as const, label: changesLabel, icon: hasReview(job) ? GitCompareArrows : FileDiff }] : []), { value: "details", label: "Details" }]}
        />
      </div>
      {agentDir && <StartAgentSheet open={starting} onClose={() => setStarting(false)} dir={agentDir} projectId={job.project_id ?? undefined} where={shortTitle(job.title, 40)} />}
      {herdrTab ? (
        <SpaceTabBody key={herdrTab.id} id={id} tab={herdrTab} view={agentView} />
      ) : (
        <TabPanel id={id} value={view} className="flex min-h-0 flex-1 flex-col gap-3 md:overflow-y-auto">
          {view === "details" && (
            <Overview
              job={job}
              openTerminal={() => {
                if (!agentTab) return void toast.show({ tone: "warning", title: "Its agent is not in the session any more" });
                setTab(`tab:${agentTab}`);
                setAgentView("screen");
              }}
              openReview={() => pick("changes")}
            />
          )}
          {view === "changes" && hasReview(job) && <ReviewPanel job={job} />}
          {view === "changes" && hasChanges(job) && <EmbeddedDiff who={{ kind: "job", id: job.id }} />}
        </TabPanel>
      )}
    </article>
  );
}

/** A job in a folder of its own that is not a worktree (those have the Review tab): its diff is the
 * folder's changes since it started (DESIGN.md 6.21). Reviewers read, they do not change. */
function hasChanges(job: Detail): boolean {
  return !hasReview(job) && !!(job.work_dir || job.dir) && !job.review_of && job.role !== "reviewer";
}

function JobHeader({ job }: { job: Detail }) {
  // The board's own chip leads (lib/jobs.ts nextStep), so the card, the detail and the counts say
  // one thing (R10 Opus B3, F15; Fable "a job chip and its detail disagree"). The acceptance verdict
  // follows only when it adds to that and nothing has overtaken it (comments sent back, a merge).
  const chip = nextStep(job);
  const accept = verdictBeside(job, chip.label);
  // The project and what it is doing (DESIGN.md 12.13), in the header and the browser's tab.
  const project = useProjects().data?.projects.find((candidate) => candidate.id === job.project_id);
  usePageTitle(`${project?.name ?? "Home"} · ${shortTitle(job.title, 40)}`);
  return (
    <header className="flex flex-col gap-1.5">
      <p className="text-2xs text-muted">
        {project ? (
          <Link to="/projects/$slug" params={{ slug: project.slug }} className="inline-flex min-h-11 min-w-11 items-center hover:text-heading hover:underline md:min-h-0 md:min-w-0">
            {project.name}
          </Link>
        ) : (
          <Link to="/home" className="inline-flex min-h-11 min-w-11 items-center hover:text-heading hover:underline md:min-h-0 md:min-w-0">
            Orchestrator
          </Link>
        )}{" "}
        ›
      </p>
      <h2 className="break-words text-base font-semibold leading-snug text-heading">{job.title}</h2>
      <div className="flex flex-wrap items-center gap-1.5">
        <Chip tone={chip.tone}>{chip.label}</Chip>
        {accept && (
          <Chip tone={accept.tone} title={accept.title}>
            {accept.label}
          </Chip>
        )}
        <Chip mono>{job.id}</Chip>
        {job.engine !== "claude" && <Chip>{job.engine}</Chip>}
        {job.model && <Chip mono>{job.model}</Chip>}
        {job.nudges > 0 && <Chip tone="warning">{job.nudges} nudges</Chip>}
        {job.restarts > 0 && <Chip tone="warning">{job.restarts} restarts</Chip>}
      </div>
      <Ownership job={job} />
      <EngineNote engine={job.engine} />
      {/* One line: the folder's last two parts and the branch; the whole path is the tooltip (R10 Fable: three lines of mono on every header). */}
      <p className="truncate font-mono text-2xs text-muted" title={job.work_dir || job.dir || undefined}>
        {shortPath(job.work_dir || job.dir) || (job.project_id ? "the project's lead" : "orchestrator")}
        {job.worktree_branch && ` · ${job.worktree_branch}`}
      </p>
      {!isFinished(job.state) && job.doing_now && (
        <p className="text-sm text-body">
          <span className="text-muted">Doing now: </span>
          {job.doing_now}
          {job.last_activity_at && <span className="text-2xs text-muted"> · active {relativeTime(job.last_activity_at)}</span>}
        </p>
      )}
      <WaitLine job={job} />
    </header>
  );
}

/**
 * Who owns the job and what it delegated (DESIGN.md 22.4): the chain from the human down, each
 * job in it a link, and the jobs it started below.
 */
function Ownership({ job }: { job: Detail }) {
  const jobs = useJobs();
  const projects = useProjects();
  const navigate = useNavigate();
  const all = jobs.data ?? [];
  const projectName = job.project_id ? projects.data?.projects.find((project) => project.id === job.project_id)?.name : undefined;
  const chain = ownershipChain(job, all, projectName);
  const children = childrenOf(job, all);
  const open = (id: string) => void navigate({ to: "/jobs", search: (previous: Record<string, unknown>) => ({ ...previous, job: id }) } as never);
  return (
    <div className="flex flex-col gap-1 text-xs">
      <nav aria-label="Owned by" className="flex flex-wrap items-center gap-1 text-muted">
        {chain.map((link, index) => (
          <span key={index} className="inline-flex items-center gap-1">
            {index > 0 && <span aria-hidden>→</span>}
            {link.jobId && link.jobId !== job.id ? (
              <button type="button" onClick={() => open(link.jobId!)} className="font-mono text-accent hover:underline">
                {link.label}
              </button>
            ) : (
              // The job itself: its role (its id is in the header already: R10 Fable "one id, four times").
              <span className="text-heading">{link.jobId === job.id ? job.role : link.label}</span>
            )}
          </span>
        ))}
      </nav>
      {children.length > 0 && (
        <ul aria-label="Jobs it started" className="flex flex-wrap items-center gap-1">
          <span className="text-muted">Started:</span>
          {children.map((child) => (
            <li key={child.id}>
              <button type="button" onClick={() => open(child.id)} className="rounded border border-border px-1.5 py-0.5 text-left hover:bg-hover">
                <span className="font-mono">{child.id}</span> <span className="text-body">{child.title}</span> <span className="text-muted">· {child.state.replace("_", " ")}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** The acceptance verdict as a second chip, or null when the next-step chip already says it or something overtook it. */
function verdictBeside(job: Detail, step: string): ReturnType<typeof acceptChip> {
  const accept = acceptChip(job);
  if (!accept || job.state === "in_review" || job.changes_state || job.land_state) return null;
  if (job.accept_state === "unverified" && step.includes("not checked")) return null;
  return step.toLowerCase().includes(accept.label.toLowerCase()) ? null : accept;
}


// ---- Overview ------------------------------------------------------------------------------

function Overview({ job, openTerminal, openReview }: { job: Detail; openTerminal: () => void; openReview: () => void }) {
  const open = job.questions.filter((question) => question.status === "open");
  const settled = job.questions.filter((question) => question.status !== "open");
  // Rescue buttons for a job's own agent; a standing agent (a lead, the orchestrator) has its own
  // controls, and restart-agent refuses its jobs.
  const rescuable = !isFinished(job.state) && !!job.pane_id && !job.agent_name.startsWith("lead-") && job.agent_name !== "orchestrator" && job.accept_state !== "checking";
  const talkable = !isFinished(job.state) && !!job.pane_id;
  // A waiting agent that said something: its words and the reply box come first, the rescue
  // buttons folded under them (R10 Fable F2, Opus F3: the one sentence the agent said, and the
  // answer to it, were 1.5 screens down under eight buttons of equal weight).
  const replyFirst = talkable && !!job.last_message && (job.stuck || job.state === "needs_you" || job.state === "blocked");
  return (
    <>
      <StuckBanner job={job} openTerminal={openTerminal} openReview={openReview} />
      {/* Why it waits for you and what each choice does, before anything else (j_114). */}
      <HeldForYouCard held={job.held_for_you} />
      {replyFirst ? (
        <>
          <LastMessage job={job} />
          <JobMessageBox job={job} />
          {rescuable && <RescuePanel job={job} title="Other ways to get it moving" />}
        </>
      ) : (
        <>
          {rescuable && <RescuePanel job={job} defaultOpen={job.stuck || job.state === "needs_you"} />}
          <LastMessage job={job} />
        </>
      )}
      {job.state === "in_review" && job.accept_state === "checking" && (
        <Banner tone="info" icon={GitCompareArrows}>
          The agent said it is done; crowsnest is checking before it believes it: {job.accept_detail}
        </Banner>
      )}
      {job.state === "in_review" && job.accept_state !== "checking" && (
        <Banner tone="info" icon={GitCompareArrows} action={<Button compact onClick={openReview}>Open the review</Button>}>
          In review, round {job.review_round ?? 1} of 2: a reviewer agent is looking at the change.
        </Banner>
      )}
      {readyToLand(job) && job.state === "done" && (
        <Banner tone="success" icon={GitCompareArrows} action={<Button compact variant="primary" onClick={openReview}>Review and land</Button>}>
          Finished in its worktree{job.review_verdict === "approve" ? ", review approved" : ""}: merge it, open a pull request, or discard it.
        </Banner>
      )}
      {job.state === "blocked" && <Banner tone="warning">Blocked: {job.blocked_reason}</Banner>}
      {/* What the agent did comes before the evidence about it (R11 Fable F2). */}
      {job.state === "done" && <Result job={job} />}
      <PagesCard filter={{ job: job.id }} from={`/jobs?job=${job.id}`} />
      <ChangesCard job={job} />
      <EvidenceCard job={job} />
      <BudgetCard job={job} />
      {job.state === "needs_you" && job.cause === "review" && job.review_md && (
        <Card title={`Review findings (round ${job.review_round ?? 1})`} tone="danger">
          <Markdown className="text-sm">{withoutVerdict(job.review_md)}</Markdown>
        </Card>
      )}
      {job.state === "failed" && <FailedBanner job={job} />}
      {keepsUnfinishedWork(job) && (
        <Banner
          tone="warning"
          icon={FolderGit2}
          action={
            <Button compact icon={GitCompareArrows} onClick={openReview}>
              Review or discard
            </Button>
          }
        >
          This job's agent, worktree and branch are still here. Crowsnest never removes unfinished work by itself: look at it, then discard it to
          stop the agent and remove all three.
        </Banner>
      )}
      {open.map((question) => (
        <Card key={question.id} title={`Question ${question.id}`} tone="danger" bodyClassName="p-0">
          <QuestionDetail id={question.id} />
        </Card>
      ))}
      {talkable && !replyFirst && <JobMessageBox job={job} />}
      <Card title="Brief">
        <Markdown className="text-sm">{job.brief_md}</Markdown>
        {job.done_when && <p className="mt-2 text-xs text-muted">Done when: {job.done_when}</p>}
      </Card>
      <JobFiles jobId={job.id} />
      <SpendSection spend={job.spend} turns={job.spend_turns} />
      {job.pane_id && !job.agent_name.startsWith("lead-") && (
        <AgentInstructionsCard subject={job.id} restart={{ kind: "job", id: job.id }} who={`${job.id}'s agent`} canRestart={!isFinished(job.state)} />
      )}
      {settled.length > 0 && (
        <Card title="Answered questions">
          <ul className="flex flex-col gap-1 text-xs">
            {settled.map((question) => (
              <li key={question.id}>
                <span className="font-mono text-muted">{question.id}</span> {question.title} <span className="text-muted">→ {jobAnswerText(question)}</span>
              </li>
            ))}
          </ul>
        </Card>
      )}
      <JobRulesCard jobId={job.id} finished={isFinished(job.state)} />
      <Timeline events={job.timeline} />
      {!isFinished(job.state) && <CancelJob id={job.id} effect={cancelEffect(job)} />}
    </>
  );
}

/** Why the job is stuck, in words, and the one action that fits it. */
function StuckBanner({ job, openTerminal, openReview }: { job: Detail; openTerminal: () => void; openReview: () => void }) {
  const action = actionFor(job);
  const run = useJobAction(job.id);
  const startAnyway = useStartAnyway();
  const guard = useJobGuard(job.id);
  const navigate = useNavigate();
  const toast = useToast();
  if (!action || (!job.stuck && job.state !== "needs_you" && job.cause !== "held")) return null;
  const retry = retryLabel(job);
  // Never recommend the nudge that already failed, nor a nudge to an agent that asked a question:
  // the one action is a reply (R10 Fable F2, Opus F3).
  const asked = askedInProse(job.last_message);
  const reply = action === "nudge" && !!job.pane_id && !isFinished(job.state) && (asked || job.nudges >= 2);
  const press = () => {
    if (reply) {
      const box = document.querySelector<HTMLTextAreaElement>('form[aria-label="Message the agent"] textarea');
      box?.scrollIntoView({ block: "center" });
      return box?.focus();
    }
    if (action === "terminal") return openTerminal();
    if (action === "review") return openReview();
    if (action === "budget") return document.querySelector('[aria-label="Budget"]')?.scrollIntoView({ behavior: "smooth", block: "center" });
    if (action === "recheck")
      return void guard.mutateAsync("recheck").then(
        () => toast.show({ tone: "success", title: "Running the check again" }),
        (error: Error) => toast.show({ tone: "danger", title: "Not started", description: error.message }),
      );
    if (action === "start")
      return void startAnyway.mutateAsync(job.id).then(
        () => toast.show({ tone: "success", title: "Starting it now, past the limits" }),
        (error: Error) => toast.show({ tone: "danger", title: "Not started", description: error.message }),
      );
    if (action === "inbox") return void navigate({ to: "/inbox", search: { q: job.questions.find((question) => question.status === "open")?.id } });
    // mutateAsync: a nudge that works clears the stuck flag, and the refetch removes this banner
    // before mutate's own callbacks would run (see DialogCard).
    run.mutateAsync(action === "retry" || action === "resume" ? "resume" : "nudge").then(
      () => toast.show({ tone: "success", title: actionLabels[action] + ": done" }),
      (error: unknown) => toast.show({ tone: "danger", title: actionLabels[action] + " failed", description: error instanceof Error ? error.message : String(error) }),
    );
  };
  return (
    <Banner
      tone={job.cause === "held" ? "info" : job.state === "needs_you" ? "danger" : "warning"}
      role="alert"
      action={
        <Button
          compact
          variant="warning"
          icon={reply ? MessageSquare : action === "terminal" ? SquareTerminal : action === "nudge" ? Zap : action === "start" ? Play : action === "review" ? GitCompareArrows : RefreshCw}
          onClick={press}
          disabled={run.isPending || startAnyway.isPending || guard.isPending}
        >
          {reply ? "Reply" : actionLabels[action]}
        </Button>
      }
    >
      {asked ? (
        <>
          {/* Its own words are under the banner: never "without saying why" above them (R11 Opus F-new 9). */}
          <strong className="font-semibold">Asked in its message</strong>
          <span>: answer it below</span>
        </>
      ) : (
        <>
          {/* It did say something, below: "without saying where it stands" contradicted it (R12). */}
          <strong className="font-semibold">
            {job.cause === "unresponsive" && job.last_message ? "Stopped without declaring a state; its last message is below" : job.cause_text}
          </strong>
          {job.cause_detail && <span>: {job.cause_detail.replace(/\.\s*$/, "")}</span>}
          {/* The nudges are counted in the detail above; say only what to do (R11 Opus F-new 9: one count). */}
          {reply && <span>. Say what it should do.</span>}
        </>
      )}
      <HelpButton topic={causeHelpTopic(job.cause)} what={`why: ${job.cause_text}`} className="ml-1 align-middle" />
      {retry && <span className="block text-xs">{retry} (attempt {job.retry_count + 1})</span>}
    </Banner>
  );
}

function Result({ job }: { job: Detail }) {
  return (
    <Card title="Result" actions={<CheckCircle2 className="h-4 w-4 text-success" aria-label="Done" />}>
      <Markdown className="text-sm">{withoutVerdict(job.result_md)}</Markdown>
      <div className="mt-3 grid gap-3 sm:grid-cols-2">
        <Evidence title="Verified (reported by the agent)" items={job.verified} empty="Nothing was verified." tone="text-success" />
        <Evidence title="Not verified (reported by the agent)" items={job.not_verified} empty="Nothing left unverified." tone="text-warning" />
      </div>
      <PublishedLine job={job.id} />
    </Card>
  );
}

function Evidence({ title, items, empty, tone }: { title: string; items: string[]; empty: string; tone: string }) {
  return (
    <section aria-label={title}>
      <h3 className={`mb-1 text-xs font-semibold ${tone}`}>{title}</h3>
      {items.length === 0 ? (
        <p className="text-xs text-muted">{empty}</p>
      ) : (
        <ul className="list-disc pl-4 text-xs text-body">
          {items.map((item) => (
            <li key={item}>{item}</li>
          ))}
        </ul>
      )}
    </section>
  );
}

const eventTones: Record<string, string> = {
  nudge: "text-warning",
  stuck: "text-warning",
  fail: "text-danger",
  done: "text-success",
  restart: "text-warning",
  retry: "text-warning",
  question: "text-accent",
  accept: "text-accent",
  budget: "text-warning",
  wake: "text-accent",
};

function Timeline({ events }: { events: JobEvent[] }) {
  return (
    <Card title="Timeline" bodyClassName="p-0">
      <ol aria-label="Timeline" className="divide-y divide-border">
        {[...events].reverse().map((event) => (
          <li key={event.id} className="flex gap-2 px-3 py-1.5 text-xs">
            <time dateTime={event.at} title={new Date(event.at).toLocaleString()} className="w-16 shrink-0 text-2xs text-muted">
              {relativeTime(event.at)}
            </time>
            <span className={`w-16 shrink-0 font-mono text-2xs ${eventTones[event.kind] ?? "text-muted"}`}>{event.kind}</span>
            <span className="min-w-0 flex-1 break-words text-body">{event.summary}</span>
          </li>
        ))}
      </ol>
    </Card>
  );
}

function CancelJob({ id, effect }: { id: string; effect: string }) {
  const [confirming, setConfirming] = useState(false);
  const run = useJobAction(id);
  const toast = useToast();
  if (!confirming) {
    return (
      <Button compact variant="ghost" icon={Ban} className="self-start" onClick={() => setConfirming(true)}>
        Cancel job
      </Button>
    );
  }
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs text-body">
      Cancel {id}? {effect}
      <Button
        compact
        variant="danger"
        disabled={run.isPending}
        onClick={() => run.mutate("cancel", { onError: (error) => toast.show({ tone: "danger", title: "Not cancelled", description: error.message }) })}
      >
        Cancel the job
      </Button>
      <Button compact variant="ghost" onClick={() => setConfirming(false)}>
        Keep it
      </Button>
    </div>
  );
}

// ---- Conversation and terminal -----------------------------------------------------------

/**
 * A failed job's way on (R11 Fable F5: its sheet had the reason and no action): Give it again opens
 * the job form on the same project with the brief in it, to send as is or changed; Dismiss takes
 * it out of Needs you (it stays on the board and in history).
 */
function FailedBanner({ job }: { job: Detail }) {
  const [again, setAgain] = useState(false);
  const projects = useProjects();
  const project = job.project_id ? projects.data?.projects.find((candidate) => candidate.id === job.project_id) : undefined;
  const attention = useAttention();
  const dismiss = useAttentionAction();
  const queued = attention.data?.items.some((item) => item.id === `job:${job.id}`) ?? false;
  const toast = useToast();
  const giveAgain = () => {
    offerJobDraft({ brief: job.brief_md });
    setAgain(true);
  };
  return (
    <>
      <Banner
        tone="danger"
        icon={CircleSlash}
        action={
          <span className="flex flex-wrap gap-1.5">
            <Button compact variant="primary" icon={RefreshCw} onClick={giveAgain}>
              Give it again
            </Button>
            {queued && (
              <Button
                compact
                variant="ghost"
                disabled={dismiss.isPending}
                onClick={() =>
                  void dismiss.mutateAsync({ action: "dismiss", id: `job:${job.id}` }).then(
                    () => toast.show({ tone: "success", title: `Dismissed: ${job.id} is out of Needs you` }),
                    (error: Error) => toast.show({ tone: "danger", title: "Not dismissed", description: error.message }),
                  )
                }
              >
                Dismiss
              </Button>
            )}
          </span>
        }
      >
        Failed: {job.fail_reason}
      </Banner>
      <Sheet open={again} onClose={() => setAgain(false)} title={project ? `Give it again, to ${project.name}` : "Give it again"}>
        <NewJobForm project={project} autoFocus ownDraft />
      </Sheet>
    </>
  );
}
