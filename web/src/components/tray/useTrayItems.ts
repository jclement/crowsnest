// The tray's rows and its snooze, shared by the desktop panel, the phone bar and the Now view
// (DESIGN.md 8.7, 22). Both come from the server: the rows are the attention queue, and a snooze
// is kept on the server so it holds on every device.
import { useMemo } from "react";
import { trayItems, type TrayItem } from "../../lib/needsYou";
import { useAttention, useAttentionAction } from "../../lib/queries";
import { useToast } from "../ui/toast-context";

/** The tray's rows, kept live by the `attention` event. */
export function useTrayItems(): TrayItem[] {
  const attention = useAttention();
  return useMemo(() => trayItems(attention.data), [attention.data]);
}

/**
 * Snoozes an item for 10 minutes on every device, and says so with Undo (R11 Fable F4: a tap on
 * the clock hid a blocking approval without a word).
 */
export function useSnooze(): (id: string, title: string) => void {
  const action = useAttentionAction();
  const toast = useToast();
  const undo = (id: string) =>
    action.mutateAsync({ action: "unsnooze", id }).catch((error: Error) => toast.show({ tone: "danger", title: "Not brought back", description: error.message }));
  // mutateAsync: the snooze removes the row that called this, and mutate's own callbacks are
  // dropped once that row has unmounted (R12 M2/M3: the toast with Undo usually never showed).
  return (id: string, title: string) =>
    void action.mutateAsync({ action: "snooze", id }).then(
      () => toast.show({ tone: "success", title: `Snoozed for 10 min: ${title}`, action: { label: "Undo", onClick: () => void undo(id) } }),
      (error: Error) => toast.show({ tone: "danger", title: "Not snoozed", description: error.message }),
    );
}
