// The signed-in frame: a dark header (session, connection state, what needs you, the palette,
// Terminal, Settings, speak mode when voice is on, theme, user menu) with the now-playing strip
// under it, the tree (components/shell/ShellTree.tsx) at the left from md and a three-tab bottom
// bar on a phone (Needs you, Projects, Orchestrator; DESIGN.md 12.13), the reconnect banner, and the
// footer, the command palette (⌘K; components/palette) and the needs-you tray (components/tray). It owns the one event stream (lib/live.ts), which keeps every query fresh. The nav
// badge and the tab title show the attention queue's one number (counts.total from the server,
// DESIGN.md 22), the same number the tray, the palette, the Inbox and the Now view show.
import { useQueryClient } from "@tanstack/react-query";
import {
  Link,
  Outlet,
  useNavigate,
  useRouter,
  useRouterState,
} from "@tanstack/react-router";
import { useEffect, useRef, type ComponentType } from "react";
import { BookOpenText, Bot, FolderKanban, Settings, SquareTerminal, type LucideIcon } from "lucide-react";
import { endpoints, fixturesEnabled } from "../lib/api";
import { cn } from "../lib/cn";
import { toggleTerminal, useTerminalPopup } from "../lib/globalTerminal";
import { TerminalPopup } from "../routes/ShellView";
import { pageTitle } from "../lib/fleet";
import { isHighlightColor, textOn, useHighlightIcon } from "../lib/highlight";
import { listenForNavigation, registerServiceWorker } from "../lib/push";
import { useLiveQueries } from "../lib/live";
import { currentTitlePart, useAttention, useMe } from "../lib/queries";
import { playEarcon } from "../lib/voice/earcons";
import { speakModeOn } from "../lib/voice/speak";
import { player } from "../lib/voice/player";
import { useNoStrayFileDrops } from "./attach/useAttachments";
import { Heartbeat } from "./brand/Heartbeat";
import { Wordmark } from "./brand/Brand";
import { Connect } from "./Connect";
import { ConnectionBanner } from "./ConnectionBanner";
import { LimitBanner } from "./control/LimitBanner";
import { PauseBanner } from "./control/PauseBanner";
import { usePresenceHeartbeat } from "./control/usePresenceHeartbeat";
import { Footer } from "./Footer";
import { ShellTree } from "./shell/ShellTree";
import { useBrowserBeat } from "../lib/browserBeat";
import { useListKeys } from "../lib/listKeys";
import { PaletteButton } from "./palette/PaletteButton";
import { NewJobButton } from "./jobs/NewJobButton";
import { MachineStrip } from "./system/MachineStats";
import { UpdateNotice } from "./system/UpdateNotice";
import { HeavyChip } from "./control/HeavySlots";
import { PaletteProvider } from "./palette/PaletteProvider";
import { ThemeToggle } from "./ThemeToggle";
import { TrayBar, TrayPanel } from "./tray/NeedsYouTray";
import { UserMenu } from "./UserMenu";
import { OrchestratorTalk } from "./voice/OrchestratorTalk";
import { NowPlaying, SpeakToggle } from "./voice/SpeakMode";
import { useSyncPlaybackRate } from "../lib/voice/settings";

/** The frame, and push to talk to the orchestrator beside it, so no change of view unmounts that. */
export function AppFrame() {
  return (
    <>
      <Frame />
      <OrchestratorTalk />
    </>
  );
}

/**
 * The document never stays scrolled while the frame is up. The frame fills the window and its
 * views scroll inside it, so a scrolled document only ever means the whole app slid up and left a
 * blank band under it (Jeff, v0.2.0). The frame clips its own overflow; this catches what sits
 * outside it (a portal, a measuring element) and whatever comes next. Only with a mouse: on a
 * phone the browser scrolls the document to keep a focused field above the keyboard, and putting
 * it back would hide the field.
 */
function useDocumentStaysPut() {
  useEffect(() => {
    if (
      typeof window.matchMedia !== "function" ||
      !window.matchMedia("(hover: hover) and (pointer: fine)").matches
    )
      return;
    const putBack = () => {
      const root = document.scrollingElement;
      if (root && (root.scrollTop !== 0 || root.scrollLeft !== 0))
        root.scrollTo(0, 0);
    };
    window.addEventListener("scroll", putBack, { passive: true });
    putBack();
    return () => window.removeEventListener("scroll", putBack);
  }, []);
}

function Frame() {
  useNoStrayFileDrops();
  usePresenceHeartbeat();
  useDocumentStaysPut();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const pathname = useRouterState({
    select: (state) => state.location.pathname,
  });
  const popup = useTerminalPopup();
  const terminalOpen = popup || pathname === "/terminal";
  const me = useMe();
  const stream = useLiveQueries();
  const attention = useAttention();
  const needsYou = attention.data?.counts.total ?? 0;
  const mainRef = useRef<HTMLElement>(null);
  // After a move to another view (a g key, a nav link), focus starts in the view rather than on
  // the page's body (R10 F-F10, O-F22), so the next Tab reaches its first row. Only when nothing
  // else holds focus: a field or a sheet that took it keeps it.
  const previousPath = useRef(pathname);
  useEffect(() => {
    if (previousPath.current === pathname) return;
    previousPath.current = pathname;
    const settle = () => {
      const active = document.activeElement;
      if (!active || active === document.body || active.closest("nav"))
        mainRef.current?.focus({ preventScroll: true });
    };
    settle();
    // A view loaded on demand (Jobs, Settings) replaces what had focus once it arrives, and focus
    // fell back to the body (R11 Fable F15, Opus F-new 13: after g j and g s): look again.
    const timer = setTimeout(settle, 400);
    return () => clearTimeout(timer);
  }, [pathname]);
  useBrowserBeat();
  useListKeys(pathname);
  const fullWidth = pathname === "/terminal" || pathname === "/agents";
  const voice = me.data?.features.voice ?? false;
  useSyncPlaybackRate(voice);

  const name = me.data?.features.name;
  const color = me.data?.features.color;
  useHighlightIcon(color);
  useEffect(() => {
    document.title = pageTitle(needsYou, name, currentTitlePart() || undefined);
  }, [needsYou, name, pathname]);

  // With speak mode on, something new joining the queue is an earcon (R4 Fable 4.1): Jeff on a
  // walk hears that something needs him without looking. Only a rise counts, never the first load.
  const previousNeeds = useRef<number | null>(null);
  useEffect(() => {
    if (!attention.data) return;
    if (previousNeeds.current !== null && needsYou > previousNeeds.current && speakModeOn() && !player.held)
      playEarcon("needs-you");
    previousNeeds.current = needsYou;
  }, [needsYou, attention.data]);

  // Web Push (DESIGN.md 8.5): keep the service worker registered (it caches nothing; it only shows
  // pushes), and follow a tapped notification to its item without a reload.
  const router = useRouter();
  useEffect(() => {
    if (!fixturesEnabled()) void registerServiceWorker();
    return listenForNavigation((path) => router.history.push(path));
  }, [router]);

  const signOut = async () => {
    try {
      await endpoints.logout();
    } finally {
      queryClient.clear();
      await navigate({ to: "/login", search: { redirect: undefined } });
    }
  };

  // The standalone diff and a page's reader are full screen: no header, nav, tray or footer
  // (DESIGN.md 6.21 and 24.4).
  if (pathname === "/diff" || pathname.startsWith("/pages/")) {
    return (
      <PaletteProvider onSignOut={() => void signOut()}>
        <TerminalPopup open={popup} />
        <div inert={popup} aria-hidden={popup || undefined} className="flex h-full flex-col overflow-clip">
          <ConnectionBanner stream={stream} />
          <main className="relative min-h-0 flex-1">
            <Outlet />
          </main>
        </div>
      </PaletteProvider>
    );
  }

  return (
    <PaletteProvider onSignOut={() => void signOut()}>
      {/* overflow-clip: nothing inside the frame can make the document taller than the window, so
        the document cannot scroll and the whole app cannot slide up and leave a blank band under
        it (Jeff, v0.2.0; twice patched one cause at a time before: R10 F-B1, R11 N-B1). clip, not
        hidden: a hidden box can still be scrolled by scrollIntoView and by focus. */}
      <div className="flex h-full flex-col overflow-clip">
        {/* R10 O-F22: ten tab stops of chrome came before the view's first item. */}
        <a
          href="#main"
          onClick={(event) => {
            event.preventDefault();
            mainRef.current?.focus();
          }}
          className="absolute -top-20 left-2 z-50 inline-flex min-h-11 items-center rounded border border-border bg-surface px-3 text-sm text-accent focus:top-2"
        >
          Skip to content
        </a>
        <header className="box-content flex h-11 shrink-0 items-center gap-2 border-b border-chrome-border bg-chrome pl-3 pr-1 pt-[env(safe-area-inset-top)] text-chrome-fg md:h-10">
          <Link to="/home" search={{}} aria-label="Crowsnest home" title="Home"
            className="inline-flex h-full shrink-0 items-center rounded hover:bg-chrome-hover max-sm:-mx-3 max-sm:px-3">
            <Wordmark compact />
          </Link>
          {me.data?.features.name && (
            <span
              className={cn(
                "min-w-0 max-w-[40%] truncate text-sm font-semibold text-chrome-fg",
                isHighlightColor(color) && "rounded px-1.5 py-0.5",
              )}
              style={
                isHighlightColor(color)
                  ? { backgroundColor: color, color: textOn(color) }
                  : undefined
              }
              title={`This crowsnest is ${me.data.features.name}`}
            >
              {me.data.features.name}
            </span>
          )}
          {me.data && (
            <span
              className="hidden min-w-0 truncate rounded bg-chrome-hover px-1.5 py-0.5 font-mono text-xs text-chrome-fg sm:inline"
              title={`herdr session ${me.data.features.session}`}
            >
              {me.data.features.session}
            </span>
          )}
          {/* Not below 400 px, where with talk mode's speaker and New job it pushed the header past the
            screen's edge (R10). */}
          {me.data?.features.demo && (
            <span className="hidden rounded bg-chrome-warning/20 px-1.5 py-0.5 text-xs text-chrome-warning min-[400px]:inline">
              demo
            </span>
          )}
          {fixturesEnabled() && (
            <span
              className="rounded bg-chrome-warning/20 px-1.5 py-0.5 text-xs text-chrome-warning"
              title="Data comes from lib/fixtures.ts"
            >
              fixtures
            </span>
          )}
          <MachineStrip className="ml-auto" />
          {me.data?.features.connect && <Connect />}
          <HeavyChip />
          <UpdateNotice />
          <NeedsCount count={needsYou} />
          <NewJobButton className="md:hidden" />
          <PaletteButton className="sm:mr-1" />
          {/* On a phone both are in the palette (and Settings in the account menu): the bar has no room. */}
          <HeaderIcon to="/pages" label="Pages" icon={BookOpenText} />
          <Link
            to="/terminal"
            aria-label="Terminal"
            aria-expanded={terminalOpen}
            aria-haspopup="dialog"
            title={terminalOpen ? "Hide terminal" : "Terminal (g t)"}
            className={cn("hidden h-8 w-8 shrink-0 items-center justify-center rounded text-chrome-fg hover:bg-chrome-hover md:inline-flex",
              terminalOpen && "bg-chrome-hover text-chrome-accent")}
            onClick={event => {
              if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
              event.preventDefault();
              toggleTerminal(router);
            }}
          >
            <SquareTerminal className="h-4 w-4" aria-hidden />
          </Link>
          <HeaderIcon to="/settings" label="Settings" icon={Settings} />
          <div className="flex items-center">
            <Heartbeat status={stream.status} />
            {voice && <SpeakToggle />}
            {/* On a phone its room goes to New job and the machine name (R10 F-F3, Fable polish):
              the mode is in Settings → Appearance and the palette there. */}
            <span className="hidden sm:contents">
              <ThemeToggle />
            </span>
            {me.data && (
              <UserMenu me={me.data} onSignOut={() => void signOut()} />
            )}
          </div>
        </header>
        <div className="relative flex min-h-0 flex-1 flex-col">
          <TerminalPopup open={popup} />
          <div inert={popup} aria-hidden={popup || undefined} className="flex min-h-0 flex-1 flex-col">
            <ConnectionBanner stream={stream} />
            <PauseBanner />
            <LimitBanner />
            {voice && <NowPlaying />}
            <div className="flex min-h-0 flex-1">
              {/* The tree is the navigation (DESIGN.md 12.13); Terminal and herdr's own TUI are full width. */}
              {!fullWidth && (
                <div className="hidden w-[252px] shrink-0 flex-col border-r border-border bg-surface-raised md:flex">
                  <ShellTree className="flex-1" />
                  <Footer className="px-4 pb-2 pt-1" />
                </div>
              )}
              <main
                id="main"
                ref={mainRef}
                tabIndex={-1}
                className="relative flex min-w-0 flex-1 flex-col overflow-y-auto outline-none"
              >
                {/* min-h-0 only from md: on a phone the view grows with its content and the footer
                  follows it; on desktop views like Fleet fill the height and scroll inside. */}
                <div className="flex-1 md:min-h-0">
                  <Outlet />
                </div>
                {/* Not under Chat on a phone: its composer sticks to the bottom, and a footer below it
                  would show up under the composer at the end of the conversation. */}
                {pathname !== "/home" && pathname !== "/decide" && (
                  <Footer className="border-t border-border px-3 py-2 md:hidden" />
                )}
              </main>
              {/* Docked beside the view, in the layout: it never floats over content (R8). */}
              <TrayPanel />
            </div>
            <TrayBar />
            <nav
              aria-label="Views"
              className="flex shrink-0 border-t border-border bg-surface-raised pb-[env(safe-area-inset-bottom)] md:hidden"
            >
              {bottomNav.map((item) => (
                <Link
                  key={item.to}
                  to={item.to}
                  activeOptions={{ includeSearch: false }}
                  className={bottomItemClass}
                >
                  <span className="relative">
                    <item.icon className="h-5 w-5" aria-hidden />
                    {item.badge && (
                      <Badge
                        count={needsYou}
                        className="absolute -right-2.5 -top-1.5"
                      />
                    )}
                  </span>
                  {item.label}
                </Link>
              ))}
            </nav>
          </div>
        </div>
      </div>
    </PaletteProvider>
  );
}

const bottomItemClass =
  "relative flex min-h-12 min-w-0 flex-1 flex-col items-center justify-center gap-0.5 text-2xs text-muted data-[status=active]:font-medium data-[status=active]:text-accent";

/** The phone's bottom bar (DESIGN.md 12.13): what needs you, the tree, what was published, and the
 * orchestrator. */
const bottomNav: Array<{ to: "/inbox" | "/projects" | "/pages" | "/home"; label: string; icon: ComponentType<{ className?: string }>; badge?: true }> = [
  { to: "/inbox", label: "Needs you", icon: DiamondIcon, badge: true },
  { to: "/projects", label: "Projects", icon: FolderKanban },
  { to: "/pages", label: "Pages", icon: BookOpenText },
  { to: "/home", label: "Orchestrator", icon: Bot },
];

/** The needs-you mark as an icon: the one loud shape. */
function DiamondIcon({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 20 20" className={className} aria-hidden>
      <rect x="5" y="5" width="10" height="10" rx="1" transform="rotate(45 10 10)" fill="none" stroke="currentColor" strokeWidth="1.8" />
    </svg>
  );
}

/** The top bar's count of what needs you; nothing when nothing does. */
function NeedsCount({ count }: { count: number }) {
  if (count <= 0) return null;
  return (
    <Link
      to="/inbox"
      title="What needs you"
      aria-label={`${count} need you`}
      className="hidden min-h-8 items-center gap-1.5 rounded px-2 text-xs font-semibold text-chrome-fg hover:bg-chrome-hover md:inline-flex"
    >
      <span aria-hidden className="inline-block h-2 w-2 rotate-45 rounded-[1px] bg-status-blocked" />
      {count} need you
    </Link>
  );
}

/** A view's icon in the top bar, from md (DESIGN.md 12.13). */
function HeaderIcon({ to, label, icon: Icon }: { to: "/pages" | "/settings"; label: string; icon: LucideIcon }) {
  return (
    <Link
      to={to}
      aria-label={label}
      title={label}
      className="hidden h-8 w-8 shrink-0 items-center justify-center rounded text-chrome-fg hover:bg-chrome-hover md:inline-flex"
    >
      <Icon className="h-4 w-4" aria-hidden />
    </Link>
  );
}

/** A count pill; nothing when the count is zero. */
function Badge({ count, className }: { count: number; className?: string }) {
  if (count <= 0) return null;
  return (
    <span
      aria-label={`${count} need you`}
      className={cn(
        "inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-status-blocked px-1 text-[10px] font-semibold leading-none text-status-fg tabular-nums",
        className,
      )}
    >
      {count > 99 ? "99+" : count}
    </span>
  );
}
