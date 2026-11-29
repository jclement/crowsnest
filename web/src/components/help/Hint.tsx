// A first-visit hint: one line at the top of a view the first time you open it, with a link to the
// manual and "Got it". Sparse (a handful in the whole app), dismissible, never modal, remembered per
// browser (localStorage crowsnest-hint:<id>). A plain strip in the flow of the page.
import { Lightbulb, X } from "lucide-react";
import { useState, type ReactNode } from "react";
import { usePaletteMaybe } from "../palette/palette-context";

const PREFIX = "crowsnest-hint:";

function hintSeen(id: string, storage: Pick<Storage, "getItem"> | undefined = safeStorage()): boolean {
  try {
    return storage?.getItem(PREFIX + id) === "1";
  } catch {
    return true;
  }
}

function markSeen(id: string) {
  try {
    safeStorage()?.setItem(PREFIX + id, "1");
  } catch {
    // Private mode: the hint comes back next time, which is harmless.
  }
}

function safeStorage(): Storage | undefined {
  try {
    return typeof window === "undefined" ? undefined : window.localStorage;
  } catch {
    return undefined;
  }
}

export function Hint({ id, topic, children }: { id: string; topic?: string; children: ReactNode }) {
  const [seen, setSeen] = useState(() => hintSeen(id));
  const palette = usePaletteMaybe();
  if (seen) return null;
  const dismiss = () => {
    markSeen(id);
    setSeen(true);
  };
  return (
    // One row: Read more runs on from the text and Got it is a small button at the end (R11 Fable
    // polish: the buttons took a row of their own, 185 px on a phone for two lines of text).
    <aside aria-label="Hint" data-hint={id} className="flex items-start gap-x-2 rounded border border-accent/30 bg-accent/5 pl-2.5 text-xs text-body">
      <Lightbulb className="mt-2 h-3.5 w-3.5 shrink-0 text-accent" aria-hidden />
      <p className="min-w-0 flex-1 py-1.5">
        {children}{" "}
        {topic && palette && (
          // 44 px to tap, 16 px in the line: the negative margin gives back what the target adds, or
          // the line it ends on opens a gap in the paragraph (R12 Fable M3).
          <button type="button" className="-my-3.5 inline-flex min-h-11 items-center font-medium text-accent hover:underline md:my-0 md:min-h-0" onClick={() => palette.openHelp(topic)}>
            Read more
          </button>
        )}
      </p>
      <button type="button" onClick={dismiss} className="inline-flex h-11 shrink-0 items-center gap-1 rounded px-2 text-muted hover:bg-hover hover:text-heading md:h-8">
        <X className="h-3.5 w-3.5" aria-hidden />
        Got it
      </button>
    </aside>
  );
}
