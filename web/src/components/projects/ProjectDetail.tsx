// ProjectDetail: one project in full (DESIGN.md 21): what and where it is, its Space's herdr tabs
// (DESIGN.md 12.12: the lead's tab on Chat with a Screen toggle, a shell's as a terminal), its lead
// (LeadControls), its jobs, its schedules (GET /schedule?project=id, with Run now and the Schedule
// sheet filtered to it), its own instruction layer (edited in place) and what its lead was
// started with, and its approval rules (ApprovalRulesCard, 8.7 Policy). Opening it tells the
// server once (?open=1), which starts a lead set to start "when I open the project".
import { useNavigate } from "@tanstack/react-router";
import { CalendarClock, FolderLock, ListTodo, Pencil, Play, Plus, RefreshCw } from "lucide-react";
import { Fragment, useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { endpoints, queryKeys } from "../../lib/api";
import { leadSubject } from "../../lib/instructions";
import { boardSections, type Job } from "../../lib/jobs";
import { relativeTime } from "../../lib/format";
import { projectSpace } from "../../lib/spaceTree";
import { leadRunning, type ProjectView } from "../../lib/projects";
import { useAddTerminal, useFleet, useJobs, useProject, useSchedule, useScheduleAction, useTrustProject } from "../../lib/queries";
import { nextDueText, targetOf } from "../../lib/schedule";
import { ApprovalRulesCard } from "../approvals/ApprovalRulesCard";
import { AgentInstructionsCard } from "../instructions/AgentInstructionsCard";
import { LayerEditor } from "../instructions/LayerEditor";
import { SpaceTabBody, SpaceTabStrip } from "../space/SpaceTabs";
import { JobCard } from "../jobs/JobCard";
import { ScheduleSheet } from "../schedule/SchedulePanel";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Chip } from "../ui/Chip";
import { SkeletonRows } from "../ui/Skeleton";
import { useToast } from "../ui/toast-context";
import { PathText } from "../ui/PathText";
import { AcceptCard } from "./AcceptCard";
import { AgentStartList } from "./AgentStartList";
import { ProjectChangesCard } from "../changes/ProjectChanges";
import { useDiffProgress } from "../../lib/changes-queries";
import { countParts } from "../../lib/counts";
import { PagesCard } from "../pages/PageList";
import { LeadControls } from "./LeadControls";
import { RepoConfigBanner } from "./RepoConfigBanner";
import { ArchiveButton, EditProjectSheet } from "./ProjectSheets";

export function ProjectDetail({ slug, tab }: { slug: string; tab?: string }) {
  const query = useProject(slug);
  useOpenProject(slug);
  if (query.isPending) return <SkeletonRows rows={8} label="Loading the project" />;
  if (query.isError) {
    return (
      <Banner tone="danger" role="alert" action={<Button compact icon={RefreshCw} onClick={() => void query.refetch()}>Retry</Button>}>
        Could not load {slug}: {query.error.message}
      </Banner>
    );
  }
  return <Detail project={query.data} tab={tab} />;
}

/** Tells the server the project was opened, once per mount (lead_start=open starts the lead). */
function useOpenProject(slug: string) {
  const queryClient = useQueryClient();
  const sent = useRef(false);
  useEffect(() => {
    if (sent.current) return;
    sent.current = true;
    endpoints
      .project(slug, true)
      .then((project) => queryClient.setQueryData(queryKeys.project(slug), project))
      .catch(() => {}); // the plain fetch shows any error
  }, [slug, queryClient]);
}

function Detail({ project, tab }: { project: ProjectView; tab?: string }) {
  const [editing, setEditing] = useState(false);
  return (
    <article aria-label={project.name} className="flex max-w-4xl flex-col gap-3 p-3 md:p-4">
      <header className="flex flex-col gap-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="min-w-0 break-words text-base font-semibold text-heading">{project.name}</h2>
          <Chip mono>{project.slug}</Chip>
          {project.archived && <Chip tone="warning">archived</Chip>}
          <span className="ml-auto flex flex-wrap gap-1">
            <Button compact variant="ghost" icon={Pencil} onClick={() => setEditing(true)}>
              Edit
            </Button>
            {project.archived && <ArchiveButton project={project} />}
          </span>
        </div>
        <p className="text-2xs text-muted">
          <PathText path={project.dir} />
          {/* The repository only when it is somewhere else, not the same folder seen through /private. */}
          {project.root_dir && project.root_dir.replace(/^\/private(?=\/)/, "") !== project.dir.replace(/^\/private(?=\/)/, "") && (
            <>
              {" · repository "}
              <PathText path={project.root_dir} />
            </>
          )}
        </p>
        {project.description && <p className="text-sm text-body">{project.description}</p>}
        <Defaults project={project} />
      </header>
      {project.folder_trusted === false && !project.archived && <TrustFolderBanner project={project} />}
      {project.codex_config && !project.codex_config.seen && !project.archived && <RepoConfigBanner project={project} engine="codex" />}
      {project.agy_config && !project.agy_config.seen && !project.archived && <RepoConfigBanner project={project} engine="agy" />}
      <ProjectSpace project={project} tab={tab} />
      <LeadControls project={project} />
      <ProjectChangesCard slug={project.slug} />
      <PagesCard filter={{ project: project.id }} from={`/projects/${project.slug}`} />
      <ProjectJobs project={project} />
      <ProjectSchedules project={project} />
      <ApprovalRulesCard projectRef={project.slug} archived={project.archived} />
      <AcceptCard projectId={project.id} />
      <Card title="Project instructions" aria-label="Project instructions">
        <LayerEditor scope="project" apiKey={String(project.id)} hint="The lead and every job agent of this project get this, after the global and role layers." />
      </Card>
      <AgentInstructionsCard subject={leadSubject(project.slug)} restart={{ kind: "lead", slug: project.slug }} who={`${project.name}'s lead`} canRestart={leadRunning(project.lead)} />
      <EditProjectSheet project={project} open={editing} onClose={() => setEditing(false)} />
    </article>
  );
}

/**
 * The project's folder is not trusted by Claude Code yet (DESIGN.md 8.2.1): its lead and its first
 * job will stop at the trust question. One press records the answer, as creating the project with
 * its box ticked would have; otherwise the question comes as a card when an agent starts.
 */
function TrustFolderBanner({ project }: { project: ProjectView }) {
  const trust = useTrustProject(project.slug);
  const toast = useToast();
  const press = () =>
    trust.mutate({ codex: project.codex_config?.fingerprint ?? "", agy: project.agy_config?.fingerprint ?? "" }, {
      onSuccess: (saved) => {
        const problem = (saved.trust ?? []).find((result) => result.status === "failed" || result.status === "skipped");
        if (saved.folder_trusted) toast.show({ tone: "success", title: `Agents may work in ${project.name}'s folder`, description: project.dir });
        if (problem) toast.show({ tone: "warning", title: `${problem.agent === "codex" ? "Codex" : "Claude Code"}: not recorded`, description: problem.detail ?? problem.status });
      },
      onError: (error) => toast.show({ tone: "danger", title: "The folder was not trusted", description: error.message }),
    });
  return (
    <Banner
      tone="info"
      icon={FolderLock}
      className="rounded"
      action={
        <Button compact variant="primary" disabled={trust.isPending} onClick={press}>
          Trust this folder
        </Button>
      }
    >
      <div className="flex flex-col gap-1.5">
        <span>
          Claude Code has not been told to trust this folder, so the lead and the first job here will stop to ask (you
          answer on their card). Trust it now if it is yours: agents may then read, edit and run files in it, whatever the
          folder carries for agents runs as soon as one starts, and its job worktrees inherit the answer.
        </span>
        <AgentStartList findings={project.agent_start ?? []} />
      </div>
    </Banner>
  );
}

/** The defaults its jobs get, as chips. */
function Defaults({ project }: { project: ProjectView }) {
  const chips: string[] = [];
  if (project.default_role) chips.push(`role ${project.default_role}`);
  if (project.default_engine) chips.push(project.default_engine);
  if (project.default_model) chips.push(project.default_model);
  if (project.default_isolate !== null) chips.push(project.default_isolate ? "own worktree" : "no worktree");
  if (project.permission_mode) chips.push(project.permission_mode);
  chips.push(`lead starts: ${project.lead_start}`);
  return (
    <div className="flex flex-wrap gap-1" aria-label="Defaults">
      {chips.map((chip) => (
        <Chip key={chip}>{chip}</Chip>
      ))}
    </div>
  );
}

/** The project's Space in herdr: its tabs, as herdr has them; a tab opens below (DESIGN.md 12.12). */
function ProjectSpace({ project, tab }: { project: ProjectView; tab?: string }) {
  const fleet = useFleet();
  const navigate = useNavigate();
  const [selected, setSelected] = useState(tab ?? "");
  const [asked, setAsked] = useState(tab);
  if (asked !== tab) {
    setAsked(tab);
    setSelected(tab ?? "");
  }
  const space = projectSpace(fleet.data, project.id);
  const terminal = useAddTerminal(space?.id ?? "");
  const toast = useToast();
  if (!fleet.data) return null;
  if (!space) {
    return <p className="text-2xs text-muted">No Space open in herdr for this project: one opens when its lead starts or a job needs it.</p>;
  }
  const open = space.tabs.find((candidate) => candidate.id === selected);
  const id = `project-${project.id}`;
  const pick = (next: string, force?: string) => {
    const value = force ?? (next === selected ? "" : next); // a second press folds it away
    setSelected(value);
    void navigate({ to: "/projects/$slug", params: { slug: project.slug }, search: value ? { tab: value } : {}, replace: true });
  };
  return (
    <section aria-label={`${project.name}'s Space`} className="flex flex-col gap-2">
      <SpaceTabStrip
        id={id}
        label={`Tabs in ${project.name}`}
        tabs={space.tabs}
        value={open?.id ?? ""}
        onChange={pick}
        adding={terminal.isPending}
        onAddTerminal={() =>
          terminal.mutate(undefined, {
            onSuccess: (opened) => pick(opened.tab_id, opened.tab_id),
            onError: (error: Error) => toast.show({ tone: "danger", title: "No terminal opened", description: error.message }),
          })
        }
      />
      {open ? <SpaceTabBody key={open.id} id={id} tab={open} /> : <p className="text-2xs text-muted">Pick a tab to open it: an agent's opens on Chat, a shell's as a terminal.</p>}
    </section>
  );
}

/** The project's live jobs and the ones finished today; the board has the rest. */
function ProjectJobs({ project }: { project: ProjectView }) {
  const jobs = useJobs();
  const progress = useDiffProgress();
  const navigate = useNavigate();
  const mine = (jobs.data ?? []).filter((job) => (job.project_id ?? 0) === project.id);
  const sections = boardSections(mine);
  const shown: Job[] = [...sections.attention, ...sections.running, ...sections.today];
  const open = (id: string) => void navigate({ to: "/jobs", search: { job: id, project: project.slug } });
  return (
    <Card
      title={
        <>
          Jobs
          {/* Each count stays whole and the line breaks between them (R11 Opus polish: Phosphor broke
              "8 in / all"); the breakable space is outside the unbreakable part. */}
          <span className="min-w-0 font-normal text-muted">
            {[...countParts(project.counts).map((part) => part.text), `${project.counts.total} in all`].map((text, i) => (
              <Fragment key={text}>
                {i > 0 && " · "}
                <span className="whitespace-nowrap">{text}</span>
              </Fragment>
            ))}
          </span>
        </>
      }
      aria-label="Project jobs"
      bodyClassName="p-0"
      actions={
        <>
          <Button compact variant="ghost" icon={ListTodo} onClick={() => void navigate({ to: "/jobs", search: { project: project.slug } })}>
            Board
          </Button>
          <Button compact variant="ghost" icon={Plus} onClick={() => void navigate({ to: "/jobs", search: { project: project.slug, new: true } })} disabled={project.archived}>
            New job
          </Button>
        </>
      }
    >
      {jobs.isPending ? (
        <SkeletonRows rows={2} label="Loading jobs" />
      ) : shown.length === 0 ? (
        <p className="px-3 py-2 text-xs text-muted">{mine.length === 0 ? "No jobs in this project yet." : "Nothing live or finished today; the board has the older ones."}</p>
      ) : (
        <ul className="divide-y divide-border">
          {shown.map((job) => (
            <JobCard key={job.id} job={job} onSelect={open} progress={progress.data?.[job.id]} />
          ))}
        </ul>
      )}
    </Card>
  );
}

function ProjectSchedules({ project }: { project: ProjectView }) {
  const schedule = useSchedule(true, project.id);
  const [open, setOpen] = useState(false);
  const action = useScheduleAction();
  const toast = useToast();
  const run = (name: string, asJob: boolean) =>
    action
      .mutateAsync({ name, run: true })
      .then(() => toast.show({ tone: "success", title: asJob ? `${name}: job started` : `${name} goes with the lead's next poke` }))
      .catch((error: Error) => toast.show({ tone: "danger", title: "Could not run it", description: error.message }));
  const tasks = schedule.data?.tasks ?? [];
  return (
    <Card
      title="Schedules"
      aria-label="Project schedules"
      bodyClassName="p-0"
      actions={
        <Button compact variant="ghost" icon={CalendarClock} onClick={() => setOpen(true)}>
          Manage
        </Button>
      }
    >
      {schedule.isPending ? (
        <SkeletonRows rows={2} label="Loading schedules" />
      ) : tasks.length === 0 ? (
        <p className="px-3 py-2 text-xs text-muted">No schedules for this project. Manage → New schedule makes one for its lead or as a job.</p>
      ) : (
        <ul className="divide-y divide-border">
          {tasks.map((task) => (
            <li key={task.name} className="flex flex-wrap items-center gap-x-2 gap-y-0.5 px-3 py-1.5 text-xs">
              <span className="font-mono font-semibold text-heading">{task.name}</span>
              <Chip tone={targetOf(task) === "job" ? "accent" : "neutral"}>{targetOf(task) === "job" ? "job" : "to the lead"}</Chip>
              {!task.enabled && <Chip>off</Chip>}
              <span className="min-w-0 flex-1 truncate text-body">{task.schedule}</span>
              <span className="text-2xs text-muted">
                last {task.last_run_at ? relativeTime(task.last_run_at) : "never"} · next {nextDueText(task, relativeTime)}
              </span>
              <Button compact variant="ghost" icon={Play} onClick={() => void run(task.name, task.as === "job")} disabled={action.isPending || task.run_now} aria-label={`Run now: ${task.name}`}>
                Run now
              </Button>
            </li>
          ))}
        </ul>
      )}
      <ScheduleSheet open={open} onClose={() => setOpen(false)} projectId={project.id} />
    </Card>
  );
}
