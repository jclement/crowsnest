// Every page, newest first, filtered by project (DESIGN.md 24.4): /pages, /pages?project=<id>,
// /pages?project=none for those of no project.
import { useNavigate } from "@tanstack/react-router";
import { BookOpenText } from "lucide-react";
import { useEffect } from "react";
import { PageRows } from "../components/pages/PageList";
import { Banner } from "../components/ui/Banner";
import { EmptyState } from "../components/ui/EmptyState";
import { SkeletonRows } from "../components/ui/Skeleton";
import { filterPages } from "../lib/pages";
import { usePages } from "../lib/pages-queries";
import { useProjects } from "../lib/queries";

export function PagesView({ project = "all" }: { project?: string }) {
  const navigate = useNavigate();
  const query = usePages();
  const projects = useProjects();
  useEffect(() => {
    document.title = "Pages · crowsnest";
  }, []);
  const named = projects.data?.projects ?? [];
  const projectName = (id: number) => (id === 0 ? "No project" : (named.find((item) => item.id === id)?.name ?? `Project ${id}`));
  const pages = filterPages(query.data ?? [], project);
  const from = project === "all" ? "/pages" : `/pages?project=${encodeURIComponent(project)}`;

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex w-full max-w-4xl flex-col gap-3 p-3 md:p-4">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="mr-auto text-base font-semibold text-heading">Pages</h1>
          <label className="flex items-center gap-2 text-xs text-muted">
            Project
            <select
              value={project}
              onChange={(event) => void navigate({ to: "/pages", search: { project: event.target.value === "all" ? undefined : event.target.value } })}
              className="min-h-11 rounded border border-border-strong bg-surface px-2 text-sm text-body md:min-h-8"
            >
              <option value="all">All</option>
              {named.map((item) => (
                <option key={item.id} value={String(item.id)}>
                  {item.name}
                </option>
              ))}
              <option value="none">No project</option>
            </select>
          </label>
        </div>
        {query.isPending ? (
          <SkeletonRows rows={5} label="Loading pages" />
        ) : query.isError ? (
          <Banner tone="danger">The pages could not be loaded: {query.error.message}</Banner>
        ) : pages.length === 0 ? (
          <EmptyState icon={BookOpenText} title={project === "all" ? "No pages yet" : "No pages here"}>
            Agents publish what is worth reading at length here: a report, a comparison, a mock-up. Ask for one in a job’s brief.
          </EmptyState>
        ) : (
          <div className="min-w-0 rounded-md border border-border bg-surface">
            <PageRows pages={pages} label="Pages" from={from} projectName={projectName} />
          </div>
        )}
      </div>
    </div>
  );
}
