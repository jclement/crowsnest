// A Markdown page (DESIGN.md 24.2), through the app's untrusted-markdown renderer: raw HTML is
// dropped, never run or sandboxed. On top of it, what a page needs: pictures from the page's own
// files (and nowhere else), links that stay in the page, download one of its files or open
// another site, headings with anchors, ```diff fences as real diffs, ```changes fences as the
// job's live diff, and pictures and diagrams that open larger.
import type { Element, ElementContent, Root } from "hast";
import { Download, ExternalLink, Maximize2 } from "lucide-react";
import { lazy, Suspense, useMemo, useState, type ReactNode } from "react";
import type { Components } from "react-markdown";
import { slugger } from "../../lib/manual";
import { changesPaths, classifyPageLink, goToAnchor, HEADING_PREFIX, isPicture, pageFileUrl, resolveFile, type PageFile } from "../../lib/pages";
import { Markdown, type Fences } from "../Markdown";
import { IconButton } from "../ui/Button";
import { Sheet } from "../ui/Sheet";
import { SkeletonRows } from "../ui/Skeleton";

const MermaidDiagram = lazy(() => import("../MermaidDiagram"));
const PatchView = lazy(() => import("./PatchView").then((module) => ({ default: module.PatchView })));
const LiveChanges = lazy(() => import("./PatchView").then((module) => ({ default: module.LiveChanges })));

function textOf(node: Element | ElementContent): string {
  if (node.type === "text") return node.value;
  if (node.type === "element") return node.children.map(textOf).join("");
  return "";
}

/** Every heading gets its anchor, prefixed; the footnotes' own heading keeps the id GFM gave it. */
function rehypePageHeadings() {
  return (tree: Root) => {
    const slug = slugger();
    const walk = (node: Root | Element) => {
      for (const child of node.children) {
        if (child.type !== "element") continue;
        if (!/^h[1-6]$/.test(child.tagName)) walk(child);
        else if (!child.properties.id) child.properties = { ...child.properties, id: HEADING_PREFIX + slug(textOf(child)) };
      }
    };
    walk(tree);
  };
}
const rehypePlugins = [rehypePageHeadings];

interface PageMarkdownProps {
  id: string;
  version: number;
  /** The page's job, "" for none: whose changes a ```changes fence shows. */
  job: string;
  entry: string;
  files: PageFile[];
  children: string;
}

export function PageMarkdown({ id, version, job, entry, files, children }: PageMarkdownProps) {
  const components = useMemo<Components>(
    () => ({
      a: ({ node: _node, href = "", children: label, ...props }) => {
        const link = classifyPageLink(href, entry, files);
        switch (link.kind) {
          case "anchor":
            return (
              <a
                {...props}
                href={"#" + link.id}
                onClick={(event) => {
                  event.preventDefault();
                  goToAnchor(link.id);
                }}
              >
                {label}
              </a>
            );
          case "file":
            return (
              <a href={pageFileUrl(id, version, link.file.path)} download={link.file.path.split("/").pop()}>
                {label}
                <Download className="ml-0.5 inline h-3 w-3 align-baseline" aria-label="(download)" />
              </a>
            );
          case "external":
            return (
              <a href={link.href} target="_blank" rel="noopener noreferrer">
                {label}
                <ExternalLink className="ml-0.5 inline h-3 w-3 align-baseline" aria-label="(opens another site)" />
              </a>
            );
          default:
            return <span title={href ? "This link goes nowhere a page may link to" : undefined}>{label}</span>;
        }
      },
      // Scrolls inside itself, by keyboard too.
      table: ({ node: _node, ...props }) => (
        <div className="page-table" role="group" aria-label="Table" tabIndex={0}>
          <table {...props} />
        </div>
      ),
      // A task list's box is drawn by GFM with no name of its own.
      input: ({ node: _node, ...props }) => <input {...props} aria-label={props.checked ? "Done" : "Not done"} />,
      img: ({ node: _node, src, alt = "" }) => {
        const file = typeof src === "string" ? resolveFile(src, entry, files) : null;
        if (!file || !isPicture(file)) {
          return <span className="rounded border border-dashed border-border px-1 text-xs text-muted">[picture not published{alt ? `: ${alt}` : ""}]</span>;
        }
        return <Picture src={pageFileUrl(id, version, file.path)} alt={alt} />;
      },
    }),
    [id, version, entry, files],
  );
  const fences = useMemo<Fences>(
    () => ({
      mermaid: (source) => <Diagram source={source} />,
      diff: (source) => lazily(source, <PatchView text={source} />),
      patch: (source) => lazily(source, <PatchView text={source} />),
      changes: (source) => lazily("", <LiveChanges job={job} paths={changesPaths(source)} />),
    }),
    [job],
  );
  return (
    <Markdown className="page-markdown" components={components} fences={fences} extraRehypePlugins={rehypePlugins}>
      {children}
    </Markdown>
  );
}

function lazily(source: string, content: ReactNode): ReactNode {
  return <Suspense fallback={source ? <pre>{source}</pre> : <SkeletonRows rows={3} label="Loading" />}>{content}</Suspense>;
}

/** A whole page that is a patch. */
export function PagePatch({ text }: { text: string }) {
  return <>{lazily(text, <PatchView text={text} />)}</>;
}

// ---- Larger on tap ---------------------------------------------------------------------------

function Picture({ src, alt }: { src: string; alt: string }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" onClick={() => setOpen(true)} aria-label={alt ? `${alt}: open larger` : "Open the picture larger"} className="my-1 block max-w-full cursor-zoom-in rounded">
        <img src={src} alt={alt} loading="lazy" className="max-h-[80vh] max-w-full rounded border border-border" />
      </button>
      <Sheet open={open} onClose={() => setOpen(false)} title={<span className="truncate">{alt || "Picture"}</span>}>
        {/* Its own size, scrolling both ways: on a phone that is larger than the page showed it. */}
        <div className="min-h-full overflow-auto bg-hover p-2">
          <img src={src} alt={alt} className="mx-auto block max-w-none" />
        </div>
      </Sheet>
    </>
  );
}

function Diagram({ source }: { source: string }) {
  const [open, setOpen] = useState(false);
  const diagram = (scale: number) => (
    <Suspense fallback={<pre className="text-muted">{source}</pre>}>
      <MermaidDiagram source={source} scale={scale} />
    </Suspense>
  );
  return (
    <div className="relative min-w-0">
      {/* The button is the way in by keyboard; a tap anywhere on the drawing does the same. */}
      <div
        className="cursor-zoom-in"
        onClick={(event) => {
          if (event.target instanceof Element && event.target.closest("svg")) setOpen(true);
        }}
      >
        {diagram(1)}
      </div>
      <IconButton icon={Maximize2} label="Open the diagram larger" onClick={() => setOpen(true)} className="page-no-print absolute right-1 top-1 bg-surface/90" />
      <Sheet open={open} onClose={() => setOpen(false)} title="Diagram">
        <div className="p-2">{diagram(1.75)}</div>
      </Sheet>
    </div>
  );
}
