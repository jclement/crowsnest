// What an action says once it is done (R12: "a good moment that was built and then does not
// show"), against `crowsnest --demo`. Each action here removes the very thing it was pressed on,
// so its confirmation has to come from something that outlives the row or box.
//
// The lost confirmations were races between the action's reply and the live event that removes
// the row. `replyLast` settles the race the losing way every time: the server acts at once (its
// event goes out), and its reply reaches the page later.
//
// And what must not happen by accident: text lost when its form closes, a paid job from a typo in
// the palette, a commit merged or a call allowed that nobody was shown.
import { execFileSync } from "node:child_process";
import type { Page } from "@playwright/test";
import { detailRegion, expect, isPhone, test } from "../support/fixtures";

/** How long a reply is held back: longer than the live event and its refetch take. */
const REPLY_DELAY_MS = 1500;

async function replyLast(page: Page, path: string) {
  await page.route(`**${path}`, async (route) => {
    const response = await route.fetch();
    await new Promise((resolve) => setTimeout(resolve, REPLY_DELAY_MS));
    await route.fulfill({ response });
  });
}

test("a merge of a job opened from its queue row ends on the Landed card", async ({ page }, testInfo) => {
  await page.goto("/inbox");
  await page.getByRole("button", { name: /Retry widget fetches with back-off/ }).first().click();
  // No tab is tapped here: a tapped tab always stayed, which is how the jump went unnoticed.
  const detail = detailRegion(page, testInfo, "Selected job");
  await detail.getByRole("button", { name: "Merge", exact: true }).click();
  await detail.getByRole("alertdialog", { name: "Confirm Merge" }).getByRole("button", { name: "Yes, merge" }).click();
  await expect(detail.getByTestId("landed-line")).toContainText(/^Merged into main/, { timeout: 20_000 });
  await expect(detail.getByRole("tab", { name: "Changes" })).toHaveAttribute("aria-selected", "true");
  // And it is what the job shows when it is opened again later.
  await page.goto("/jobs?job=j_18");
  await expect(page.getByTestId("landed-line")).toContainText(/^Merged into main/);
});

test("snoozing a row on Now says so after the row has gone, and Undo brings it back", async ({ page }) => {
  await replyLast(page, "/attention/snooze");
  await page.goto("/");
  const clock = page.getByRole("button", { name: /^Snooze for 10 minutes: / }).first();
  const name = (await clock.getAttribute("aria-label")) ?? "";
  expect(name).not.toBe("");
  await clock.click();
  await expect(page.getByRole("button", { name, exact: true })).toHaveCount(0);
  await expect(page.getByText(/^Snoozed for 10 min: /)).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("button", { name, exact: true }).first()).toBeVisible();
});

async function typeInPalette(page: Page, text: string) {
  await page.getByRole("button", { name: "Search or run…" }).click();
  const input = page.getByRole("combobox", { name: "Search or run a command" });
  await expect(input).toBeFocused();
  await input.fill(text);
  return page.getByRole("dialog").locator("[role=option][aria-selected=true]");
}

const jobCount = (page: Page) => page.evaluate(() => fetch("/api/v1/jobs").then((r) => r.json()).then((b: { data: unknown[] }) => b.data.length));

test("Enter in the palette on a typo, a missing job or an unknown project gives nothing", async ({ page }) => {
  await page.goto("/jobs");
  const before = await jobCount(page);
  for (const [query, row] of [
    ["cancel j_999", "There is no j_999 here"],
    ["@nosuch fix the login test", "No project called @nosuch"],
    ["zzzz", "Write a job: zzzz"],
  ] as const) {
    await page.goto("/jobs");
    const active = await typeInPalette(page, query);
    await expect(active).toContainText(row);
    await page.keyboard.press("Enter");
    await expect(page.getByRole("combobox", { name: "Search or run a command" })).toHaveCount(0);
  }
  // The last one opened the form with its text, waiting for its own Give job.
  await expect(page.getByRole("dialog", { name: /^New job/ }).getByLabel("What needs doing?")).toHaveValue("zzzz");
  expect(await jobCount(page)).toBe(before);
});

test("a brief is kept when its sheet closes after a failed send, and is emptied once given", async ({ page }) => {
  await page.goto("/jobs");
  const open = () => page.getByRole("button", { name: "New job", exact: true }).click();
  const sheet = page.getByRole("dialog", { name: /^New job/ });
  const box = sheet.getByLabel("What needs doing?");
  await open();
  await box.fill("Check the footer links");
  await page.context().setOffline(true);
  await sheet.getByRole("button", { name: "Give job" }).click();
  await expect(sheet.getByRole("alert")).toContainText("Your text is kept");
  await page.keyboard.press("Escape");
  await expect(sheet).toHaveCount(0);
  await open();
  await expect(box).toHaveValue("Check the footer links");
  await page.context().setOffline(false);
  await sheet.getByRole("button", { name: "Give job" }).click();
  await expect(page.getByRole("heading", { name: "Check the footer links" })).toBeVisible();
  await page.goto("/");
  await expect(page.getByLabel("What needs doing?").first()).toHaveValue("");
});

test("Merge from the palette opens Review, and a commit made while confirming is not merged", async ({ page }, testInfo) => {
  await page.goto("/jobs?job=j_18");
  const detail = detailRegion(page, testInfo, "Selected job");
  // On another tab: the palette's row still brings Review up, in the job already open.
  await detail.getByRole("tab", { name: "Details" }).click();
  if (isPhone(testInfo)) await page.goto("/jobs"); // the phone's sheet covers the header's button
  const active = await typeInPalette(page, "merge j_18");
  await expect(active).toContainText("Merge j_18");
  await page.keyboard.press("Enter");
  await expect(detail.getByRole("tab", { name: "Changes" })).toHaveAttribute("aria-selected", "true");
  await detail.getByRole("button", { name: "Merge", exact: true }).click();
  const confirm = detail.getByRole("alertdialog", { name: "Confirm Merge" });
  await expect(confirm).toContainText(/Commit [0-9a-f]{7}/);

  const job = await page.evaluate(() => fetch("/api/v1/jobs/j_18").then((r) => r.json()).then((b: { data: { work_dir: string } }) => b.data));
  const git = (...args: string[]) => execFileSync("git", ["-C", job.work_dir, "-c", "commit.gpgsign=false", "-c", "user.name=e2e", "-c", "user.email=e2e@example.invalid", ...args]).toString().trim();
  git("commit", "-q", "--allow-empty", "-m", "Made while confirming");
  const moved = git("rev-parse", "HEAD");

  // Either the page has seen it (the confirmation closed itself) or the server refuses the old head.
  await confirm.getByRole("button", { name: "Yes, merge" }).click({ timeout: 5_000 }).catch(() => undefined);
  await expect(detail.getByTestId("land-refused")).toBeVisible();
  expect(git("branch", "--contains", moved, "--format=%(refname:short)").split("\n")).not.toContain("main");
});

test("the first-run hint's Read more does not open a gap in its paragraph", async ({ page }) => {
  await page.goto("/");
  const readMore = page.getByRole("complementary", { name: "Hint" }).first().getByRole("button", { name: "Read more" });
  await expect(readMore).toBeVisible();
  const heights = await readMore.evaluate((button) => {
    const paragraph = button.closest("p")!;
    const withTarget = paragraph.getBoundingClientRect().height;
    button.style.cssText = "display:inline;min-height:0;margin:0";
    return { withTarget, asText: paragraph.getBoundingClientRect().height };
  });
  expect(Math.abs(heights.withTarget - heights.asText)).toBeLessThanOrEqual(1);
});

test("a reply to a stuck agent says it was sent after the banner has gone", async ({ page }, testInfo) => {
  await replyLast(page, "/jobs/j_6/message");
  await page.goto("/jobs?job=j_6");
  const detail = detailRegion(page, testInfo, "Selected job");
  await detail.getByLabel("Message to j_6").fill("Keep the event shape");
  await detail.getByRole("form", { name: "Message the agent" }).getByRole("button", { name: "Send" }).click();
  await expect(detail.getByText(/(Sent: the agent has it|Queued: the agent reads it at its next turn)/)).toContainText("Keep the event shape");
});
