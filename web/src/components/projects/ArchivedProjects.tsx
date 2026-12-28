// Archived projects, out of the tree: a fold listing them with Unarchive, in the New project
// sheet and under the Projects view. Unarchiving starts the lead as it does from the project's
// own page.
import { Link } from "@tanstack/react-router";
import { ArchiveRestore, ChevronDown, ChevronRight } from "lucide-react";
import { useId, useState } from "react";
import { tildePath } from "../../lib/browse";
import { cn } from "../../lib/cn";
import { useBrowsePlaces, useProjects, useUpdateProject } from "../../lib/queries";
import { Button } from "../ui/Button";
import { useToast } from "../ui/toast-context";
import { ProjectRightClick } from "./ProjectActions";

export function UnarchiveButton({ slug, name, onDone }: { slug: string; name: string; onDone?: () => void }) {
  const update = useUpdateProject(slug);
  const toast = useToast();
  // mutateAsync: unarchiving takes the row away before mutate's callbacks would run.
  const unarchive = () =>
    update
      .mutateAsync({ archived: false })
      .then(() => {
        toast.show({ tone: "success", title: `${name} unarchived` });
        onDone?.();
      })
      .catch((error: Error) => toast.show({ tone: "danger", title: "Not unarchived", description: error.message }));
  return (
    <Button compact icon={ArchiveRestore} aria-label={`Unarchive ${name}`} onClick={() => void unarchive()} disabled={update.isPending} className="shrink-0">
      {update.isPending ? "Working…" : "Unarchive"}
    </Button>
  );
}

/** Nothing when no project is archived. */
export function ArchivedProjects({ onUnarchived, unfolded = false, className }: { onUnarchived?: (slug: string) => void; unfolded?: boolean; className?: string }) {
  const [open, setOpen] = useState(unfolded);
  const id = useId();
  const projects = useProjects(true);
  const home = useBrowsePlaces(open).data?.home;
  const archived = (projects.data?.projects ?? []).filter((project) => project.archived);
  if (archived.length === 0) return null;
  const Chevron = open ? ChevronDown : ChevronRight;
  return (
    <section aria-label="Archived projects" className={cn("text-xs text-muted", className)}>
      <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)} className="inline-flex min-h-11 items-center gap-1 rounded px-1 hover:text-heading md:min-h-7">
        <Chevron className="h-3.5 w-3.5" aria-hidden />
        Archived projects ({archived.length})
      </button>
      {open && (
        <ul id={id} className="flex flex-col">
          {archived.map((project) => (
            <li key={project.id} className="border-t border-border first:border-t-0">
              <ProjectRightClick project={project}>
                <div className="flex items-center gap-2 py-1">
                  <div className="min-w-0 flex-1">
                    <Link to="/projects/$slug" params={{ slug: project.slug }} className="flex min-h-6 items-center text-sm text-heading hover:underline">
                      <span className="truncate">{project.name}</span>
                    </Link>
                    <span className="block truncate font-mono text-2xs" title={project.dir}>
                      {tildePath(project.dir, home)}
                    </span>
                  </div>
                  <UnarchiveButton slug={project.slug} name={project.name} onDone={() => onUnarchived?.(project.slug)} />
                </div>
              </ProjectRightClick>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
