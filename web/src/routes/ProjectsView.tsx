// The Projects view (DESIGN.md 12.13): a project's page (/projects/<slug>, ProjectDetail), Home
// (/home) or another Space (/spaces/<id>, SpaceView). The tree beside every view is the list on a
// wide screen; on a phone /projects is the tree itself, and a page opens in its place with a way
// back. "New project" (the tree's +, ?new=1) opens a sheet with the directory picker. Archived
// projects are listed under the empty page.
import { Link, useNavigate } from "@tanstack/react-router";
import { ArrowLeft, FolderKanban } from "lucide-react";
import { useState } from "react";
import { ProjectRightClick } from "../components/projects/ProjectActions";
import { ProjectDetail } from "../components/projects/ProjectDetail";
import { NewProjectSheet } from "../components/projects/ProjectSheets";
import { ShellTree } from "../components/shell/ShellTree";
import { EmptyState } from "../components/ui/EmptyState";
import { DESKTOP_QUERY, useMediaQuery } from "../lib/media";
import { useProjects } from "../lib/queries";
import { SpaceView, type SpaceRef } from "../components/space/SpaceView";
import type { AgentView } from "../components/space/SpaceTabs";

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
  if (!desktop && detail && !(space && "home" in space)) {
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
  if (detail) return <>{detail}{sheet}</>;
  return (
    <>
      {desktop ? (
        <div className="flex flex-col gap-3 p-4">
          <EmptyState icon={FolderKanban} title="Pick a project">
            The tree at the left has your projects and their worktrees. A project&apos;s page has its herdr tabs, its lead&apos;s chat, its jobs and its instructions.
          </EmptyState>
          <ArchivedProjects />
        </div>
      ) : (
        <>
          <ShellTree />
          <ArchivedProjects />
        </>
      )}
      {sheet}
    </>
  );
}

/** Archived projects, out of the tree: a link to each, where it can be brought back or deleted. */
function ArchivedProjects() {
  const projects = useProjects(true);
  const archived = (projects.data?.projects ?? []).filter((project) => project.archived);
  if (archived.length === 0) return null;
  return (
    <section aria-label="Archived projects" className="px-4 py-2 text-xs text-muted">
      <h2 className="pb-1 text-2xs font-semibold uppercase tracking-wide">Archived</h2>
      <ul className="flex flex-wrap gap-x-3 gap-y-1">
        {archived.map((project) => (
          <li key={project.id}>
            <ProjectRightClick project={project}>
              <Link to="/projects/$slug" params={{ slug: project.slug }} className="inline-flex min-h-11 items-center hover:text-heading hover:underline md:min-h-0">
                {project.name}
              </Link>
            </ProjectRightClick>
          </li>
        ))}
      </ul>
    </section>
  );
}
