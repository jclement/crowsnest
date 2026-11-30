import { describe, expect, it } from "vitest";
import { parseHunks } from "./changes";
import { changesPaths, classifyPageLink, filterPages, pageFileUrl, resolveFile, splitFence, splitPatch, type Page, type PageFile } from "./pages";

const file = (path: string, type = "image/png"): PageFile => ({ path, type, size: 1 });
const files = [file("report.md", "text/plain"), file("img/a b.png"), file("pic.svg", "image/svg+xml"), file("data.csv", "text/csv")];

describe("resolveFile", () => {
  it("finds a file of the version by a relative reference", () => {
    expect(resolveFile("img/a%20b.png", "report.md", files)?.path).toBe("img/a b.png");
    expect(resolveFile("./pic.svg?v=2#x", "report.md", files)?.path).toBe("pic.svg");
    expect(resolveFile("../pic.svg", "docs/report.md", files)?.path).toBe("pic.svg");
  });

  it.each([
    "/api/v1/backup",
    "/api/v1/projects/1?open=1",
    "//evil.example/x.png",
    "https://evil.example/x.png",
    "data:image/png;base64,AAAA",
    "javascript:alert(1)",
    "JAVASCRIPT:alert(1)",
    "blob:x",
    "../pic.svg",
    "..%2fpic.svg",
    "img\\a.png",
    "%",
    "",
    "#top",
    "missing.png",
    "PIC.svg",
  ])("refuses %s", (reference) => {
    expect(resolveFile(reference, "report.md", files)).toBeNull();
  });
});

describe("classifyPageLink", () => {
  const classify = (href: string) => classifyPageLink(href, "report.md", files, "https://quark.example.ts.net:2769");

  it("moves within the page, downloads its files and opens other sites", () => {
    expect(classify("#the-end")).toEqual({ kind: "anchor", id: "the-end" });
    expect(classify("data.csv")).toMatchObject({ kind: "file", file: { path: "data.csv" } });
    expect(classify("https://example.com/a")).toEqual({ kind: "external", href: "https://example.com/a" });
    expect(classify("mailto:a@example.com")).toMatchObject({ kind: "external" });
  });

  it.each([
    "/api/v1/projects/1?open=1",
    "/jobs?job=j_1",
    "https://quark.example.ts.net:2769/api/v1/backup",
    "https://quark.example.ts.net/api/v1/backup",
    "http://QUARK.example.ts.net:9999/",
    "//example.com/x",
    "javascript:alert(1)",
    "data:text/html,<script>1</script>",
    "https://[bad",
    "#%",
    "",
  ])("makes nothing of %s", (href) => {
    expect(classify(href)).toEqual({ kind: "none" });
  });
});

describe("pageFileUrl", () => {
  it("escapes each part and keeps the slashes", () => {
    expect(pageFileUrl("pg_4", 2, "img/a b?#.png")).toBe("/api/v1/pages/pg_4/versions/2/files/img/a%20b%3F%23.png");
  });
});

const gitPatch = `From 0123 Mon Sep 17 00:00:00 2001
Subject: [PATCH] Things

---
 a.go | 2 +-

diff --git a/a.go b/a.go
index 1..2 100644
--- a/a.go
+++ b/a.go
@@ -1,3 +1,3 @@ package a
 one
-- a/looks like a header
+++ b/so does this
 three
@@ -10 +10,2 @@
 ten
+eleven
\\ No newline at end of file
diff --git a/new file.txt b/new file.txt
new file mode 100644
--- /dev/null
+++ b/new file.txt
@@ -0,0 +1 @@
+hello
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
--- a/gone.txt
+++ /dev/null
@@ -1 +0,0 @@
-bye
diff --git a/old.ts b/new.ts
similarity index 100%
rename from old.ts
rename to new.ts
diff --git a/pic.png b/pic.png
Binary files a/pic.png and b/pic.png differ
diff --git "a/caf\\303\\251.md" "b/caf\\303\\251.md"
--- "a/caf\\303\\251.md"
+++ "b/caf\\303\\251.md"
@@ -1 +1 @@
-x
+y
--
2.50.0
`;

describe("splitPatch", () => {
  const patch = splitPatch(gitPatch);

  it("finds every file of a git patch, with its status and counts", () => {
    expect(patch.map(({ view, added, deleted }) => [view.path, view.old_path, view.status, added, deleted, view.binary])).toEqual([
      ["a.go", undefined, "modified", 2, 1, false],
      ["new file.txt", undefined, "added", 1, 0, false],
      ["gone.txt", undefined, "deleted", 0, 1, false],
      ["new.ts", "old.ts", "renamed", 0, 0, false],
      ["pic.png", undefined, "modified", 0, 0, true],
      ["café.md", undefined, "modified", 1, 1, false],
    ]);
  });

  it("counts a hunk's lines, so content that looks like a header stays content", () => {
    const hunks = parseHunks(patch[0]!.view.diff);
    expect(hunks).toHaveLength(2);
    expect(hunks[0]!.lines.map((line) => [line.kind, line.text])).toEqual([
      ["context", "one"],
      ["del", "- a/looks like a header"],
      ["add", "++ b/so does this"],
      ["context", "three"],
    ]);
    expect(hunks[1]!.lines.at(-1)).toMatchObject({ kind: "add", new: 11, noNewline: true });
    // The mail signature after the last hunk is not a removed line.
    expect(parseHunks(patch.at(-1)!.view.diff)[0]!.lines).toHaveLength(2);
  });

  it("reads plain unified diffs, timestamps, CRLF and trimmed blank lines", () => {
    const plain = splitPatch("--- a.txt\t2026-01-01\r\n+++ b.txt\t2026-01-02\r\n@@ -1,3 +1,3 @@\r\n x\r\n\r\n-y\r\n+z\r\n--- c\n+++ c\n@@ -1 +1 @@\n-1\n+2\n");
    expect(plain.map(({ view }) => view.path)).toEqual(["b.txt", "c"]);
    expect(parseHunks(plain[0]!.view.diff)[0]!.lines.map((line) => line.kind)).toEqual(["context", "context", "del", "add"]);
  });

  it("is empty for text that is not a diff", () => {
    for (const text of ["", "hello", "- a list\n- of things", "--- \nyaml: true"]) expect(splitPatch(text)).toEqual([]);
  });
});

describe("splitFence", () => {
  it("reads bare + and - lines as one hunk", () => {
    const [only, ...rest] = splitFence("-old\n+new\n+more\n same\nno sign\n");
    expect(rest).toEqual([]);
    expect(only).toMatchObject({ added: 2, deleted: 1 });
    expect(parseHunks(only!.view.diff)[0]).toMatchObject({ oldLines: 3, newLines: 4 });
  });

  it("leaves text with no change in it alone", () => {
    expect(splitFence("just text\n")).toEqual([]);
  });
});

describe("changesPaths", () => {
  it("is one path a line, without comments, blanks or repeats", () => {
    expect(changesPaths("\n a.go \n# a note\nb/c.ts\na.go\n")).toEqual(["a.go", "b/c.ts"]);
    expect(changesPaths("\n")).toEqual([]);
  });
});

describe("filterPages", () => {
  it("filters by project, with one choice for those of none", () => {
    const pages = [1, 0, 2].map((project_id, index) => ({ id: `pg_${index}`, project_id }) as Page);
    expect(filterPages(pages, "all")).toHaveLength(3);
    expect(filterPages(pages, "2").map((page) => page.id)).toEqual(["pg_2"]);
    expect(filterPages(pages, "none").map((page) => page.id)).toEqual(["pg_1"]);
  });
});
