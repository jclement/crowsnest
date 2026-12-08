// The Projects view (DESIGN.md 21, 12.12): /projects is the Space tree, herdr's Spaces in herdr's
// order: Home, each project with its directory, its lead's state (and Chat with the lead, right
// there), how many of its jobs need you or are running, its herdr tabs and the job Spaces herdr
// groups under it; then the projects with no Space open, and under Other spaces the Spaces
// crowsnest did not make. Archived projects behind a toggle. /projects/<slug> opens one
// (ProjectDetail), /home opens Home and /spaces/<id> another Space (SpaceView): beside the list
// from md, on its own page on a phone. "New project" opens a sheet with the directory picker.
import { Link, useNavigate } from "@tanstack/react-router";
import { ArrowLeft, FolderKanban, MessageSquare, Plus, RefreshCw } from "lucide-react";
import { useState } from "react";
import { ProjectDetail } from "../components/projects/ProjectDetail";
import { NewProjectSheet } from "../components/projects/ProjectSheets";
import { Banner } from "../components/ui/Banner";
import { Button } from "../components/ui/Button";
import { Chip } from "../components/ui/Chip";
import { EmptyState } from "../components/ui/EmptyState";
import { SkeletonRows } from "../components/ui/Skeleton";
import { cn } from "../lib/cn";
import { displayPath } from "../lib/format";
import { DESKTOP_QUERY, useMediaQuery } from "../lib/media";
import { leadChip, type ProjectView } from "../lib/projects";
import { useFleet, useJobs, useProjects } from "../lib/queries";
import { spaceTree, tabLinkFor, type SpaceNode } from "../lib/spaceTree";
import { SpaceRow, TabChips } from "../components/space/SpaceRows";
import { SpaceView, type SpaceRef } from "../components/space/SpaceView";
import type { AgentView } from "../components/space/SpaceTabs";
import { countParts, countsText } from "../lib/counts";
import { HelpButton } from "../components/help/HelpButton";
import { Hint } from "../components/help/Hint";

export function ProjectsView({ slug, space, create, tab, view }: { slug?: string; space?: SpaceRef; create?: "1" | "browse"; tab?: string; view?: AgentView }) {
  const desktop = useMediaQuery(DESKTOP_QUERY);
  const [creating, setCreating] = useState(!!create);
  const navigate = useNavigate();
  // A link that asks for New project (?new=…) opens it, also when this view is already showing.
  const [askedFor, setAskedFor] = useState(create);
  if (askedFor !== create) {
    setAskedFor(create);
    if (create) setCreating(true);
  }
  const closeNew = () => {
    setCreating(false);
    if (create) void navigate({ to: "/projects", search: {}, replace: true });
  };
  const sheet = (
    <NewProjectSheet
      open={creating}
      browse={create === "browse"}
      onClose={closeNew}
      onCreated={(project) => void navigate({ to: "/projects/$slug", params: { slug: project.slug } })}
    />
  );

  // What opens beside the list (on a phone, instead of it): a project, Home, or another Space.
  const detail = slug ? (
    <ProjectDetail key={slug} slug={slug} tab={tab} view={view} />
  ) : space ? (
    <SpaceView key={"home" in space ? "home" : space.id} space={space} tab={tab} view={view} />
  ) : null;
  if (!desktop && detail) {
    return (
      <div className="flex min-h-full flex-col">
        <div className="flex min-h-11 items-center border-b border-border bg-surface-raised px-1">
          <Link to="/projects" className="inline-flex min-h-11 items-center gap-1 rounded px-2 text-sm text-body hover:bg-hover">
            <ArrowLeft className="h-4 w-4" aria-hidden /> Projects
          </Link>
        </div>
        {detail}
        {sheet}
      </div>
    );
  }
  return (
    <div className="flex h-full min-h-0 flex-col md:flex-row">
      <div className="flex min-h-0 flex-col border-border md:w-96 md:shrink-0 md:border-r lg:w-[28rem]">
        <ProjectList selected={slug} selectedSpace={space} onNew={() => setCreating(true)} />
      </div>
      {desktop && (
        <section aria-label="Selected project" className="min-h-0 min-w-0 flex-1 overflow-y-auto">
          {detail ?? (
            <EmptyState icon={FolderKanban} title="Pick a project">
              Its lead, jobs, schedules and instructions open here.
            </EmptyState>
          )}
        </section>
      )}
      {sheet}
    </div>
  );
}

function ProjectList({ selected, selectedSpace, onNew }: { selected?: string; selectedSpace?: SpaceRef; onNew: () => void }) {
  const [archived, setArchived] = useState(false);
  const projects = useProjects(archived);
  const fleet = useFleet();
  const jobs = useJobs();
  const list = projects.data?.projects ?? [];
  const tree = spaceTree(fleet.data, list, jobs.data ?? []);
  const viewOf = (id: number) => list.find((project) => project.id === id);
  return (
    <>
      <header className="flex min-h-11 shrink-0 items-center gap-2 border-b border-border bg-surface-raised px-3">
        <h1 className="text-sm font-semibold text-heading">Projects</h1>
        <HelpButton topic="concepts/projects-and-leads" what="projects, leads and the orchestrator" />
        <label className="ml-auto inline-flex min-h-11 items-center gap-1.5 text-xs text-muted md:min-h-7">
          <input type="checkbox" checked={archived} onChange={(event) => setArchived(event.target.checked)} className="h-4 w-4 accent-[var(--color-accent)]" />
          Show archived
        </label>
        <Button compact variant="primary" icon={Plus} onClick={onNew}>
          New project
        </Button>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="px-3 pt-2 empty:hidden">
          <Hint id="projects" topic="concepts/projects-and-leads">
            A project is a repository with its own standing lead: give the project a job and its lead plans it and hands it to agents in worktrees.
          </Hint>
        </div>
        {projects.isPending ? (
          <SkeletonRows rows={4} label="Loading projects" />
        ) : projects.isError ? (
          <Banner tone="danger" role="alert" action={<Button compact icon={RefreshCw} onClick={() => void projects.refetch()}>Retry</Button>}>
            Could not load projects: {projects.error.message}
          </Banner>
        ) : projects.data.projects.length === 0 ? (
          <EmptyState icon={FolderKanban} title="No projects yet" action={<Button variant="primary" icon={Plus} onClick={onNew}>New project</Button>}>
            A project is a directory with its own lead (a standing Claude), defaults for its jobs and its own instructions.
          </EmptyState>
        ) : (
          <>
            <ul aria-label="Projects" className="divide-y divide-border">
              {tree.spaces.map((node) => {
                const project = node.kind === "project" && node.project ? viewOf(node.project.id) : undefined;
                return project ? (
                  <ProjectRow key={node.workspace.id} project={project} selected={selected === project.slug} node={node} />
                ) : (
                  <SpaceRow key={node.workspace.id} node={node} selected={isSelected(node, selectedSpace)} counts={node.kind === "home" ? projects.data.unfiled : undefined} />
                );
              })}
              {tree.closed.map((project) => {
                const view = viewOf(project.id);
                return view && <ProjectRow key={project.id} project={view} selected={selected === project.slug} />;
              })}
            </ul>
            {tree.other.length > 0 && (
              <section aria-labelledby="other-spaces" className="border-t border-border">
                <h2 id="other-spaces" className="px-3 pb-1 pt-2 text-2xs font-semibold uppercase tracking-wide text-muted">
                  Other spaces
                </h2>
                <ul aria-label="Other spaces" className="divide-y divide-border">
                  {tree.other.map((node) => (
                    <SpaceRow key={node.workspace.id} node={node} selected={isSelected(node, selectedSpace)} />
                  ))}
                </ul>
              </section>
            )}
            {!tree.spaces.some((node) => node.kind === "home") && (
              <p className="border-t border-border px-3 py-2 text-2xs text-muted">
                Home: {countsText(projects.data.unfiled, "nothing live")} · {projects.data.unfiled.total} in all
              </p>
            )}
          </>
        )}
      </div>
    </>
  );
}

/** Whether a Space row is the one open beside the list. */
function isSelected(node: SpaceNode, space?: SpaceRef): boolean {
  if (!space) return false;
  return "home" in space ? node.kind === "home" : node.workspace.id === space.id;
}

function ProjectRow({ project, selected, node }: { project: ProjectView; selected: boolean; node?: SpaceNode }) {
  const chip = leadChip(project.lead);
  const navigate = useNavigate();
  return (
    <li className={cn("flex flex-col", selected && "bg-selected")}>
      <div className="flex items-stretch">
      <Link
        to="/projects/$slug"
        params={{ slug: project.slug }}
        aria-current={selected || undefined}
        className="flex min-h-14 min-w-0 flex-1 flex-col gap-1 px-3 py-2.5 hover:bg-hover"
      >
        <span className="flex items-start gap-2">
          <span className="min-w-0 flex-1 truncate text-sm font-medium text-heading">{project.name}</span>
          {project.archived && <Chip>archived</Chip>}
          <Chip tone={chip.tone}>{chip.label}</Chip>
        </span>
        <span className="truncate font-mono text-2xs text-muted" title={project.dir}>
          {displayPath(project.dir, undefined, 36)}
        </span>
        <span className="flex flex-wrap gap-1 text-2xs text-muted">
          {countParts(project.counts).map((part) => (
            <Chip key={part.key} tone={part.key === "needs_you" ? "danger" : part.key === "running" ? "accent" : "neutral"}>
              {part.text}
            </Chip>
          ))}
          <span>
            {project.counts.total} job{project.counts.total === 1 ? "" : "s"}
          </span>
        </span>
        {!node && !project.archived && <span className="text-2xs text-muted">No Space open in herdr</span>}
      </Link>
      {!project.archived && (
        <div className="flex shrink-0 items-center pr-2">
          {/* Chat with the lead: the project's page on the lead's tab (DESIGN.md 12.12), which
              offers Start lead when the lead is off; stopping and the rest are in its Settings
              (Jeff, 2026-12-03: Stop lead on every row was noise). */}
          <Button
            compact
            icon={MessageSquare}
            onClick={() => void navigate({ to: "/projects/$slug", params: { slug: project.slug }, search: { view: "chat" } })}
            // The visible word starts the name (axe: label-content-name-mismatch), then the project.
            aria-label={`Chat with lead: ${project.name}`}
            className="min-h-11 px-3 md:min-h-9"
          >
            Chat
          </Button>
        </div>
      )}
      </div>
      {node && <TabChips tabs={node.workspace.tabs} label={`Tabs in ${project.name}`} link={tabLinkFor(node)} className="px-3 pb-2" />}
      {node && node.children.length > 0 && (
        <ul aria-label={`Work in ${project.name}`} className="border-t border-border/60">
          {node.children.map((child) => (
            <SpaceRow key={child.workspace.id} node={child} nested />
          ))}
        </ul>
      )}
    </li>
  );
}
