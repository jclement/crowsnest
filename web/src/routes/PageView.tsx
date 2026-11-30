// The reader (DESIGN.md 24.4): /pages/pg_4, with ?version= for an older one and ?from= for where
// Back goes. Full screen like the standalone diff (AppFrame's bare mode): the title, who
// published it and when, the version picker, the Viewed mark and a link to copy; then the page.
// Escape goes back. Printing shows the whole page, in the light theme, without the controls.
import { Link, useNavigate, useRouter } from "@tanstack/react-router";
import { ArrowLeft, Link2, List, Printer, Trash2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { PageMarkdown, PagePatch } from "../components/pages/PageMarkdown";
import { SandboxedPage } from "../components/pages/SandboxedPage";
import { Banner } from "../components/ui/Banner";
import { Button, IconButton } from "../components/ui/Button";
import { Sheet } from "../components/ui/Sheet";
import { SkeletonRows } from "../components/ui/Skeleton";
import { useToast } from "../components/ui/toast-context";
import { relativeTime } from "../lib/format";
import { parseHeadings } from "../lib/manual";
import { CONTENTS_FROM, goToAnchor, type PageContent, type PageDetail } from "../lib/pages";
import { useDeletePage, useMarkViewed, usePage, usePageContent } from "../lib/pages-queries";

interface PageViewProps {
  id: string;
  version?: number;
  from?: string;
}

export function PageView({ id, version, from }: PageViewProps) {
  const navigate = useNavigate();
  const router = useRouter();
  const page = usePage(id);
  const shown = version ?? page.data?.version ?? 0;
  const content = usePageContent(id, shown);
  const leave = useCallback(() => {
    if (from) router.history.push(from);
    else void navigate({ to: "/pages", search: { project: undefined } });
  }, [from, navigate, router]);
  useEscape(leave);
  usePrintLight();
  const title = content.data?.title ?? page.data?.title ?? "Page";
  useEffect(() => {
    document.title = `${title} · crowsnest`;
  }, [title]);

  const error = page.error ?? content.error;
  return (
    <div className="page-reader flex h-full flex-col bg-surface pt-[env(safe-area-inset-top)]">
      <header className="flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b border-border px-2 py-1">
        <Button compact variant="ghost" icon={ArrowLeft} onClick={leave} className="page-no-print">
          Back
        </Button>
        <div className="min-w-0 flex-1 basis-48">
          <h1 className="truncate text-sm font-semibold text-heading">{title}</h1>
          {content.data && page.data && <Byline page={page.data} content={content.data} />}
        </div>
        {page.data && content.data && (
          <Controls
            page={page.data}
            shown={shown}
            content={content.data}
            onVersion={(next) => void navigate({ to: "/pages/$id", params: { id }, search: { version: next === page.data.version ? undefined : next, from }, replace: true })}
            onDeleted={leave}
          />
        )}
      </header>
      {page.data && shown < page.data.version && (
        <p className="page-no-print border-b border-border bg-warning/10 px-3 py-1 text-xs text-body">
          This is version {shown}. The newest is {page.data.version}.
        </p>
      )}
      <div className="page-scroll min-h-0 flex-1 overflow-y-auto">
        {error ? (
          <div className="p-3">
            <Banner tone="danger">{error.message}</Banner>
          </div>
        ) : !content.data || !page.data ? (
          <SkeletonRows rows={8} label="Loading the page" />
        ) : content.data.kind === "html" ? (
          <SandboxedPage id={id} version={shown} title={title} />
        ) : (
          <article aria-label={title} className="mx-auto w-full min-w-0 max-w-5xl px-3 py-4 md:px-6 md:py-6">
            {content.data.kind === "diff" ? (
              <PagePatch text={content.data.text} />
            ) : (
              <PageMarkdown id={id} version={shown} job={page.data.job_id} entry={content.data.entry} files={content.data.files}>
                {content.data.text}
              </PageMarkdown>
            )}
          </article>
        )}
      </div>
    </div>
  );
}

function Byline({ page, content }: { page: PageDetail; content: PageContent }) {
  return (
    <p className="truncate text-2xs text-muted">
      {page.job_id && (
        <>
          <Link to="/jobs" search={{ job: page.job_id, project: undefined }} className="text-accent underline underline-offset-2">
            {page.job_id}
          </Link>{" "}
          ·{" "}
        </>
      )}
      {content.agent && `${content.agent} · `}
      <time dateTime={content.published_at} title={new Date(content.published_at).toLocaleString()}>
        {relativeTime(content.published_at)}
      </time>
    </p>
  );
}

function Controls({ page, shown, content, onVersion, onDeleted }: {
  page: PageDetail;
  shown: number;
  content: PageContent;
  onVersion: (version: number) => void;
  onDeleted: () => void;
}) {
  const toast = useToast();
  const mark = useMarkViewed(page.id);
  // The tick answers the tap at once, and goes back if the server refuses it. It is kept here
  // because the mutation says it is pending only after React has drawn the box as it was.
  const [asked, setAsked] = useState<number | null>(null);
  const viewed = (asked ?? page.viewed_version) === shown;
  const toggle = () => {
    const next = viewed ? 0 : shown;
    setAsked(next);
    mark.mutate(next, {
      onError: (error) => toast.show({ tone: "danger", title: "Not saved", description: error.message }),
      onSettled: () => setAsked(null),
    });
  };
  const copy = async () => {
    const link = `${window.location.origin}/pages/${page.id}?version=${shown}`;
    try {
      await navigator.clipboard.writeText(link);
      toast.show({ tone: "success", title: "Link copied", description: link });
    } catch {
      toast.show({ tone: "warning", title: "Could not copy", description: link });
    }
  };
  return (
    <div className="page-no-print flex flex-wrap items-center gap-1">
      {page.versions.length > 1 && (
        <select
          aria-label="Version"
          value={shown}
          onChange={(event) => onVersion(Number(event.target.value))}
          className="min-h-11 rounded border border-border-strong bg-surface px-2 text-xs text-body md:min-h-7"
        >
          {page.versions.map((item) => (
            <option key={item.version} value={item.version}>
              Version {item.version} · {relativeTime(item.published_at)}
            </option>
          ))}
        </select>
      )}
      <label className="flex min-h-11 cursor-pointer items-center gap-1 rounded border border-border px-2 text-xs md:min-h-7">
        <input
          type="checkbox"
          checked={viewed}
          onChange={toggle}
          className="h-4 w-4 accent-[var(--color-success)]"
        />
        Viewed
      </label>
      {content.kind === "markdown" && <Contents text={content.text} />}
      <IconButton icon={Link2} label="Copy a link to this version" onClick={() => void copy()} />
      {content.kind !== "html" && <IconButton icon={Printer} label="Print" onClick={() => window.print()} />}
      <DeletePage page={page} onDeleted={onDeleted} />
    </div>
  );
}

/** The contents of a long page. */
function Contents({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  const headings = useMemo(() => parseHeadings(text).filter((heading) => heading.depth <= 3), [text]);
  if (headings.length < CONTENTS_FROM) return null;
  return (
    <>
      <Button compact variant="ghost" icon={List} onClick={() => setOpen(true)}>
        Contents
      </Button>
      <Sheet open={open} onClose={() => setOpen(false)} title="Contents" size="md">
        <nav aria-label="Contents">
          <ul className="p-2">
            {headings.map((heading) => (
              <li key={heading.slug}>
                <button
                  type="button"
                  style={{ paddingLeft: `${(heading.depth - 1) * 1 + 0.5}rem` }}
                  className="min-h-11 w-full rounded pr-2 text-left text-sm text-body hover:bg-hover md:min-h-8"
                  onClick={() => {
                    setOpen(false);
                    // After the sheet gives focus back to its button.
                    setTimeout(() => goToAnchor(heading.slug));
                  }}
                >
                  {heading.text}
                </button>
              </li>
            ))}
          </ul>
        </nav>
      </Sheet>
    </>
  );
}

function DeletePage({ page, onDeleted }: { page: PageDetail; onDeleted: () => void }) {
  const [asking, setAsking] = useState(false);
  const remove = useDeletePage(page.id);
  return (
    <>
      <IconButton icon={Trash2} label="Delete this page" onClick={() => setAsking(true)} />
      <Sheet open={asking} onClose={() => setAsking(false)} title="Delete this page?" size="md">
        <div className="flex flex-col gap-3 p-3 text-sm">
          <p>
            “{page.title}” and {page.versions.length === 1 ? "its one version" : `all ${page.versions.length} of its versions`} are deleted for good.
          </p>
          {remove.isError && <Banner tone="danger">{remove.error.message}</Banner>}
          <div className="flex justify-end gap-2">
            <Button onClick={() => setAsking(false)}>Keep it</Button>
            <Button variant="danger" disabled={remove.isPending} onClick={() => remove.mutate(undefined, { onSuccess: onDeleted })}>
              Delete
            </Button>
          </div>
        </div>
      </Sheet>
    </>
  );
}

/** Escape goes back, unless something over the page (a sheet, the palette) is open to take it. */
function useEscape(leave: () => void) {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented || document.querySelector('[role="dialog"]')) return;
      leave();
    };
    // In the capture phase: a sheet closing on this same key is still in the document.
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [leave]);
}

/** Prints in the theme's light mode: a dark theme's pale text would be unreadable on paper. */
function usePrintLight() {
  useEffect(() => {
    const root = document.documentElement;
    let wasDark = false;
    const before = () => {
      wasDark = root.classList.contains("dark");
      root.classList.remove("dark");
    };
    const after = () => {
      if (wasDark) root.classList.add("dark");
    };
    window.addEventListener("beforeprint", before);
    window.addEventListener("afterprint", after);
    return () => {
      window.removeEventListener("beforeprint", before);
      window.removeEventListener("afterprint", after);
    };
  }, []);
}
