// Routes (TanStack Router, code-based). /login and /setup are public; everything else sits under
// the "app" layout, whose beforeLoad makes sure there is a session (or --no-auth) before
// rendering, and sends the browser to /login otherwise, or to /setup while crowsnest is locked
// waiting for first-run setup.
import type { QueryClient } from "@tanstack/react-query";
import { lazy, Suspense } from "react";
import { Outlet, createRootRouteWithContext, createRoute, createRouter, redirect } from "@tanstack/react-router";
import { AppFrame } from "./components/AppFrame";
import { SkeletonRows } from "./components/ui/Skeleton";
import { ApiError, endpoints, isSetupRequired, queryKeys, type Me } from "./lib/api";
import { LoginPage } from "./routes/LoginPage";
import { SetupPage } from "./routes/SetupPage";
import { NotFound } from "./routes/NotFound";
import { AgentsView } from "./routes/AgentsView";
import { AgentsRedirect } from "./routes/AgentsRedirect";
import { agentViewOf } from "./lib/spaceTree";
import { slugOfLead } from "./lib/projects";
import { JobDetail } from "./components/jobs/JobDetail";
import { ShellView } from "./routes/ShellView";
import { SettingsView } from "./routes/SettingsView";
import { InboxView } from "./routes/InboxView";
import { JobsView } from "./routes/JobsView";
import { DecideView } from "./routes/DecideView";
import { ProjectsView } from "./routes/ProjectsView";
import { SystemView } from "./routes/SystemView";
import { HelpView } from "./routes/HelpView";
import { DiffView } from "./routes/DiffView";
import { validateDiffSearch } from "./lib/diffSearch";
import { WelcomePage } from "./routes/WelcomePage";

// Loaded when first opened, so the reader and its renderer stay out of the main bundle.
const PagesView = lazy(() => import("./routes/PagesView").then((module) => ({ default: module.PagesView })));
const PageView = lazy(() => import("./routes/PageView").then((module) => ({ default: module.PageView })));

interface RouterContext {
  queryClient: QueryClient;
}

const rootRoute = createRootRouteWithContext<RouterContext>()({
  component: Outlet,
  notFoundComponent: NotFound,
});

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/login",
  validateSearch: (search: Record<string, unknown>): { redirect?: string } => ({
    redirect: typeof search.redirect === "string" ? search.redirect : undefined,
  }),
  // Already signed in, or no login configured: skip the form.
  beforeLoad: async ({ context }) => {
    let setupRequired = false;
    const me = await context.queryClient.fetchQuery({ queryKey: queryKeys.me, queryFn: endpoints.me }).catch((error: unknown) => {
      setupRequired = isSetupRequired(error);
      return null;
    });
    if (setupRequired) throw redirect({ to: "/setup" });
    if (me) throw redirect({ to: "/" });
  },
  component: function LoginRoute() {
    const { redirect: target } = loginRoute.useSearch();
    return <LoginPage redirect={target} />;
  },
});

// First-run setup. Once setup is done (or with a configured login) there is nothing here, and
// the app decides between the login page and the views.
const setupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/setup",
  loader: async () => {
    const info = await endpoints.setupInfo();
    if (!info.required) throw redirect({ to: "/" });
    return info;
  },
  component: function SetupRoute() {
    const info = setupRoute.useLoaderData();
    return <SetupPage defaultName={info.default_name ?? ""} minLength={info.min_password_length} />;
  },
});

const appRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: "app",
  beforeLoad: async ({ context, location }) => {
    try {
      await context.queryClient.ensureQueryData({ queryKey: queryKeys.me, queryFn: endpoints.me });
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        throw redirect({ to: "/login", search: { redirect: location.href } });
      }
      if (isSetupRequired(error)) throw redirect({ to: "/setup" });
      throw error;
    }
    // The first-run checklist is unfinished: finish it before the app (DESIGN.md 4.14.1).
    const me = context.queryClient.getQueryData<Me>(queryKeys.me);
    if (me?.features.onboarding) throw redirect({ to: "/welcome" });
  },
  component: AppFrame,
});

// The guided first run: after setup's password step, before the app. Signed in, outside the frame.
const welcomeRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/welcome",
  beforeLoad: async ({ context, location }) => {
    try {
      await context.queryClient.fetchQuery({ queryKey: queryKeys.me, queryFn: endpoints.me });
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) throw redirect({ to: "/login", search: { redirect: location.href } });
      if (isSetupRequired(error)) throw redirect({ to: "/setup" });
      throw error;
    }
  },
  component: WelcomePage,
});

// / is the orchestrator's page, Home (DESIGN.md 12.13). Links made before it existed opened the
// board at /?job=j_12 or /?project=<slug> (old notifications, bookmarks): those go on to the
// board, search and all.
const nowRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/",
  validateSearch: (search: Record<string, unknown>): { job?: string; project?: string } => ({
    job: typeof search.job === "string" && search.job ? search.job : undefined,
    project: typeof search.project === "string" && search.project ? search.project : undefined,
  }),
  beforeLoad: ({ search }) => {
    if (search.job || search.project) throw redirect({ to: "/jobs", search: { job: search.job, project: search.project } });
    throw redirect({ to: "/home", search: {} });
  },
});
const jobsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/jobs",
  // ?job=j_12 selects a job, so a link or a reload opens the same one; ?project=<slug> (or
  // "unfiled", or "all") picks the board's project; ?new=1 opens the new-job form over the board
  // (the palette's "open the full form" and a project's New job land there; ?new=1 is read too);
  // ?tab=review shows the selected job's Changes (the palette's "Review and merge"); ?tab=<herdr
  // tab id> one of its Space's tabs (DESIGN.md 12.12).
  validateSearch: (search: Record<string, unknown>): { job?: string; project?: string; tab?: string; view?: "chat" | "screen"; new?: true } => ({
    job: typeof search.job === "string" && search.job ? search.job : undefined,
    project: typeof search.project === "string" && search.project ? search.project : undefined,
    tab: typeof search.tab === "string" && /^[\w:.-]{1,64}$/.test(search.tab) ? search.tab : undefined,
    view: agentViewOf(search.view),
    new: search.new === true || search.new === 1 || search.new === "1" ? true : undefined,
  }),
  component: JobsView,
});
// The old Chat view: the orchestrator is Home's tab, a lead its project's (DESIGN.md 12.13).
const chatRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/chat",
  validateSearch: (search: Record<string, unknown>): { target?: string } => ({
    target: typeof search.target === "string" && search.target ? search.target : undefined,
  }),
  beforeLoad: ({ search }) => {
    const slug = search.target ? slugOfLead(search.target) : null;
    if (slug) throw redirect({ to: "/projects/$slug", params: { slug }, search: { view: "chat" } });
    throw redirect({ to: "/home", search: { view: "chat" } });
  },
});
// A Space page's search (DESIGN.md 12.12): ?tab=<herdr tab id> opens one of its tabs.
// ?view=chat|screen picks an agent tab's view (the old Agents view's conversation|terminal too).
const tabSearch = (search: Record<string, unknown>): { tab?: string; view?: "chat" | "screen" } => ({
  tab: typeof search.tab === "string" && /^[\w:.-]{1,64}$/.test(search.tab) ? search.tab : undefined,
  view: agentViewOf(search.view),
});
// A worktree's page (DESIGN.md 12.13): a job's Space, full width beside the tree. ?tab= as /jobs.
const jobRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/jobs/$id",
  validateSearch: tabSearch,
  component: function JobRoute() {
    const { id } = jobRoute.useParams();
    const { tab, view } = jobRoute.useSearch();
    return <JobDetail key={id} id={id} asked={tab} view={view} />;
  },
});
const projectsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/projects",
  // ?new=1 opens New project; ?new=browse opens it with the folder picker up (the palette's
  // "New project in…").
  validateSearch: (search: Record<string, unknown>): { new?: "1" | "browse" } => ({
    new: search.new === "browse" ? "browse" : search.new === "1" || search.new === 1 ? "1" : undefined,
  }),
  component: function ProjectsRoute() {
    const search = projectsRoute.useSearch();
    return <ProjectsView create={search.new} />;
  },
});
const projectRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/projects/$slug",
  // ?tab=<herdr tab id> opens that tab of the project's Space (DESIGN.md 12.12).
  validateSearch: tabSearch,
  component: function ProjectRoute() {
    const { slug } = projectRoute.useParams();
    const { tab, view } = projectRoute.useSearch();
    return <ProjectsView slug={slug} tab={tab} view={view} />;
  },
});
// Home (DESIGN.md 12.12): the orchestrator's Space, its herdr tabs; ?tab=<herdr tab id> opens one.
const homeRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/home",
  validateSearch: tabSearch,
  component: function HomeRoute() {
    const { tab, view } = homeRoute.useSearch();
    return <ProjectsView space={{ home: true }} tab={tab} view={view} />;
  },
});
// A Space that is neither a project's nor a job's (Other spaces), by its herdr id.
const spaceRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/spaces/$id",
  validateSearch: tabSearch,
  component: function SpaceRoute() {
    const { id } = spaceRoute.useParams();
    const { tab, view } = spaceRoute.useSearch();
    return <ProjectsView space={{ id }} tab={tab} view={view} />;
  },
});
const inboxRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/inbox",
  // ?q=q_7 (a question) or ?q=dialog:<pane id> (a terminal dialog) selects an item.
  validateSearch: (search: Record<string, unknown>): { q?: string } => ({
    q: typeof search.q === "string" && search.q ? search.q : undefined,
  }),
  component: InboxView,
});
// Agents (R8): the Fleet tree and the session terminal in one view. ?agent=<pane id> selects an
// agent, so a link or a reload opens the same one; &view=terminal or conversation picks its tab
// (the command palette's "Open terminal"); ?session=true opens the herdr session's terminal.
type AgentsSearch = { agent?: string; view?: "conversation" | "terminal"; session?: true };
const agentsSearch = (search: Record<string, unknown>): AgentsSearch => ({
  agent: typeof search.agent === "string" && search.agent ? search.agent : undefined,
  view: search.view === "terminal" || search.view === "conversation" ? search.view : undefined,
  session: search.session === true || search.session === "true" || search.session === 1 ? true : undefined,
});
// Without ?session, the Space tree is the session (DESIGN.md 12.12): an agent's link opens its
// Space's page (AgentsRedirect); ?session=true is herdr's own TUI.
const agentsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/agents",
  validateSearch: agentsSearch,
  component: function AgentsRoute() {
    const search = agentsRoute.useSearch();
    return search.session ? <AgentsView /> : <AgentsRedirect agent={search.agent} view={search.view} />;
  },
});
// The views Agents replaced: old links (notifications, bookmarks, the manual's history) land on it.
const fleetRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/fleet",
  validateSearch: agentsSearch,
  beforeLoad: ({ search }) => {
    throw redirect({ to: "/agents", search });
  },
});
// The decision packet: ?item=<attention item id> (question:q_7, approval:ap_3, dialog:<pane>).
const decideRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/decide",
  validateSearch: (search: Record<string, unknown>): { item?: string } => ({
    item: typeof search.item === "string" && search.item ? search.item : undefined,
  }),
  component: DecideView,
});
// More → Terminal: Home › terminal, full width, a shell tab in Home opened (or an idle one reused)
// through the layout keeper (routes/ShellView.tsx); with no Home open, the plain shell.
const terminalRoute = createRoute({ getParentRoute: () => appRoute, path: "/terminal", component: ShellView });
const systemRoute = createRoute({ getParentRoute: () => appRoute, path: "/system", component: SystemView });
// Settings (R8): the one door to configuration; #<section> lands on a section (lib/settingsSections.ts).
const settingsRoute = createRoute({ getParentRoute: () => appRoute, path: "/settings", component: SettingsView });
// The built-in manual (DESIGN.md 12.11): /help is its contents, /help/<page>#<heading> a place in it.
const helpRoute = createRoute({ getParentRoute: () => appRoute, path: "/help", component: () => <HelpView /> });
const helpPageRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/help/$",
  component: function HelpPageRoute() {
    const { _splat } = helpPageRoute.useParams();
    return <HelpView pageId={_splat} />;
  },
});
// The standalone diff (DESIGN.md 6.21): full screen, the app's chrome hidden (AppFrame).
const diffRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/diff",
  validateSearch: validateDiffSearch,
  component: function DiffRoute() {
    return <DiffView search={diffRoute.useSearch()} />;
  },
});

// Pages (DESIGN.md 24): the list, and the reader (full screen, as the standalone diff is).
const pagesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/pages",
  validateSearch: (search: Record<string, unknown>): { project?: string } => ({
    // The router reads ?project=2 as a number.
    project: typeof search.project === "number" || (typeof search.project === "string" && search.project) ? String(search.project) : undefined,
  }),
  component: function PagesRoute() {
    return (
      <Suspense fallback={<SkeletonRows rows={6} label="Loading pages" />}>
        <PagesView project={pagesRoute.useSearch().project} />
      </Suspense>
    );
  },
});
const pageRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/pages/$id",
  validateSearch: (search: Record<string, unknown>): { version?: number; from?: string } => {
    const version = Number(search.version);
    return {
      version: Number.isInteger(version) && version > 0 ? version : undefined,
      // An in-app path only, as the diff's (lib/diffSearch.ts).
      from: validateDiffSearch({ from: search.from }).from,
    };
  },
  component: function PageRoute() {
    const { id } = pageRoute.useParams();
    const { version, from } = pageRoute.useSearch();
    return (
      <Suspense fallback={<SkeletonRows rows={8} label="Loading the page" />}>
        <PageView key={id} id={id} version={version} from={from} />
      </Suspense>
    );
  },
});

// An unknown path inside the app keeps the header and the nav (R10: the 404 had neither, so the
// way back was the one link on it).
const missingRoute = createRoute({ getParentRoute: () => appRoute, path: "$", component: NotFound });

const routeTree = rootRoute.addChildren([loginRoute, setupRoute, welcomeRoute, appRoute.addChildren([nowRoute, jobsRoute, jobRoute, projectsRoute, projectRoute, homeRoute, spaceRoute, chatRoute, inboxRoute, decideRoute, agentsRoute, fleetRoute, terminalRoute, systemRoute, settingsRoute, helpRoute, helpPageRoute, diffRoute, pagesRoute, pageRoute, missingRoute])]);

export function makeRouter(queryClient: QueryClient) {
  return createRouter({ routeTree, context: { queryClient }, defaultPreload: "intent" });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof makeRouter>;
  }
}
