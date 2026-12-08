// The Terminal view (More → Terminal, /terminal; DESIGN.md 12.12): Home › terminal. It opens a
// shell tab in Home, in the home folder, through the layout keeper (POST /spaces/<Home>/terminal,
// which reuses an idle one crowsnest opened), then shows Home on that tab. With no Home open (the
// orchestrator is off) it is the plain shell of before: a shell as the user in the home directory,
// kept in a herdr pane of its own (internal/term/shell.go), so a reload reconnects to it.
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { TerminalPanel } from "../components/terminal/TerminalPanel";
import { homeWorkspace } from "../components/space/SpaceView";
import { SkeletonRows } from "../components/ui/Skeleton";
import { terminalPaths } from "../lib/api";
import { useAddTerminal, useFleet } from "../lib/queries";

export function ShellView() {
  const fleet = useFleet();
  const navigate = useNavigate();
  const home = homeWorkspace(fleet.data?.workspaces);
  const terminal = useAddTerminal(home?.id ?? "");
  const [failed, setFailed] = useState(false);
  const asked = useRef(false);
  useEffect(() => {
    if (!home || asked.current) return;
    asked.current = true;
    terminal.mutate(undefined, {
      onSuccess: (opened) => void navigate({ to: "/home", search: { tab: opened.tab_id }, replace: true }),
      onError: () => setFailed(true),
    });
  }, [home, terminal, navigate]);
  if (!fleet.data) return <SkeletonRows rows={4} label="Opening a terminal" />;
  if (home && !failed) return <SkeletonRows rows={4} label="Opening a terminal in Home" />;
  return <TerminalPanel path={terminalPaths.shell} label="Terminal: a shell on this machine" fill="viewport" />;
}
