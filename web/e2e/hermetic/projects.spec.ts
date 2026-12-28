// Projects, leads, instruction layers and app schedules (DESIGN.md 21) against `crowsnest --demo`,
// which seeds five projects (crowsnest, website and mobile with their leads running and answering
// with canned replies, infra and handbook with their leads off), jobs filed under them, the
// schedules evening-review (to the crowsnest lead) and link-check (a job for website), and edited
// instruction layers.
//
// Journeys, at 1440 and 375 px: the tree (DESIGN.md 12.13); create a project from a directory the
// test makes; start a lead and give it a job "to the lead", held by lead-<slug>; chat with a lead
// and get its reply;
// filter the board by project (remembered across a reload); edit a role's instructions and see
// the diff against the built-in; make a schedule and Run it now. The desktop and phone Chromium
// runs also photograph the views into web/screenshots (projects-*.png), light and dark.
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Page, TestInfo } from "@playwright/test";
import { expect, expectNoSidewaysScroll, isPhone, smallTapTargets, test } from "../support/fixtures";
import { shotPath } from "../support/shots";

/** Photographs from the two Chromium projects only (WebKit would write the same files). */
async function shot(page: Page, testInfo: TestInfo, name: string, dark = false) {
  if (testInfo.project.name === "mobile-webkit") return;
  const size = isPhone(testInfo) ? "375x812" : "1440x900";
  if (dark) {
    await page.evaluate(() => {
      localStorage.setItem("crowsnest-theme", "dark");
      document.documentElement.classList.add("dark");
    });
  }
  await page.evaluate(() => document.fonts.ready);
  await page.screenshot({ path: shotPath(`screenshots/projects-${name}-${size}${dark ? "-dark" : ""}.png`), animations: "disabled", caret: "hide" });
  if (dark) {
    await page.evaluate(() => {
      localStorage.setItem("crowsnest-theme", "light");
      document.documentElement.classList.remove("dark");
    });
  }
}

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    if (!localStorage.getItem("crowsnest-theme")) localStorage.setItem("crowsnest-theme", "light");
  });
});

test("the tree shows each project with one short fact and its worktrees; a project page has its lead, then Jobs, Instructions and Details", async ({ page }, testInfo) => {
  await page.goto("/projects");
  const list = page.getByRole("list", { name: "Projects" });
  await expect(list.getByRole("link", { name: /Crowsnest/ })).toBeVisible();
  // The tree (DESIGN.md 12.13): Project › Worktree. Tabs are never rows (no chips), and a
  // worktree is named by what it does, its job id only in the tooltip.
  await expect(list.getByRole("link", { name: /^(Crowsnest|Website|Mobile|Infra|Handbook)/ })).toHaveCount(5);
  await expect(list.getByRole("list", { name: /^Tabs in/ })).toHaveCount(0);
  // j_18 is in no project: its worktree sits under the Orchestrator.
  const worktree = page.getByRole("list", { name: "Worktrees of no project" }).getByRole("link", { name: /^Retry widget fetches/ });
  await expect(worktree).toHaveAttribute("title", /^j_18 · Retry widget fetches/);
  await expect(list.getByRole("link", { name: /Infra/ })).toContainText("no lead");
  await expect(list.getByRole("link", { name: /Website/ })).not.toContainText("no lead");
  if (isPhone(testInfo)) await expectNoSidewaysScroll(page);
  await shot(page, testInfo, "list");

  await list.getByRole("link", { name: /Crowsnest/ }).click();
  await expect(page).toHaveURL(/\/projects\/crowsnest$/);
  const project = page.getByRole("article", { name: "Crowsnest" });
  await expect(project.getByTestId("lead-state")).not.toHaveText("Lead off");
  // The page is its Space: it opens on the lead's tab, on Chat.
  await expect(project.getByRole("tablist", { name: "Tabs in Crowsnest" }).getByRole("tab", { selected: true })).toContainText("Lead");
  await expect(project.getByRole("textbox", { name: "Message to Crowsnest's lead" })).toBeVisible({ timeout: 15_000 });
  if (isPhone(testInfo)) await expectNoSidewaysScroll(page);
  await shot(page, testInfo, "detail");
  await shot(page, testInfo, "detail", true);
  // crowsnest's own views follow herdr's tabs, after a divider.
  const views = project.getByRole("tablist", { name: "Tabs in Crowsnest: crowsnest's views" });
  await views.getByRole("tab", { name: "Instructions" }).click();
  await expect(page).toHaveURL(/tab=instructions/);
  await expect(project.getByRole("region", { name: "Project instructions" }).getByRole("textbox")).toHaveValue(/mise run check/);
  await expect(project.getByRole("region", { name: "Instructions" }).getByRole("list", { name: "Layers at start" })).toBeVisible();
  await views.getByRole("tab", { name: "Details" }).click();
  await expect(project.getByRole("region", { name: "Project schedules" })).toContainText("evening-review");
  if (isPhone(testInfo)) await expectNoSidewaysScroll(page);
  await shot(page, testInfo, "settings");
  // Jobs: its live jobs, and the board filtered to it.
  await views.getByRole("tab", { name: "Jobs" }).click();
  await project.getByRole("region", { name: "Project jobs" }).getByRole("button", { name: "Board" }).click();
  await expect(page).toHaveURL(/\/jobs\?project=crowsnest/);
  // A worktree's own page, beside the tree, loads from its link too.
  await page.goto("/jobs/j_18");
  await expect(page.getByRole("article", { name: /^Retry widget fetches/ })).toBeVisible();
});

test("create a project from a directory: the name follows the directory, and the project page opens", async ({ page }, testInfo) => {
  const dir = mkdtempSync(join(tmpdir(), "cn-e2e-garden-"));
  try {
    await page.goto("/projects");
    await page.getByRole("link", { name: "New project" }).click();
    const form = page.getByRole("form", { name: "New project" });
    await form.getByLabel(/Directory/).fill(dir);
    await expect(form.getByLabel("Name", { exact: true })).toHaveValue(/^Cn e2e garden/);
    await form.getByLabel("Name", { exact: true }).fill("Garden");
    await form.getByRole("button", { name: /Defaults for its jobs/ }).click();
    await form.getByLabel("Start the lead").selectOption("manual");
    if (isPhone(testInfo)) await expectNoSidewaysScroll(page);
    await shot(page, testInfo, "new");
    await form.getByRole("button", { name: "Create project" }).click();
    await expect(page).toHaveURL(/\/projects\/garden$/);
    const project = page.getByRole("article", { name: "Garden" });
    await expect(project.getByTestId("lead-state")).toHaveText("Lead off");
    await expect(project).toContainText(dir.split("/").pop() ?? "");

    // The server's refusal comes back in words: a second project on the same directory overlaps.
    await page.goto("/projects?new=1");
    await page.getByRole("form", { name: "New project" }).getByLabel(/Directory/).fill(dir);
    await page.getByRole("form", { name: "New project" }).getByLabel("Name", { exact: true }).fill("Garden again");
    await page.getByRole("button", { name: "Create project" }).click();
    await expect(page.getByRole("form", { name: "New project" }).getByRole("alert")).toBeVisible();
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("start a lead and give it a job to the lead: filed in the project, for its lead, with no directory", async ({ page }) => {
  await page.goto("/projects/infra");
  const project = page.getByRole("article", { name: "Infra" });
  await expect(project.getByTestId("lead-state")).toHaveText("Lead off");
  await project.getByRole("button", { name: "Start lead" }).click();
  await expect(project.getByTestId("lead-state")).not.toHaveText("Lead off", { timeout: 20_000 });

  await page.goto("/?project=infra");
  await expect(page.getByRole("combobox", { name: "Project" })).toHaveValue("infra");
  // The board has no composer; New job opens the form, given to the board's project.
  await page.getByRole("button", { name: "New job" }).click();
  await expect(page.getByRole("dialog", { name: "New job for Infra" })).toBeVisible();
  await expect(page.getByRole("radio", { name: "To the lead" })).toHaveAttribute("aria-checked", "true");
  await page.getByLabel("What needs doing?").fill("Rotate the devbox image's base to the new release");
  await page.getByRole("button", { name: "Give job" }).click();
  await expect(page).toHaveURL(/job=j_\d+/);
  const card = page.getByRole("button", { name: /Rotate the devbox image/ }).first();
  await expect(card).toBeVisible();
  const job = await page.evaluate(() =>
    fetch("/api/v1/jobs")
      .then((r) => r.json())
      .then((body: { data: Array<{ title: string; project_id: number; dir: string; role: string; agent_name: string }> }) => body.data.find((j) => j.title.startsWith("Rotate the devbox"))),
  );
  const infra = await page.evaluate(() => fetch("/api/v1/projects/infra").then((r) => r.json()).then((body: { data: { id: number } }) => body.data.id));
  expect(job).toMatchObject({ project_id: infra, dir: "", role: "lead" });
  // The lead takes it once it is ready: a lead's status turning idle dispatches its waiting job.
  await expect
    .poll(
      () =>
        page.evaluate(() =>
          fetch("/api/v1/jobs")
            .then((r) => r.json())
            .then((body: { data: Array<{ title: string; agent_name: string }> }) => body.data.find((j) => j.title.startsWith("Rotate the devbox"))?.agent_name ?? ""),
        ),
      { timeout: 20_000 },
    )
    .toBe("lead-infra");
});

test("chat with a project's lead: its tab on the project's page, and the lead replies", async ({ page }, testInfo) => {
  await page.goto("/projects/crowsnest");
  const box = page.getByRole("textbox", { name: "Message to Crowsnest's lead" });
  await expect(box).toBeVisible({ timeout: 15_000 });
  const replies = page.getByRole("article", { name: "Reply" });
  const before = await replies.count();
  await box.fill("What is open in this project?");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(page.getByRole("list", { name: "Conversation" }).getByText("What is open in this project?", { exact: true })).toBeVisible();
  // More than before, not exactly one more: the demo lead can still be finishing an earlier
  // scripted reply when `before` is counted, and under a loaded machine that late reply made an
  // exact count fail about once in a few hundred runs. What matters is that the message was answered.
  await expect.poll(() => replies.count(), { timeout: 30_000 }).toBeGreaterThan(before);
  if (isPhone(testInfo)) await expectNoSidewaysScroll(page);
  await shot(page, testInfo, "chat-lead");

  // The menu acts on the lead: no compaction, but its instructions.
  await page.getByRole("button", { name: "Conversation menu" }).click();
  await expect(page.getByRole("menuitem", { name: "Compact now" })).toHaveCount(0);
  await page.getByRole("menuitem", { name: "Instructions" }).click();
  await expect(page.getByRole("dialog").getByRole("list", { name: "Layers at start" })).toBeVisible();
});

test("a project opens on its lead's chat; an off lead offers Start lead; old chat links land there; an archived project with work open says so", async ({ page }, testInfo) => {
  await page.goto("/projects");
  const list = page.getByRole("list", { name: "Projects" });
  const row = list.getByRole("link", { name: /^Crowsnest/ });
  // A phone-size tap target: 44 px on a phone.
  const box = await row.boundingBox();
  expect(box?.height ?? 0).toBeGreaterThanOrEqual(isPhone(testInfo) ? 44 : 28);
  if (isPhone(testInfo)) await expectNoSidewaysScroll(page);
  await row.click();
  await expect(page.getByRole("textbox", { name: "Message to Crowsnest's lead" })).toBeVisible({ timeout: 15_000 });

  // A lead that is off: its page says so and offers Start lead, so the row is never a dead end.
  await page.goto("/projects/infra");
  await expect(page.getByText("Infra's lead is off")).toBeVisible();
  await expect(page.getByRole("button", { name: "Start lead" })).toBeVisible();
  // An old link to a lead's chat lands on its project's page, on Chat.
  await page.goto("/chat?target=lead-infra");
  await expect(page).toHaveURL(/\/projects\/infra\?view=chat$/);
  await expect(page.getByText("Infra's lead is off")).toBeVisible();
  // And the old Chat view is the orchestrator's page.
  await page.goto("/chat");
  await expect(page).toHaveURL(/\/home\?view=chat$/);

  // Archived by the plain switch while a job of its waits at a dialog: listed under Archived, and
  // still in the tree so that the job is not lost. (Archive in the menu closes first, below.)
  const archived = await page.evaluate(() =>
    fetch("/api/v1/projects/handbook", { method: "PUT", headers: { "Content-Type": "application/json", "X-Crowsnest": "1" }, body: JSON.stringify({ archived: true }) }).then((r) => r.status),
  );
  expect(archived).toBe(200);
  await page.goto("/projects");
  await expect(list.getByRole("link", { name: /^Handbook.*archived, still open/ })).toBeVisible();
  if (isPhone(testInfo)) await page.getByRole("region", { name: "Archived projects" }).getByRole("button", { name: /^Archived projects/ }).click();
  await expect(page.getByRole("region", { name: "Archived projects" }).getByRole("link", { name: "Handbook" })).toBeVisible();
});

test("an archived project holding work is not deleted; one holding none is, and its folder stays", async ({ page }) => {
  const api = (method: string, path: string, body?: unknown) =>
    page.evaluate(
      async ({ method, path, body }) => {
        const r = await fetch(path, { method, headers: { "Content-Type": "application/json", "X-Crowsnest": "1" }, ...(body ? { body: JSON.stringify(body) } : {}) });
        return { status: r.status, body: await r.json() };
      },
      { method, path, body },
    );
  await page.goto("/projects");
  expect((await api("PUT", "/api/v1/projects/handbook", { archived: true })).status).toBe(200);
  await page.goto("/projects/handbook?tab=details");
  const settings = page.getByRole("article", { name: "Handbook" });
  await expect(settings.getByText(/Delete is offered once it holds no work: \d+ jobs? (is|are) not finished/)).toBeVisible();
  await expect(settings.getByRole("button", { name: "Delete project" })).toHaveCount(0);

  // A project with nothing in it, inside the archived one's folder: archived, it can be deleted.
  const handbook = await api("GET", "/api/v1/projects/handbook");
  // The folder itself is refused (unarchive instead), so Scratch takes one inside it.
  expect((await api("POST", "/api/v1/projects", { name: "Scratch", dir: handbook.body.data.dir })).status).toBe(400);
  const made = await api("POST", "/api/v1/projects", { name: "Scratch", dir: `${handbook.body.data.dir}/.git` });
  expect(made.status).toBe(201);
  expect((await api("PUT", "/api/v1/projects/scratch", { archived: true })).status).toBe(200);
  await page.goto("/projects/scratch?tab=details");
  const scratch = page.getByRole("article", { name: "Scratch" });
  await scratch.getByRole("button", { name: "Delete project" }).click();
  const confirm = scratch.getByRole("alertdialog", { name: "Confirm delete of Scratch" });
  await expect(confirm).toContainText("stays on disk, untouched");
  await expect(confirm).toContainText("0 jobs' records");
  await confirm.getByRole("button", { name: "Yes, delete it" }).click();
  await expect(page.getByText("Scratch deleted")).toBeVisible();
  await expect(page).toHaveURL(/\/projects$/);
  expect((await api("GET", "/api/v1/projects/scratch")).status).toBe(404);
});

test("filter the board by project; the choice is remembered", async ({ page }) => {
  await page.goto("/jobs");
  await expect(page.getByRole("region", { name: "Needs you or stuck" })).toBeVisible();
  await page.getByRole("combobox", { name: "Project" }).selectOption("website");
  await expect(page).toHaveURL(/project=website/);
  const cards = page.locator('ul > li > button[class*="min-h-14"]');
  await expect(cards.first()).toBeVisible();
  const allCount = await page.evaluate(() => fetch("/api/v1/jobs").then((r) => r.json()).then((body: { data: unknown[] }) => body.data.length));
  expect(await cards.count()).toBeLessThan(allCount);
  await page.goto("/jobs");
  await expect(page.getByRole("combobox", { name: "Project" })).toHaveValue("website");
  await page.getByRole("combobox", { name: "Project" }).selectOption("");
  await expect(page.getByRole("button", { name: /Crowsnest/ }).first()).toBeVisible();
});

test("edit a role's instructions and see the diff against the built-in", async ({ page }, testInfo) => {
  await page.goto("/jobs");
  // Settings → Instructions and roles (R8: one Settings view); the palette's old target lands there.
  await page.goto("/settings#instructions");
  const sheet = page.getByRole("region", { name: "Instructions and roles" });
  await sheet.getByRole("region", { name: "Roles" }).getByRole("button", { name: /tester/ }).click();
  const editor = sheet.getByRole("textbox", { name: /tester instructions/ });
  await expect(editor).not.toHaveValue("");
  await expect(sheet.getByTestId("layer-source")).toHaveText("built-in");
  await editor.fill(`${await editor.inputValue()}\n\nAlways attach the failing test's output.`);
  await sheet.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("Instructions saved")).toBeVisible();
  await expect(sheet.getByTestId("layer-source")).toHaveText("edited");
  await sheet.getByRole("tab", { name: "Diff vs built-in" }).click();
  await expect(sheet.getByText("Always attach the failing test's output.")).toBeVisible();
  if (isPhone(testInfo)) await expectNoSidewaysScroll(page);
  await shot(page, testInfo, "instructions");
  await sheet.getByRole("tab", { name: /History/ }).click();
  await expect(sheet.getByRole("list", { name: "Revisions" }).getByRole("listitem")).toHaveCount(1);
});

test("make a schedule in the app and Run it now", async ({ page }, testInfo) => {
  await page.goto("/jobs");
  await page.getByRole("button", { name: "Schedule", exact: true }).click();
  const sheet = page.getByRole("dialog", { name: "Schedule" });
  await expect(sheet.getByText("link-check").locator("visible=true").first()).toBeVisible();
  await sheet.getByRole("button", { name: "New schedule" }).click();
  const form = sheet.getByRole("form", { name: "New schedule" });
  await form.getByLabel("Name", { exact: true }).fill("weekly-deps");
  await form.getByLabel("Cadence").selectOption("days");
  await form.getByLabel("Days").fill("7");
  await form.getByRole("radio", { name: "A job" }).check();
  await form.getByLabel("Project", { exact: true }).selectOption({ label: "Website" });
  await form.getByRole("textbox", { name: /brief/ }).fill("# Check the dependencies\n\nList outdated packages.");
  if (isPhone(testInfo)) await expectNoSidewaysScroll(page);
  await shot(page, testInfo, "schedule-new");
  await form.getByRole("button", { name: "Create schedule" }).click();
  await expect(page.getByText("Schedule weekly-deps made")).toBeVisible();
  const runNow = sheet.getByRole("button", { name: "Run weekly-deps now" }).locator("visible=true");
  await runNow.click();
  await expect(page.getByText("weekly-deps: job started")).toBeVisible();
  await expect(sheet.getByText(/every 7d/).locator("visible=true").first()).toBeVisible();
  await shot(page, testInfo, "schedule");
});

test("the Orchestrator is pinned above the projects: its page is Home, opening on the orchestrator, and Terminal opens a tab there", async ({ page }) => {
  await page.goto("/projects");
  await page.getByRole("link", { name: /^Orchestrator/ }).first().click();
  await expect(page).toHaveURL(/\/home$/);
  const page_ = page.getByRole("article", { name: "Home" });
  await expect(page_.getByRole("tab", { name: /^Orchestrator/ })).toHaveAttribute("aria-selected", "true");
  await expect(page_.getByRole("button", { name: "Jobs", exact: true })).toBeVisible();
  // / is Home too.
  await page.goto("/");
  await expect(page).toHaveURL(/\/home$/);

  // Terminal: Home › terminal, full width, with no tree beside it.
  await page.goto("/terminal");
  await expect(page.getByRole("status").filter({ hasText: "Connected" })).toBeVisible();
  await expect(page).toHaveURL(/\/terminal$/);
  await expect(page.getByRole("list", { name: "Projects" })).toHaveCount(0);
  // Again: the idle terminal is reused, not a second one opened.
  await page.goto("/terminal");
  await expect(page.getByRole("status").filter({ hasText: "Connected" })).toBeVisible();
  await page.goto("/home");
  await expect(page.getByRole("article", { name: "Home" }).getByRole("tab", { name: /^terminal/ })).toHaveCount(1);
});

test("unarchiving from a Space's Make a project opens the project", async ({ page }) => {
  await page.goto("/projects");
  await page.evaluate(() =>
    fetch("/api/v1/projects/handbook", { method: "PUT", headers: { "Content-Type": "application/json", "X-Crowsnest": "1" }, body: JSON.stringify({ archived: true }) }),
  );
  await page.getByRole("list", { name: "Other spaces" }).getByRole("link", { name: /^notes/ }).first().click();
  await page.getByRole("button", { name: "Make a project" }).click();
  const sheet = page.getByRole("dialog", { name: "Make a project" });
  await sheet.getByRole("button", { name: "Archived projects (1)" }).click();
  await sheet.getByRole("button", { name: "Unarchive Handbook" }).click();
  await expect(page).toHaveURL(/\/projects\/handbook$/);
});

test("Other spaces: a Space crowsnest did not make has its own page, its tabs, and Make a project filled in from it", async ({ page }) => {
  await page.goto("/projects");
  const other = page.getByRole("list", { name: "Other spaces" });
  await expect(other).toContainText("notes");
  await other.getByRole("link", { name: /^notes/ }).first().click();
  await expect(page).toHaveURL(/\/spaces\/w\d+$/);
  const space = page.getByRole("article", { name: "notes" });
  // Its one tab, a shell, opens as a terminal.
  await expect(space.getByRole("tablist", { name: "Tabs in notes" }).getByRole("tab")).toHaveCount(1);
  await expect(page.getByRole("status").filter({ hasText: "Connected" })).toBeVisible();
  await space.getByRole("button", { name: "Make a project" }).click();
  const form = page.getByRole("form", { name: "New project" });
  await expect(form.getByLabel(/Directory/)).toHaveValue("~/notes");
  await expect(form.getByLabel("Name", { exact: true })).toHaveValue("notes");
  await expect(page.getByRole("dialog", { name: "Make a project" })).toBeVisible();
});

test("+ Agent on a worktree's page starts another agent there, with its role and engine", async ({ page }) => {
  await page.goto("/jobs/j_18");
  const article = page.getByRole("article", { name: /^Retry widget fetches/ });
  await article.getByRole("button", { name: "New agent in this Space" }).click();
  const form = page.getByRole("form", { name: "Start an agent" });
  await form.getByLabel("Task").fill("Read the retry code and list what is untested");
  await form.getByLabel("Role").selectOption("reviewer");
  await form.getByRole("button", { name: "Start" }).click();
  await expect(page.getByText("Started a reviewer here")).toBeVisible();
  // A job in the worktree's folder, with no worktree of its own.
  const job = await page.evaluate(() =>
    fetch("/api/v1/jobs")
      .then((r) => r.json())
      .then((body: { data: Array<{ title: string; role: string; isolate: boolean; dir: string }> }) => body.data.find((j) => j.title.startsWith("Read the retry code"))),
  );
  expect(job).toMatchObject({ role: "reviewer", isolate: false });
  expect(job?.dir).toContain("job-18");
});

test("an agent can be given a name: its tab and chat say it, and ⌘K finds it (DESIGN.md 12.13)", async ({ page }) => {
  await page.goto("/projects/crowsnest");
  const project = page.getByRole("article", { name: "Crowsnest" });
  await expect(project.getByRole("textbox", { name: "Message to Crowsnest's lead" })).toBeVisible({ timeout: 15_000 });
  await project.getByRole("button", { name: /^Name and voice:/ }).click();
  const form = page.getByRole("form", { name: "Agent name" });
  await form.getByLabel("Name (optional)").fill("Bob");
  await form.getByRole("button", { name: "Save name" }).click();
  await expect(page.getByText("Named Bob")).toBeVisible();
  await expect(project.getByRole("tablist", { name: "Tabs in Crowsnest" }).getByRole("tab", { selected: true })).toContainText("Bob");
  await expect(project.getByRole("heading", { name: "Bob", level: 3 })).toBeVisible();

  await page.getByRole("button", { name: "Search or run…" }).click();
  await page.getByRole("combobox", { name: "Search or run a command" }).fill("bob");
  await expect(page.getByRole("option", { name: /Bob · Crowsnest/ }).first()).toBeVisible();
  await page.keyboard.press("Escape");

  // Taken away: back to "Lead".
  await project.getByRole("button", { name: /^Name and voice:/ }).click();
  await page.getByRole("form", { name: "Agent name" }).getByLabel("Name (optional)").fill("");
  await page.getByRole("form", { name: "Agent name" }).getByRole("button", { name: "Save name" }).click();
  await expect(project.getByRole("tablist", { name: "Tabs in Crowsnest" }).getByRole("tab", { selected: true })).toContainText("Lead");
});

test("a project's actions are in its header on every tab, on its Details card and, on a desktop, on a right-click", async ({ page }, testInfo) => {
  await page.goto("/projects/infra?tab=jobs");
  const project = page.getByRole("article", { name: "Infra" });
  await project.getByRole("button", { name: "Project actions" }).click();
  await expect(page.getByRole("menuitem")).toHaveText(["Edit project", "Close project", "Archive project"]);
  await page.keyboard.press("Escape");
  await project.getByRole("button", { name: "Archive project" }).click();
  await page.getByRole("dialog", { name: "Archive Infra?" }).getByRole("button", { name: "Cancel" }).click();
  if (isPhone(testInfo)) await expectNoSidewaysScroll(page);
  await shot(page, testInfo, "project-header-actions");
  await page.goto("/projects/infra?tab=details");
  await expect(project.getByRole("region", { name: "Project settings" }).getByRole("button", { name: "Archive project" })).toBeVisible();
  if (isPhone(testInfo)) return;
  await page.getByRole("list", { name: "Projects" }).getByRole("link", { name: /^Website/ }).click({ button: "right" });
  await page.getByRole("menu", { name: "Website actions" }).getByRole("menuitem", { name: "Edit project" }).click();
  await expect(page.getByRole("dialog", { name: "Edit Website" })).toBeVisible();
});

test("projects are reordered with Arrange, and the order is kept across a reload", async ({ page }, testInfo) => {
  await page.goto("/projects");
  const names = () => page.getByRole("list", { name: "Projects" }).locator(":scope > li").evaluateAll((rows) => rows.map((row) => row.getAttribute("data-project")));
  await expect(page.getByRole("list", { name: "Projects" }).locator("[data-project]").first()).toBeVisible();
  const before = await names();
  await page.getByRole("button", { name: "Arrange projects" }).click();
  const arrange = page.getByRole("list", { name: "Arrange projects" });
  if (isPhone(testInfo)) expect(await smallTapTargets(page, "nav[aria-label='Projects and worktrees'] ol")).toEqual([]);
  await expectNoSidewaysScroll(page);
  const second = arrange.getByRole("listitem").nth(1);
  const name = (await second.textContent()) ?? "";
  const saved = page.waitForResponse((response) => response.url().endsWith("/projects/order") && response.ok());
  await second.getByRole("button", { name: `Move ${name} up` }).click();
  await expect(arrange.getByRole("listitem").first()).toHaveText(name);
  await saved;
  // With a mouse a row drags onto another's place too.
  if (!isPhone(testInfo)) {
    const dragged = page.waitForResponse((response) => response.url().endsWith("/projects/order") && response.ok());
    const rows = arrange.getByRole("listitem");
    await rows.nth(0).dragTo(rows.nth(1));
    await dragged;
    await expect(rows.nth(1)).toHaveText(name);
    const back = page.waitForResponse((response) => response.url().endsWith("/projects/order") && response.ok());
    await rows.nth(1).dragTo(rows.nth(0));
    await back;
    await expect(rows.nth(0)).toHaveText(name);
  }
  await page.getByRole("button", { name: "Done arranging projects" }).click();
  await page.reload();
  await expect(page.getByRole("list", { name: "Projects" }).locator("[data-project]").first()).toBeVisible();
  expect(await names()).toEqual([before[1], before[0], ...before.slice(2)]);
});

test("an archived project's folder offers Unarchive in New project, which also lists it", async ({ page }, testInfo) => {
  await page.goto("/projects");
  const dir = await page.evaluate(async () => {
    const r = await fetch("/api/v1/projects/handbook", { method: "PUT", headers: { "Content-Type": "application/json", "X-Crowsnest": "1" }, body: JSON.stringify({ archived: true }) });
    return ((await r.json()) as { data: { dir: string } }).data.dir;
  });
  await page.goto("/projects?new=1");
  const sheet = page.getByRole("dialog", { name: "New project" });
  const toggle = sheet.getByRole("button", { name: "Archived projects (1)" });
  await toggle.click();
  await expect(sheet.getByRole("button", { name: "Unarchive Handbook" })).toBeVisible();
  await sheet.getByLabel(/^Directory/).fill(dir);
  await expect(sheet.getByRole("alert")).toContainText("This folder is the archived project Handbook. Unarchive it?");
  await expect(sheet.getByRole("button", { name: "Create project" })).toBeDisabled();
  await expect(sheet.getByRole("alert")).toBeInViewport({ ratio: 1 });
  if (isPhone(testInfo)) await expectNoSidewaysScroll(page);
  await shot(page, testInfo, "new-project-archived");
  await sheet.getByRole("alert").getByRole("button", { name: "Unarchive Handbook" }).click();
  await expect(page.getByText("Handbook unarchived")).toBeVisible();
  await expect(page).toHaveURL(/\/projects\/handbook$/);
  await expect(sheet).toHaveCount(0);
});

test("explorer actions open a project terminal and ask before closing it", async ({ page }, info) => {
  await page.goto("/projects");
  const tree = page.getByRole("navigation", { name: "Projects and worktrees" });
  const row = tree.getByRole("link", { name: /^Website/ });
  const button = tree.getByRole("button", { name: "Website actions" });
  const menu = page.getByRole("menu", { name: "Website actions" });
  if (isPhone(info)) {
    await button.click();
    await expectNoSidewaysScroll(page);
  } else {
    await row.press("Shift+F10");
    await expect(menu.getByRole("menuitem").first()).toBeFocused();
    await page.keyboard.press("End");
    await expect(menu.getByRole("menuitem", { name: "Archive project" })).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(row).toBeFocused();
    await row.click({ button: "right" });
  }
  await expect(menu.getByRole("menuitem", { name: "New job" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Stop lead" })).toBeVisible();
  await shot(page, info, "explorer-menu");
  await menu.getByRole("menuitem", { name: "Open terminal" }).click();
  await expect(page).toHaveURL(/\/projects\/website\?tab=/);
  await expect(page.getByRole("tab", { name: /^terminal/ })).toHaveAttribute("aria-selected", "true");
  if (isPhone(info)) await page.goto("/projects");
  await button.click();
  await expect(menu.getByRole("menuitem", { name: "Close lead" })).toHaveCount(0);
  await menu.getByRole("menuitem", { name: /^Close terminal/ }).click();
  const dialog = page.getByRole("dialog", { name: /Close terminal/ });
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await button.click();
  await menu.getByRole("menuitem", { name: /^Close terminal/ }).click();
  await dialog.getByRole("button", { name: "Close terminal" }).click();
  await expect(dialog).toHaveCount(0);
  await button.click();
  await expect(menu.getByRole("menuitem", { name: "Open terminal" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: /^Close terminal/ })).toHaveCount(0);
});

test("explorer actions follow the job and confirm a finished worktree's closure", async ({ page }) => {
  await page.goto("/projects");
  const tree = page.getByRole("list", { name: "Worktrees of no project" });
  const active = tree.getByRole("button", { name: /^Cache widgets for a minute/ });
  await active.click();
  const menu = page.getByRole("menu");
  await expect(menu.getByRole("menuitem")).toHaveText(["Open job", "Open terminal"]);
  await active.click();
  await expect(menu).toHaveCount(0);
  const finished = tree.getByRole("button", { name: /^Retry widget fetches/ });
  await finished.click();
  await expect(menu.getByRole("menuitem", { name: "Archive job" })).toBeVisible();
  await menu.getByRole("menuitem", { name: "Close space" }).click();
  const dialog = page.getByRole("dialog", { name: "Close j_18's space?" });
  await expect(dialog).toContainText("worktree and branch are kept");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await active.click();
  await menu.getByRole("menuitem", { name: "Open terminal" }).click();
  await expect(page).toHaveURL(/\/jobs\/j_19\?tab=/);
  await expect(page.getByRole("tab", { name: /^terminal/ })).toHaveAttribute("aria-selected", "true");
});

test("closing a project shows what stops, then ends its jobs and Space; archiving takes it out of the tree and it can come back", async ({ page }, info) => {
  await page.goto("/projects");
  const tree = page.getByRole("navigation", { name: "Projects and worktrees" });
  const jobsOf = () =>
    page.evaluate(async () => {
      const project = ((await (await fetch("/api/v1/projects/infra")).json()) as { data: { id: number } }).data;
      const all = ((await (await fetch("/api/v1/jobs")).json()) as { data: { project_id: number | null; state: string }[] }).data;
      return all.filter((job) => job.project_id === project.id && !["done", "failed", "cancelled"].includes(job.state)).length;
    });
  expect(await jobsOf()).toBeGreaterThan(0);

  await tree.getByRole("button", { name: "Infra actions" }).click();
  await page.getByRole("menuitem", { name: "Close project" }).click();
  const closing = page.getByRole("dialog", { name: "Close Infra?" });
  await expect(closing.getByRole("region", { name: "Stops" })).toContainText("cancelled", { timeout: 15_000 });
  await expect(closing).toContainText("Files, worktrees, branches and commits stay where they are.");
  if (isPhone(info)) await expectNoSidewaysScroll(page);
  await shot(page, info, "close-project");
  await closing.getByRole("button", { name: "Cancel" }).click();
  expect(await jobsOf()).toBeGreaterThan(0);

  await tree.getByRole("button", { name: "Infra actions" }).click();
  await page.getByRole("menuitem", { name: "Close project" }).click();
  await closing.getByRole("button", { name: "Close project" }).click();
  await expect(page.getByText("Infra closed")).toBeVisible({ timeout: 30_000 });
  await expect(tree.getByRole("link", { name: /^Infra/ })).toContainText("closed");
  expect(await jobsOf()).toBe(0);

  // Nothing left to stop, so archiving only puts it away; the page lists it with Unarchive.
  await tree.getByRole("button", { name: "Infra actions" }).click();
  await page.getByRole("menuitem", { name: "Archive project" }).click();
  const archiving = page.getByRole("dialog", { name: "Archive Infra?" });
  await expect(archiving).toContainText("Nothing of it is running and it has no Space open.");
  await archiving.getByRole("button", { name: "Archive" }).click();
  await expect(tree.getByRole("link", { name: /^Infra/ })).toHaveCount(0);
  const put = page.getByRole("region", { name: "Archived projects" });
  if (isPhone(info)) await put.getByRole("button", { name: /^Archived projects/ }).click();
  await put.getByRole("button", { name: "Unarchive Infra" }).click();
  await expect(tree.getByRole("link", { name: /^Infra/ })).toBeVisible();
});
