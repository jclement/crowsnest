// Old Agents links (DESIGN.md 12.12) against `crowsnest --demo`. The Space tree on Projects is the
// session now, so /agents?agent=<pane> opens the page of the Space the pane is in, on its tab
// (a job's page, a project's, Home, or the Space's own), and &view=terminal|conversation picks
// Screen or Chat; plain /agents opens Projects; /agents?session=true is still herdr's own TUI; and
// the older /fleet links land on /agents and so on the same page.
//
// Demo fleet (internal/herdr/fake/demo.go, names in internal/demostory): w1 Home (the
// orchestrator); one workspace per project (w2 "Crowsnest" …): w2 has job-1 in w2:p1 with a
// transcript and a shell in tab "shell" w2:p6; w4 "mobile" has the hand-started Codex agent
// "linter" in w4:p3; w6 "handbook" has job-5 at a terminal dialog in w6:p1.
import { expect, test } from "../support/fixtures";

test("plain /agents opens Projects, the Space tree", async ({ page }) => {
  await page.goto("/agents");
  await expect(page).toHaveURL(/\/projects$/);
  await expect(page.getByRole("list", { name: "Projects" })).toBeVisible();
});

test("an agent's link opens its job's page on its tab: Chat, or Screen with view=terminal", async ({ page }) => {
  await page.goto("/agents?agent=w2%3Ap1");
  await expect(page).toHaveURL(/\/jobs\?job=j_1&tab=/);
  const job = page.getByRole("article", { name: /Add retry back-off/ });
  // The webhook builder (job-1) has a transcript, so it opens on Chat.
  await expect(job.getByRole("tab", { name: "Chat" })).toHaveAttribute("aria-selected", "true");
  await expect(job.getByRole("list", { name: "Conversation" })).toBeVisible();

  await page.goto("/agents?agent=w2%3Ap1&view=terminal");
  await expect(page).toHaveURL(/\/jobs\?job=j_1&tab=.*view=screen/);
  await expect(page.getByRole("tab", { name: "Screen" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("status").filter({ hasText: "Connected" })).toBeVisible();
});

test("an agent at a dialog opens with the dialog's card; one with no transcript on Screen", async ({ page }) => {
  await page.goto("/agents?agent=w6%3Ap1");
  await expect(page.getByLabel("Dialog from job-5")).toBeVisible();
  // A Codex agent crowsnest did not start has no transcript: Screen.
  await page.goto("/agents?agent=w4%3Ap3");
  await expect(page).toHaveURL(/\/projects\/mobile\?tab=/);
  await expect(page.getByRole("tab", { name: "Screen" })).toHaveAttribute("aria-selected", "true");
});

test("a plain shell pane opens its tab as a terminal", async ({ page }) => {
  await page.goto("/agents?agent=w2%3Ap6");
  await expect(page).toHaveURL(/\/projects\/crowsnest\?tab=/);
  await expect(page.getByRole("status").filter({ hasText: "Connected" })).toBeVisible();
  await page.locator("[data-terminal]").click();
  await page.keyboard.type("hello pane", { delay: 10 });
  await page.keyboard.press("Enter");
  await expect.poll(() => page.locator("[data-terminal] .xterm-rows").innerText()).toContain("you typed: hello pane");
});

test("an unknown agent in the URL opens Projects", async ({ page }) => {
  await page.goto("/agents?agent=w99%3Ap9");
  await expect(page).toHaveURL(/\/projects$/);
});

test("the session terminal is still herdr's own TUI", async ({ page }) => {
  await page.goto("/agents?session=true");
  await expect(page.getByRole("status").filter({ hasText: "Connected" }).first()).toBeVisible();
  await expect(page.locator("[data-terminal] .xterm-rows").first()).toBeVisible();
});

test("old links: /fleet keeps its agent", async ({ page }) => {
  await page.goto("/fleet?agent=w2%3Ap1&view=terminal");
  await expect(page).toHaveURL(/\/jobs\?job=j_1&tab=.*view=screen/);
});
