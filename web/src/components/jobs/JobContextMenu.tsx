// A job row's right-click menu: a desktop shortcut for Open, and for a finished job the board's
// Select-mode actions that keep its work (Close space, Archive). Phones reach them there.
import { Archive, FolderX, SquareArrowOutUpRight } from "lucide-react";
import { isFinished, type Job } from "../../lib/jobs";
import { tidyOutcomeText } from "../../lib/landing";
import { useTidyApply } from "../../lib/queries";
import { ContextMenu, type MenuEntry, type Point } from "../ui/Menu";
import { useToast } from "../ui/toast-context";

export function JobContextMenu({ job, at, onOpen, onClose }: { job: Job; at: Point; onOpen: (id: string) => void; onClose: () => void }) {
  const apply = useTidyApply();
  const toast = useToast();
  // mutateAsync: choosing an item closes the menu, and mutate's callbacks would not run.
  const run = (action: "close" | "archive", done: string) =>
    void apply
      .mutateAsync({ action, ids: [job.id] })
      .then((results) => toast.show(tidyOutcomeText(results, done)))
      .catch((error: Error) => toast.show({ tone: "danger", title: "Not done", description: error.message }));
  const items: MenuEntry[] = [{ icon: SquareArrowOutUpRight, label: "Open job", onSelect: () => onOpen(job.id) }];
  if (isFinished(job.state)) {
    // The server closes only a worktree's Space that is the job's to close (tidy.go CloseSpace).
    if (job.worktree_branch && !job.torn_down_at && !job.fix_job) {
      items.push({ icon: FolderX, label: "Close space", onSelect: () => run("close", "closed") });
    }
    items.push({ icon: Archive, label: "Archive job", onSelect: () => run("archive", "archived") });
  }
  return <ContextMenu at={at} label={`${job.id} actions`} items={items} onClose={onClose} />;
}
