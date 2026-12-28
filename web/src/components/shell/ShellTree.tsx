// The shell's tree (DESIGN.md 12.13), the navigation: this machine, what needs you (pinned), the
// Orchestrator, then Project › Worktree, then the herdr Spaces crowsnest did not make. A row is a
// glyph, a name and one short fact; a project's or worktree's tabs are never rows (they are its
// page's strip). Idle worktrees fold into one line. Beside every view on a wide screen; on a phone
// it is the Projects tab.
import { Link } from "@tanstack/react-router";
import { ChevronDown, ChevronRight, Plus } from "lucide-react";
import { useState, type ReactNode } from "react";
import { activeItems, itemLink, kindLabel, whereLine } from "../../lib/attention";
import { cn } from "../../lib/cn";
import { useAttention, useFleet, useJobs, useMe, useProjects } from "../../lib/queries";
import { homeWorktrees, needsIndex, otherRows, projectRows, shortTitle, spaceGlyph, type ProjectRow, type WorktreeRow, type Worktrees } from "../../lib/shellTree";
import { spaceTree, type TabTarget } from "../../lib/spaceTree";
import { homeWorkspace } from "../space/SpaceView";
import { ExplorerData, ExplorerRow } from "./ExplorerRow";
import { ProjectArrange } from "../projects/ProjectArrange";
import type { ProjectView } from "../../lib/projects";
import { StateGlyph, StateWord } from "./StateGlyph";

const rowClass =
  "flex min-h-11 min-w-0 items-center gap-2 rounded px-2 text-sm text-body hover:bg-hover md:min-h-7 data-[status=active]:bg-selected data-[status=active]:font-medium data-[status=active]:text-heading";

function RowLink({ to, title, className, children }: { to: TabTarget; title?: string; className?: string; children: ReactNode }) {
  return (
    <Link to={to.to as never} params={to.params as never} search={(to.search ?? {}) as never} title={title} activeOptions={{ includeSearch: false }} className={cn(rowClass, className)}>
      {children}
    </Link>
  );
}

function Heading({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <h2 className="flex items-center px-2 pb-0.5 pt-3 text-2xs font-semibold uppercase tracking-wide text-muted">
      <span className="flex-1">{children}</span>
      {action}
    </h2>
  );
}

export function ShellTree({ className }: { className?: string }) {
  const me = useMe();
  const fleet = useFleet();
  const projects = useProjects();
  const jobs = useJobs();
  const attention = useAttention();
  const items = activeItems(attention.data);
  const needs = needsIndex(items, fleet.data);
  const list = projects.data?.projects ?? [];
  const archived = (useProjects(true).data?.projects ?? []).filter((project) => project.archived);
  const known = [...list, ...archived];
  const [arranging, setArranging] = useState(false);
  const tree = spaceTree(fleet.data, known, jobs.data ?? []);
  const rows = projectRows(tree, known, needs);
  const others = otherRows(tree, needs);
  const homeWork = homeWorktrees(tree, needs);
  const home = homeWorkspace(fleet.data?.workspaces);
  const machine = me.data?.features.name || me.data?.features.session || "This machine";
  const navigation = (
    <nav aria-label="Projects and worktrees" className={cn("flex min-h-0 flex-col overflow-y-auto p-2", className)}>
      <p className="truncate px-2 font-mono text-2xs text-muted" title={me.data ? `herdr session ${me.data.features.session}` : undefined}>
        {machine}
      </p>
      {items.length > 0 && (
        <section aria-label="Needs you">
          <Heading>
            <Link to="/inbox" className="inline-flex min-h-11 items-center hover:text-heading md:min-h-0">
              Needs you · {items.length}
            </Link>
          </Heading>
          <ul className="flex flex-col">
            {items.slice(0, 6).map((item) => {
              const link = itemLink(item);
              return (
                <li key={item.id}>
                  <RowLink to={link} title={item.title} className="items-start py-1">
                    <StateGlyph glyph="needs" className="mt-1.5" />
                    <span className="flex min-w-0 flex-col">
                      <span className="truncate text-xs text-heading">{shortTitle(item.title, 40)}</span>
                      <span className="truncate text-2xs text-muted">
                        {kindLabel(item)} · {whereLine(item)}
                      </span>
                    </span>
                  </RowLink>
                </li>
              );
            })}
          </ul>
          {items.length > 6 && (
            <Link to="/inbox" className="flex min-h-11 items-center px-2 text-2xs text-accent hover:underline md:min-h-0">
              All {items.length}
            </Link>
          )}
        </section>
      )}
      <ul className="mt-2 flex flex-col">
        <li>
          <ExplorerRow name="Orchestrator" spaceId={home?.id}>
            <RowLink to={{ to: "/home" }} title="The orchestrator's Space in herdr (Home)">
              <StateGlyph glyph={spaceGlyph(home, needs)} />
              <span className="min-w-0 flex-1 truncate font-medium">Orchestrator</span>
              <StateWord glyph={spaceGlyph(home, needs)} />
            </RowLink>
          </ExplorerRow>
          {homeWork.length > 0 && (
            <ul aria-label="Worktrees of no project" className="ml-3 flex flex-col border-l border-border pl-1">
              {homeWork.map((worktree) => (
                <WorktreeItem key={worktree.id} row={worktree} />
              ))}
            </ul>
          )}
        </li>
      </ul>
      <Heading
        action={
          <>
            {(list.length > 1 || arranging) && (
              <button
                type="button"
                onClick={() => setArranging((value) => !value)}
                aria-label={arranging ? "Done arranging projects" : "Arrange projects"}
                className="inline-flex min-h-11 items-center rounded px-2 text-2xs font-semibold uppercase tracking-wide hover:bg-hover hover:text-heading md:min-h-6"
              >
                {arranging ? "Done" : "Arrange"}
              </button>
            )}
            <Link to="/projects" search={{ new: "1" }} aria-label="New project" title="New project" className="inline-flex h-11 w-11 items-center justify-center rounded hover:bg-hover hover:text-heading md:h-6 md:w-6">
              <Plus className="h-3.5 w-3.5" aria-hidden />
            </Link>
          </>
        }
      >
        Projects
      </Heading>
      {projects.isPending ? (
        <p className="px-2 text-2xs text-muted">Loading…</p>
      ) : arranging ? (
        <ProjectArrange projects={list} />
      ) : (
        <ul aria-label="Projects" className="flex flex-col">
          {rows.map((row) => (
            <ProjectItem key={row.slug} row={row} project={known.find((project) => project.slug === row.slug)} />
          ))}
          {rows.length === 0 && <li className="px-2 text-2xs text-muted">No projects yet: + makes one.</li>}
        </ul>
      )}
      {archived.length > 0 && !arranging && (
        <Link to="/projects" className="hidden min-h-6 items-center rounded px-2 text-2xs text-muted hover:bg-hover hover:text-heading md:flex">
          {archived.length} archived
        </Link>
      )}
      {others.length > 0 && (
        <>
          <Heading>Other herdr spaces</Heading>
          <ul aria-label="Other spaces" className="flex flex-col">
            {others.map((row) => (
              <li key={row.id}>
                <ExplorerRow name={row.name} spaceId={row.id}>
                  <RowLink to={{ to: "/spaces/$id", params: { id: row.id } }} title={row.label}>
                    <StateGlyph glyph={row.glyph} />
                    <span className="min-w-0 flex-1 truncate">{row.name}</span>
                    <span className="text-2xs text-muted">
                      {row.tabs} tab{row.tabs === 1 ? "" : "s"}
                    </span>
                    <StateWord glyph={row.glyph} />
                  </RowLink>
                </ExplorerRow>
                <WorktreeList of={row.name} worktrees={row} />
              </li>
            ))}
          </ul>
        </>
      )}
    </nav>
  );
  return <ExplorerData spaces={fleet.data?.workspaces} jobs={jobs.data}>{navigation}</ExplorerData>;
}

function ProjectItem({ row, project }: { row: ProjectRow; project?: ProjectView }) {
  const link = (
    <RowLink to={{ to: "/projects/$slug", params: { slug: row.slug } }} title={row.name}>
      <StateGlyph glyph={row.glyph} />
      <span className="min-w-0 flex-1 truncate">{row.name}</span>
      {row.fact && <span className={cn("shrink-0 text-2xs", row.duplicateLeads ? "text-status-blocked" : "text-muted")}>{row.fact}</span>}
      <StateWord glyph={row.glyph} />
    </RowLink>
  );
  return (
    <li data-project={row.slug}>
      <ExplorerRow name={row.name} project={project} spaceId={row.key}>{link}</ExplorerRow>
      <WorktreeList of={row.name} worktrees={row} />
    </li>
  );
}

function WorktreeList({ of, worktrees }: { of: string; worktrees: Worktrees }) {
  const [unfolded, setUnfolded] = useState(false);
  const { live, idle } = worktrees;
  if (live.length + idle.length === 0) return null;
  return (
    <ul aria-label={`Worktrees of ${of}`} className="ml-3 flex flex-col border-l border-border pl-1">
      {live.map((worktree) => (
        <WorktreeItem key={worktree.id} row={worktree} />
      ))}
      {unfolded && idle.map((worktree) => <WorktreeItem key={worktree.id} row={worktree} />)}
      {idle.length > 0 && (
        <li>
          <button
            type="button"
            onClick={() => setUnfolded((value) => !value)}
            aria-expanded={unfolded}
            className="flex min-h-11 w-full items-center gap-1 rounded px-2 text-left text-2xs text-muted hover:bg-hover hover:text-heading md:min-h-6"
          >
            {unfolded ? <ChevronDown className="h-3 w-3" aria-hidden /> : <ChevronRight className="h-3 w-3" aria-hidden />}
            {unfolded ? "Hide idle" : `+${idle.length} idle worktree${idle.length === 1 ? "" : "s"}`}
          </button>
        </li>
      )}
    </ul>
  );
}

function WorktreeItem({ row }: { row: WorktreeRow }) {
  return (
    <li>
      <ExplorerRow name={row.title} spaceId={row.id}>
        <RowLink to={row.to} title={row.hint} className="text-xs">
          <StateGlyph glyph={row.glyph} />
          <span className="min-w-0 flex-1 truncate">{row.title}</span>
          {row.agents > 1 && <span className="shrink-0 text-2xs text-muted">{row.agents} agents</span>}
          <StateWord glyph={row.glyph} />
        </RowLink>
      </ExplorerRow>
    </li>
  );
}
