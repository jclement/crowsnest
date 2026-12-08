// The Space tree's rows (DESIGN.md 12.12): a Space's herdr tabs as a line of chips, each with its
// agent's state in herdr's words, and the row of a Space that is not a project's own (Home, a
// job's, one crowsnest did not make). The Projects list draws them.
import { Link } from "@tanstack/react-router";
import { ChevronRight } from "lucide-react";
import { herdrTone, herdrWord, spaceName, tabState, type SpaceNode } from "../../lib/spaceTree";
import type { Tab } from "../../lib/types";
import { Chip } from "../ui/Chip";

/** A Space's tabs in herdr's order: the tab's name, and its agent's state when it has one. */
export function TabChips({ tabs, label }: { tabs: Tab[]; label: string }) {
  if (tabs.length === 0) return null;
  return (
    <ul aria-label={label} className="flex flex-wrap gap-1">
      {tabs.map((tab) => {
        const state = tabState(tab);
        return (
          <li key={tab.id}>
            <Chip tone={state ? herdrTone(state) : "neutral"} title={state ? `${tab.label}: ${state}` : `${tab.label}: a terminal`}>
              {tab.label}
              {state && <span className="font-normal opacity-80">· {state}</span>}
            </Chip>
          </li>
        );
      })}
    </ul>
  );
}

/** Where a Space's row opens: Home's chat, a job's page, else the Agents view on its first pane. */
function target(node: SpaceNode): { to: string; search?: Record<string, string> } {
  if (node.kind === "home") return { to: "/chat" };
  if (node.kind === "job" && node.workspace.job_id) return { to: "/jobs", search: { job: node.workspace.job_id } };
  const pane = node.workspace.tabs[0]?.panes[0];
  return pane ? { to: "/agents", search: { agent: pane.id } } : { to: "/agents" };
}

/** One Space that is not a project's own, with its tabs; nested is a job's under its project. */
export function SpaceRow({ node, nested }: { node: SpaceNode; nested?: boolean }) {
  const name = spaceName(node);
  const to = target(node);
  const state = herdrWord(node.workspace.agent_status);
  return (
    <li data-space={node.workspace.id} className="flex flex-col">
      <Link
        to={to.to as never}
        search={to.search as never}
        className="flex min-h-11 min-w-0 flex-col gap-1 py-2 pr-3 hover:bg-hover"
        style={{ paddingLeft: nested ? "1.75rem" : "0.75rem" }}
      >
        <span className="flex items-center gap-2">
          {nested && (
            <span aria-hidden className="text-muted">
              └
            </span>
          )}
          <span className="min-w-0 flex-1 truncate text-sm text-heading">{name}</span>
          {state !== "unknown" && <Chip tone={herdrTone(state)}>{state}</Chip>}
          <ChevronRight className="h-4 w-4 shrink-0 text-muted" aria-hidden />
        </span>
        <TabChips tabs={node.workspace.tabs} label={`Tabs in ${name}`} />
      </Link>
    </li>
  );
}
