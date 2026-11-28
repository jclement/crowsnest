// Small pure helpers shared by components (kept out of component files so React Fast Refresh
// can hot-swap those).

/** Formats the server version: "dev" builds show DEV, a bare semver gains a leading v, and
 * anything else (a tag, or a commit hash from an untagged build) is shown as is. */
export function formatVersion(version: string | undefined): string {
  if (!version) return "";
  if (version === "dev") return "DEV";
  return /^\d+\.\d+/.test(version) ? `v${version}` : version;
}

/** Keeps a post-login redirect on this site: a path, not "//evil.example" or a URL. */
export function safeRedirect(target: string | undefined): string {
  if (!target || !target.startsWith("/") || target.startsWith("//") || target.startsWith("/login")) return "/";
  return target;
}

/** "just now", "5 min ago", "in 3 h", "2 d ago": a compact distance from now for a timestamp. */
export function relativeTime(iso: string, now: number = Date.now()): string {
  const then = Date.parse(iso);
  if (Number.isNaN(then)) return "";
  const seconds = Math.round((then - now) / 1000);
  const abs = Math.abs(seconds);
  if (abs < 45) return "just now";
  const [value, unit] =
    abs < 3600 ? [Math.round(abs / 60), "min"] : abs < 86_400 ? [Math.round(abs / 3600), "h"] : [Math.round(abs / 86_400), "d"];
  return seconds < 0 ? `${value} ${unit} ago` : `in ${value} ${unit}`;
}

/** "/a/b/c/.worktrees/job-120" as "…/.worktrees/job-120": the last two parts of a long path (the whole is the tooltip). */
export function shortPath(path: string | undefined): string {
  if (!path) return "";
  const parts = path.split("/").filter(Boolean);
  return parts.length <= 2 ? path : `…/${parts.slice(-2).join("/")}`;
}

/**
 * A path as a person reads it in a card, a header or a confirm (R11 Fable B3/F8, Opus O-F17): inside
 * `root` (the job's worktree, the project's folder) it is relative to it; a home folder is `~`; what
 * is still long is cut in the middle, so the file name is never the part that goes. The whole path
 * belongs in a title or one tap away.
 */
export function displayPath(path: string | undefined, root?: string, max = 48): string {
  if (!path) return "";
  let shown = path;
  const base = root?.replace(/\/+$/, "");
  if (base && shown === base) return ".";
  if (base && shown.startsWith(`${base}/`)) shown = shown.slice(base.length + 1);
  else shown = shown.replace(/^\/(?:Users|home)\/[^/]+(?=\/|$)/, "~").replace(/^\/root(?=\/|$)/, "~");
  if (shown.length <= max) return shown;
  const parts = shown.split("/");
  const tail = parts.slice(-2).join("/");
  const head = shown.startsWith("/") ? `/${parts[1] ?? ""}` : (parts[0] ?? "");
  const cut = `${head}/…/${tail}`;
  return cut.length < shown.length ? cut : `…${shown.slice(-(max - 1))}`;
}

/** Every absolute path inside a sentence (a server's refusal, say) shown as displayPath shows it. */
export function shortPathsIn(text: string, root?: string): string {
  return text.replace(/(?<![\w.])\/(?:[\w.@~+-]+\/)+[\w.@~+-]*/g, (path) => displayPath(path, root));
}
