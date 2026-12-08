// TidySheet (DESIGN.md 6.11; j_125 plan, step 9): what settled jobs leave behind, in two groups.
// Safe: worktrees with nothing to lose and settled job records, tidied in one press. Has work:
// each item says what would be lost, with its own buttons: Close space (keeps the work), Changes
// (to land or push it), and Discard, which asks a second time, repeating what would be lost. A
// worktree with uncommitted or untracked files has no Discard: crowsnest never forces one; its
// Terminal is where it is cleaned. The server judges every item again when a button is pressed.
import { useState } from "react";
import { FolderGit2, FolderX, Sparkles, SquareTerminal, Trash2 } from "lucide-react";
import { ageText, tidyOutcomeText, tidyVerb, type TidyItem } from "../../lib/landing";
import { useTidy, useTidyApply } from "../../lib/queries";
import { Button } from "../ui/Button";
import { Chip } from "../ui/Chip";
import { EmptyState } from "../ui/EmptyState";
import { Sheet } from "../ui/Sheet";
import { useToast } from "../ui/toast-context";

interface TidySheetProps {
  open: boolean;
  onClose: () => void;
  onOpenJob: (id: string, tab?: string) => void;
  /** A project's slug, "unfiled", or "" for everything. */
  project?: string;
}

export function TidySheet({ open, onClose, onOpenJob, project = "" }: TidySheetProps) {
  const tidy = useTidy(project, open);
  const apply = useTidyApply();
  const toast = useToast();
  const safe = tidy.data?.safe ?? [];
  const work = tidy.data?.work ?? [];
  const tidySafe = () => {
    const worktrees = safe.filter((item) => item.kind === "worktree").map((item) => item.job.id);
    const records = safe.filter((item) => item.kind === "record").map((item) => item.job.id);
    const run = async () => {
      const results = [
        ...(worktrees.length ? await apply.mutateAsync({ action: "remove", ids: worktrees }) : []),
        ...(records.length ? await apply.mutateAsync({ action: "archive", ids: records }) : []),
      ];
      toast.show(tidyOutcomeText(results, "tidied"));
    };
    run().catch((error: Error) => toast.show({ tone: "danger", title: "Not tidied", description: error.message }));
  };
  return (
    <Sheet open={open} onClose={onClose} title="Tidy">
      <div className="flex flex-col gap-3 p-3 text-sm">
        {tidy.isPending ? (
          <p className="text-muted">Looking at what finished jobs left behind…</p>
        ) : safe.length === 0 && work.length === 0 ? (
          <EmptyState icon={Sparkles} title="Nothing to tidy">
            Every finished job has been landed, discarded or archived.
          </EmptyState>
        ) : (
          <>
            {safe.length > 0 && (
              <section aria-label="Safe to tidy" className="flex flex-col gap-2">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-muted">Safe</h3>
                <p className="text-body">Nothing here holds work: no commits waiting, no changed files, no open questions.</p>
                <ul aria-label="Safe items" className="divide-y divide-border rounded border border-border">
                  {safe.map((item) => (
                    <li key={item.job.id} className="flex items-center gap-2 px-2 py-1.5">
                      <JobLink item={item} onOpenJob={onOpenJob} />
                      <span className="shrink-0 text-2xs text-muted">{tidyVerb(item)}</span>
                    </li>
                  ))}
                </ul>
                <div>
                  <Button compact variant="primary" icon={Sparkles} disabled={apply.isPending} onClick={tidySafe}>
                    Tidy {safe.length} safe {safe.length === 1 ? "item" : "items"}
                  </Button>
                </div>
              </section>
            )}
            {work.length > 0 && (
              <section aria-label="Has work" className="flex flex-col gap-2">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-muted">Has work</h3>
                <p className="text-body">Each of these holds something a removal would lose. Close space keeps it all.</p>
                <ul aria-label="Items with work" className="divide-y divide-border rounded border border-border">
                  {work.map((item) => (
                    <WorkRow key={item.job.id} item={item} onOpenJob={onOpenJob} />
                  ))}
                </ul>
              </section>
            )}
          </>
        )}
      </div>
    </Sheet>
  );
}

function JobLink({ item, onOpenJob }: { item: TidyItem; onOpenJob: (id: string, tab?: string) => void }) {
  return (
    <button type="button" className="min-w-0 flex-1 truncate text-left hover:underline" onClick={() => onOpenJob(item.job.id)}>
      <span className="font-mono text-2xs text-muted">{item.job.id}</span> {item.job.title}
      <span className="ml-1 text-2xs text-muted">· {ageText(item.age_seconds)}</span>
    </button>
  );
}

function WorkRow({ item, onOpenJob }: { item: TidyItem; onOpenJob: (id: string, tab?: string) => void }) {
  const apply = useTidyApply();
  const toast = useToast();
  const [confirming, setConfirming] = useState(false);
  // mutateAsync, not mutate with callbacks: the row unmounts when the list refetches (a discarded
  // job moves to Safe as a record), and mutate's callbacks never fire for an unmounted component.
  const run = (action: "close" | "discard", confirmLoss = false) => {
    setConfirming(false);
    apply
      .mutateAsync({ action, ids: [item.job.id], confirmLoss })
      .then((results) => toast.show(tidyOutcomeText(results, action === "close" ? "closed" : "discarded")))
      .catch((error: Error) => toast.show({ tone: "danger", title: "Not done", description: error.message }));
  };
  const files = item.loss.changed + item.loss.untracked > 0;
  return (
    <li className="flex flex-col gap-1.5 px-2 py-2">
      <div className="flex items-center gap-2">
        <JobLink item={item} onOpenJob={onOpenJob} />
        {item.space_open && <Chip>Space open</Chip>}
      </div>
      {item.loss_text && <p className="text-xs text-warning">Would lose: {item.loss_text}</p>}
      {item.note && <p className="text-xs text-warning">{item.note}</p>}
      <div className="flex flex-wrap gap-1.5">
        {item.actions.includes("close") && (
          <Button compact icon={FolderX} disabled={apply.isPending} onClick={() => run("close")}>
            Close space
          </Button>
        )}
        <Button compact variant="ghost" icon={FolderGit2} onClick={() => onOpenJob(item.job.id, "review")}>
          Changes
        </Button>
        {files && (
          <Button compact variant="ghost" icon={SquareTerminal} onClick={() => onOpenJob(item.job.id, "terminal")}>
            Open Terminal
          </Button>
        )}
        {item.actions.includes("discard") && !confirming && (
          <Button compact variant="danger" icon={Trash2} disabled={apply.isPending} onClick={() => setConfirming(true)}>
            Discard
          </Button>
        )}
      </div>
      {confirming && (
        <div role="alertdialog" aria-label={`Confirm discard of ${item.job.id}`} className="rounded border border-danger/40 bg-danger/10 p-2 text-sm">
          <p className="text-body">
            Discard {item.job.id}: remove its worktree and delete its branch. This loses {item.loss_text}, and cannot be undone.
          </p>
          <div className="mt-2 flex gap-2">
            <Button compact variant="danger" disabled={apply.isPending} onClick={() => run("discard", true)}>
              Yes, lose {item.loss_text}
            </Button>
            <Button compact variant="ghost" onClick={() => setConfirming(false)}>
              Not now
            </Button>
          </div>
        </div>
      )}
    </li>
  );
}
