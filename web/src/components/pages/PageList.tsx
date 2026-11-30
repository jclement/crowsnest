// Lists of pages (DESIGN.md 24.4): the rows every place shares, and the card a job and a project
// show (nothing at all when there are none).
import { Link } from "@tanstack/react-router";
import { BookOpenText, FileDiff, FileText, LayoutTemplate, type LucideIcon } from "lucide-react";
import { cn } from "../../lib/cn";
import { relativeTime } from "../../lib/format";
import { kindWords, type Page, type PageKind } from "../../lib/pages";
import { usePages, type PageFilter } from "../../lib/pages-queries";
import { Card } from "../ui/Card";
import { Chip } from "../ui/Chip";

const kindIcons: Record<PageKind, LucideIcon> = { markdown: FileText, html: LayoutTemplate, diff: FileDiff };

interface PageRowsProps {
  pages: Page[];
  label: string;
  /** Where the reader's Back goes (an in-app path). */
  from?: string;
  /** Says which project a page is of, where the list spans several. */
  projectName?: (id: number) => string;
}

export function PageRows({ pages, label, from, projectName }: PageRowsProps) {
  return (
    <ul aria-label={label} className="divide-y divide-border">
      {pages.map((page) => {
        const Icon = kindIcons[page.kind];
        const facts = [projectName?.(page.project_id), page.job_id, page.agent, relativeTime(page.updated_at), page.version > 1 && `version ${page.version}`];
        return (
          <li key={page.id}>
            <Link to="/pages/$id" params={{ id: page.id }} search={{ version: undefined, from }} className="flex min-h-11 items-start gap-2 px-3 py-2 hover:bg-hover">
              <Icon className="mt-0.5 h-4 w-4 shrink-0 text-muted" aria-label={kindWords[page.kind]} />
              <span className="min-w-0 flex-1">
                <span className={cn("block break-words text-sm", page.viewed ? "text-body" : "font-medium text-heading")}>{page.title}</span>
                <span className="block truncate text-2xs text-muted">{facts.filter(Boolean).join(" · ")}</span>
              </span>
              {page.viewed ? (
                <span className="shrink-0 text-2xs text-muted">Viewed</span>
              ) : (
                page.viewed_version > 0 && <Chip tone="warning">new version</Chip>
              )}
            </Link>
          </li>
        );
      })}
    </ul>
  );
}

/** A job's or a project's pages. It takes no room while there are none. */
export function PagesCard({ filter, from }: { filter: PageFilter; from: string }) {
  const query = usePages(filter);
  if (!query.data || query.data.length === 0) return null;
  return (
    <Card title="Pages" aria-label="Pages" bodyClassName="p-0" actions={<BookOpenText className="h-4 w-4 text-muted" aria-hidden />}>
      <PageRows pages={query.data} label="Pages" from={from} />
    </Card>
  );
}

/** "Published: …" under a finished job's result. */
export function PublishedLine({ job }: { job: string }) {
  const query = usePages({ job });
  if (!query.data || query.data.length === 0) return null;
  return (
    <p className="mt-2 border-t border-border pt-2 text-xs text-muted">
      Published:{" "}
      {query.data.map((page, index) => (
        <span key={page.id}>
          {index > 0 && ", "}
          <Link to="/pages/$id" params={{ id: page.id }} search={{ version: undefined, from: `/jobs?job=${job}` }} className="text-accent underline underline-offset-2">
            {page.title}
          </Link>
        </span>
      ))}
    </p>
  );
}
