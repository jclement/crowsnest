// The Agents view (DESIGN.md 12; R8 merged Fleet and Terminal into it) against `crowsnest --demo`:
// the tree (the orchestrator, unfiled jobs, each project with its lead and its work, those that
// need you first), at 1440 and 390 px, the filter, an
// agent's detail with its Conversation and Terminal tabs, a plain shell pane's terminal, the
// session terminal beside the tree (a row of its own on a phone), a link that lands on an agent,
// and the old /fleet links landing here.
//
// Demo fleet (internal/herdr/fake/demo.go, names in internal/demostory): workspace w1
// "orchestrator"; one per project (named for it: w2 "Crowsnest" …), each agent named after the job it holds: w2 "crowsnest"
// (job-1 in w2:p1 with a transcript, job-11, job-12, job-13 at its force-push approval's dialog,
// job-6, a shell in tab "shell" w2:p6), w3 "website" (job-2, job-14 at a dialog, job-15), w4
// "mobile" (job-3, job-16 at a dialog, the hand-started Codex agent "linter" in w4:p3), w5
// "infra" (job-17), w6 "handbook" (job-5 at a terminal dialog, w6:p1). Leads are
// tabs in their project's workspace; jobs in a worktree have a workspace each.
import type { Page } from "@playwright/test";
import { detailRegion, expect, expectNoSidewaysScroll, isPhone, test } from "../support/fixtures";

async function openFleet(page: Page, search = "") {
  await page.goto(`/agents${search}`);
  await expect(page.getByRole("list", { name: "Workspaces" })).toBeVisible();
}

/** Crowsnest's group header. */
const crowsnestGroup = /^Crowsnest\s*(\d+ waiting on you\s*)?\d+ agents?$/;

/** The group names in the order the tree shows them. */
async function groupOrder(page: Page): Promise<string[]> {
  const groups = page.getByRole("list", { name: "Workspaces" }).locator(":scope > li > button");
  return (await groups.allInnerTexts()).map((text) => text.split("\n").map((part) => part.trim()).filter(Boolean)[0] ?? text);
}

for (const size of [
  { width: 1440, height: 900 },
  { width: 390, height: 844 },
]) {
  test(`the tree has the model's shape at ${size.width} px: a project, its lead, its work`, async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== "desktop-chromium", "sets its own size");
    await page.setViewportSize(size);
    await openFleet(page);
    const order = await groupOrder(page);
    expect(order[0]).toBe("Orchestrator");
    expect(order).not.toContain("lead crowsnest");
    const rows = page.getByRole("list", { name: "Agents in Crowsnest" }).getByRole("button");
    await expect(rows.first()).toContainText("Lead");
    await expect(rows.first()).toContainText("lead-crowsnest");
    // A job is its title, its id and its state; one at a dialog says it waits on you.
    const webhook = rows.filter({ hasText: "job-1 ·" });
    await expect(webhook).toContainText("Add retry back-off");
    await expect(webhook.getByText(/^j_1 · [a-z ]+$/)).toBeVisible();
    await expect(rows.filter({ hasText: "job-13 ·" })).toContainText("waiting on you");
    // Nothing runs off the side, and every id and state is whole.
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
    for (const meta of await page.getByText(/^j_\d+ · [a-z ]+$/).all()) {
      const box = await meta.boundingBox();
      expect(box && box.x >= 0 && box.x + box.width <= size.width).toBeTruthy();
    }
    await page.screenshot({ path: testInfo.outputPath(`agents-${size.width}.png`) });
  });
}

test("a project's page is its Space: herdr's tabs in herdr's order, an agent's on Chat with Screen, a shell's a terminal, + Terminal", async ({ page }, testInfo) => {
  await page.goto("/projects/crowsnest");
  const strip = page.getByRole("tablist", { name: "Tabs in Crowsnest" });
  await expect(strip.getByRole("tab")).toHaveText([/^1/, /^fleet cache/, /^cache review/, /^limiter review/, /^profile/, /^shell/, /^lead/]);
  await strip.getByRole("tab", { name: /^fleet cache/ }).click();
  await expect(page).toHaveURL(/tab=w2(%3A|:)t2/);
  const space = page.getByRole("region", { name: "Crowsnest's Space" });
  await expect(space.getByRole("tab", { name: "Chat" })).toBeVisible();
  await space.getByRole("tab", { name: "Screen" }).click();
  await expect(space.locator("[data-terminal]")).toBeVisible();
  // A shell's tab is its terminal, nothing more.
  await strip.getByRole("tab", { name: /^shell/ }).click();
  await expect(space.getByRole("tab", { name: "Chat" })).toHaveCount(0);
  await expect(space.locator("[data-terminal]")).toBeVisible();
  if (isPhone(testInfo)) await expectNoSidewaysScroll(page);

  // + Terminal: a shell tab in the project's folder, shown at once; idle, it is reused.
  await space.getByRole("button", { name: "New terminal in this Space" }).click();
  await expect(strip.getByRole("tab", { name: /^terminal/ })).toHaveCount(1);
  await expect(strip.getByRole("tab", { name: /^terminal/ })).toHaveAttribute("aria-selected", "true");
  await expect(space.locator("[data-terminal]")).toBeVisible();
  await space.getByRole("button", { name: "New terminal in this Space" }).click();
  await expect(strip.getByRole("tab", { name: /^terminal/ })).toHaveCount(1);
});

test("the tree shows every project and agent, with the ones that need you first", async ({ page }) => {
  await openFleet(page);
  const tree = page.getByRole("list", { name: "Workspaces" });
  for (const name of ["orchestrator", "job-1(?!\\d)", "job-12", "job-5(?!\\d)", "job-17", "linter"]) {
    await expect(tree.getByRole("button", { name: new RegExp(name) }).first()).toBeVisible();
  }
  // After the orchestrator and unfiled work, the projects holding an agent at a dialog sort
  // first, in herdr's order, and say so; Infra, where nothing waits, comes after them.
  expect((await groupOrder(page)).filter((name) => name !== "Unfiled")).toEqual(["Orchestrator", "Crowsnest", "Website", "Mobile", "Handbook", "Infra"]);
  await expect(tree.getByRole("button", { name: crowsnestGroup })).toContainText("1 waiting on you");
  await expect(tree.getByRole("button", { name: /^Handbook\s*1 waiting on you\s*1 agent/ })).toBeVisible();
  const handbook = tree.getByRole("button", { name: /job-5(?!\d)/ });
  await expect(handbook).toHaveAttribute("data-needs-you", "true");
  await expect(handbook).toContainText("waiting on you");
  // The shell pane is listed as a pane, not an agent.
  await expect(tree.getByRole("button", { name: /^shell w2:p6/i })).toBeVisible();

  // A group collapses and expands.
  const crowsnest = tree.getByRole("button", { name: crowsnestGroup });
  await crowsnest.click();
  await expect(crowsnest).toHaveAttribute("aria-expanded", "false");
  await expect(page.getByRole("list", { name: "Agents in Crowsnest" })).toHaveCount(0);
  await crowsnest.click();
  await expect(page.getByRole("list", { name: "Agents in Crowsnest" })).toBeVisible();
});

test("the filter narrows the tree by agent, workspace or path, and clears", async ({ page }) => {
  await openFleet(page);
  const filter = page.getByRole("searchbox", { name: "Filter the fleet" }).or(page.getByRole("textbox", { name: "Filter the fleet" }));
  await filter.fill("lint");
  const tree = page.getByRole("list", { name: "Workspaces" });
  await expect(tree.getByRole("button", { name: /linter/ })).toBeVisible();
  await expect(tree.getByRole("button", { name: /job-1(?!\d)/ })).toHaveCount(0);
  await expect(tree.getByRole("button", { name: /^shell/i })).toHaveCount(0);
  await filter.fill("no-such-agent-anywhere");
  await expect(tree.getByRole("button", { name: /linter|job-/ })).toHaveCount(0);
  await page.getByRole("button", { name: "Clear filter" }).click();
  await expect(filter).toHaveValue("");
  await expect(tree.getByRole("button", { name: /job-1(?!\d)/ })).toBeVisible();
});

test("an agent's detail: its conversation, then its terminal", async ({ page }, testInfo) => {
  await openFleet(page);
  await page.getByRole("list", { name: "Workspaces" }).getByRole("button", { name: /job-1(?!\d)/ }).click();
  await expect(page).toHaveURL(/agent=w2%3Ap1|agent=w2:p1/);
  const detail = isPhone(testInfo) ? page.getByRole("dialog") : page.getByRole("article", { name: "Agent job-1" });
  await expect(detail.getByText("w2:p1", { exact: true })).toBeVisible();
  // The webhook builder (job-1) has a transcript, so the conversation opens first.
  await expect(detail.getByRole("tab", { name: "Chat" })).toHaveAttribute("aria-selected", "true");
  await expect(detail.getByRole("list", { name: "Conversation" })).toBeVisible();
  await expect(detail.getByRole("textbox", { name: "Message to job-1" })).toBeVisible();

  await detail.getByRole("tab", { name: "Screen" }).click();
  await expect(detail.locator("[data-terminal]")).toBeVisible();
  await expect(detail.getByRole("status").filter({ hasText: "Connected" })).toBeVisible();

  // A reload lands on the same agent.
  await page.reload();
  await expect((isPhone(testInfo) ? page.getByRole("dialog") : page.getByRole("article", { name: "Agent job-1" })).getByText("w2:p1", { exact: true })).toBeVisible();
});

test("an agent at a dialog shows the dialog card in its detail", async ({ page }, testInfo) => {
  await openFleet(page, "?agent=w6%3Ap1");
  const detail = isPhone(testInfo) ? page.getByRole("dialog") : page.getByRole("article", { name: "Agent job-5" });
  await expect(detail.getByLabel("Dialog from job-5")).toBeVisible();
  // Codex agents have no transcript: the linter opens on its terminal.
  await openFleet(page, "?agent=w4%3Ap3");
  const linter = isPhone(testInfo) ? page.getByRole("dialog") : page.getByRole("article", { name: "Agent linter" });
  await expect(linter.getByRole("tab", { name: "Screen" })).toHaveAttribute("aria-selected", "true");
});

test("a plain shell pane opens a terminal on that pane", async ({ page }, testInfo) => {
  await openFleet(page);
  await page.getByRole("button", { name: /^shell w2:p6/i }).click();
  const detail = detailRegion(page, testInfo, "unused").or(page.getByRole("article", { name: "Shell w2:p6" }));
  await expect(page.getByRole("status").filter({ hasText: "Connected" })).toBeVisible();
  await page.locator("[data-terminal]").click();
  await page.keyboard.type("hello pane", { delay: 10 });
  await page.keyboard.press("Enter");
  await expect.poll(() => page.locator("[data-terminal] .xterm-rows").innerText()).toContain("you typed: hello pane");
  await expect(detail.first()).toBeVisible();
});

test("an unknown agent in the URL shows the tree with nothing selected", async ({ page }) => {
  await openFleet(page, "?agent=w99%3Ap9");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByRole("list", { name: "Workspaces" })).toBeVisible();
});

test("the session terminal: beside the tree when no agent is chosen, its own row on a phone", async ({ page }, testInfo) => {
  await openFleet(page);
  const connected = page.getByRole("status").filter({ hasText: "Connected" });
  if (isPhone(testInfo)) {
    await expect(connected).toHaveCount(0);
    await page.getByRole("button", { name: /Session terminal/ }).click();
    await expect(page).toHaveURL(/\/agents\?session=true$/);
    await expect(connected).toBeVisible();
    await expect(page.locator("[data-terminal] .xterm-rows").first()).toBeVisible();
    await page.getByRole("button", { name: "Agents" }).click();
    await expect(page.getByRole("list", { name: "Workspaces" })).toBeVisible();
  } else {
    await expect(connected).toBeVisible();
    await expect(page.getByRole("button", { name: /Session terminal/ })).toHaveAttribute("aria-current", "true");
    await expect(page.locator("[data-terminal] .xterm-rows").first()).toBeVisible();
  }
});

test("old links: /fleet keeps its agent", async ({ page }) => {
  await page.goto("/fleet?agent=w2%3Ap1&view=terminal");
  await expect(page).toHaveURL(/\/agents\?agent=w2(%3A|:)p1&view=terminal$/);
  // /terminal no longer redirects here: it is the plain shell (terminal.spec.ts).
});
