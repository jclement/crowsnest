// What a Markdown page shows, and what a hostile one cannot do (DESIGN.md 24.2 and 24.3).
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { PageFile } from "../../lib/pages";
import { PageMarkdown, PagePatch } from "./PageMarkdown";
import { SandboxedPage } from "./SandboxedPage";

const mermaidMock = vi.hoisted(() => ({
  initialize: vi.fn(),
  render: vi.fn(async () => ({ svg: '<svg viewBox="0 0 640 80" data-testid="diagram"><text>A to B</text></svg>' })),
}));
vi.mock("mermaid", () => ({ default: mermaidMock }));

const files: PageFile[] = [
  { path: "report.md", type: "text/plain", size: 10 },
  { path: "chart.png", type: "image/png", size: 10 },
  { path: "data.csv", type: "text/csv", size: 10 },
  { path: "page.html", type: "text/html", size: 10 },
];

function show(text: string, job = "") {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <PageMarkdown id="pg_4" version={2} job={job} entry="report.md" files={files}>
        {text}
      </PageMarkdown>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  delete (window as { pwned?: boolean }).pwned;
});

describe("a Markdown page", () => {
  it("shows tables, task lists, footnotes and highlighted code", () => {
    const { container } = show("| a | b |\n|---|---|\n| 1 | 2 |\n\n- [x] done\n\nText[^1]\n\n```go\nfunc main() {}\n```\n\n[^1]: The note.");
    expect(screen.getByRole("table")).toBeInTheDocument();
    expect(screen.getByRole("checkbox")).toBeChecked();
    expect(screen.getByText("The note.")).toBeInTheDocument();
    expect(container.querySelector(".hljs-keyword")).toHaveTextContent("func");
  });

  it("shows its own pictures, which open larger", async () => {
    show("![The chart](chart.png)");
    const address = "/api/v1/pages/pg_4/versions/2/files/chart.png";
    expect(screen.getByRole("img", { name: "The chart" })).toHaveAttribute("src", address);
    await userEvent.click(screen.getByRole("button", { name: "The chart: open larger" }));
    expect(within(screen.getByRole("dialog")).getByRole("img")).toHaveAttribute("src", address);
  });

  it("gives headings anchors no app element can have, and keeps the footnotes' own", async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    const { container } = show("# root\n\n[down](#the-end) note[^1]\n\n## The end\n\n[^1]: x");
    expect(container.querySelector("#root")).toBeNull();
    expect(container.querySelector("#page-root")).toHaveTextContent("root");
    expect(container.querySelector("#footnote-label")).not.toBeNull();
    await userEvent.click(screen.getByRole("link", { name: "down" }));
    expect(scroll).toHaveBeenCalledTimes(1);
    expect(document.activeElement).toBe(container.querySelector("#page-the-end"));
    await userEvent.click(container.querySelector<HTMLElement>("[data-footnote-ref]")!);
    expect(scroll).toHaveBeenCalledTimes(2);
  });

  it("links: its files download, other sites open apart from the app", () => {
    show("[data](data.csv) [site](https://example.com/x)");
    expect(screen.getByRole("link", { name: /^data/ })).toHaveAttribute("download", "data.csv");
    const site = screen.getByRole("link", { name: /^site/ });
    expect(site).toHaveAttribute("rel", "noopener noreferrer");
    expect(site).toHaveAttribute("target", "_blank");
  });

  it("draws diagrams at their own size, and shows the source and the error of one that fails", async () => {
    show("```mermaid\ngraph LR\n  A --> B\n```");
    const drawing = await screen.findByTestId("diagram");
    expect(drawing.parentElement?.style.getPropertyValue("--diagram-width")).toBe("640px");
    expect(mermaidMock.initialize).toHaveBeenCalledWith(expect.objectContaining({ securityLevel: "strict" }));
    await userEvent.click(screen.getByRole("button", { name: "Open the diagram larger" }));
    expect(await within(screen.getByRole("dialog")).findByTestId("diagram")).toBeInTheDocument();

    mermaidMock.render.mockRejectedValueOnce(new Error("Parse error on line 1"));
    show("```mermaid\nnot a diagram\n```");
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Parse error on line 1"));
    expect(screen.getByText("not a diagram")).toBeInTheDocument();
  });

  it("shows a diff fence with the diff viewer's rows, highlighted, a header per file", async () => {
    show("```diff\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-func a() {}\n+func b() {}\n--- a/y.go\n+++ b/y.go\n@@ -1 +1 @@\n-1\n+2\n```");
    const table = await screen.findByRole("table", { name: "Diff of x.go" });
    expect(within(table).getAllByText("func")[0]).toHaveClass("hljs-keyword");
    expect(screen.getByRole("table", { name: "Diff of y.go" })).toBeInTheDocument();
  });

  it("warns of a diff that hides characters, as the diff viewer does", async () => {
    show("```diff\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+a‮b\n```");
    expect(await screen.findByText("⟨U+202E⟩")).toBeInTheDocument();
  });

  it("says why a live diff cannot be shown on a page of no job", async () => {
    show("```changes\n```");
    expect(await screen.findByText(/belongs to no job/)).toBeInTheDocument();
  });
});

describe("a page that is a patch", () => {
  it("shows its files, and text that is not a patch as it is", async () => {
    const { unmount } = render(<PagePatch text={"--- a/x.ts\n+++ b/x.ts\n@@ -1 +1 @@\n-1\n+2\n"} />);
    expect(await screen.findByRole("table", { name: "Diff of x.ts" })).toBeInTheDocument();
    unmount();
    render(<PagePatch text="not a patch" />);
    expect(await screen.findByText("not a patch")).toBeInTheDocument();
  });
});

describe("a hostile Markdown page", () => {
  it("runs nothing: raw HTML is dropped, handlers and all", () => {
    const { container } = show(
      [
        "<script>window.pwned = true</script>",
        '<img src="x" onerror="window.pwned = true">',
        '<iframe src="/api/v1/backup"></iframe>',
        '<form action="/api/v1/jobs"><button>go</button></form>',
        'inline <b onclick="window.pwned = true">bold</b> <a href="javascript:window.pwned=true">a</a>',
        "<style>body { display: none }</style>",
        "<svg onload=\"window.pwned = true\"></svg>",
      ].join("\n\n"),
    );
    for (const selector of ["script", "img", "iframe", "form", "button", "b", "style", "svg", "a"]) {
      expect(container.querySelector(selector), selector).toBeNull();
    }
    expect(container.innerHTML).not.toMatch(/\son\w+=|javascript:/i);
    expect((window as { pwned?: boolean }).pwned).toBeUndefined();
  });

  it("has no link into crowsnest, and none that runs script", () => {
    const { container } = show(
      `[a](javascript:window.pwned=true) [b](/api/v1/projects/1?open=1) [c](${window.location.origin}/api/v1/backup) [d](data:text/html,x) [e](//example.com) <javascript:alert(1)>`,
    );
    expect(container.querySelectorAll("a")).toHaveLength(0);
  });

  it("makes no request for a picture that is not its own", () => {
    const { container } = show(
      "![a](/api/v1/projects/1?open=1) ![b](https://evil.example/track.png) ![c](../../x.png) ![d](data:image/svg+xml,x) ![e](page.html) ![f](missing.png)\n\n![g][r]\n\n[r]: /api/v1/backup",
    );
    expect(container.querySelectorAll("img")).toHaveLength(0);
    expect(screen.getAllByText(/picture not published/)).toHaveLength(7);
  });

  it("cannot name a fence after something every object has", () => {
    show("```constructor\nx\n```\n\n```__proto__\ny\n```");
    expect(screen.getByText("x")).toBeInTheDocument();
    expect(screen.getByText("y")).toBeInTheDocument();
  });
});

describe("an HTML page", () => {
  it("runs in a frame that may run scripts and nothing else", async () => {
    const address = "/api/v1/page-content/token/mock.html";
    const fetching = vi.fn(async () => new Response(JSON.stringify({ data: { url: address } }), { status: 201, headers: { "Content-Type": "application/json" } }));
    vi.stubGlobal("fetch", fetching);
    render(<SandboxedPage id="pg_2" version={1} title="Mock-up" />);
    const frame = await screen.findByTitle("Mock-up");
    expect(frame).toHaveAttribute("sandbox", "allow-scripts");
    expect(frame).toHaveAttribute("src", address);
    expect(frame).toHaveAttribute("allow", "");
    expect(frame).toHaveAttribute("referrerpolicy", "no-referrer");
    expect(frame).not.toHaveAttribute("srcdoc");
    expect(fetching).toHaveBeenCalledWith("/api/v1/pages/pg_2/versions/1/open", expect.objectContaining({ method: "POST" }));
  });
});
