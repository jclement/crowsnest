// The Jobs view as a user drives it (DESIGN.md 6 and 12), against `crowsnest --demo`: give a job
// from its New job sheet, the same form as Now's job box (with and without the options) and watch it land on the board and move; open
// a running job, message its agent, answer its question inline; a stuck job says why and offers
// the one action that fits; nudge; cancel behind a confirmation; a finished job's result with
// what was and was not verified; the board's order; the empty state.
//
// Demo job ids, in seed order (internal/jobs/demo.go): j_1 running (worktree, agent job-1), j_2
// nudged, j_3 stuck on a limit, j_4 needs you (question q_8), j_5 needs you (a dialog), j_6
// unresponsive, j_7 blocked, j_8 done, j_9 failed (older), j_10 queued for the orchestrator (it
// picks it up); then j_11 and j_15 waiting on questions, j_13, j_14 and j_16 on approvals, j_12 and
// j_17 running. Then the landing demo (internal/jobs/demo_landing.go): j_18 done and ready to land, j_19 in
// review (reviewers j_20, j_21), j_22 waiting for a slot, j_23 whose check failed (DESIGN.md 6.15).
// The diff demo (demo_diff.go): j_24 running, j_25 done and ready to land (DESIGN.md 6.21). A job
// given here is j_26, held by job-26.
import type { Page } from "@playwright/test";
import { detailRegion, expect, expectAccessible, isPhone, test } from "../support/fixtures";

async function openBoard(page: Page, search = "") {
  await page.goto(`/jobs${search}`); // Jobs moved off home (Now) to /jobs
  await expect(page.getByRole("region", { name: "Needs you or stuck" })).toBeVisible();
}

/** Opens the new-job form: the board has no composer of its own, only New job (R8). */
async function openForm(page: Page) {
  await page.getByRole("button", { name: "New job" }).click();
  await expect(page.getByRole("dialog", { name: "New job" })).toBeVisible();
  await expect(page.getByLabel("What needs doing?")).toBeFocused();
}

/** The titles of a board section, top to bottom. */
async function sectionTitles(page: Page, section: string): Promise<string[]> {
  const items = page.getByRole("region", { name: section }).getByRole("listitem");
  const titles: string[] = [];
  for (const item of await items.all()) titles.push((await item.locator("span.font-medium").first().innerText()).trim());
  return titles;
}

test("the board is a list: no composer until New job opens the form, and ?new=1 opens it too", async ({ page }) => {
  await openBoard(page);
  await expect(page.getByLabel("What needs doing?")).toHaveCount(0);
  await openForm(page);
  await expect(page).toHaveURL(/new=true/);
  await page.keyboard.press("Escape");
  await expect(page.getByLabel("What needs doing?")).toHaveCount(0);
  await expect(page).not.toHaveURL(/new=true/);
  await openBoard(page, "?new=1");
  await expect(page.getByLabel("What needs doing?")).toBeVisible();
});

test("giving a job with a directory starts an agent, and the card moves from queued to running", async ({ page, app }, testInfo) => {
  await openBoard(page);
  await openForm(page);
  await page.getByLabel("What needs doing?").fill("Add a health check to the webhook sender\n\nReport the last delivery and the queue depth.");
  await page.getByRole("button", { name: /To the orchestrator/ }).click();
  // The instance's own scratch directory: it exists, and nothing else uses it.
  await page.getByLabel(/^Where/).fill(app.root);
  await page.getByLabel("Role").selectOption("tester");
  await page.getByLabel("Done when").fill("the endpoint answers and the README says how");
  await expect(page.getByRole("button", { name: new RegExp(`To ${app.root.split("/").pop()} · tester`) })).toBeVisible();
  await page.getByRole("button", { name: "Give job" }).click();

  // The board opens the job it made (the form closes with it): no toast to read (R11).
  await expect(page).toHaveURL(/job=j_26/);
  const detail = detailRegion(page, testInfo, "Selected job");
  await expect(detail.getByRole("heading", { name: "Add a health check to the webhook sender" })).toBeVisible();
  await expect(detail.getByText("Done when: the endpoint answers and the README says how")).toBeVisible();
  // The launcher opens a pane, sends the brief and the job is running, all on the timeline.
  const timeline = detail.getByRole("list", { name: "Timeline" });
  await expect(timeline).toContainText("Brief sent to its agent", { timeout: 15_000 });
  await expect(timeline).toContainText("queued → running");
  await expect(detail.getByText("Running", { exact: true }).first()).toBeVisible();

  // On the board it sits in progress, with one id, the job's: its pane's name is for Agents (R11 F-new 2).
  if (isPhone(testInfo)) await page.getByRole("button", { name: "Close" }).click();
  const card = page.getByRole("region", { name: "In progress" }).getByRole("button", { name: /Add a health check/ });
  await expect(card).toContainText("j_26");
  await expect(card).not.toContainText("job-26");
  // The form closed with the job given; opened again, it is empty for the next one.
  await expect(page.getByLabel("What needs doing?")).toHaveCount(0);
  await openForm(page);
  await expect(page.getByLabel("What needs doing?")).toHaveValue("");
});

test("a directory that does not exist is refused with a message, and the brief is kept", async ({ page }) => {
  await openBoard(page);
  await openForm(page);
  await page.getByLabel("What needs doing?").fill("Build the thing");
  await page.getByRole("button", { name: /To the orchestrator/ }).click();
  await page.getByLabel(/^Where/).fill("/nonexistent/e2e/dir");
  await page.getByRole("button", { name: "Give job" }).click();
  // Said in the form, beside the text, with Retry (R11): not a toast.
  await expect(page.getByRole("alert").filter({ hasText: /Not given: .*does not exist or is not a directory/ })).toBeVisible();
  await expect(page.getByRole("form", { name: "New job" }).getByRole("button", { name: "Retry" })).toBeVisible();
  await expect(page.getByLabel("What needs doing?")).toHaveValue("Build the thing");
  await expect(page).not.toHaveURL(/job=/);
});

test("giving a job without options sends it to the orchestrator; Cmd/Ctrl+Enter gives it", async ({ page }, testInfo) => {
  await openBoard(page);
  await openForm(page);
  const box = page.getByLabel("What needs doing?");
  await box.fill("Summarise yesterday's merged PRs");
  await box.press("ControlOrMeta+Enter");
  await expect(page).toHaveURL(/job=j_26/);
  const detail = detailRegion(page, testInfo, "Selected job");
  await expect(detail.getByRole("heading", { name: "Summarise yesterday's merged PRs" })).toBeVisible();
  await expect(detail.getByText("orchestrator", { exact: true }).first()).toBeVisible();
  await expect(detail.getByText("lead", { exact: true })).toBeVisible();
  // The orchestrator holds j_10 already, so this one waits its turn.
  await expect(detail.getByText("Queued", { exact: true }).first()).toBeVisible();
  // An empty brief cannot be given.
  if (isPhone(testInfo)) await page.getByRole("button", { name: "Close" }).click();
  await openForm(page);
  await expect(page.getByRole("button", { name: "Give job" })).toBeDisabled();
});

test("the board puts needs-you first, then stuck, then running, then finished today, older behind a toggle", async ({ page }) => {
  await openBoard(page);
  const attention = await sectionTitles(page, "Needs you or stuck");
  // Needs-you (three questions, the dialog, three approvals, and the landing demo's failed check)
  // before stuck (the limit and the unresponsive job).
  expect(attention.slice(0, 8).sort()).toEqual([
    "Add pull-to-refresh to the inbox screen",
    "Coalesce the fleet cache refresh",
    "Decide the release date for v0.2",
    "Fix the broken links the link check found",
    "Rebuild and publish the handbook site",
    "Render widgets at three sizes",
    "Review the rate-limiter fix on fix/limiter",
    "Rewrite the homepage hero",
  ]);
  expect(attention.slice(8).sort()).toEqual(["Migrate the settings page to the new form kit", "Profile the fleet cache"]);
  const running = await sectionTitles(page, "In progress");
  expect(running).toEqual(expect.arrayContaining(["Add retry back-off to the webhook sender", "Tidy the install guide", "Upgrade the Postgres driver", "Review the fleet cache refactor", "Pin the devbox base image by digest"]));
  // The demo's finished jobs settled 2 h and 5 h before it started, so which side of midnight they
  // fall on depends on the time of day (and the timezone) the test runs in. Each one must be in
  // exactly one of the two places, today's list or behind the toggle, never lost. Asserting an
  // exact "Finished today" list made this test fail whenever it ran more than 5 h after midnight.
  // The landing demo adds a job ready to land and the first review round of the job in review.
  const finished = ["Fix the flaky SSE reconnect test", "Port the TUI to Bubble Tea v2", "Retry widget fetches with back-off", "Review job j_19 (round 1)", "Round prices to the cent"];
  const today = (await page.getByRole("region", { name: "Finished today" }).count()) > 0 ? await sectionTitles(page, "Finished today") : [];
  expect(today.every((title) => finished.includes(title))).toBe(true);
  const behindToggle = finished.filter((title) => !today.includes(title));
  const older = page.getByRole("button", { name: /Show \d+ older/ });
  expect(await older.isVisible()).toBe(behindToggle.length > 0);
  if (behindToggle.length > 0) {
    await older.click();
    for (const title of behindToggle) await expect(page.getByRole("region", { name: "Older" })).toContainText(title);
    await page.getByRole("button", { name: "Hide older" }).click();
    await expect(page.getByRole("region", { name: "Older" })).toHaveCount(0);
  }
  // Cards carry the state, the progress line and the counts.
  const limited = page.getByRole("button", { name: /Migrate the settings page/ });
  await expect(limited).toContainText("Retry in");
  await expect(page.getByRole("button", { name: /Tidy the install guide/ })).toContainText(/\d+ nudges/);
  await expect(page.getByRole("button", { name: /Decide the release date/ })).toContainText("1 question");
});

test("a running job: message its agent and watch the timeline", async ({ page }, testInfo) => {
  await openBoard(page, "?job=j_1");
  const detail = detailRegion(page, testInfo, "Selected job");
  await expect(detail.getByRole("heading", { name: "Add retry back-off to the webhook sender" })).toBeVisible();
  await expect(detail.getByText("Doing now:")).toBeVisible();
  // One line: the folder's last two parts and the branch (R10 Fable, lane A). The demo makes j_1 a
  // real worktree of the Crowsnest repository (R10 lane B: a made-up path read as "not in a git
  // repository" on the project page), so its last two parts are .worktrees/job-1-….
  await expect(detail.getByText(/\.worktrees\/job-1-add-retry-back-off · job\/1-add-retry-back-off/)).toBeVisible();
  // A job names the agent its pane holds (R3, ExpectAgent): job-1, in the Crowsnest workspace.
  const box = detail.getByRole("textbox", { name: "Message to j_1" });
  await box.fill("Use full jitter, not equal jitter");
  await detail.getByRole("button", { name: "Send" }).click();
  // job-1 is working, so Claude queues it.
  await expect(page.getByText(/Queued: the agent reads it at its next turn|Sent: the agent has it/)).toBeVisible(); // a line that stays (R11)
  await expect(box).toHaveValue("");
  await expect(detail.getByRole("list", { name: "Timeline" })).toContainText("Use full jitter", { timeout: 10_000 });
});

test("a job waiting on a question is answered inline and goes back to running", async ({ page }, testInfo) => {
  await openBoard(page, "?job=j_4");
  const detail = detailRegion(page, testInfo, "Selected job");
  const banner = detail.getByRole("alert");
  await expect(banner).toContainText("1 open question");
  await expect(banner.getByRole("button", { name: "Answer in Inbox" })).toBeVisible();
  const question = detail.getByRole("article", { name: "Ship v0.2 on Friday?" });
  await question.getByRole("textbox", { name: /Note/ }).fill("Friday, after the docs pass");
  await question.getByRole("button", { name: /Friday/ }).click();
  // The confirmation survives the form being replaced by the answer (M9 bug: it was dropped).
  await expect(page.getByText("Answered q_8")).toBeVisible();
  await expect(detail.getByText("Running", { exact: true }).first()).toBeVisible({ timeout: 10_000 });
  await expect(detail.getByRole("alert")).toHaveCount(0);
  await expect(detail.getByText(/q_8 Ship v0\.2 on Friday\? → Friday/)).toBeVisible();
});

test("'Answer in Inbox' opens the job's question in the Inbox", async ({ page }, testInfo) => {
  await openBoard(page, "?job=j_4");
  const detail = detailRegion(page, testInfo, "Selected job");
  await detail.getByRole("button", { name: "Answer in Inbox" }).click();
  await expect(page).toHaveURL(/\/inbox\?q=q_8/);
  await expect(detailRegion(page, testInfo, "Selected item").getByRole("heading", { name: "Ship v0.2 on Friday?" })).toBeVisible();
});

test("each stuck cause shows its reason and the one action that fits", async ({ page }, testInfo) => {
  // A usage limit: the reason, the countdown, Retry now.
  await openBoard(page, "?job=j_3");
  let detail = detailRegion(page, testInfo, "Selected job");
  let banner = detail.getByRole("alert");
  await expect(banner).toContainText("Hit a usage or rate limit");
  await expect(banner).toContainText(/Usage limit reached; resets at \d\d:\d\d/);  await expect(banner).toContainText(/Retry in .* \(attempt 2\)/);
  await banner.getByRole("button", { name: "Retry now" }).click();
  await expect(page.getByText("Retry now: done")).toBeVisible();

  // A dialog: Open terminal switches to the job's tab, on its Screen.
  await openBoard(page, "?job=j_5");
  detail = detailRegion(page, testInfo, "Selected job");
  banner = detail.getByRole("alert");
  await expect(banner).toContainText("Claude wants to run: rm -rf dist && npm run build");
  await banner.getByRole("button", { name: "Open terminal" }).click();
  // Its agent's herdr tab, on Screen (DESIGN.md 12.12).
  await expect(detail.getByRole("tab", { name: "Screen" })).toHaveAttribute("aria-selected", "true");
  await expect(detail.locator("[data-terminal]")).toBeVisible();

  // Unresponsive after three nudges: not a fourth nudge but a reply, with the agent's words and the
  // message box first (R10 Fable F2, Opus F3).
  await openBoard(page, "?job=j_6");
  detail = detailRegion(page, testInfo, "Selected job");
  banner = detail.getByRole("alert");
  // One count, said once (R11 Opus F-new 9): never "three times" beside "4 times".
  await expect(banner).toContainText("Ended its turn 4 times in a row, 3 of them after a nudge");
  await expect(banner).not.toContainText("three times");
  await expect(banner).not.toContainText("without saying why");
  await banner.getByRole("button", { name: "Reply" }).click();
  await expect(detail.getByRole("form", { name: "Message the agent" }).getByRole("textbox")).toBeFocused();
});

test("nudging an unresponsive job sends it back to work and clears the flag", async ({ page }, testInfo) => {
  await openBoard(page, "?job=j_6");
  const detail = detailRegion(page, testInfo, "Selected job");
  // The banner recommends a reply after three nudges; Nudge is under "Other ways to get it moving".
  const rescue = detail.getByTestId("rescue-panel");
  await rescue.getByRole("button", { name: "Other ways to get it moving" }).click();
  await rescue.getByRole("list", { name: "Rescue actions" }).getByRole("button", { name: /^Nudge/ }).click();
  await expect(page.getByText("Nudged", { exact: true })).toBeVisible();
  await expect(detail.getByRole("alert")).toHaveCount(0);
  await expect(detail.getByRole("list", { name: "Timeline" })).toContainText("Nudged by you");
  await expect(detail.getByText("4 nudges")).toBeVisible();
});

test("cancelling asks first, then the job is cancelled and leaves the live sections", async ({ page }, testInfo) => {
  await openBoard(page, "?job=j_1");
  const detail = detailRegion(page, testInfo, "Selected job");
  await detail.getByRole("button", { name: "Cancel job" }).click();
  await expect(detail.getByText("Cancel j_1? Esc is sent to the agent; its pane stays open.")).toBeVisible();
  await detail.getByRole("button", { name: "Keep it" }).click();
  await expect(detail.getByText(/^Cancel j_1\?/)).toHaveCount(0);
  await detail.getByRole("button", { name: "Cancel job" }).click();
  await detail.getByRole("button", { name: "Cancel the job" }).click();
  await expect(detail.getByText("Cancelled", { exact: true }).first()).toBeVisible();
  // A finished job has no message box and no cancel.
  await expect(detail.getByRole("button", { name: "Cancel job" })).toHaveCount(0);
  await expect(detail.getByRole("form", { name: "Message the agent" })).toHaveCount(0);
  if (isPhone(testInfo)) await page.getByRole("button", { name: "Close" }).click();
  await expect(page.getByRole("region", { name: "In progress" })).not.toContainText("Add retry back-off");
  await expect(page.getByRole("region", { name: "Finished today" })).toContainText("Add retry back-off");
});

test("a finished job shows its result, what was verified and what was not", async ({ page }, testInfo) => {
  await openBoard(page, "?job=j_8");
  const detail = detailRegion(page, testInfo, "Selected job");
  const result = detail.getByText("Fixed the race in sse.test.tsx: the fake timer advanced");
  await expect(result).toBeVisible();
  await expect(detail.getByRole("region", { name: "Verified (reported by the agent)", exact: true })).toContainText("mise run check: green");
  await expect(detail.getByRole("region", { name: "Verified (reported by the agent)", exact: true })).toContainText("50 runs, 0 failures");
  await expect(detail.getByRole("region", { name: "Not verified (reported by the agent)" })).toContainText("Safari");
  await expect(detail.getByLabel("Done")).toBeVisible();
  // A failed job says why instead.
  await openBoard(page, "?job=j_9");
  await expect(detailRegion(page, testInfo, "Selected job").getByText("Failed: Bubble Tea v2 is not released yet; the beta API changed twice this week.")).toBeVisible();
});

test("a blocked job says what it is waiting for", async ({ page }, testInfo) => {
  await openBoard(page, "?job=j_7");
  await expect(detailRegion(page, testInfo, "Selected job").getByText("Blocked: Waiting for the staging database to come back").first()).toBeVisible();
});

test("an empty board invites the first job", async ({ page }) => {
  await page.route("**/api/v1/jobs", (route) => (route.request().method() === "GET" ? route.fulfill({ json: { data: [] } }) : route.continue()));
  await page.goto("/jobs");
  await expect(page.getByRole("heading", { name: "No jobs yet" })).toBeVisible();
  await expect(page.getByText(/Give one from Now's job box or with New job/)).toBeVisible();
});

test("a job that does not exist says so", async ({ page }, testInfo) => {
  await openBoard(page, "?job=j_999");
  const alert = detailRegion(page, testInfo, "Selected job").getByRole("alert");
  // At once: the first 404 is final (R11 Opus N-B5: three 404s and 5 to 10 s of skeleton first).
  await expect(alert).toContainText("There is no job j_999.", { timeout: 2_500 });
  // Retry cannot help a job that is not there; the board can (R10).
  await expect(alert.getByRole("button", { name: "Retry" })).toHaveCount(0);
  await expect(alert.getByRole("link", { name: "Back to Jobs" })).toBeVisible();
});

test("an unknown page keeps the header and the tree, and leads back to the orchestrator (R10)", async ({ page }) => {
  await page.goto("/nope");
  // Exact: the footer's random tagline can be "Nothing on the horizon but merge conflicts.", and a
  // loose match then finds two elements (a service-branch run failed on exactly that).
  await expect(page.getByText("Nothing on the horizon", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Search or run…" })).toBeVisible();
  await page.getByRole("link", { name: "Back to the orchestrator" }).click();
  await expect(page).toHaveURL(/\/home$/);
});

test("choosing Codex for a job says plainly what it runs without (R8), from GET /engines", async ({ page }) => {
  await openBoard(page);
  await openForm(page);
  const form = page.getByRole("form", { name: "New job" });
  await form.getByRole("button", { name: /To the orchestrator/ }).click();
  const note = form.getByTestId("engine-note");
  await expect(note).toHaveCount(0);
  await form.getByRole("combobox", { name: /^Engine/ }).selectOption("codex");
  await expect(note).toContainText(/^Codex runs without /);
  await form.getByRole("combobox", { name: /^Engine/ }).selectOption("claude");
  await expect(note).toHaveCount(0);
});

// R11 (Fable F1, Opus F-new 3, N-B4): the phone's "+" chooses the project up front and remembers
// it; offline it says so and keeps the text; the job given ends on a line that stays; a retried
// submit makes one job.
test("the phone's + sheet: For, remembered, offline kept, given once", async ({ page }, testInfo) => {
  test.skip(!isPhone(testInfo), "the + is the phone header's");
  await page.goto("/");
  const plus = page.getByRole("banner").getByRole("button", { name: "Give a job" });
  await plus.click();
  const sheet = page.getByRole("dialog", { name: "New job" });
  const forSelect = sheet.getByLabel("For");
  await expect(forSelect).toBeVisible();
  await forSelect.selectOption({ label: "Website" });
  const box = sheet.getByLabel("What needs doing?");
  await box.fill("Check the footer links");

  await page.context().setOffline(true);
  await sheet.getByRole("button", { name: "Give job" }).click();
  await expect(sheet.getByRole("alert")).toContainText("This browser is offline");
  await expect(box).toHaveValue("Check the footer links");
  await page.context().setOffline(false);

  const before = await page.evaluate(() => fetch("/api/v1/jobs").then((r) => r.json()).then((b: { data: unknown[] }) => b.data.length));
  await sheet.getByRole("button", { name: "Retry" }).click();
  const given = sheet.getByRole("status").filter({ hasText: "Given to Website's lead" });
  await expect(given).toContainText("Check the footer links");
  await expect(sheet.getByRole("button", { name: /^Open j_\d+$/ })).toBeVisible();
  await expect.poll(() => page.evaluate(() => fetch("/api/v1/jobs").then((r) => r.json()).then((b: { data: unknown[] }) => b.data.length))).toBe(before + 1);
  await expectAccessible(page, testInfo, "the + sheet, given");

  // Closed and opened again: For starts on Website.
  await page.keyboard.press("Escape");
  await plus.click();
  await expect(page.getByRole("dialog", { name: "New job" }).getByLabel("For")).toHaveValue("website");
});
