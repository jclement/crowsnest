// CompactionRow: one compaction of an agent's conversation, drawn as one collapsed line
// ("Compacted · manual · 104k → 41k tokens") instead of the continuation summary,
// the /compact command and its output that Claude records for it, which buried the history
// around every compaction. Nothing is dropped: the command, its output and the summary are one
// tap away.
import { ChevronRight, Shrink } from "lucide-react";
import { useState } from "react";
import { cn } from "../../lib/cn";
import { compactionLine, type Compaction } from "../../lib/conversation";

export function CompactionRow({ compaction }: { compaction: Compaction | undefined }) {
  const [open, setOpen] = useState(false);
  const c = compaction ?? {};
  const failed = !c.trigger && !!c.output;
  return (
    <div role="note" aria-label="Compaction" className="min-w-0 text-xs text-muted">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((value) => !value)}
        className="flex min-h-11 w-full min-w-0 items-center gap-1.5 rounded px-1 text-left hover:text-heading md:min-h-7"
      >
        <span aria-hidden className="h-px w-3 shrink-0 bg-border" />
        <ChevronRight aria-hidden className={cn("h-3.5 w-3.5 shrink-0 transition-transform", open && "rotate-90")} />
        <Shrink aria-hidden className="h-3.5 w-3.5 shrink-0" />
        <span className={cn("min-w-0 truncate font-medium", failed && "text-danger")}>{compactionLine(compaction)}</span>
        <span aria-hidden className="h-px min-w-3 flex-1 bg-border" />
      </button>
      {open && (
        <div className="mb-1 ml-6 min-w-0 space-y-2 border-l-2 border-border pl-4">
          {c.command && <p className="font-mono break-words whitespace-pre-wrap">{c.command}</p>}
          {c.output && <p className="break-words whitespace-pre-wrap">{c.output}</p>}
          {c.summary && (
            <div>
              <p className="font-medium text-heading">Summary the conversation continued from</p>
              <p className="break-words whitespace-pre-wrap">{c.summary}</p>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
