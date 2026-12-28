// JobCard: one row of the board (DESIGN.md 12): title, its one chip (what happens next and who
// owns it, lib/jobs.ts nextStep; R8 replaced the state chip plus the acceptance chip), the
// progress line (one line of fixed height), "active 2m ago", open questions, nudges when there
// were any, the estimated spend, and the agent. A stuck job says why in words, and a job waiting on a retry counts down
// to it. The job's detail keeps the full facts.
import { Box, FolderKanban, MessageCircleQuestion, RotateCcw, Zap } from "lucide-react";
import { cn } from "../../lib/cn";
import { relativeTime } from "../../lib/format";
import { budgetChip } from "../../lib/accept";
import { cardLine, isFinished, nextOwnerText, nextStep, queuedFor, retryLabel, waitOwnerText, type Job } from "../../lib/jobs";
import { LastMessage } from "./AcceptPanels";
import { SpendChip } from "../spend/SpendChip";
import { EngineNote } from "./EngineNote";
import { Chip } from "../ui/Chip";
import { useContextMenu } from "../ui/Menu";
import { JobContextMenu } from "./JobContextMenu";
import { viewedText, type DiffProgress } from "../../lib/changes";

interface JobCardProps {
  job: Job;
  selected?: boolean;
  onSelect: (id: string) => void;
  /** The project's name, for a chip (the board shows it when it lists every project). */
  projectName?: string;
  /** How much of its diff is marked viewed, once its diff was opened (DESIGN.md 6.21). */
  progress?: DiffProgress;
  /** Select mode (j_125 plan, step 9): whether the card is chosen; undefined when not selecting. */
  chosen?: boolean;
  onChoose?: (id: string) => void;
}

export function JobCard({ job, selected, onSelect, projectName, progress, chosen, onChoose }: JobCardProps) {
  const menu = useContextMenu();
  const chip = nextStep(job);
  const line = cardLine(job);
  const retry = retryLabel(job);
  // The budget's own chip, unless the one chip already says the budget holds it.
  const budget = chip.label === "Held: budget" ? null : budgetChip(job.budget);
  // A job held by the fleet's usage limit is one banner, not a red card each (6.17).
  const limitHeld = job.cause === "limit" && /usage limit/.test(job.cause_detail);
  const active = job.last_activity_at ?? job.started_at ?? job.created_at;
  return (
    <li className={chosen !== undefined ? "flex items-stretch" : undefined}>
      {chosen !== undefined && (
        <label className="flex shrink-0 items-center pl-3">
          <input type="checkbox" className="h-5 w-5" aria-label={`Choose ${job.id}`} checked={chosen} onChange={() => onChoose?.(job.id)} />
        </label>
      )}
      <button
        type="button"
        data-nav-row
        onContextMenu={chosen === undefined ? menu.onContextMenu : undefined}
        onClick={() => (chosen !== undefined ? onChoose?.(job.id) : onSelect(job.id))}
        aria-current={selected || undefined}
        className={cn("flex w-full min-h-14 flex-col gap-1 px-3 py-2.5 text-left hover:bg-hover focus-visible:bg-hover", selected && "bg-selected")}
      >
        <span className="flex w-full items-start gap-2">
          <span className="min-w-0 flex-1 break-words text-sm font-medium text-heading">{job.title}</span>
          <Chip tone={chip.tone} title={`Next: ${chip.label}. ${nextOwnerText(chip.owner)}.`}>
            {chip.label}
          </Chip>
        </span>
        {/* One line, always there, cut with an ellipsis: a line that grew to two, shrank or went
            empty as the agent worked moved every card below it (the full line is its title and
            the job's detail). */}
        <span
          data-card-line
          title={line || undefined}
          className={cn("block h-4 w-full truncate text-xs leading-4", (job.stuck && !limitHeld) || job.state === "needs_you" ? "text-warning" : "text-body")}
        >
          {line}
        </span>
        {job.wake && job.state === "blocked" && (
          <span className="text-2xs text-muted">
            Waits on {waitOwnerText(job)}: {job.wake}
          </span>
        )}
        {job.wake && job.state === "queued" && !job.cause && (
          <span className="text-2xs text-muted">{queuedFor(job, projectName)}</span>
        )}
        {!limitHeld && <LastMessage job={job} clamp />}
        {(job.engine === "codex" || job.engine === "agy") && <EngineNote engine={job.engine} compact />}
        {progress && progress.total > 0 && (
          <span className="flex items-center gap-2 text-2xs text-muted">
            <span className="h-1 w-16 overflow-hidden rounded bg-surface-sunken" role="progressbar" aria-label="Files viewed" aria-valuemin={0} aria-valuemax={progress.total} aria-valuenow={progress.viewed}>
              <span className="block h-full bg-success" style={{ width: `${Math.round((progress.viewed / progress.total) * 100)}%` }} />
            </span>
            {viewedText(progress.viewed, progress.total)}
          </span>
        )}
        <span className="flex flex-wrap items-center gap-1 text-2xs text-muted">
          {/* A finished job's age is when it finished: its last activity said "1 min ago" of one that failed 5 h ago (R12). */}
          <span>
            {job.state === "queued"
              ? `queued ${relativeTime(job.created_at)}`
              : isFinished(job.state) && job.settled_at
                ? `finished ${relativeTime(job.settled_at)}`
                : `active ${relativeTime(active)}`}
          </span>
          {job.sandbox && (
            <Chip title={`Runs in the project's sandbox${job.sandbox_name ? ` (${job.sandbox_name})` : ""}: the VM is shared with this project’s other workers`}>
              <Box className="h-3 w-3" aria-hidden />
              sandboxed
            </Chip>
          )}
          {job.open_questions > 0 && (
            <Chip tone="danger" title="Open questions">
              <MessageCircleQuestion className="h-3 w-3" aria-hidden />
              {job.open_questions} {job.open_questions === 1 ? "question" : "questions"}
            </Chip>
          )}
          {job.nudges > 0 && (
            <Chip tone="warning" title="Times crowsnest sent the agent back to work">
              <Zap className="h-3 w-3" aria-hidden />
              {job.nudges} {job.nudges === 1 ? "nudge" : "nudges"}
            </Chip>
          )}
          {retry && (
            <Chip tone="warning">
              <RotateCcw className="h-3 w-3" aria-hidden />
              {retry}
            </Chip>
          )}
          {projectName && (
            <Chip tone="accent" title="Project">
              <FolderKanban className="h-3 w-3" aria-hidden />
              {projectName}
            </Chip>
          )}
          {budget && (
            <Chip tone={budget.tone} title={budget.title}>
              {budget.label}
            </Chip>
          )}
          <SpendChip spend={job.spend} />
          {/* One id per card: the job's. Its pane's name (job-14) is for Agents and the Terminal (R11 F-new 2). */}
          <Chip mono>{job.id}</Chip>
        </span>
      </button>
      {menu.used && <JobContextMenu job={job} at={menu.at} onOpen={onSelect} onClose={menu.close} />}
    </li>
  );
}
