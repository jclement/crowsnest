// The Terminal view (More → Terminal, /terminal; DESIGN.md 12.12): Home › terminal, full width,
// with no project list beside it. It opens a shell tab in Home, in the home folder, through the
// layout keeper (POST /spaces/<Home>/terminal, which reuses an idle one crowsnest opened) and shows
// that pane here. With no Home open (the orchestrator is off) it is the plain shell: a shell as the
// user in the home directory, kept in a herdr pane of its own (internal/term/shell.go), so a reload
// reconnects to it.
import { useEffect, useRef, useState } from "react";
import { TerminalPanel } from "../components/terminal/TerminalPanel";
import { homeWorkspace } from "../components/space/SpaceView";
import { SkeletonRows } from "../components/ui/Skeleton";
import { terminalPaths } from "../lib/api";
import { useAddTerminal, useFleet } from "../lib/queries";

export function ShellView() {
  const fleet = useFleet();
  const home = homeWorkspace(fleet.data?.workspaces);
  const terminal = useAddTerminal(home?.id ?? "");
  const [pane, setPane] = useState<string>();
  const [failed, setFailed] = useState(false);
  const asked = useRef(false);
  useEffect(() => {
    if (!home || asked.current) return;
    asked.current = true;
    terminal.mutateAsync().then(
      (opened) => setPane(opened.pane_id),
      () => setFailed(true),
    );
  }, [home, terminal]);
  if (!fleet.data) return <SkeletonRows rows={4} label="Opening a terminal" />;
  if (pane) return <TerminalPanel path={terminalPaths.pane(pane)} label="Terminal: a shell on this machine" fill="viewport" />;
  if (home && !failed) return <SkeletonRows rows={4} label="Opening a terminal in Home" />;
  return <TerminalPanel path={terminalPaths.shell} label="Terminal: a shell on this machine" fill="viewport" />;
}
