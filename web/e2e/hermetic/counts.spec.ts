// One fact, said one way (R11 Opus N-B2, N-B3, O-F15; Fable B1), against `crowsnest --demo`: every
// surface that counts the fleet — the Jobs view's project chips, the Projects list and its Unfiled
// line, a project's page, Now's rows — says what the jobs list itself says, counted by the one rule
// (lib/counts.ts countOf, the server's jobs.CountOf). A queued job is never "running". And a
// finished job sent back with comments is "Changes requested" on its card, never "Ready to land"
// in the queue, on Now, in the Inbox or in the palette.
//
// The demo's story moves jobs while the test reads, so each comparison re-reads the API and the
// page together until they agree (toPass): a real disagreement never settles.
import type { APIRequestContext, Page } from "@playwright/test";
import { countJobs, countParts, countsText, type LiveCounts } from "../../src/lib/counts";
import { expect, sameOriginHeaders, test } from "../support/fixtures";

interface ApiJob {
  id: string;
  state: "queued" | "running" | "needs_you" | "blocked" | "in_review" | "done" | "failed" | "cancelled";
  stuck: boolean;
  project_id: number;
}
interface ApiProject {
  id: number;
  slug: string;
  name: string;
  counts: { needs_you: number; running: number; queued?: number; total: number };
}

async function read<T>(request: APIRequestContext, path: string): Promise<T> {
  const response = await request.get(`/api/v1${path}`);
  expect(response.ok(), path).toBeTruthy();
  return ((await response.json()) as { data: T }).data;
}

/** The fleet as the jobs list says it, per project id (0 Unfiled), with need-you from the queue. */
async function truth(request: APIRequestContext) {
  const [jobs, projects, attention] = await Promise.all([
    read<ApiJob[]>(request, "/jobs"),
    read<{ projects: ApiProject[]; unfiled: ApiProject["counts"] }>(request, "/projects"),
    read<{ counts: { by_project: Record<string, number> } }>(request, "/attention"),
  ]);
  const of = (id: number): LiveCounts => ({ ...countJobs(jobs.filter((job) => job.project_id === id)), needs_you: attention.counts.by_project[String(id)] ?? 0 });
  return { jobs, projects: projects.projects, unfiled: projects.unfiled, of };
}

async function textOf(_page: Page, selector: ReturnType<Page["locator"]>): Promise<string> {
  return (await selector.innerText()).replace(/\s+/g, " ").trim();
}

test("every surface counts the fleet as the jobs list does, and queued is never running", async ({ page, request }) => {
  // The server's own counts are the rule's.
  await expect(async () => {
    const t = await truth(request);
    for (const project of t.projects) {
      const want = t.of(project.id);
      expect({ running: project.counts.running, queued: project.counts.queued ?? 0, needs_you: project.counts.needs_you }, project.slug).toEqual({
        running: want.running,
        queued: want.queued,
        needs_you: want.needs_you,
      });
    }
    const unfiled = t.of(0);
    expect({ running: t.unfiled.running, queued: t.unfiled.queued ?? 0 }).toEqual({ running: unfiled.running, queued: unfiled.queued });
    // The demo has queued jobs: the test means something.
    expect(t.jobs.some((job) => job.state === "queued")).toBeTruthy();
  }).toPass({ timeout: 20_000 });

  // The Jobs view's project dropdown: each option says its project's counts in words.
  await page.goto("/jobs");
  const picker = page.getByRole("combobox", { name: "Project" });
  await expect(picker).toBeVisible();
  const optionText = (name: string, counts: string) => (counts ? `${name} — ${counts}` : name);
  await expect(async () => {
    const t = await truth(request);
    for (const project of t.projects) {
      await expect(picker.locator(`option[value="${project.slug}"]`)).toHaveText(optionText(project.name, countsText(t.of(project.id), "")), { timeout: 1000 });
    }
    await expect(picker.locator('option[value="unfiled"]')).toHaveText(optionText("Home", countsText(t.of(0), "")), { timeout: 1000 });
  }).toPass({ timeout: 20_000 });

  // The Projects list: each row's chips and the Unfiled line.
  await page.goto("/projects");
  const list = page.getByRole("list", { name: "Projects" });
  await expect(list).toBeVisible();
  await expect(async () => {
    const t = await truth(request);
    for (const project of t.projects) {
      const row = list.getByRole("listitem").filter({ hasText: project.name }).first();
      const said = await textOf(page, row);
      for (const part of countParts(t.of(project.id))) expect(said, project.slug).toContain(part.text);
      if (!t.of(project.id).running) expect(said, project.slug).not.toMatch(/\d+ running/);
    }
    // The jobs in no project are Home's: Home's row says their counts.
    const home = await textOf(page, list.locator("li[data-space]").filter({ hasText: /^Home/ }).first());
    for (const part of countParts(t.of(0))) expect(home, "Home").toContain(part.text);
  }).toPass({ timeout: 20_000 });

  // A project's page.
  const crowsnest = (await truth(request)).projects.find((project) => project.slug === "crowsnest")!;
  await page.goto("/projects/crowsnest");
  // Its jobs card is in its Settings (DESIGN.md 12.12).
  await page.getByRole("article", { name: "Crowsnest" }).getByRole("button", { name: "Settings", exact: true }).click();
  const jobsCard = page.getByRole("dialog", { name: "Crowsnest: settings" }).getByRole("region", { name: "Project jobs" });
  await expect(jobsCard).toBeVisible();
  await expect(async () => {
    const t = await truth(request);
    const said = await textOf(page, jobsCard);
    for (const part of countParts(t.of(crowsnest.id))) expect(said).toContain(part.text);
  }).toPass({ timeout: 20_000 });

  // Now's rows: running and queued figures apart.
  await page.goto("/");
  const rows = page.getByRole("list", { name: "Projects" });
  await expect(rows).toBeVisible();
  await expect(async () => {
    const t = await truth(request);
    for (const project of t.projects) {
      const said = await textOf(page, rows.getByRole("listitem").filter({ hasText: project.name }).first());
      const want = t.of(project.id);
      expect(said, project.slug).toContain(`${want.running} running`);
      if (want.queued) expect(said, project.slug).toContain(`${want.queued} queued`);
    }
  }).toPass({ timeout: 20_000 });
});

test("a finished job sent back with comments is Changes requested everywhere, never Ready to land", async ({ page, request, app }) => {
  // j_18 is the demo's finished job whose worktree waits to be landed.
  await expect(async () => {
    const attention = await read<{ items: { id: string; detail: string }[] }>(request, "/attention");
    expect(attention.items.find((item) => item.id === "job:j_18")?.detail ?? "").toMatch(/^Ready to land/);
  }).toPass({ timeout: 20_000 });
  // A line comment on its diff (the demo makes the repository in the background), then Send.
  let file: { path: string; hash: string } | undefined;
  await expect(async () => {
    file = (await read<{ files: { path: string; hash: string }[] }>(request, "/changes/jobs/j_18")).files[0];
    expect(file).toBeTruthy();
  }).toPass({ timeout: 30_000 });
  const added = await request.post("/api/v1/changes/jobs/j_18/comments", {
    headers: sameOriginHeaders(app),
    data: { path: file!.path, scope: "all", side: "new", line_start: 1, line_end: 1, body: "Name the back-off constant.", hash: file!.hash },
  });
  expect(added.ok(), await added.text()).toBeTruthy();
  const sent = await request.post("/api/v1/changes/jobs/j_18/comments/send", { headers: sameOriginHeaders(app), data: {} });
  expect(sent.ok(), await sent.text()).toBeTruthy();

  // The server: the queue no longer offers it to land, and the job says changes were requested.
  await expect(async () => {
    const job = await read<{ changes_state: string }>(request, "/jobs/j_18");
    expect(job.changes_state).toBe("requested");
    const attention = await read<{ items: { id: string; title: string; detail: string }[] }>(request, "/attention");
    for (const item of attention.items.filter((candidate) => candidate.id === "job:j_18")) expect(item.detail).not.toContain("Ready to land");
  }).toPass({ timeout: 20_000 });

  // The board's card and the job's header.
  await page.goto("/jobs?job=j_18");
  await expect(page.getByText("Changes requested").first()).toBeVisible();
  // Now, the Inbox and the palette never call it ready to land.
  for (const path of ["/", "/inbox"]) {
    await page.goto(path);
    const queue = path === "/" ? page.getByRole("region", { name: "Needs you" }) : page.getByRole("list", { name: "Needs you" });
    await expect(queue.getByRole("listitem").first()).toBeVisible();
    await expect(queue.getByText("Retry widget fetches with back-off")).toHaveCount(0);
  }
  await page.keyboard.press(process.platform === "darwin" ? "Meta+k" : "Control+k");
  const palette = page.getByRole("dialog");
  if (await palette.isVisible().catch(() => false)) {
    await page.keyboard.type("back-off");
    await expect(palette.getByText("Ready to land")).toHaveCount(0);
  }
});
