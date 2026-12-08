// BulkBar (j_125 plan, step 9): the Jobs board's Select mode. Close spaces keeps every worktree
// and branch; Archive hides settled jobs from the board; Discard removes worktrees and branches
// after a confirmation, and the server leaves out every job that holds work, saying why.
import { useState } from "react";
import { Archive, FolderX, Trash2 } from "lucide-react";
import { tidyOutcomeText, type TidyAction } from "../../lib/landing";
import { useTidyApply } from "../../lib/queries";
import { Button } from "../ui/Button";
import { useToast } from "../ui/toast-context";

const doneWord: Record<Exclude<TidyAction, "remove">, string> = { close: "closed", archive: "archived", discard: "discarded" };

export function BulkBar({ chosen, onDone }: { chosen: string[]; onDone: () => void }) {
  const apply = useTidyApply();
  const toast = useToast();
  const [confirming, setConfirming] = useState(false);
  const run = (action: Exclude<TidyAction, "remove">) =>
    apply.mutate(
      { action, ids: chosen },
      {
        onSuccess: (results) => {
          toast.show(tidyOutcomeText(results, doneWord[action]));
          onDone();
        },
        onError: (error) => toast.show({ tone: "danger", title: "Not done", description: error.message }),
        onSettled: () => setConfirming(false),
      },
    );
  const none = chosen.length === 0 || apply.isPending;
  return (
    <div role="toolbar" aria-label="Bulk actions" className="flex flex-col gap-1.5 border-b border-border bg-surface-raised px-2 py-1.5 text-sm">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="mr-auto text-xs text-muted">{chosen.length} chosen</span>
        <Button compact icon={FolderX} disabled={none} onClick={() => run("close")} title="Close their Spaces; worktrees and branches are kept">
          Close spaces
        </Button>
        <Button compact icon={Archive} disabled={none} onClick={() => run("archive")} title="Hide finished jobs from the board; nothing on disk changes">
          Archive
        </Button>
        <Button compact variant="danger" icon={Trash2} disabled={none} onClick={() => setConfirming(true)}>
          Discard
        </Button>
      </div>
      {confirming && (
        <div role="alertdialog" aria-label="Confirm bulk discard" className="rounded border border-danger/40 bg-danger/10 p-2">
          <p className="text-body">
            Discard {chosen.length} {chosen.length === 1 ? "job" : "jobs"}: remove their worktrees and delete their branches. A job holding work (commits not
            merged or pushed, changed files, open questions) is left out and says why: discard it from Tidy, one at a time.
          </p>
          <div className="mt-2 flex gap-2">
            <Button compact variant="danger" disabled={apply.isPending} onClick={() => run("discard")}>
              Yes, discard
            </Button>
            <Button compact variant="ghost" onClick={() => setConfirming(false)}>
              Not now
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
