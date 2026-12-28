// The lead card and the explorer share the same confirmations and outcomes.
import { useState } from "react";
import { pokeToast, type PokeResult } from "../../lib/journal";
import { leadConfirmations, type LeadAction, type ProjectView } from "../../lib/projects";
import { useLeadAction } from "../../lib/queries";
import { Button } from "../ui/Button";
import { Sheet } from "../ui/Sheet";
import { useToast } from "../ui/toast-context";

type Confirmable = "restart" | "new" | "stop";

const doneWords: Record<Exclude<LeadAction, "poke">, string> = {
  start: "Lead started",
  stop: "Lead stopped",
  restart: "Lead restarted",
  new: "New conversation started",
};

export function useLeadControls(project: ProjectView) {
  const action = useLeadAction(project.slug);
  const toast = useToast();
  const [confirming, setConfirming] = useState<Confirmable | null>(null);
  const words = leadConfirmations(project.name);

  const run = (which: LeadAction) =>
    action.mutate(which, {
      onSuccess: (result) => {
        setConfirming(null);
        toast.show(which === "poke" ? pokeToast(result as PokeResult) : { tone: "success", title: doneWords[which] });
      },
      onError: (error) => toast.show({ tone: "danger", title: "The lead did not change", description: error.message }),
    });

  const confirmation = (
    <Sheet open={confirming !== null} onClose={() => setConfirming(null)} title={confirming ? words[confirming].title : ""} size="md">
      {confirming && (
        <div className="flex flex-col gap-4 p-4">
          <p className="text-sm text-body">{words[confirming].body}</p>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setConfirming(null)}>
              Cancel
            </Button>
            <Button variant="danger" onClick={() => run(confirming)} disabled={action.isPending}>
              {action.isPending ? "Working…" : words[confirming].button}
            </Button>
          </div>
        </div>
      )}
    </Sheet>
  );
  return { action, run, setConfirming, confirmation };
}
