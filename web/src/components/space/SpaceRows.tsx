// The Space tree's rows (DESIGN.md 12.12): a Space's herdr tabs as a line of chips, each with its
// agent's state in herdr's words, and the row of a Space that is not a project's own (Home, a
// job's, one crowsnest did not make). The Projects list draws them.
import { Link } from "@tanstack/react-router";
import { ChevronRight } from "lucide-react";
import { herdrTone, herdrWord, spaceName, tabLinkFor, tabState, type SpaceNode, type TabLink } from "../../lib/spaceTree";
import type { Tab } from "../../lib/types";
import { cn } from "../../lib/cn";
import { Chip } from "../ui/Chip";

/** A Space's tabs in herdr's order, each a link to it: the tab's name, and its agent's state when it has one. */
export function TabChips({ tabs, label, link, className }: { tabs: Tab[]; label: string; link: TabLink; className?: string }) {
  if (tabs.length === 0) return null;
  return (
    <ul aria-label={label} className={cn("flex flex-wrap gap-1", className)}>
      {tabs.map((tab) => {
        const state = tabState(tab);
        const to = link(tab);
        return (
          <li key={tab.id}>
            <Link
              to={to.to as never}
              params={to.params as never}
              search={to.search as never}
              title={state ? `${tab.label}: ${state}` : `${tab.label}: a terminal`}
              className="inline-flex min-h-11 items-center md:min-h-0"
            >
              <Chip tone={state ? herdrTone(state) : "neutral"} className="hover:underline">
                {tab.label}
                {state && <span className="font-normal opacity-80">· {state}</span>}
              </Chip>
            </Link>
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
    <li data-space={node.workspace.id} className="flex flex-col pb-1.5" style={{ paddingLeft: nested ? "1rem" : 0 }}>
      <Link to={to.to as never} search={to.search as never} className="flex min-h-11 min-w-0 flex-col gap-1 px-3 py-2 hover:bg-hover">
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
      </Link>
      <TabChips tabs={node.workspace.tabs} label={`Tabs in ${name}`} link={tabLinkFor(node)} className={nested ? "pl-7 pr-3" : "px-3"} />
    </li>
  );
}
