// The job view's acceptance, budget and wait panels (DESIGN.md 6.15 to 6.18): crowsnest's own
// evidence for a finished coding job (the check it ran, against which commit, its output) with
// "Run the check again" and "Ask an agent to rebase"; the budget against its limits with Raise,
// Let it finish this step and Stop; who owns the wait and what ends it, with Wake it; and what
// the agent last said when it ended a turn.
import { AlarmClock, Gauge, GitMerge, MessageSquareQuote, RefreshCw, ShieldCheck, Square, StepForward } from "lucide-react";
import { quotedReply } from "../../lib/protocol";
import { useState } from "react";
import { acceptChip, budgetRows, checkedIn, durationText, type Evidence } from "../../lib/accept";
import { relativeTime } from "../../lib/format";
import { isFinished, waitOwnerText, type JobDetail as Detail, type Job } from "../../lib/jobs";
import { useJobAction, useJobGuard, useSetBudget, type GuardAction } from "../../lib/queries";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Chip } from "../ui/Chip";
import { useToast } from "../ui/toast-context";
import { HelpButton } from "../help/HelpButton";

function useGuard(id: string) {
  const run = useJobGuard(id);
  const toast = useToast();
  const press = (action: GuardAction, done: string) =>
    // mutateAsync: the action can remove the card it was pressed on (R12 M2/M3).
    void run.mutateAsync(action).then(
      () => toast.show({ tone: "success", title: done }),
      (error: Error) => toast.show({ tone: "danger", title: "Not done", description: error.message }),
    );
  return { press, pending: run.isPending };
}

/** crowsnest's evidence: the check it ran itself, pinned to a commit. */
export function EvidenceCard({ job }: { job: Detail }) {
  const guard = useGuard(job.id);
  const chip = acceptChip(job);
  if (!job.accept_state) return null;
  const evidence = job.evidence;
  // Unverified means the project has no check command: there is nothing to run again (R10 Fable).
  // Never offered while a fix job holds the branch: the server refuses it then (R11 Opus F-new 10).
  const canRecheck =
    (job.state === "done" ||
      (job.state === "needs_you" && job.cause === "check") ||
      // Held for its review with stale or failed evidence: re-checked as evidence only (j_147).
      (job.state === "needs_you" && job.cause === "review" && (job.accept_state === "stale" || job.accept_state === "failed"))) && job.accept_state !== "checking" && job.accept_state !== "unverified" && !job.torn_down_at && !job.fix_job;
  // Not offered while a fix job makes the changes: the server refuses it then (R11 Opus F-new 10).
  return (
    <Card
      aria-label="crowsnest's check"
      title={
        <>
          <ShieldCheck className="h-4 w-4" aria-hidden />
          crowsnest's check
        </>
      }
      tone={job.accept_state === "failed" ? "danger" : job.accept_state === "stale" || job.accept_state === "needs_rebase" || job.accept_state === "unverified" ? "warning" : "default"}
      actions={
        <span className="flex items-center gap-1">
          {chip && <Chip tone={chip.tone} title={chip.title}>{chip.label}</Chip>}
          <HelpButton topic="concepts/acceptance#what-accepted-proves-and-what-it-does-not" what="what accepted proves" />
        </span>
      }
    >
      <p className="text-sm text-body">{job.accept_detail}</p>
      {job.no_commits_reason && <p className="mt-1 text-xs text-muted">No commits, because: {job.no_commits_reason}</p>}
      {evidence && (
        <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 text-xs">
          <dt className="text-muted">Command</dt>
          <dd className="break-all font-mono text-body">{evidence.command}</dd>
          <dt className="text-muted">Result</dt>
          <dd className={evidence.status === "passed" ? "text-success" : evidence.status === "running" ? "text-accent" : "text-danger"}>
            {evidence.status}
            {evidence.status !== "running" && ` · exit ${evidence.exit_code} · ${durationText(evidence.duration_ms)}`}
            {evidence.finished_at && <span className="text-muted"> · {relativeTime(evidence.finished_at)}</span>}
          </dd>
          <dt className="text-muted">Checked in</dt>
          <dd className="text-body" data-testid="checked-in">
            {checkedIn(evidence)}
          </dd>
          <dt className="text-muted">Commit</dt>
          <dd className="font-mono text-body">
            {evidence.commit.slice(0, 10)}
            {evidence.stale && evidence.head && <span className="text-warning"> (the branch is now at {evidence.head.slice(0, 10)})</span>}
          </dd>
        </dl>
      )}
      {(job.accept_state === "accepted" || evidence?.status === "passed") && <AcceptedMeans evidence={evidence} />}
      {evidence?.output_tail && (
        <details className="mt-2" open={evidence.status !== "passed"}>
          <summary className="cursor-pointer text-xs text-muted">The end of its output</summary>
          <pre className="mt-1 max-h-72 overflow-auto whitespace-pre-wrap break-words rounded border border-border bg-surface-raised p-2 font-mono text-2xs text-body">{evidence.output_tail}</pre>
        </details>
      )}
      {job.fix_job && <p className="mt-2 text-xs text-muted">Checked again when fix job {job.fix_job} is done.</p>}
      {(canRecheck || job.accept_state === "needs_rebase") && (
        <div className="mt-2 flex flex-wrap gap-2">
          {canRecheck && (
            <Button compact icon={RefreshCw} disabled={guard.pending} onClick={() => guard.press("recheck", "Running the check again")}>
              Run the check again
            </Button>
          )}
          {job.accept_state === "needs_rebase" && job.state === "done" && (
            <Button compact icon={GitMerge} disabled={guard.pending} onClick={() => guard.press("rebase", "An agent is bringing the branch up to date")}>
              Ask an agent to rebase
            </Button>
          )}
        </div>
      )}
    </Card>
  );
}

/**
 * The human's request for changes on a finished job (R9-C1): which fix job is making them, and the
 * one decision that lets the job land again. Land refuses it until then; a passing re-check alone
 * does not say the comments were addressed, so accepting is the human's.
 */
export function ChangesCard({ job }: { job: Job }) {
  const guard = useGuard(job.id);
  const state = job.changes_state;
  if (!state || job.land_state || job.torn_down_at) return null;
  const busy = !!job.fix_job || job.accept_state === "checking";
  const words =
    state === "requested"
      ? `You sent this job back with review comments. ${job.fix_job ? `Fix job ${job.fix_job}` : "A fix job"} is making the changes in its worktree; Land waits until they are made and you accept them.`
      : state === "fix_failed"
        ? "You sent this job back with review comments, and the fix job did not finish: the changes are not made. Send the comments again from the diff, or set the request aside to land the job as it is."
        : "The fix job made the changes you asked for. Look at the diff, then accept them: the job does not land until you do.";
  return (
    <Card
      aria-label="Changes requested"
      title={
        <>
          <MessageSquareQuote className="h-4 w-4" aria-hidden />
          {state === "made" ? "Changes made" : "Changes requested"}
        </>
      }
      tone={state === "fix_failed" ? "danger" : "warning"}
      actions={job.fix_job ? <Chip tone="accent">{job.fix_job}</Chip> : undefined}
    >
      <p className="text-sm text-body">{words}</p>
      {state !== "requested" && (
        <div className="mt-2 flex flex-wrap gap-2">
          <Button compact icon={ShieldCheck} disabled={guard.pending || busy} onClick={() => guard.press("resolve-changes", state === "made" ? "Changes accepted" : "Request set aside")}>
            {state === "made" ? "Accept the changes" : "Set the request aside"}
          </Button>
        </div>
      )}
    </Card>
  );
}

/**
 * What "accepted" proves, said plainly (R6-C02, R6-S4): the project's own check passed on that
 * commit, in a clean tree. The branch can change its check, so this is not independent evidence;
 * when it did, the files are named.
 */
export function AcceptedMeans({ evidence }: { evidence?: Evidence | null }) {
  const changed = evidence?.definition_changed ?? [];
  // Folded to one line (R11 Opus F-new 11, Fable F2: nine lines of caveat sat above the output on
  // the phone's Overview); a branch that changed its own check is said outright, never folded.
  return (
    <div className="mt-2 text-2xs text-muted">
      {changed.length > 0 && (
        <p className="mb-1 font-medium text-warning" data-testid="check-definition-changed">
          This branch changed its own check definition ({changed.join(", ")}): the pass is the branch's word about itself. Read those changes.
        </p>
      )}
      <details data-testid="accepted-means">
        <summary className="cursor-pointer">What a pass proves, and what it does not</summary>
      <p className="mt-1">
        Accepted means the project's own check passed on this commit, in a clean tree. The branch can change that check, so it is not independent
        evidence: the reviewer and you are the independent part.
      </p>
      {evidence?.mode === "sandbox" ? (
        <p className="mt-1">
          It ran in the project's sandbox, never on your Mac, in a fresh copy of exactly this commit that crowsnest checked the sandbox saw unchanged. The
          sandbox is shared with the project's other jobs, so something an earlier job left there can still affect a check.
        </p>
      ) : evidence?.mode === "isolated" ? (
        <p className="mt-1">
          It ran in an isolated copy of exactly this commit, with only what the project's prepare command installed: nothing the agent changed or left
          in its worktree reached it.
        </p>
      ) : (
        <p className="mt-1">
          It ran in the job's working tree, with the dependencies and caches there: the tree was clean, with the same content, at its start and its end,
          and the agent's tools were held meanwhile, but a process the agent left running could still have changed files and put them back. The
          project's "isolated check" rules that out.
        </p>
      )}
      </details>
    </div>
  );
}

/** The budget: each limit with what was used ("not measured" where crowsnest cannot see spend). */
export function BudgetCard({ job }: { job: Detail }) {
  const budget = job.budget;
  const guard = useGuard(job.id);
  const cancel = useJobAction(job.id);
  const set = useSetBudget(job.id);
  const toast = useToast();
  const [raising, setRaising] = useState(false);
  const [usd, setUsd] = useState("");
  const [minutes, setMinutes] = useState("");
  if (!budget || isFinished(job.state)) return null;
  const over = job.state === "needs_you" && job.cause === "budget";
  const rows = budgetRows(budget);
  const raise = () => {
    const body: { usd?: number; minutes?: number } = {};
    if (usd.trim()) body.usd = Number(usd);
    if (minutes.trim()) body.minutes = Number(minutes);
    void set.mutateAsync(body).then(
      () => {
        setRaising(false);
        toast.show({ tone: "success", title: "Budget changed" });
      },
      (error: Error) => toast.show({ tone: "danger", title: "Not changed", description: error.message }),
    );
  };
  return (
    <Card
      aria-label="Budget"
      actions={<HelpButton topic="concepts/budgets-limits-pause#budget-states" what="budget states" />}
      tone={over ? "danger" : budget.state === "warned" || budget.state === "grace" ? "warning" : "default"}
      title={
        <>
          <Gauge className="h-4 w-4" aria-hidden />
          Budget
          {budget.used.children > 0 && <span className="font-normal text-muted">(with {budget.used.children} delegated)</span>}
        </>
      }
    >
      {rows.length === 0 ? (
        <p className="text-xs text-muted">No limit set.</p>
      ) : (
        <ul className="flex flex-col gap-1.5">
          {rows.map((row) => (
            <li key={row.label} className="text-xs">
              <div className="flex justify-between gap-2">
                <span className="text-muted">{row.label}</span>
                <span className={row.share === null ? "italic text-muted" : "text-body"}>
                  {row.used} of {row.limit}
                </span>
              </div>
              {row.share !== null && (
                <div className="mt-0.5 h-1.5 rounded bg-surface-raised" aria-hidden>
                  <div
                    className={row.share >= 1 ? "h-1.5 rounded bg-danger" : row.share >= 0.8 ? "h-1.5 rounded bg-warning" : "h-1.5 rounded bg-accent"}
                    style={{ width: `${Math.min(100, Math.round(row.share * 100))}%` }}
                  />
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {!budget.used.measured && <p className="mt-1 text-2xs text-muted">This agent's spend is not measured: time and turns bound it.</p>}
      {budget.detail && <p className="mt-1 text-xs text-body">{budget.detail}</p>}
      <div className="mt-2 flex flex-wrap gap-2">
        <Button compact icon={Gauge} variant={over ? "primary" : "secondary"} onClick={() => setRaising(!raising)}>
          Raise the budget
        </Button>
        {over && (
          <>
            <Button compact icon={StepForward} disabled={guard.pending} onClick={() => guard.press("finish-step", "It may finish the step it is in")}>
              Let it finish this step
            </Button>
            <Button
              compact
              variant="danger"
              icon={Square}
              disabled={cancel.isPending}
              onClick={() => cancel.mutate("cancel", { onError: (error) => toast.show({ tone: "danger", title: "Not stopped", description: error.message }) })}
            >
              Stop the job
            </Button>
          </>
        )}
      </div>
      {raising && (
        <form
          className="mt-2 flex flex-wrap items-end gap-2 text-xs"
          onSubmit={(event) => {
            event.preventDefault();
            raise();
          }}
        >
          <label className="flex flex-col gap-0.5">
            <span className="text-muted">Dollars</span>
            <input aria-label="Budget in dollars" inputMode="decimal" value={usd} onChange={(event) => setUsd(event.target.value)} placeholder={String(budget.limits.usd || "")}
              className="h-9 w-24 rounded border border-border bg-surface px-2 text-body" />
          </label>
          <label className="flex flex-col gap-0.5">
            <span className="text-muted">Minutes</span>
            <input aria-label="Budget in minutes" inputMode="numeric" value={minutes} onChange={(event) => setMinutes(event.target.value)} placeholder={String(budget.limits.minutes || "")}
              className="h-9 w-24 rounded border border-border bg-surface px-2 text-body" />
          </label>
          <Button compact variant="primary" type="submit" disabled={set.isPending}>
            Save
          </Button>
        </form>
      )}
    </Card>
  );
}

/** Who owns the wait and what ends it, with Wake it for a blocked job. */
export function WaitLine({ job }: { job: Job }) {
  const guard = useGuard(job.id);
  if (isFinished(job.state) || !job.wake) return null;
  // Said elsewhere or saying nothing: a stuck job's banner already names the wait, and a running
  // agent waiting on its own next turn is just working (R10 Fable: "Waits on job-24: its next turn
  // (an undeclared stop is refused)" above the fold of every running job).
  if (job.stuck || (job.state === "running" && job.wait_owner === job.agent_name)) return null;
  return (
    <p className="flex flex-wrap items-center gap-1.5 text-xs text-body" aria-label="Who it waits on">
      <AlarmClock className="h-3.5 w-3.5 text-muted" aria-hidden />
      <span className="text-muted">Waits on</span> {waitOwnerText(job)}: {job.wake}
      {job.rechecks ? <span className="text-muted">· {job.rechecks} recheck{job.rechecks === 1 ? "" : "s"}</span> : null}
      <HelpButton topic="concepts/supervisor#waits-always-have-an-owner" what="who a wait belongs to" />
      {job.state === "blocked" && (
        <Button compact variant="ghost" disabled={guard.pending} onClick={() => guard.press("wake", "Woken")}>
          Wake it
        </Button>
      )}
    </p>
  );
}

/** What the agent last said when it ended a turn: on stuck and waiting jobs, so the human sees it. */
export function LastMessage({ job, clamp }: { job: Job; clamp?: boolean }) {
  const said = job.last_message ? quotedReply(job.last_message) : "";
  if (!said) return null;
  const waiting = job.stuck || job.state === "needs_you" || job.state === "blocked";
  if (!waiting) return null;
  return (
    // A span, not a blockquote: on the board it sits inside the card's button.
    <span role="note" aria-label="What the agent last said" className="flex gap-1.5 border-l-2 border-border-strong pl-2 text-xs text-body">
      <MessageSquareQuote className="mt-0.5 h-3.5 w-3.5 shrink-0 text-muted" aria-hidden />
      <span className={clamp ? "line-clamp-2 break-words" : "whitespace-pre-wrap break-words"}>
        {said}
        {job.last_message_at && !clamp && <span className="text-2xs text-muted"> · {relativeTime(job.last_message_at)}</span>}
      </span>
    </span>
  );
}
