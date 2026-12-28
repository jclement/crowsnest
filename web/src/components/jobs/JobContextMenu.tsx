// A job row's right-click menu: a desktop shortcut for Open, and for a finished job the board's
// Select-mode actions that keep its work (Close space, Archive). Phones reach them there.
import { Archive, FolderX, SquareArrowOutUpRight } from "lucide-react";
import { useState } from "react";
import { isFinished, type Job } from "../../lib/jobs";
import { tidyOutcomeText } from "../../lib/landing";
import { useTidyApply } from "../../lib/queries";
import { Button } from "../ui/Button";
import { Sheet } from "../ui/Sheet";
import { ContextMenu, type MenuEntry, type Point } from "../ui/Menu";
import { useToast } from "../ui/toast-context";

export function JobContextMenu({ job, at, onOpen, onClose, extra = [] }: { extra?: MenuEntry[]; job: Job; at: Point | null; onOpen: (id: string) => void; onClose: () => void }) {
  const [closing, setClosing] = useState(false);
  const apply = useTidyApply();
  const toast = useToast();
  // Closing or archiving can remove the row before the response arrives.
  const run = (action: "close" | "archive", done: string) =>
    void apply
      .mutateAsync({ action, ids: [job.id] })
      .then((results) => toast.show(tidyOutcomeText(results, done)))
      .catch((error: Error) => toast.show({ tone: "danger", title: "Not done", description: error.message }));
  const items: MenuEntry[] = [{ icon: SquareArrowOutUpRight, label: "Open job", onSelect: () => onOpen(job.id) }, ...extra];
  if (isFinished(job.state)) {
    // The server closes only a worktree's Space that is the job's to close (tidy.go CloseSpace).
    if (job.worktree_branch && !job.torn_down_at && !job.fix_job) {
      items.push({ icon: FolderX, label: "Close space", onSelect: () => setClosing(true) });
    }
    items.push({ icon: Archive, label: "Archive job", onSelect: () => run("archive", "archived") });
  }
  return (
    <>
      {at && <ContextMenu at={at} label={`${job.id} actions`} items={items} onClose={onClose} />}
      <Sheet open={closing} onClose={() => setClosing(false)} title={`Close ${job.id}'s space?`} size="md">
        <div className="flex flex-col gap-4 p-4 text-sm text-body">
          <p className="font-medium text-heading">{job.title}</p>
          <p>Closing this space stops its terminals for everyone. The worktree and branch are kept.</p>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setClosing(false)}>Cancel</Button>
            <Button variant="danger" disabled={apply.isPending} onClick={() => {
              setClosing(false);
              run("close", "closed");
            }}>Close space</Button>
          </div>
        </div>
      </Sheet>
    </>
  );
}
