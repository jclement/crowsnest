// Pages: what agents publish to read (DESIGN.md 24). The shapes mirror internal/pages, and the
// pure parts of the renderer live here: which references may load, the files of a patch, the
// contents list, and what a ```changes fence names.
//
// Everything here is untrusted. A reference becomes a request only when it names a file of the
// version being shown; nothing else on this origin (or any other) is ever fetched by a page.
import type { FileView } from "./changes";

export type PageKind = "markdown" | "html" | "diff";

export interface Page {
  id: string;
  /** "" when it is a project's or the instance's. */
  job_id: string;
  project_id: number;
  name: string;
  title: string;
  kind: PageKind;
  version: number;
  agent: string;
  created_at: string;
  updated_at: string;
  viewed_version: number;
  viewed: boolean;
}

export interface PageFile {
  path: string;
  type: string;
  size: number;
}

export interface PageVersion {
  version: number;
  title: string;
  kind: PageKind;
  entry: string;
  agent: string;
  size: number;
  published_at: string;
  files?: PageFile[];
}

export interface PageDetail extends Page {
  versions: PageVersion[];
}

/** A version with its files and, unless it is HTML, its text. */
export interface PageContent extends PageVersion {
  files: PageFile[];
  text: string;
}

export const kindWords: Record<PageKind, string> = { markdown: "Document", html: "Interactive", diff: "Diff" };

/** Where the app reads one of a version's files. */
export function pageFileUrl(id: string, version: number, path: string): string {
  return `/api/v1/pages/${encodeURIComponent(id)}/versions/${version}/files/${path.split("/").map(encodeURIComponent).join("/")}`;
}

// ---- References ------------------------------------------------------------------------------

/**
 * The file of the version a reference in its entry names, or null for anything else: a web
 * address, a path from the root (/api/…), one that climbs out, or a file that did not come along.
 */
export function resolveFile(reference: string, entry: string, files: PageFile[]): PageFile | null {
  const bare = reference.replace(/[?#].*$/s, "");
  if (!bare || bare.startsWith("/") || bare.includes("\\") || /^[a-z][a-z0-9+.-]*:/i.test(bare)) return null;
  let decoded: string;
  try {
    decoded = decodeURIComponent(bare);
  } catch {
    return null;
  }
  const parts = entry.split("/").slice(0, -1);
  for (const part of decoded.split("/")) {
    if (part === "" || part === ".") continue;
    if (part === "..") {
      if (parts.length === 0) return null;
      parts.pop();
    } else parts.push(part);
  }
  const path = parts.join("/");
  return files.find((file) => file.path === path) ?? null;
}

export type PageLink = { kind: "anchor"; id: string } | { kind: "file"; file: PageFile } | { kind: "external"; href: string } | { kind: "none" };

/**
 * What a link in a page may do: move within it, download one of its files, or open another site.
 * A link back into crowsnest is none of these: the API answers a click like any GET, and some
 * GETs act (a page must not talk its reader into one).
 */
export function classifyPageLink(href: string, entry: string, files: PageFile[], origin: string = window.location.origin): PageLink {
  if (href.startsWith("#")) {
    try {
      return { kind: "anchor", id: decodeURIComponent(href.slice(1)) };
    } catch {
      return { kind: "none" };
    }
  }
  if (/^mailto:/i.test(href)) return { kind: "external", href };
  if (/^https?:\/\//i.test(href)) {
    try {
      const url = new URL(href);
      const here = new URL(origin);
      return url.hostname === here.hostname ? { kind: "none" } : { kind: "external", href: url.href };
    } catch {
      return { kind: "none" };
    }
  }
  const file = resolveFile(href, entry, files);
  return file ? { kind: "file", file } : { kind: "none" };
}

const pictureTypes = new Set(["image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/svg+xml"]);

/** Whether the app may show a file as a picture (mirrors httpd's pagePictures). */
export function isPicture(file: PageFile): boolean {
  return pictureTypes.has(file.type);
}

// ---- Patches ---------------------------------------------------------------------------------

/** One file of a patch, in the shape the diff viewer's rows are drawn from. */
export interface PatchFile {
  view: FileView;
  added: number;
  deleted: number;
}

/** A path from a ---, +++ or rename line: git's quoting, the a/ or b/ prefix and a tab's timestamp removed. */
function patchPath(raw: string, prefix: "a" | "b" | null): string {
  let path = raw;
  if (path.startsWith('"')) {
    const end = path.lastIndexOf('"');
    path = unquote(path.slice(1, end > 0 ? end : undefined));
  } else path = path.replace(/\t.*$/, "");
  if (path === "/dev/null") return "";
  return prefix && path.startsWith(prefix + "/") ? path.slice(2) : path;
}

/** Undoes git's C-style quoting; its octal escapes are the bytes of UTF-8. */
function unquote(text: string): string {
  const bytes: number[] = [];
  const encoder = new TextEncoder();
  const escapes: Record<string, number> = { n: 10, t: 9, r: 13, '"': 34, "\\": 92, a: 7, b: 8, f: 12, v: 11 };
  for (let i = 0; i < text.length; ) {
    const octal = /^\\([0-3][0-7]{2})/.exec(text.slice(i, i + 4));
    if (octal) {
      bytes.push(parseInt(octal[1]!, 8));
      i += 4;
    } else if (text[i] === "\\" && text[i + 1] !== undefined) {
      bytes.push(escapes[text[i + 1]!] ?? text.charCodeAt(i + 1) & 0xff);
      i += 2;
    } else {
      const char = String.fromCodePoint(text.codePointAt(i)!);
      bytes.push(...encoder.encode(char));
      i += char.length;
    }
  }
  return new TextDecoder().decode(new Uint8Array(bytes));
}

/**
 * Splits a unified diff or a git patch (format-patch's mail header and trailer included) into its
 * files, or returns [] when it is not one: no hunk header and no git file header. Hunk lines are
 * counted by the hunk's own header, so a removed line that reads "-- a/x" is not taken for the
 * next file's "--- a/x".
 */
export function splitPatch(text: string): PatchFile[] {
  interface Draft {
    old: string;
    new: string;
    git: boolean;
    status: string;
    binary: boolean;
    lines: string[];
    added: number;
    deleted: number;
  }
  const drafts: Draft[] = [];
  let current: Draft | null = null;
  let oldLeft = 0;
  let newLeft = 0;
  const start = (git: boolean): Draft => {
    current = { old: "", new: "", git, status: "modified", binary: false, lines: [], added: 0, deleted: 0 };
    drafts.push(current);
    return current;
  };
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]!;
    const draft = current as Draft | null;
    if (draft && (oldLeft > 0 || newLeft > 0)) {
      const sign = line[0];
      if (sign === "+" || sign === "-" || sign === " " || line === "" || sign === "\\") {
        if (line === "" && i === lines.length - 1) break;
        draft.lines.push(line === "" ? " " : line); // some tools trim a blank context line
        if (sign === "+") {
          newLeft--;
          draft.added++;
        } else if (sign === "-") {
          oldLeft--;
          draft.deleted++;
        } else if (sign !== "\\") {
          oldLeft--;
          newLeft--;
        }
        continue;
      }
      oldLeft = newLeft = 0; // a hunk cut short: what follows is read as headers again
    }
    const hunk = /^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@/.exec(line);
    if (hunk) {
      (draft ?? start(false)).lines.push(line);
      oldLeft = hunk[1] === undefined ? 1 : Number(hunk[1]);
      newLeft = hunk[2] === undefined ? 1 : Number(hunk[2]);
      continue;
    }
    if (line.startsWith("\\") && draft && draft.lines.length > 0) {
      draft.lines.push(line); // "\ No newline at end of file" after a hunk's last line
      continue;
    }
    const header = /^diff --git (?:"?a\/(.+?)"?) (?:"?b\/(.+?)"?)$/.exec(line);
    if (line.startsWith("diff --git ")) {
      const next = start(true);
      if (header) {
        // Enough for a file with no --- and +++ lines (a binary or a mode change).
        next.old = header[1]!;
        next.new = header[2]!;
      }
      continue;
    }
    if (line.startsWith("--- ") && lines[i + 1]?.startsWith("+++ ")) {
      const target: Draft = draft && draft.git && draft.lines.length === 0 ? draft : start(false);
      target.old = patchPath(line.slice(4), "a");
      target.new = patchPath(lines[i + 1]!.slice(4), "b");
      if (!target.old) target.status = "added";
      else if (!target.new) target.status = "deleted";
      i++;
      continue;
    }
    if (!draft || !draft.git || draft.lines.length > 0) continue;
    if (line.startsWith("new file mode ")) draft.status = "added";
    else if (line.startsWith("deleted file mode ")) draft.status = "deleted";
    else if (line.startsWith("rename from ")) {
      draft.status = "renamed";
      draft.old = patchPath(line.slice(12), null);
    } else if (line.startsWith("rename to ")) draft.new = patchPath(line.slice(10), null);
    else if (line.startsWith("Binary files ") || line === "GIT binary patch") draft.binary = true;
  }
  return drafts
    .filter((draft) => draft.git || draft.lines.length > 0)
    .map((draft) => {
      const path = (draft.status === "deleted" ? draft.old : draft.new) || draft.old || draft.new;
      return {
        added: draft.added,
        deleted: draft.deleted,
        view: {
          path,
          old_path: draft.old && draft.old !== path && draft.status === "renamed" ? draft.old : undefined,
          status: draft.status,
          hash: "",
          diff: draft.lines.join("\n"),
          binary: draft.binary,
          too_large: false,
          cut: false,
          old_text: null,
          new_text: null,
          since: false,
          context: 0,
        },
      };
    });
}

/**
 * The files of a ```diff fence. Agents often write one as bare + and - lines: with no hunk header
 * it is read as a single hunk, numbered from 1.
 */
export function splitFence(source: string): PatchFile[] {
  const files = splitPatch(source);
  if (files.length > 0) return files;
  const lines = source.replace(/\n$/, "").split("\n");
  if (!lines.some((line) => line.startsWith("+") || line.startsWith("-"))) return [];
  const body = lines.map((line) => (/^[-+ ]/.test(line) ? line : " " + line));
  const count = (sign: string) => body.filter((line) => !line.startsWith(sign)).length;
  return splitPatch([`@@ -1,${count("+")} +1,${count("-")} @@`, ...body].join("\n"));
}

/** The file paths a ```changes fence names, one a line; none means the job's whole diff. */
export function changesPaths(source: string): string[] {
  return [...new Set(source.split("\n").map((line) => line.trim()).filter((line) => line && !line.startsWith("#")))];
}

// ---- Contents --------------------------------------------------------------------------------

/** How many headings make a page long enough for a contents list. */
export const CONTENTS_FROM = 4;

/** Page headings get this prefix, so one can never take the id of something in the app. */
export const HEADING_PREFIX = "page-";

/** Scrolls to a place in the page: a heading, or a footnote (whose ids GFM prefixes itself). */
export function goToAnchor(id: string): void {
  const target = document.getElementById(HEADING_PREFIX + id) ?? (id.startsWith("user-content-") ? document.getElementById(id) : null);
  if (!target) return;
  target.scrollIntoView({ block: "start" });
  if (!target.hasAttribute("tabindex")) target.setAttribute("tabindex", "-1");
  target.focus({ preventScroll: true });
}

/** The pages of one project ("all": every page; "none": those of no project). */
export function filterPages(pages: Page[], project: string): Page[] {
  if (project === "all") return pages;
  return pages.filter((page) => (project === "none" ? page.project_id === 0 : String(page.project_id) === project));
}
