// What an action says once it is done (R12: "a good moment that was built and then does not
// show"), against `crowsnest --demo`. Each action here removes the very thing it was pressed on,
// so its confirmation has to come from something that outlives the row or box.
//
// The lost confirmations were races between the action's reply and the live event that removes
// the row. `replyLast` settles the race the losing way every time: the server acts at once (its
// event goes out), and its reply reaches the page later.
import type { Page } from "@playwright/test";
import { detailRegion, expect, test } from "../support/fixtures";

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
  await expect(detail.getByRole("tab", { name: "Review" })).toHaveAttribute("aria-selected", "true");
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

test("a reply to a stuck agent says it was sent after the banner has gone", async ({ page }, testInfo) => {
  await replyLast(page, "/jobs/j_6/message");
  await page.goto("/jobs?job=j_6");
  const detail = detailRegion(page, testInfo, "Selected job");
  await detail.getByLabel("Message to j_6").fill("Keep the event shape");
  await detail.getByRole("form", { name: "Message the agent" }).getByRole("button", { name: "Send" }).click();
  await expect(detail.getByText(/(Sent: the agent has it|Queued: the agent reads it at its next turn)/)).toContainText("Keep the event shape");
});
