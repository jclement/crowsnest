// The global shell is a Home terminal, or a standalone shell when Home is off.
// Dismissing the viewer detaches the socket. Ending a shell is a separate,
// confirmed action on the Home tab.
import { useRouter } from "@tanstack/react-router";
import { Maximize2, Minimize2, SquareTerminal, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { TerminalPanel } from "../components/terminal/TerminalPanel";
import { homeWorkspace } from "../components/space/SpaceView";
import { IconButton } from "../components/ui/Button";
import { SkeletonRows } from "../components/ui/Skeleton";
import { terminalPaths } from "../lib/api";
import { cn } from "../lib/cn";
import { toggleTerminal } from "../lib/globalTerminal";
import { useAddTerminal, useFleet } from "../lib/queries";

/** Direct visits to /terminal still have a full-page shell with a way out. */
export function ShellView() {
  return <Shell open standalone />;
}

export function TerminalPopup({ open }: { open: boolean }) {
  return <Shell open={open} />;
}

function Shell({ open, standalone = false }: { open: boolean; standalone?: boolean }) {
  const router = useRouter();
  const panel = useRef<HTMLDivElement>(null);
  const [expanded, setExpanded] = useState(false);
  const fleet = useFleet(open);
  const home = homeWorkspace(fleet.data?.workspaces);
  const terminal = useAddTerminal(home?.id ?? "");
  const asked = useRef(false);

  // Keep the last pane across toggles, even while it runs a command. Opening
  // another terminal via the API would only reuse a shell if it were idle.
  useEffect(() => {
    const previous = terminal.data;
    const reusable = previous && home?.tabs.some(tab => tab.id === previous.tab_id && tab.can_close &&
      tab.panes.some(pane => pane.id === previous.pane_id && !pane.agent));
    if (!open) {
      // A shell may be closed or replaced from the Home strip while hidden.
      if ((previous && !reusable) || terminal.isError) terminal.reset();
      asked.current = false;
      return;
    }
    if (!home || asked.current || terminal.isPending) return;
    asked.current = true;
    if (reusable) return;
    terminal.mutate();
  }, [open, home, terminal]);

  useEffect(() => {
    if (!open || standalone) return;
    const opener = document.activeElement;
    panel.current?.focus({ preventScroll: true });
    return () => {
      if (opener instanceof HTMLElement && opener.isConnected && document.activeElement === document.body)
        opener.focus({ preventScroll: true });
    };
  }, [open, standalone]);

  if (!open) return null;
  const dismiss = () => toggleTerminal(router);
  const pane = terminal.data?.pane_id;
  const waiting = fleet.isPending || (home && !pane && !terminal.isError);
  const content = <>
    <header className="flex min-h-11 shrink-0 items-center gap-2 border-b border-border bg-surface pl-3 pr-1 md:min-h-9">
      <SquareTerminal className="h-4 w-4 text-accent" aria-hidden />
      <h2 className="min-w-0 flex-1 truncate text-sm font-semibold text-heading">{home ? "Home terminal" : "Terminal"}</h2>
      <span className="hidden text-xs text-muted sm:inline">Hiding keeps the shell running</span>
      {!standalone && (
        <span className="hidden md:contents">
          <IconButton icon={expanded ? Minimize2 : Maximize2}
            label={expanded ? "Restore terminal size" : "Expand terminal"} onClick={() => setExpanded(!expanded)} />
        </span>
      )}
      <IconButton icon={X} label="Hide terminal" onClick={dismiss} />
    </header>
    {waiting ? <SkeletonRows rows={4} label="Opening a terminal" /> :
      <TerminalPanel path={pane ? terminalPaths.pane(pane) : terminalPaths.shell} label="Terminal: a shell on this machine" fill="viewport" />}
  </>;

  if (standalone) return content;
  return (
    <div className={cn("absolute inset-0 z-30 flex justify-center", !expanded && "md:p-6")}>
      <div aria-hidden className="absolute inset-0 bg-overlay" onClick={dismiss} />
      <div
        ref={panel}
        role="dialog"
        aria-label="Terminal"
        tabIndex={-1}
        data-terminal-popup
        onKeyDown={event => {
          // Escape belongs to the shell when editing commands or using a TUI.
          if (event.key === "Escape" && !event.defaultPrevented && !(event.target as Element).closest("[data-terminal]")) {
            event.stopPropagation();
            dismiss();
          }
        }}
        className={cn("relative flex min-h-0 w-full flex-col overflow-hidden bg-surface pb-[env(safe-area-inset-bottom)] shadow-2xl outline-none",
          !expanded && "md:max-w-6xl md:rounded-lg md:border md:border-border")}
      >
        {content}
      </div>
    </div>
  );
}
