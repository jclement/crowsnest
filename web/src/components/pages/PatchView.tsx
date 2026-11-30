// A patch inside a page (DESIGN.md 24.2): each file under its own header, its rows drawn by the
// diff viewer's FileDiff, so the colours, the highlighting, the word emphasis and the warnings
// about hidden characters are the viewer's own. And the live embed: the same rows over the
// changes of the page's own job, read now rather than when the page was published.
import { Link } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { useDiffFile, useDiffSummary } from "../../lib/changes-queries";
import type { DiffFile, DiffWho, FileView } from "../../lib/changes";
import { splitFence, type PatchFile } from "../../lib/pages";
import { FileDiff } from "../changes/FileDiff";
import { Revealed } from "../ui/Revealed";
import { SkeletonRows } from "../ui/Skeleton";

/** How many files of one diff are open to begin with; the rest open on a tap. */
const OPEN_FILES = 10;
/** A file with more changed lines than this starts closed. */
const OPEN_LINES = 1500;

/** One file: a header that folds it, and the diff viewer's rows scrolling inside their own box. */
function FileBlock({ path, oldPath, status, added, deleted, open, children }: {
  path: string;
  oldPath?: string;
  status: string;
  added: number;
  deleted: number;
  open: boolean;
  children: () => ReactNode;
}) {
  const [shown, setShown] = useState(open);
  return (
    <details
      open={open}
      onToggle={(event) => event.currentTarget.open && setShown(true)}
      aria-label={path || "diff"}
      data-patch-file={path}
      className="min-w-0 overflow-hidden rounded border border-border bg-surface"
    >
      <summary className="flex min-h-11 cursor-pointer items-center gap-2 bg-surface-raised px-2 py-1 md:min-h-8">
        <span className="min-w-0 flex-1 break-all font-mono text-xs text-heading">
          {oldPath && (
            <span className="text-muted">
              <Revealed text={oldPath} /> →{" "}
            </span>
          )}
          <Revealed text={path || "diff"} />
        </span>
        {status !== "modified" && <span className="shrink-0 text-2xs text-muted">{status}</span>}
        <span className="shrink-0 font-mono text-2xs">
          <span className="text-success">+{added}</span> <span className="text-danger">−{deleted}</span>
        </span>
      </summary>
      {shown && <div className="min-w-0 overflow-x-auto border-t border-border">{children()}</div>}
    </details>
  );
}

function Rows({ view, onMoreContext }: { view: FileView; onMoreContext?: (lines: number) => void }) {
  if (view.binary) return <p className="px-3 py-2 text-xs text-muted">Binary file; not shown.</p>;
  return <FileDiff view={view} split={false} wrap={false} onMoreContext={onMoreContext ?? (() => undefined)} />;
}

/** A static diff. Text that is not one is shown as it is. */
export function PatchView({ text }: { text: string }) {
  const files: PatchFile[] = splitFence(text);
  if (files.length === 0) return <pre>{text}</pre>;
  return (
    <div className="page-patch flex min-w-0 flex-col gap-2">
      {files.map((file, index) => (
        <FileBlock
          key={`${index}:${file.view.path}`}
          path={file.view.path}
          oldPath={file.view.old_path}
          status={file.view.status}
          added={file.added}
          deleted={file.deleted}
          open={index < OPEN_FILES && file.added + file.deleted <= OPEN_LINES}
        >
          {() => <Rows view={file.view} />}
        </FileBlock>
      ))}
    </div>
  );
}

// ---- The live embed --------------------------------------------------------------------------

/** The job's changes now: the files named, or all of them. */
export function LiveChanges({ job, paths }: { job: string; paths: string[] }) {
  const who: DiffWho = { kind: "job", id: job };
  const summary = useDiffSummary(who, "all", "", job !== "");
  if (!job) return <Notice>This page belongs to no job, so there are no changes to show here.</Notice>;
  if (summary.isPending) return <SkeletonRows rows={3} label="Reading the job's changes" />;
  if (summary.isError) return <Notice>The changes of {job} cannot be shown: {summary.error.message}</Notice>;
  const all = summary.data.files;
  const files = paths.length === 0 ? all : all.filter((file) => paths.includes(file.path));
  const missing = paths.filter((path) => !all.some((file) => file.path === path));
  return (
    <section aria-label={`Changes of ${job}, live`} className="page-patch flex min-w-0 flex-col gap-2">
      <p className="text-2xs text-muted">
        {job}’s changes as they are now, not as they were when this was published.{" "}
        <Link to="/diff" search={{ job, file: files.length === 1 ? files[0]?.path : undefined }} className="text-accent underline underline-offset-2">
          Review and comment
        </Link>
      </p>
      {files.map((file, index) => (
        <FileBlock
          key={file.path}
          path={file.path}
          oldPath={file.old_path}
          status={file.status}
          added={file.added}
          deleted={file.deleted}
          open={index < OPEN_FILES && !file.churn && file.added + file.deleted <= OPEN_LINES}
        >
          {() => <LiveFile who={who} file={file} />}
        </FileBlock>
      ))}
      {files.length === 0 && missing.length === 0 && <Notice>{job} has no changes now.</Notice>}
      {missing.length > 0 && <Notice>Not among {job}’s changes now: {missing.join(", ")}</Notice>}
    </section>
  );
}

function LiveFile({ who, file }: { who: DiffWho; file: DiffFile }) {
  const [context, setContext] = useState(0);
  const skip = file.too_large || file.binary;
  const query = useDiffFile(who, file.path, file.hash, "all", { context, ignoreWhitespace: false, since: false }, "", !skip);
  if (skip) return <p className="px-3 py-2 text-xs text-muted">{file.note ?? (file.binary ? "Binary file; not shown." : "Too large to show.")}</p>;
  if (query.isPending) return <SkeletonRows rows={3} label={`Loading ${file.path}`} />;
  if (query.isError) return <Notice>Could not load the diff: {query.error.message}</Notice>;
  return <Rows view={query.data} onMoreContext={setContext} />;
}

function Notice({ children }: { children: ReactNode }) {
  return <p className="rounded border border-dashed border-border px-3 py-2 text-xs text-muted">{children}</p>;
}
