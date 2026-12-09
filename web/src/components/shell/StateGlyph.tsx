// The one set of state marks (DESIGN.md 12.13): an orange diamond is "needs you" and the only loud
// colour; a cyan dot is working; a hollow ring is ready or idle (not news, so no badge); grey is
// unknown. Rows, tabs and the top bar all use these.
import { cn } from "../../lib/cn";
import type { Glyph } from "../../lib/shellTree";

const shapes: Record<Glyph, string> = {
  needs: "bg-status-blocked rotate-45 rounded-[1px] scale-90",
  blocked: "bg-status-blocked rotate-45 rounded-[1px] scale-90",
  working: "bg-status-working rounded-full",
  ready: "border-2 border-status-idle rounded-full",
  unknown: "border border-status-unknown rounded-full",
};

const words: Record<Glyph, string> = { needs: "needs you", blocked: "needs you", working: "working", ready: "ready", unknown: "" };

/** The mark alone, hidden from screen readers: a row says its state in words at its end (StateWord). */
export function StateGlyph({ glyph, className }: { glyph: Glyph; className?: string }) {
  return <span aria-hidden data-glyph={glyph} className={cn("inline-block h-2 w-2 shrink-0", shapes[glyph], className)} />;
}

/** The state in words, for screen readers, after a row's name. */
export function StateWord({ glyph }: { glyph: Glyph }) {
  const word = words[glyph];
  return word ? <span className="sr-only">, {word}</span> : null;
}
