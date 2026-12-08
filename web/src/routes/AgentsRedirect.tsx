// /agents without ?session (DESIGN.md 12.12): the Space tree is the session now, so an old link to
// an agent (/agents?agent=<pane>&view=terminal, from notifications, bookmarks, the palette and
// "Open terminal" buttons) opens the page of the Space its pane is in, on its tab and view; plain
// /agents opens Projects. /agents?session=true is still herdr's own TUI (AgentsView).
import { Navigate } from "@tanstack/react-router";
import { SkeletonRows } from "../components/ui/Skeleton";
import { useFleet, useJobs, useProjects } from "../lib/queries";
import { agentViewOf, paneTarget } from "../lib/spaceTree";

export function AgentsRedirect({ agent, view }: { agent?: string; view?: string }) {
  const fleet = useFleet();
  const projects = useProjects();
  const jobs = useJobs();
  if (!agent) return <Navigate to="/projects" replace />;
  if (!fleet.data || projects.isPending || jobs.isPending) return <SkeletonRows rows={4} label="Finding the agent" />;
  const target = paneTarget(fleet.data, projects.data?.projects ?? [], jobs.data ?? [], agent, agentViewOf(view));
  return <Navigate to={target.to as never} params={target.params as never} search={target.search as never} replace />;
}
