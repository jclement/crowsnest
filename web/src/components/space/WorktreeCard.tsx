// What crowsnest knows about a Space's worktree: the jobs that work in that folder, each with its
// diff, and the pages they published. Only a linked worktree has one (a main checkout's list would
// be its whole history), it takes no room when no job works there, and a long one scrolls inside
// itself so the tabs below keep their room.
import { Link } from "@tanstack/react-router";
import { FileDiff, FolderGit2 } from "lucide-react";
import type { Job } from "../../lib/jobs";
import type { Workspace } from "../../lib/types";
import { usePages } from "../../lib/pages-queries";
import { useJobs } from "../../lib/queries";
import { PageRows } from "../pages/PageList";
import { Card } from "../ui/Card";

/** The jobs working in folder, newest first; reviewers read the same checkout and add nothing. */
export function jobsInFolder(jobs: Job[], folder: string): Job[] {
  return jobs
    .filter((job) => (job.work_dir || job.dir) === folder && !job.review_of)
    .sort((a, b) => Number(b.id.slice(2)) - Number(a.id.slice(2)));
}

export function WorktreeCard({ workspace }: { workspace: Workspace }) {
  const folder = workspace.worktree?.is_linked_worktree ? workspace.worktree.checkout_path : "";
  const spaceId = workspace.id;
  const all = useJobs().data ?? [];
  const jobs = folder ? jobsInFolder(all, folder) : [];
  const pages = usePages({}, jobs.length > 0);
  if (jobs.length === 0) return null;
  const mine = new Set(jobs.map((job) => job.id));
  const published = (pages.data ?? []).filter((page) => mine.has(page.job_id));
  // The newest job that still has a diff to read.
  const changed = jobs.find((job) => !job.torn_down_at && !job.land_state);
  return (
    <Card
      title="This worktree"
      aria-label="This worktree"
      className="shrink-0"
      bodyClassName="max-h-56 overflow-y-auto p-0"
      actions={
        changed && (
          <Link to="/diff" search={{ job: changed.id, from: `/spaces/${spaceId}` }} className="ml-auto inline-flex min-h-11 items-center gap-1.5 text-xs font-medium text-accent hover:underline md:min-h-8">
            <FileDiff className="h-4 w-4" aria-hidden />
            Changes
          </Link>
        )
      }
    >
      <ul aria-label="Jobs in this worktree" className="divide-y divide-border">
        {jobs.map((job) => (
          <li key={job.id}>
            <Link to="/jobs" search={{ job: job.id, project: undefined }} className="flex min-h-11 items-center gap-2 px-3 py-1 text-xs hover:bg-hover md:min-h-8">
              <FolderGit2 className="h-4 w-4 shrink-0 text-muted" aria-hidden />
              <span className="min-w-0 flex-1 truncate text-body">
                {job.id}: {job.title}
              </span>
              <span className="shrink-0 text-2xs text-muted">{job.state.replace("_", " ")}</span>
            </Link>
          </li>
        ))}
      </ul>
      {published.length > 0 && (
        <div className="border-t border-border">
          <PageRows pages={published} label="Pages from this worktree" from={`/spaces/${spaceId}`} />
        </div>
      )}
    </Card>
  );
}
