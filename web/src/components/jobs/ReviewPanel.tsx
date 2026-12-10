// ReviewPanel: a job's Review tab (DESIGN.md 6.11, 6.21). What the branch produced (commits
// ahead of its base, files and lines, whether the tree is clean and the branch pushed), the live
// diff viewer (components/changes: syntax-highlighted, with Viewed ticks tied to each file's
// content, "N files not viewed" here and in Land's confirmation); beside it the agent's own account
// (result, evidence, walkthrough) and the review rounds; and the Land actions, each behind a
// confirmation that says exactly what will happen. Diff text is rendered as text nodes only.
// Line comments left in the viewer have their own card here: how many wait to be sent, when they
// were last sent, and "Send N comments to the agent"; with Settings' "Require all files viewed
// before Land" on, unsent ones are named in Land's confirmation (a warning, never a block).
import { AlertTriangle, ChevronRight, Eye, GitBranch, GitMerge, GitPullRequest, Trash2 } from "lucide-react";
import { Link } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { cn } from "../../lib/cn";
import { confirmLines, landActions, landLabels, refusedForDirtyCheckout, verdictText, type LandAction, type ReviewView } from "../../lib/landing";
import { acceptChip } from "../../lib/accept";
import { isFinished, landedLine, readyToLand, type JobDetail } from "../../lib/jobs";
import { chipText, formatDuration } from "../../lib/spend";
import { whereText } from "../../lib/comments";
import { useJobGuard, useJobs, useLand, useLandOverride, useProjects, useReopen, useReview, useTeardown } from "../../lib/queries";
import { useDiffSummary } from "../../lib/changes-queries";
import { useComments } from "../../lib/comments-queries";
import { withoutVerdict } from "../../lib/protocol";
import { shortPathsIn } from "../../lib/format";
import { SendForm } from "../changes/Comments";
import { EmbeddedDiff } from "../changes/JobChanges";
import { Markdown } from "../Markdown";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { ChangesCard } from "./AcceptPanels";
import { Chip } from "../ui/Chip";
import { Revealed } from "../ui/Revealed";
import { SkeletonRows } from "../ui/Skeleton";
import { useToast } from "../ui/toast-context";
import { HelpButton } from "../help/HelpButton";

const actionIcons = { merge: GitMerge, pr: GitPullRequest, discard: Trash2 } as const;

/** The walkthrough's first line of prose, as plain text, for its folded summary. */
function walkthroughPreview(markdown: string): string {
  const line = markdown
    .split("\n")
    .map((text) => text.trim())
    .find((text) => text && !text.startsWith("#") && !text.startsWith("```"));
  return (line ?? "")
    .replace(/^[-*>\d.\s]+/, "")
    .replace(/\]\([^)]*\)/g, "]")
    .replace(/[*_`[\]]/g, "")
    .slice(0, 160);
}

export function ReviewPanel({ job }: { job: JobDetail }) {
  const query = useReview(job.id);
  if (query.isPending) return <SkeletonRows rows={6} label="Reading the worktree" />;
  if (query.isError) return <Banner tone="danger">Could not read the review: {query.error.message}</Banner>;
  const view = query.data;
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <ChangesCard job={job} />
      <LandCard job={job} view={view} />
      {/* The guide before the code: read the walkthrough, then the diff (R10 Fable Delight 6). */}
      {view.walkthrough_md && (
        // Folded to one line, so the diff stays near the top (F1); open it to read the guide first.
        // R11 (Opus F-new 8): a chevron and its first line, so it reads as something that opens.
        <details className="group rounded-md border border-border bg-surface">
          <summary className="flex min-h-11 cursor-pointer list-none items-center gap-1.5 px-3 text-sm md:min-h-9 [&::-webkit-details-marker]:hidden">
            <ChevronRight className="h-4 w-4 shrink-0 text-muted transition-transform group-open:rotate-90" aria-hidden />
            <span className="shrink-0 font-semibold text-heading">Walkthrough</span>
            <span className="min-w-0 truncate text-xs text-muted group-open:hidden">{walkthroughPreview(view.walkthrough_md)}</span>
          </summary>
          <div className="border-t border-border px-3 py-2">
            <Markdown className="text-sm">{view.walkthrough_md}</Markdown>
          </div>
        </details>
      )}
      {view.produced && <EmbeddedDiff who={{ kind: "job", id: job.id }} />}
      {view.produced && !view.land.state && <ReviewComments job={job} />}
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <div className="flex min-w-0 flex-col gap-3">
          <WriteBlocked job={job} view={view} />
          <Summary job={job} view={view} />
        </div>
        <aside aria-label="The agent's account" className="flex min-w-0 flex-col gap-3">
          {view.reviews.length > 0 && <Reviews view={view} />}
          <Card title="Result">
            {view.result_md ? <Markdown className="text-sm">{withoutVerdict(view.result_md)}</Markdown> : <p className="text-xs text-muted">No result yet.</p>}
            <EvidenceList title="Verified (reported by the agent)" items={view.verified} tone="text-success" />
            <EvidenceList title="Not verified (reported by the agent)" items={view.not_verified} tone="text-warning" />
          </Card>
        </aside>
      </div>
    </div>
  );
}

function EvidenceList({ title, items, tone }: { title: string; items: string[]; tone: string }) {
  if (items.length === 0) return null;
  return (
    <section aria-label={title} className="mt-2">
      <h3 className={cn("text-xs font-semibold", tone)}>{title}</h3>
      <ul className="list-disc pl-4 text-xs text-body">
        {items.map((item) => (
          <li key={item}>{item}</li>
        ))}
      </ul>
    </section>
  );
}

// ---- Comments ------------------------------------------------------------------------------

/** The job's line comments: the count, when they were last sent, and Send (the list is the viewer's). */
function ReviewComments({ job }: { job: JobDetail }) {
  const who = { kind: "job", id: job.id } as const;
  const comments = useComments(who);
  if (!comments.data || comments.data.comments.length === 0) {
    return (
      <p className="flex items-center gap-1 text-2xs text-muted">
        Comment on a line, a range, a change or a file in the diff above (select a line number, then c), and send them to the agent as one message.
        <HelpButton topic="how-to/review-changes#comments" what="line comments" />
      </p>
    );
  }
  return (
    <Card title="Comments" actions={<HelpButton topic="how-to/review-changes#comments" what="line comments" />}>
      <SendForm who={who} list={comments.data} />
    </Card>
  );
}

// ---- Land ----------------------------------------------------------------------------------

/** What each merge in this page took in, for the Landed card's line (the diff is gone after). */
const landedChanges = new Map<string, { files: number; added: number; deleted: number }>();

/**
 * The end of a land, a line that stays (R11 Fable Delight 2, Opus Delight: "Merged: Merged into
 * main" in a toast that sat over the chip): what landed, how big, what it cost and how long it
 * took from the brief, then the next job ready to land, one tap away.
 */
function Landed({ job, state, detail }: { job: JobDetail; state: string; detail?: string }) {
  const jobs = useJobs();
  const changes = landedChanges.get(job.id);
  const spend = chipText(job.spend)?.text;
  const took = job.landed_at ? formatDuration((new Date(job.landed_at).getTime() - new Date(job.created_at).getTime()) / 1000) : "";
  const facts = [
    changes ? `${changes.files} ${changes.files === 1 ? "file" : "files"} +${changes.added} −${changes.deleted}` : "",
    spend ?? "",
    took ? `${took} from brief` : "",
  ].filter(Boolean);
  const next = (jobs.data ?? []).find((candidate) => candidate.id !== job.id && readyToLand(candidate));
  return (
    <div className="flex flex-col gap-1" data-testid="landed-line">
      <p className="text-sm font-medium text-heading">
        {detail?.startsWith("https://") ? (
          <>
            {landedLine(state, "")}:{" "}
            <a href={detail} target="_blank" rel="noopener noreferrer" className="text-accent underline">
              {detail}
            </a>
          </>
        ) : (
          landedLine(state, detail)
        )}
      </p>
      {facts.length > 0 && <p className="font-mono text-xs text-muted">{facts.join(" · ")}</p>}
      {next && (
        <Link to="/jobs" search={{ job: next.id }} className="inline-flex min-h-11 items-center text-xs text-accent hover:underline md:min-h-0">
          Next to land: {next.title} →
        </Link>
      )}
    </div>
  );
}

function LandCard({ job, view }: { job: JobDetail; view: ReviewView }) {
  const [confirming, setConfirming] = useState<LandAction | null>(null);
  const [override, setOverride] = useState(false);
  // A refusal stays in the card with the way out, not only in a toast that disappears (R10 Opus B7).
  const [refusal, setRefusal] = useState<{ action: LandAction; message: string } | null>(null);
  const confirmRef = useRef<HTMLDivElement>(null);
  const options = view.land;
  // The commit on screen when the confirmation opened: the one "Yes" lands, whatever a refetch
  // brings meanwhile (R5-S4, R12-C1). If the branch moves, the confirmation closes (below).
  const [confirmedHead, setConfirmedHead] = useState(options.head);
  const plainLand = useLand(job.id, confirmedHead);
  const finished = isFinished(job.state) || (job.state === "needs_you" && job.cause === "review");
  // What Land merges is the committed work: its files not yet marked viewed (a warning, unless
  // Settings require them all viewed; then the server refuses with UNVIEWED).
  const committed = useDiffSummary({ kind: "job", id: job.id }, "committed", "", finished && !options.state && !options.torn_down);
  const unviewed = committed.data ? committed.data.total - committed.data.viewed : 0;
  const comments = useComments({ kind: "job", id: job.id }, !options.state && !!view.require_viewed);
  const unsent = view.require_viewed ? (comments.data?.drafts ?? 0) : 0;
  const overrideLand = useLandOverride(job.id, confirmedHead);
  const projects = useProjects();
  const project = job.project_id ? projects.data?.projects.find((candidate) => candidate.id === job.project_id) : undefined;
  const teardown = useTeardown();
  const toast = useToast();
  // The confirmation opens where the buttons were; bring "Yes, merge" into view on a phone.
  useEffect(() => {
    if (confirming) confirmRef.current?.scrollIntoView?.({ block: "nearest" });
  }, [confirming]);
  if (options.state) {
    return (
      <Card title="Landed">
        <Landed job={job} state={options.state} detail={options.detail} />
        {!options.torn_down && (
          <div className="mt-2 flex flex-wrap items-center gap-2 text-xs text-warning">
            <AlertTriangle className="h-4 w-4" aria-hidden /> The worktree is still there (see the timeline for why).
            <Button
              compact
              disabled={teardown.isPending}
              onClick={() =>
                void teardown.mutateAsync(job.id).then(
                  (result) =>
                    toast.show(result.torn_down ? { tone: "success", title: "Torn down" } : { tone: "warning", title: "Not torn down", description: result.teardown_error }),
                  (error: Error) => toast.show({ tone: "danger", title: "Teardown failed", description: error.message }),
                )
              }
            >
              Tear down again
            </Button>
          </div>
        )}
      </Card>
    );
  }
  // No code changes (j_114): a result to read, not a merge request. Closing it removes the
  // worktree and its branch, which adds nothing; nothing is lost.
  if (finished && job.accept_state === "no_changes") {
    return (
      <Card title="Nothing to land" aria-label="Nothing to land">
        <p className="text-sm text-body" data-testid="land-nothing">
          This job changed no code: its branch adds nothing to {options.base || "its base"}, so it was not checked or reviewed and there is nothing to
          merge. Its result is the report.
        </p>
        <div className="mt-2 flex flex-wrap items-center gap-2">
          {/* A discard pinned to the commit this card showed: a commit since (the agent carried on
              after a message) refuses it rather than deleting work nobody looked at. */}
          <Button
            compact
            disabled={plainLand.isPending || !options.allowed.discard}
            title={options.why?.discard}
            onClick={() =>
              void plainLand.mutateAsync("discard").then(
                (result) =>
                  toast.show(result.teardown_error ? { tone: "warning", title: "Closed, teardown incomplete", description: result.teardown_error } : { tone: "success", title: "Closed" }),
                (error: Error) => toast.show({ tone: "danger", title: "Not closed", description: error.message }),
              )
            }
          >
            Close: remove the worktree
          </Button>
          <span className="text-2xs text-muted">Stops its agent and removes the worktree and its branch (which adds nothing). Refused if anything is uncommitted.</span>
        </div>
      </Card>
    );
  }
  // While the job works, Land is one line: nothing can land yet, and the diff belongs above the
  // fold (R10 Fable F1: three disabled buttons and three sentences explaining them came first).
  if (!finished) {
    return (
      <p className="flex min-w-0 items-center gap-1.5 text-xs text-muted" data-testid="land-pending">
        <GitMerge className="h-3.5 w-3.5 shrink-0" aria-hidden />
        <span className="min-w-0 truncate">
          Lands when it finishes: <span className="font-mono"><Revealed text={options.branch} /> → <Revealed text={options.base || "?"} /></span>
        </span>
        <HelpButton topic="concepts/worktrees-and-landing#landing" what="landing" />
      </p>
    );
  }
  // crowsnest's evidence does not support this revision: merge and push need the explicit override.
  const blocked = (action: LandAction) => !!options.evidence && action !== "discard";
  const land = confirming && blocked(confirming) ? overrideLand : plainLand;
  const run = (action: LandAction) => {
    setRefusal(null);
    // mutateAsync: leaving the tab while it lands must not lose the half-done teardown's news.
    void land.mutateAsync(action).then(
      (result) => {
        setConfirming(null);
        if (committed.data) landedChanges.set(job.id, { files: committed.data.total, added: committed.data.added, deleted: committed.data.deleted });
        // Success is the Landed card's line, which stays; only a half-done teardown is news.
        if (result.teardown_error) toast.show({ tone: "warning", title: `${landLabels[action]}: done, teardown incomplete`, description: result.teardown_error });
      },
      (error: Error) => {
        setConfirming(null);
        setRefusal({ action, message: error.message });
      },
    );
  };
  const open = (action: LandAction) => {
    setOverride(false);
    setRefusal(null);
    setConfirmedHead(options.head);
    setConfirming(action);
  };
  // Not while the land itself runs: merging and tearing down may change what the review reports.
  if (confirming && confirmedHead !== options.head && !land.isPending) {
    setConfirming(null);
    setRefusal({ action: confirming, message: `The branch moved from ${confirmedHead?.slice(0, 7) ?? "its last commit"} to ${options.head?.slice(0, 7) ?? "another commit"} while you were confirming. Nothing was landed: look at the new changes first.` });
  }
  const reasons = landActions.filter((action) => options.why?.[action]);
  return (
    <Card
      title="Land"
      bodyClassName="flex flex-col gap-3 p-3"
      actions={
        <span className="flex min-w-0 items-center gap-1">
          <span className="min-w-0 truncate font-mono text-2xs text-muted">
            <Revealed text={options.branch} /> → <Revealed text={options.base || "?"} />
          </span>
          {/* What Accepted proves and what it does not: behind the "?" (R10 Fable F9, Opus F13). */}
          <HelpButton topic="concepts/worktrees-and-landing#landing" what="landing" />
        </span>
      }
    >
      {options.request && (
        <Banner tone="warning" className="rounded">An agent asked to {options.request === "pr" ? "push it and open a pull request" : options.request + " it"}; answer in the Inbox, or land it here.</Banner>
      )}
      {job.land_refused && !options.state && (
        <Banner tone="danger" role="alert" className="rounded">
          {job.land_refused}
        </Banner>
      )}
      {options.evidence && (
        <Banner tone="warning" className="rounded">
          crowsnest's evidence does not support landing this revision: {options.evidence_why}. Run the check again (or ask an agent to rebase) in the
          Overview; landing it anyway needs an explicit override.
        </Banner>
      )}
      <LandFacts job={job} view={view} unviewed={unviewed} total={committed.data?.total} />
      {options.base_protected && (
        <p className="text-xs text-warning">{options.base} is protected: Land never merges into it. Use the pull request.</p>
      )}
      {refusal && (
        <div role="alert" className="flex flex-col gap-1.5 rounded border border-danger/50 bg-danger/5 p-2.5 text-xs text-danger" data-testid="land-refused">
          <p>
            <span className="font-semibold">{landLabels[refusal.action]} refused:</span> <span title={refusal.message}>{shortPathsIn(refusal.message)}</span>
          </p>
          <span className="flex flex-wrap gap-2">
            {refusedForDirtyCheckout(refusal.message) && project && (
              <Link to="/projects/$slug" params={{ slug: project.slug }} className="inline-flex min-h-9 items-center rounded px-1 text-accent underline-offset-2 hover:underline md:min-h-6">
                Show the main checkout's changes
              </Link>
            )}
            <Button compact variant="secondary" disabled={land.isPending} onClick={() => open(refusal.action)}>
              Try again
            </Button>
          </span>
        </div>
      )}
      {confirming ? (
        <div ref={confirmRef} role="alertdialog" aria-label={`Confirm ${landLabels[confirming]}`} className="rounded border border-border-strong bg-surface-raised p-2.5 text-sm">
          <p className="font-semibold text-heading">{landLabels[confirming]}?</p>
          {confirmedHead && (
            <p className="text-muted">
              Commit <span className="font-mono" title={confirmedHead}>{confirmedHead.slice(0, 7)}</span>
            </p>
          )}
          <ul className="mt-1 list-disc pl-4 text-xs text-body">
            {confirmLines(confirming, options.branch, options.base).map((line) => (
              <li key={line}>{line}</li>
            ))}
          </ul>
          {/* The files not viewed are said once, in the facts line right above (R11 Fable: said twice). */}
          {confirming !== "discard" && unsent > 0 && (
            <p className="mt-1.5 text-xs text-warning">
              {unsent} comment{unsent === 1 ? " is" : "s are"} not sent to the agent yet:{" "}
              {comments.data?.comments
                .filter((comment) => comment.pending)
                .slice(0, 5)
                .map((comment) => `${comment.path} (${whereText(comment)})`)
                .join(", ")}
              {unsent > 5 ? ", …" : ""}. Landing does not send them.
            </p>
          )}
          {blocked(confirming) && (
            <label className="mt-1.5 flex items-start gap-2 text-xs text-warning">
              <input type="checkbox" checked={override} onChange={(event) => setOverride(event.target.checked)} className="mt-0.5" />
              <span>Land it anyway, over crowsnest's evidence ({options.evidence_why}).</span>
            </label>
          )}
          <details className="mt-1.5 text-2xs text-muted">
            <summary className="cursor-pointer">Exactly what happens</summary>
            <p className="mt-1 break-words">{options.confirm[confirming]}</p>
          </details>
          <div className="mt-2 grid grid-cols-2 gap-2 md:flex">
            <Button
              variant={confirming === "discard" ? "danger" : "primary"}
              disabled={land.isPending || (blocked(confirming) && !override)}
              onClick={() => run(confirming)}
            >
              {land.isPending ? "Working…" : `Yes, ${landLabels[confirming].toLowerCase()}`}
            </Button>
            <Button variant="secondary" onClick={() => setConfirming(null)}>
              Not now
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-2" role="group" aria-label="Land actions">
          {landActions
            .filter((action) => action !== "discard")
            .map((action) => (
              <Button
                key={action}
                compact
                variant={action === "merge" ? "primary" : undefined}
                icon={actionIcons[action]}
                disabled={!options.allowed[action] || land.isPending}
                title={options.why?.[action]}
                onClick={() => open(action)}
              >
                {landLabels[action]}
              </Button>
            ))}
          {/* Discard is quiet and apart: it is not the counterpart of Merge (R10 Fable F9, Opus F13). */}
          <button
            type="button"
            disabled={!options.allowed.discard || land.isPending}
            title={options.why?.discard}
            onClick={() => open("discard")}
            className="ml-auto inline-flex min-h-11 items-center gap-1 rounded px-2 text-xs text-danger hover:bg-danger/10 hover:underline disabled:opacity-50 md:min-h-7"
          >
            <Trash2 className="h-3.5 w-3.5" aria-hidden />
            {landLabels.discard}
          </button>
        </div>
      )}
      {!confirming && reasons.length > 0 && (
        <ul className="mt-2 text-2xs text-muted">
          {reasons.map((action) => (
            <li key={action}>
              {landLabels[action]}: {options.why?.[action]}
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

/**
 * The facts that decide a land, in one line: the reviewer's verdict, crowsnest's check and the
 * committed files not yet viewed ("committed": the diff viewer's own count covers uncommitted work
 * too, which Land does not merge; R10 Fable "counts disagree").
 */
function LandFacts({ job, view, unviewed, total }: { job: JobDetail; view: ReviewView; unviewed: number; total?: number }) {
  const verdict = view.reviews.at(-1);
  const check = acceptChip(job);
  if (!verdict && !check && unviewed === 0) return null;
  return (
    <p className="flex flex-wrap items-center gap-1.5 text-xs">
      {verdict && <Chip tone={verdict.verdict === "approve" ? "success" : verdict.verdict === "" ? "accent" : "warning"}>Reviewer: {verdictText(verdict.verdict)}</Chip>}
      {check && (
        <Chip tone={check.tone} title={check.title}>
          Check: {check.label}
        </Chip>
      )}
      {unviewed > 0 && total !== undefined && (
        <span className="inline-flex items-center gap-1 text-warning">
          <Eye className="h-3.5 w-3.5" aria-hidden /> {unviewed} of {total} committed files not viewed
        </span>
      )}
    </p>
  );
}

// ---- What it produced ----------------------------------------------------------------------

/**
 * Why the worktree is read only now: its Space is closed (Reopen opens it again, by the branch
 * crowsnest recorded when it made the worktree), or it was reopened and a proof failed, or it was
 * made before crowsnest marked worktrees (no Reopen: remove it by hand).
 */
function WriteBlocked({ job, view }: { job: JobDetail; view: ReviewView }) {
  const reopen = useReopen();
  const toast = useToast();
  if (!view.write_blocked || view.land.state || view.land.torn_down) return null;
  const canReopen = view.write_blocked.includes("reopen it first");
  const action = canReopen ? (
    <Button
      compact
      variant="secondary"
      disabled={reopen.isPending}
      onClick={() =>
        reopen.mutate(job.id, {
          onError: (error) => toast.show({ tone: "danger", title: "Not reopened", description: error instanceof Error ? error.message : String(error) }),
        })
      }
    >
      Reopen
    </Button>
  ) : undefined;
  return (
    <Banner tone="info" action={action}>
      Read only: {view.write_blocked}
    </Banner>
  );
}

function Summary({ job, view }: { job: JobDetail; view: ReviewView }) {
  const guard = useJobGuard(job.id);
  const toast = useToast();
  if (view.inspect_error) return <Banner tone="warning">The worktree could not be read: {view.inspect_error}</Banner>;
  const produced = view.produced;
  if (!produced) return <Banner tone="info">The worktree is gone; the result and review are kept.</Banner>;
  return (
    <Card title="What it produced" actions={<GitBranch className="h-4 w-4 text-muted" aria-hidden />}>
      <div className="flex flex-wrap gap-1.5 text-xs">
        <Chip mono><Revealed text={produced.branch} /></Chip>
        <Chip>{produced.ahead} commit{produced.ahead === 1 ? "" : "s"} ahead of {produced.base || "base"}</Chip>
        {produced.behind > 0 && <Chip tone="warning">{produced.behind} behind</Chip>}
        <Chip>
          {produced.files.length} files <span className="text-success">+{produced.added}</span> <span className="text-danger">−{produced.deleted}</span>
        </Chip>
        <Chip tone={produced.clean ? "success" : "warning"}>{produced.clean ? "clean tree" : `${produced.dirty.length} uncommitted`}</Chip>
        <Chip tone={produced.pushed ? "success" : "neutral"}>{produced.pushed ? "pushed" : "not pushed"}</Chip>
      </div>
      {produced.behind > 0 && produced.base && !view.land.state && (
        <Button
          compact
          variant="secondary"
          className="mt-2"
          icon={GitMerge}
          disabled={guard.isPending}
          title={`Merge ${produced.base} into this branch, in its worktree. Nothing is pushed; the check runs again.`}
          onClick={() =>
            // mutateAsync: the button goes once the branch is current.
            void guard.mutateAsync("update-from-base").then(
              () => toast.show({ tone: "success", title: `Updated from ${produced.base}` }),
              (error: Error) => toast.show({ tone: "danger", title: "Not updated", description: error.message }),
            )
          }
        >
          Update from {produced.base}
        </Button>
      )}
      {produced.commits.length > 0 && (
        <ul aria-label="Commits" className="mt-2 flex flex-col gap-0.5 text-xs">
          {produced.commits.map((commit) => (
            <li key={commit.hash} className="truncate">
              <span className="font-mono text-muted">{commit.hash.slice(0, 8)}</span> <Revealed text={commit.subject} />
            </li>
          ))}
        </ul>
      )}
      {!produced.clean && (
        <pre className="mt-2 overflow-x-auto rounded bg-surface-sunken p-2 font-mono text-2xs text-warning">{produced.dirty.join("\n")}</pre>
      )}
    </Card>
  );
}

// ---- Review rounds -------------------------------------------------------------------------

function Reviews({ view }: { view: ReviewView }) {
  const reviewed = view.reviewed_commit;
  const moved = reviewed && view.land.head && reviewed !== view.land.head && !view.land.state;
  return (
    <Card title="Review" actions={<HelpButton topic="concepts/acceptance#the-review-gate" what="the review gate" />}>
      {moved && (
        <p className="mb-2 text-xs text-warning">
          The branch has moved since this review: it looked at <span className="font-mono" title={reviewed}>{reviewed.slice(0, 7)}</span>. What came after was not reviewed.
        </p>
      )}
      <ol aria-label="Review rounds" className="flex flex-col gap-3">
        {view.reviews.map((round) => (
          <li key={round.job_id || `round-${round.round}`}>
            <div className="mb-1 flex flex-wrap items-center gap-1.5 text-xs">
              <span className="font-semibold text-heading">Round {round.round}</span>
              <Chip tone={round.verdict === "approve" ? "success" : round.verdict === "" ? "accent" : "warning"}>{verdictText(round.verdict)}</Chip>
              {round.job_id && <Chip mono>{round.job_id}</Chip>}
              {round.engine && <Chip>{round.engine}</Chip>}
            </div>
            {round.findings && <Markdown className="text-xs">{withoutVerdict(round.findings)}</Markdown>}
          </li>
        ))}
      </ol>
    </Card>
  );
}
