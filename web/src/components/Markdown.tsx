// Markdown: renders untrusted markdown (transcripts, question bodies, job results) safely, per
// DESIGN.md section 4.8. react-markdown builds React elements, never HTML strings, and raw HTML
// in the source is dropped (skipHtml), so a <script> or an onerror attribute is inert text at
// worst. Its default urlTransform strips javascript: and other unsafe link targets. Links open in
// a new tab with rel="noopener noreferrer". Fenced ```mermaid blocks render as diagrams through
// MermaidDiagram, which loads mermaid only when one appears.
import type { Element, ElementContent } from "hast";
import { lazy, memo, Suspense, useMemo, type ComponentProps, type ReactNode } from "react";
import ReactMarkdown, { defaultUrlTransform, type Components, type UrlTransform } from "react-markdown";
import rehypeHighlight from "rehype-highlight";
import remarkGfm from "remark-gfm";
import { cn } from "../lib/cn";

const MermaidDiagram = lazy(() => import("./MermaidDiagram"));

/** The plain text inside a hast node, for handing a code block's source to mermaid. */
function textOf(node: Element | ElementContent | undefined): string {
  if (!node) return "";
  if (node.type === "text") return node.value;
  if (node.type === "element") return node.children.map(textOf).join("");
  return "";
}

/** Draws a fenced block of one language from its source. */
export type Fences = Record<string, (source: string) => ReactNode>;

const mermaidFence = (source: string) => (
  <Suspense fallback={<pre className="text-muted">{source}</pre>}>
    <MermaidDiagram source={source} />
  </Suspense>
);

const defaultFences: Fences = { mermaid: mermaidFence };

/**
 * The <pre> that hands a fenced block to its language's renderer, when there is one. focusable: one
 * that scrolls sideways can be reached, and so scrolled, with the keyboard.
 */
function preWith(fences: Fences, focusable = false): Components["pre"] {
  return function Pre({ node, children, ...props }) {
    const code = node?.children[0];
    if (code?.type === "element" && code.tagName === "code" && Array.isArray(code.properties.className)) {
      for (const name of code.properties.className) {
        const language = /^language-(.+)$/.exec(String(name))?.[1];
        const draw = language !== undefined && Object.hasOwn(fences, language) ? fences[language] : undefined;
        if (draw) return <>{draw(textOf(code))}</>;
      }
    }
    return (
      <pre {...props} tabIndex={focusable ? 0 : undefined}>
        {children}
      </pre>
    );
  };
}

const components: Components = {
  a: ({ node: _node, ...props }) => <a {...props} target="_blank" rel="noopener noreferrer" />,
  pre: preWith(defaultFences),
};

// mermaid fences are left alone by the highlighter (it has no grammar for them) so their source
// reaches MermaidDiagram as plain text.
const rehypePlugins: ComponentProps<typeof ReactMarkdown>["rehypePlugins"] = [
  [rehypeHighlight, { detect: false, plainText: ["mermaid", "text", "txt"] }],
];
const remarkPlugins = [remarkGfm];

interface MarkdownProps {
  children: string;
  className?: string;
  /**
   * Trusted callers only (the built-in manual): elements to render differently (its links and
   * images, its headings' anchors) and extra rehype plugins run after the highlighter. Raw HTML
   * stays dropped whatever is passed.
   */
  components?: Components;
  extraRehypePlugins?: ComponentProps<typeof ReactMarkdown>["rehypePlugins"];
  /** Languages whose fenced blocks are drawn specially (pages: diffs), beside mermaid. Keep it stable. */
  fences?: Fences;
  /** Replaces the default link check; it should fall back to defaultUrlTransform. */
  urlTransform?: UrlTransform;
}

export const Markdown = memo(function Markdown({ children, className, components: extra, extraRehypePlugins, fences, urlTransform }: MarkdownProps) {
  // The <pre> must stay one component across renders, or every block in it would remount.
  const pre = useMemo(() => (fences ? preWith({ ...defaultFences, ...fences }, true) : components.pre), [fences]);
  const merged = { ...components, pre, ...extra };
  const plugins = extraRehypePlugins ? [...(rehypePlugins ?? []), ...extraRehypePlugins] : rehypePlugins;
  return (
    <div className={cn("markdown", className)}>
      <ReactMarkdown remarkPlugins={remarkPlugins} rehypePlugins={plugins} components={merged} urlTransform={urlTransform ?? defaultUrlTransform} skipHtml>
        {children}
      </ReactMarkdown>
    </div>
  );
});
