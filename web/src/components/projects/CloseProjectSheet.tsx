// Close or archive a project (DESIGN.md 21.1.1). Both stop the same things, so both show the same
// list first: what stops, what closes, and the unsaved work that stays on disk. The server refuses
// if that has changed since; what it could not do is listed here and the project stays in the tree.
import { CircleAlert, CircleCheck, RefreshCw } from "lucide-react";
import { useState, type ReactNode } from "react";
import { tildePath } from "../../lib/browse";
import type { ProjectClosePlan, ProjectCloseResult, ProjectView } from "../../lib/projects";
import { useBrowsePlaces, useCloseProject, useProjectClosePlan } from "../../lib/queries";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { Sheet } from "../ui/Sheet";
import { SkeletonRows } from "../ui/Skeleton";
import { useToast } from "../ui/toast-context";

const count = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

export function CloseProjectSheet({ project, archive, open, onClose }: { project: ProjectView; archive: boolean; open: boolean; onClose: () => void }) {
  return (
    <Sheet open={open} onClose={onClose} title={`${archive ? "Archive" : "Close"} ${project.name}?`} size="md">
      {open && <CloseProject project={project} archive={archive} onClose={onClose} />}
    </Sheet>
  );
}

function CloseProject({ project, archive, onClose }: { project: ProjectView; archive: boolean; onClose: () => void }) {
  const plan = useProjectClosePlan(project.slug, true);
  const close = useCloseProject(project.slug);
  const toast = useToast();
  const [removing, setRemoving] = useState(false);
  const [left, setLeft] = useState<ProjectCloseResult>();
  const lookAgain = () => {
    setLeft(undefined);
    close.reset();
    void plan.refetch();
  };
  const run = (shown: ProjectClosePlan) =>
    // mutateAsync: archiving takes the row (and this sheet) away before mutate's callbacks would run.
    close
      .mutateAsync({ fingerprint: shown.fingerprint, archive, remove_worktrees: removing && shown.empty.length > 0 })
      .then((result) => {
        if (!result.done) {
          setLeft(result);
          return;
        }
        onClose();
        toast.show({ tone: "success", title: `${project.name} ${archive ? "archived" : "closed"}` });
      })
      .catch(() => undefined); // shown below
  let body: ReactNode;
  if (left) body = <Steps result={left} archive={archive} />;
  else if (plan.isError) body = <Banner tone="danger" role="alert">Could not read what it runs: {plan.error.message}</Banner>;
  else if (!plan.data || plan.isFetching) body = <SkeletonRows rows={4} label="Reading what it runs" />;
  else body = <Plan plan={plan.data} archive={archive} removing={removing} onRemoving={setRemoving} />;
  const ready = !left && plan.data && !plan.isFetching && !plan.isError;
  return (
    <div className="flex flex-col gap-4 p-4 text-sm text-body">
      {body}
      {close.isError && (
        <Banner tone="danger" role="alert">
          {close.error.message}
        </Banner>
      )}
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {left ? "Done" : "Cancel"}
        </Button>
        {left || plan.isError || close.isError ? (
          <Button icon={RefreshCw} onClick={lookAgain}>
            Look again
          </Button>
        ) : (
          <Button variant="danger" disabled={!ready || close.isPending} onClick={() => plan.data && void run(plan.data)}>
            {close.isPending ? "Stopping…" : archive ? "Archive" : "Close project"}
          </Button>
        )}
      </div>
    </div>
  );
}

function Plan({ plan, archive, removing, onRemoving }: { plan: ProjectClosePlan; archive: boolean; removing: boolean; onRemoving: (on: boolean) => void }) {
  const home = useBrowsePlaces(true).data?.home;
  const idle = !plan.lead_running && plan.jobs.length === 0 && plan.spaces.length === 0;
  const waiting = [
    ...(plan.holdings.questions ? [count(plan.holdings.questions, "open question")] : []),
    ...(plan.holdings.approvals ? [count(plan.holdings.approvals, "pending approval")] : []),
  ];
  return (
    <>
      {idle ? (
        <p>Nothing of it is running and it has no Space open.</p>
      ) : (
        <Section title="Stops">
          {plan.lead_running && <li>Its lead (the conversation is kept)</li>}
          {plan.jobs.map((job) => (
            <li key={job.id}>
              {job.id} {job.title} <span className="text-muted">· cancelled</span>
            </li>
          ))}
          {plan.spaces.map((space) => (
            <li key={space.id}>
              Space {space.label}
              <ul className="ml-4 text-xs text-muted">
                {space.panes.map((pane) => (
                  <li key={pane.id}>
                    {pane.tab}
                    {paneFact(pane)}
                  </li>
                ))}
              </ul>
            </li>
          ))}
          {waiting.length > 0 && <li>{waiting.join(" and ")} will go unanswered</li>}
        </Section>
      )}
      {plan.unsaved.length > 0 && (
        <Section title="Not saved anywhere else (stays on disk)">
          {plan.unsaved.map((work) => (
            <li key={work.path}>
              <span className="font-medium text-status-blocked">{work.text}</span>
              {work.job ? ` in ${work.job.id} ${work.job.title}` : work.main ? " in the project's folder" : ""}
              <span className="block break-all font-mono text-2xs text-muted">
                {tildePath(work.path, home)}
                {work.branch && ` · ${work.branch}`}
              </span>
            </li>
          ))}
        </Section>
      )}
      {plan.unread > 0 && <p>{count(plan.unread, "more checkout")} of this repository not looked at. Nothing in them is touched.</p>}
      {plan.no_remote && <p>This repository has no remote: its commits exist only on this machine.</p>}
      {plan.empty.length > 0 && (
        <label className="flex min-h-11 items-start gap-2 md:min-h-0">
          <input type="checkbox" checked={removing} onChange={(event) => onRemoving(event.target.checked)} className="mt-0.5 h-4 w-4 shrink-0 accent-[var(--color-accent)]" />
          <span>
            Also remove {count(plan.empty.length, "finished worktree")} with nothing in {plan.empty.length === 1 ? "it" : "them"} to lose
            <span className="block text-xs text-muted">{plan.empty.map((worktree) => `${worktree.job.id} ${worktree.job.title}`).join(", ")}</span>
          </span>
        </label>
      )}
      <p className="text-xs text-muted">
        Files, branches and commits stay where they are. {archive ? "It leaves the tree and takes no work until you unarchive it; its jobs, history and instructions are kept." : afterClose(plan)}
      </p>
    </>
  );
}

function paneFact(pane: ProjectClosePlan["spaces"][number]["panes"][number]): string {
  if (pane.agent) return ` · ${pane.agent}${pane.status === "working" ? ", working" : ""}`;
  if (pane.running.length > 0) return ` · running ${pane.running.join(", ")}`;
  return pane.unknown ? " · may be running something" : "";
}

/** What can start a closed project again, since it stays in the tree. */
function afterClose(plan: ProjectClosePlan): string {
  const again = [
    ...(plan.lead_start === "open" ? ["Its lead starts again when you open the project."] : []),
    ...(plan.lead_start === "always" ? ["Its lead starts again when crowsnest restarts."] : []),
    ...(plan.holdings.schedules ? [`Its ${plan.holdings.schedules === 1 ? "schedule still runs" : `${plan.holdings.schedules} schedules still run`}.`] : []),
  ];
  return ["It stays in the tree as closed; opening a terminal, a job or its lead opens it again.", ...again].join(" ");
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section aria-label={title}>
      <h3 className="text-xs font-semibold text-heading">{title}</h3>
      <ul className="mt-1 flex flex-col gap-1">{children}</ul>
    </section>
  );
}

function Steps({ result, archive }: { result: ProjectCloseResult; archive: boolean }) {
  return (
    <>
      <Banner tone="warning" role="alert">
        Not everything stopped{archive && !result.archived ? ", so it was not archived" : ""}.
      </Banner>
      <ul aria-label="What happened" className="flex flex-col gap-1">
        {result.steps.map((step) => (
          <li key={step.text} className="flex items-start gap-2">
            {step.ok ? <CircleCheck className="mt-0.5 h-4 w-4 shrink-0 text-muted" aria-label="Done" /> : <CircleAlert className="mt-0.5 h-4 w-4 shrink-0 text-status-blocked" aria-label="Failed" />}
            <span>
              {step.text}
              {step.error && <span className="block text-xs text-muted">{step.error}</span>}
            </span>
          </li>
        ))}
      </ul>
    </>
  );
}
