import { useRouterState, type RegisteredRouter } from "@tanstack/react-router";

declare module "@tanstack/react-router" {
  interface HistoryState {
    terminalPopup?: boolean;
  }
}

export function useTerminalPopup() {
  return useRouterState({ select: state => state.location.maskedLocation?.pathname === "/terminal" });
}

/** Keep the current view mounted and let the browser's Back button dismiss the popup. */
export function toggleTerminal(router: RegisteredRouter) {
  const location = router.state.location;
  if (location.maskedLocation?.pathname === "/terminal") {
    router.history.back();
  } else if (location.pathname === "/terminal") {
    // A bookmark or new tab has no underlying Crowsnest view.
    void router.navigate({ to: "/home", search: {}, replace: true });
  } else {
    void router.navigate({
      to: ".",
      search: true,
      hash: true,
      state: { terminalPopup: true },
      mask: { to: "/terminal" },
      resetScroll: false,
      hashScrollIntoView: false,
    });
  }
}
