// ProjectDetail: a project's page (DESIGN.md 12.13). It is its Space: the herdr tabs, opening on
// the lead's (its Chat is the lead's own chat, Screen its terminal), a shell's tab as a terminal,
// + Terminal; then, after a divider, crowsnest's own views: Jobs (its live jobs and today's),
// Instructions (its layer and what its lead was started with), Pages, Changes and Details (its
// lead's controls, defaults, schedules, approval rules, acceptance, and the Project card: edit, archive, delete). A view is
// ?tab=<name> as a herdr tab is ?tab=<id>. Opening it tells the server once (?open=1), which
// starts a lead set to start "when I open the project".
import { ProjectPreviews } from "../Connect";
import { useNavigate } from "@tanstack/react-router";
import { Archive, ArchiveRestore, CalendarClock, FolderLock, ListTodo, MoreHorizontal, Play, Plus, RefreshCw } from "lucide-react";
import { Fragment, useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { endpoints, queryKeys } from "../../lib/api";
import { leadSubject } from "../../lib/instructions";
import { boardSections, type Job } from "../../lib/jobs";
import { relativeTime } from "../../lib/format";
import { projectSpace, tabAgent } from "../../lib/spaceTree";
import { leadTabs } from "../../lib/shellTree";
import { leadAgentName, leadChip, leadRunning, type ProjectView } from "../../lib/projects";
import { useAddTerminal, useAgentNames, useFleet, useJobs, useMe, usePageTitle, useProject, useProjectSandbox, useSchedule, useScheduleAction, useTrustProject } from "../../lib/queries";
import type { Tab } from "../../lib/types";
import { LeadChat } from "../chat/LeadChat";
import { TabPanel } from "../ui/Tabs";
import { StartAgentSheet } from "../space/StartAgentSheet";
import { nextDueText, targetOf } from "../../lib/schedule";
import { ApprovalRulesCard } from "../approvals/ApprovalRulesCard";
import { AgentInstructionsCard } from "../instructions/AgentInstructionsCard";
import { LayerEditor } from "../instructions/LayerEditor";
import { SpaceTabBody, SpaceTabStrip, type AgentView, type ChatOverride } from "../space/SpaceTabs";
import { JobCard } from "../jobs/JobCard";
import { ScheduleSheet } from "../schedule/SchedulePanel";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Chip } from "../ui/Chip";
import { ActionMenu } from "../ui/Menu";
import { SkeletonRows } from "../ui/Skeleton";
import { useToast } from "../ui/toast-context";
import { PathText } from "../ui/PathText";
import { SandboxCard } from "./SandboxCard";
import { AcceptCard } from "./AcceptCard";
import { AgentStartList } from "./AgentStartList";
import { ProjectChangesCard } from "../changes/ProjectChanges";
import { useDiffProgress } from "../../lib/changes-queries";
import { countParts } from "../../lib/counts";
import { PagesCard } from "../pages/PageList";
import { LeadControls } from "./LeadControls";
import { RepoConfigBanner } from "./RepoConfigBanner";
import { ProjectActionsCard, useProjectActions } from "./ProjectActions";
import { EditProjectSheet } from "./ProjectSheets";

export function ProjectDetail({ slug, tab, view }: { slug: string; tab?: string; view?: AgentView }) {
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
  return <Detail project={query.data} tab={tab} view={view} />;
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

function Detail({ project, tab, view }: { project: ProjectView; tab?: string; view?: AgentView }) {
  usePageTitle(project.name);
  const vm = useProjectSandbox(project.id).data;
  const [editing, setEditing] = useState(false);
  const navigate = useNavigate();
  const chip = leadChip(project.lead);
  const actions = useProjectActions(project, () => setEditing(true));
  return (
    <article aria-label={project.name} className="flex min-h-full flex-col gap-3 p-3 md:h-full md:min-h-0 md:p-4">
      <header className="flex flex-col gap-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="min-w-0 break-words text-base font-semibold text-heading">{project.name}</h2>
          {!project.archived && <ProjectPreviews dir={project.dir} />}
          {project.archived && <Chip tone="warning">archived</Chip>}
          {!project.archived && (
            <Chip tone={chip.tone}>
              <span data-testid="lead-state">{chip.label}</span>
            </Chip>
          )}
          {vm?.enabled && <Button compact onClick={() => void navigate({to:"/projects/$slug",params:{slug:project.slug},search:{tab:"details"}})}>
            {vm.status?.state === "ready" ? "Project VM" : "VM needs setup"}
          </Button>}
          <span className="ml-auto flex flex-wrap gap-1">
            <Button compact variant="primary" icon={Plus} disabled={project.archived} onClick={() => void navigate({ to: "/jobs", search: { project: project.slug, new: true } })}>
              New job
            </Button>
            <Button compact icon={project.archived ? ArchiveRestore : Archive} onClick={project.archived ? actions.unarchive : actions.archive} disabled={actions.pending}>
              {project.archived ? "Unarchive project" : "Archive project"}
            </Button>
            <ActionMenu label="Project actions" icon={MoreHorizontal} items={actions.items} align="right" />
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
      </header>
      {project.folder_trusted === false && !project.archived && <TrustFolderBanner project={project} />}
      {project.codex_config && !project.codex_config.seen && !project.archived && <RepoConfigBanner project={project} engine="codex" />}
      {project.agy_config && !project.agy_config.seen && !project.archived && <RepoConfigBanner project={project} engine="agy" />}
      <ProjectSpace project={project} tab={tab} view={view} onEdit={() => setEditing(true)} />
      <EditProjectSheet project={project} open={editing} onClose={() => setEditing(false)} />
      {actions.sheets}
    </article>
  );
}

/** The Details view: what the project is and how it runs (DESIGN.md 12.13). */
function ProjectDetails({ project, onEdit }: { project: ProjectView; onEdit: () => void }) {
  return (
    <div className="flex flex-col gap-3" aria-label="Project details">
      <div>
        <Chip mono>{project.slug}</Chip>
      </div>
      {project.description && <p className="text-sm text-body">{project.description}</p>}
      <Defaults project={project} />
      <SandboxCard projectId={project.id} />
      <LeadControls project={project} />
      <ProjectSchedules project={project} />
      <ApprovalRulesCard projectRef={project.slug} archived={project.archived} />
      <AcceptCard projectId={project.id} />
      <ProjectActionsCard project={project} onEdit={onEdit} />
    </div>
  );
}

/** The Instructions view: the project's own layer, and what its lead was started with. */
function ProjectInstructions({ project }: { project: ProjectView }) {
  return (
    <div className="flex flex-col gap-3">
      <Card title="Project instructions" aria-label="Project instructions">
        <LayerEditor scope="project" apiKey={String(project.id)} hint="The lead and every job agent of this project get this, after the global and role layers." />
      </Card>
      <AgentInstructionsCard subject={leadSubject(project.slug)} restart={{ kind: "lead", slug: project.slug }} who={`${project.name}'s lead`} canRestart={leadRunning(project.lead)} />
    </div>
  );
}

/** crowsnest's own views on a project's page, after its herdr tabs. */
const projectViews = [
  { value: "jobs", label: "Jobs" },
  { value: "instructions", label: "Instructions" },
  { value: "pages", label: "Pages" },
  { value: "changes", label: "Changes" },
  { value: "details", label: "Details" },
] as const;
type ProjectViewName = (typeof projectViews)[number]["value"];
const isProjectView = (value: string | undefined): value is ProjectViewName => projectViews.some((view) => view.value === value);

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

/** The lead's tab: the one its agent is in, else the tab crowsnest names "lead". */
function leadTab(tabs: Tab[], slug: string): Tab | undefined {
  const name = leadAgentName(slug);
  return tabs.find((tab) => tabAgent(tab)?.agent.name === name) ?? tabs.find((tab) => tab.label === "lead");
}

/**
 * The project's Space in herdr (DESIGN.md 12.12): its tabs as herdr has them, opening on the lead's,
 * whose Chat is the lead's own chat (state, menu, voice; Start lead while it is off). With no
 * lead's tab (the lead is off, or no Space is open), the lead's chat stands in below the strip.
 * ?tab=conversation and ?tab=terminal (the old tabs' names) open the lead's tab on Chat or Screen.
 */
function ProjectSpace({ project, tab, view, onEdit }: { project: ProjectView; tab?: string; view?: AgentView; onEdit: () => void }) {
  const fleet = useFleet();
  const navigate = useNavigate();
  const legacy = tab === "conversation" || tab === "terminal";
  const [selected, setSelected] = useState(legacy ? "" : (tab ?? ""));
  const [asked, setAsked] = useState(tab);
  if (asked !== tab) {
    setAsked(tab);
    setSelected(legacy ? "" : (tab ?? ""));
  }
  const space = projectSpace(fleet.data, project.id);
  const terminal = useAddTerminal(space?.id ?? "");
  const toast = useToast();
  const [starting, setStarting] = useState(false);
  if (!fleet.data) return <SkeletonRows rows={4} label="Loading the project's Space" />;
  const lead = space ? leadTab(space.tabs, project.slug) : undefined;
  const ownView = isProjectView(selected) ? selected : undefined;
  const open = ownView ? undefined : (space?.tabs.find((candidate) => candidate.id === selected) ?? lead);
  const askedView = legacy ? (tab === "terminal" ? "screen" : "chat") : open?.id === tab ? view : undefined;
  const id = `project-${project.id}`;
  const allLeads = space ? leadTabs(space.tabs, project.slug) : [];
  // Only a running lead's pane says which tab is its own; with none, nothing is offered to close.
  const extraLeads = project.lead.pane_id ? allLeads.filter((candidate) => !candidate.panes.some((pane) => pane.id === project.lead.pane_id)) : [];
  const pick = (next: string) => {
    setSelected(next);
    void navigate({ to: "/projects/$slug", params: { slug: project.slug }, search: next ? { tab: next } : {}, replace: true });
  };
  const leadChat = (openScreen?: () => void) => <ProjectLeadChat project={project} onOpenTerminal={openScreen} />;
  const chat: ChatOverride = (agent, openScreen) => (agent.name === leadAgentName(project.slug) ? leadChat(openScreen) : null);
  return (
    <section aria-label={`${project.name}'s Space`} className="flex min-h-0 flex-1 flex-col gap-2">
      {allLeads.length > 1 && <DuplicateLeads project={project} count={allLeads.length} tabs={extraLeads} />}
      {!space && <p className="text-2xs text-muted">No Space open in herdr for this project: one opens when its lead starts or a job needs it.</p>}
        <SpaceTabStrip
          id={id}
          label={`Tabs in ${project.name}`}
          tabs={space?.tabs ?? []}
          value={ownView ?? open?.id ?? ""}
          onChange={pick}
          views={[...projectViews]}
          onAddAgent={project.archived ? undefined : () => setStarting(true)}
          adding={terminal.isPending}
          onAddTerminal={
            space
              ? () =>
                  terminal.mutate(undefined, {
                    onSuccess: (opened) => pick(opened.tab_id),
                    onError: (error: Error) => toast.show({ tone: "danger", title: "No terminal opened", description: error.message }),
                  })
              : undefined
          }
        />
      {ownView ? (
        <TabPanel id={id} value={ownView} className="flex min-h-0 max-w-4xl flex-1 flex-col gap-3 md:overflow-y-auto">
          {ownView === "jobs" && <ProjectJobs project={project} />}
          {ownView === "instructions" && <ProjectInstructions project={project} />}
          {ownView === "pages" && <PagesCard filter={{ project: project.id }} from={`/projects/${project.slug}`} />}
          {ownView === "changes" && <ProjectChangesCard slug={project.slug} />}
          {ownView === "details" && <ProjectDetails project={project} onEdit={onEdit} />}
        </TabPanel>
      ) : open ? (
        <SpaceTabBody key={`${open.id}:${askedView ?? ""}`} id={id} tab={open} view={askedView} chat={chat} />
      ) : (
        !project.archived && <div className="flex min-h-[28rem] flex-1 flex-col rounded-md border border-border md:min-h-0">{leadChat()}</div>
      )}
      <StartAgentSheet open={starting} onClose={() => setStarting(false)} dir={project.dir} projectId={project.id} where={project.name} />
    </section>
  );
}

/**
 * More than one herdr tab named lead in the project's Space (DESIGN.md 12.13): a fault. The tabs
 * that do not hold the running lead are offered to close, each after a second press; the server
 * closes one only when it can prove it is not the lead's own, and says why otherwise.
 */
function DuplicateLeads({ project, count, tabs }: { project: ProjectView; count: number; tabs: Tab[] }) {
  const [asking, setAsking] = useState("");
  const [closing, setClosing] = useState(false);
  const toast = useToast();
  const close = (tab: Tab) => {
    setClosing(true);
    endpoints
      .closeDuplicateLead(project.slug, tab.id)
      .then(() => toast.show({ tone: "success", title: `Closed the extra lead tab (${tab.id})` }))
      .catch((error: Error) => toast.show({ tone: "danger", title: "Not closed", description: error.message }))
      .finally(() => {
        setClosing(false);
        setAsking("");
      });
  };
  return (
    <Banner tone="warning" role="status" className="rounded">
      <div className="flex flex-col gap-1.5">
        <span>
          {project.name} has {count} tabs named lead in herdr. A project has one lead.
          {tabs.length === 0 && " Start the lead first: only its running pane shows which tab is its own, and then the others can be closed here."}
        </span>
        <span className="flex flex-wrap gap-1.5">
          {tabs.map((tab) =>
            asking === tab.id ? (
              <span key={tab.id} className="flex flex-wrap items-center gap-1.5">
                <Button compact variant="danger" disabled={closing} onClick={() => close(tab)}>
                  Yes, close {tab.id}
                </Button>
                <Button compact variant="ghost" onClick={() => setAsking("")}>
                  Keep it
                </Button>
              </span>
            ) : (
              <Button key={tab.id} compact onClick={() => setAsking(tab.id)}>
                Close the extra tab ({tab.id})
              </Button>
            ),
          )}
        </span>
      </div>
    </Banner>
  );
}

/** The lead's own chat inside its tab (components/chat/LeadChat.tsx), headed by its name. */
function ProjectLeadChat({ project, onOpenTerminal }: { project: ProjectView; onOpenTerminal?: () => void }) {
  const voice = useMe().data?.features.voice ?? false;
  const given = useAgentNames().data?.[leadAgentName(project.slug)];
  const [showThinking, setShowThinking] = useState(false);
  return (
    <LeadChat
      slug={project.slug}
      project={project}
      pending={false}
      switcher={<h3 className="text-sm font-semibold text-heading">{given ?? "Lead"}</h3>}
      voice={voice}
      showThinking={showThinking}
      onToggleThinking={() => setShowThinking((value) => !value)}
      onOpenTerminal={onOpenTerminal}
    />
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
