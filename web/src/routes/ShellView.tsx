// The Terminal view (More → Terminal, DESIGN.md 12): a plain shell as the user on this machine,
// starting in the home directory. Not an agent's pane and not the herdr session (those are in
// Agents). The server keeps the shell in a herdr pane of its own (internal/term/shell.go), so a
// reload or a dropped phone connection reconnects to the same shell; typing `exit` ends it, and
// Reconnect then starts a fresh one.
import { TerminalPanel } from "../components/terminal/TerminalPanel";
import { terminalPaths } from "../lib/api";

export function ShellView() {
  return <TerminalPanel path={terminalPaths.shell} label="Terminal: a shell on this machine" fill="viewport" />;
}
