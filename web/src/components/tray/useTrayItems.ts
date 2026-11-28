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
  return (id: string, title: string) =>
    action.mutate(
      { action: "snooze", id },
      {
        onSuccess: () =>
          toast.show({ tone: "success", title: `Snoozed for 10 min: ${title}`, action: { label: "Undo", onClick: () => action.mutate({ action: "unsnooze", id }) } }),
        onError: (error) => toast.show({ tone: "danger", title: "Not snoozed", description: error.message }),
      },
    );
}
