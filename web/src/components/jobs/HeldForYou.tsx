// Held for you (j_114): why a job waits on the human and what each choice does, in the server's
// words (internal/jobs/heldfor.go). The job's page shows it as a card above everything else; the
// tray's job row shows the same words, compact, so a held item never reads as a bare chip and a
// button that looks like a merge request.
import type { HeldFor } from "../../lib/jobs";
import { cn } from "../../lib/cn";
import { Card } from "../ui/Card";

/** The choices as a list: the action's name, then what it does. */
function Choices({ held, compact }: { held: HeldFor; compact?: boolean }) {
  return (
    <ul aria-label="Your choices" className={cn("flex flex-col", compact ? "gap-1" : "gap-1.5")}>
      {held.choices.map((choice) => (
        <li key={choice.label} className={cn("break-words", compact ? "text-2xs text-muted" : "text-xs text-body")}>
          <span className="font-semibold text-heading">{choice.label}</span>: {choice.does}
        </li>
      ))}
    </ul>
  );
}

/** The job page's card: why it waits for you, then your choices. */
export function HeldForYouCard({ held }: { held: HeldFor | null | undefined }) {
  if (!held) return null;
  return (
    <Card title="Waiting for you" tone="warning" aria-label="Waiting for you">
      <p className="mb-2 break-words text-sm text-body">{held.why}</p>
      {held.choices.length > 0 && (
        <>
          <p className="mb-1 text-xs font-medium text-muted">Your choices</p>
          <Choices held={held} />
        </>
      )}
    </Card>
  );
}

/** The tray's compact form: the why, and the choices in small print. */
export function HeldForYouLines({ held }: { held: HeldFor }) {
  return (
    <div className="flex flex-col gap-1" data-testid="held-for-you">
      <p className="break-words text-xs text-body">{held.why}</p>
      <Choices held={held} compact />
    </div>
  );
}
