// A multi-select question, answered on the decision screen: its options as one list of checkboxes
// in the page, the answer bar keeping only Submit (lib/picks.ts).
import { Star } from "lucide-react";
import { usePicks } from "../../lib/picks";
import type { Question } from "../../lib/questions";

/**
 * A multi-select's options as one list of checkboxes, each with what the agent said about it
 * (R11 Fable F3): no "If you choose" above a second list in the footer, and no filler line for an
 * option the agent said nothing about.
 */
export function PickList({ question }: { question: Question }) {
  const [picked, toggle] = usePicks(question.id);
  return (
    <fieldset className="rounded-md border border-border">
      <legend className="sr-only">Choose any</legend>
      <p className="border-b border-border bg-surface-raised px-2.5 py-1 text-2xs font-semibold uppercase tracking-wide text-muted" aria-hidden>
        Choose any
      </p>
      <ul className="divide-y divide-border">
        {question.options.map((option) => (
          <li key={option.key}>
            <label className="flex min-h-11 cursor-pointer items-start gap-2.5 px-2.5 py-2 hover:bg-hover">
              <input type="checkbox" checked={picked.includes(option.key)} onChange={() => toggle(option.key)} className="mt-0.5 h-4 w-4 shrink-0 accent-[var(--color-accent)]" />
              <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                <span className="flex items-center gap-1.5 text-sm font-medium text-heading">
                  {option.label}
                  {option.key === question.recommend && <Star className="h-3 w-3 text-accent" aria-label="Recommended" />}
                </span>
                {option.detail?.trim() && <span className="text-xs text-body">{option.detail}</span>}
              </span>
            </label>
          </li>
        ))}
      </ul>
    </fieldset>
  );
}

