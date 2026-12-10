// What every view owes a phone and every user (DESIGN.md 12, house style), against `crowsnest
// --demo`: at 375 px no sideways scroll, every tap target at least 44 px, and the bottom nav never
// covering the composer or the last row of a list; the theme toggle cycles system → light → dark
// and a reload never flashes the wrong theme; the offline banner when the server dies and its
// recovery when it returns; and axe finds no serious or critical violation on any view, in
// either theme.
import type { Page } from "@playwright/test";
import { expect, expectAccessible, expectNoSidewaysScroll, isPhone, smallTapTargets, test, TEST_LOGIN } from "../support/fixtures";

/** Every view, with something selected where the view has a detail, and what proves it loaded. */
const views = [
  { name: "projects", path: "/projects", ready: (page: Page) => page.getByRole("list", { name: "Projects" }) },
  { name: "jobs", path: "/jobs", ready: (page: Page) => page.getByRole("region", { name: "Needs you or stuck" }) },
  { name: "job", path: "/jobs?job=j_3", ready: (page: Page) => page.getByRole("heading", { name: "Migrate the settings page to the new form kit" }) },
  { name: "chat", path: "/chat", ready: (page: Page) => page.getByRole("list", { name: "Conversation" }) },
  { name: "inbox", path: "/inbox", ready: (page: Page) => page.getByRole("list", { name: "Needs you" }) },
  { name: "question", path: "/inbox?q=q_1", ready: (page: Page) => page.getByRole("region", { name: "Diff of internal/fleet/cache.go" }) },
  { name: "dialog", path: "/inbox?q=dialog%3Aw6%3Ap1", ready: (page: Page) => page.getByLabel("Dialog from j_5") },
  { name: "home", path: "/home", ready: (page: Page) => page.getByRole("article", { name: "Home" }).getByRole("tab", { name: /^Orchestrator/ }) },
  { name: "agent", path: "/agents?agent=w2%3Ap1", ready: (page: Page) => page.getByRole("tab", { name: "Chat" }) },
  { name: "pages", path: "/pages", ready: (page: Page) => page.getByRole("list", { name: "Pages" }) },
  { name: "terminal", path: "/agents?session=true", ready: (page: Page) => page.getByRole("status").filter({ hasText: "Connected" }) },
] as const;

async function open(page: Page, path: string, ready: (page: Page) => ReturnType<Page["getByRole"]>) {
  await page.goto(path);
  await expect(ready(page).first()).toBeVisible({ timeout: 15_000 });
  await page.evaluate(() => document.fonts.ready);
}

test.describe("at 375 px", () => {
  test.skip(({ isMobile }) => !isMobile, "the phone layout");

  for (const view of views) {
    test(`${view.name}: no sideways scroll and 44 px tap targets`, async ({ page }) => {
      await open(page, view.path, view.ready);
      await expectNoSidewaysScroll(page);
      expect(await smallTapTargets(page)).toEqual([]);
    });
  }

  for (const view of views.filter((candidate) => ["projects", "jobs", "inbox", "home", "pages"].includes(candidate.name))) {
    test(`${view.name}: the bottom nav never covers the last row`, async ({ page }) => {
      await open(page, view.path, view.ready);
      const nav = page.getByRole("navigation", { name: "Views" }).last();
      // Live rows still arrive just after the start (the demo makes its diff worktrees in the
      // background: the fleet goes from 9 workspaces to 14), and one that lands between the scroll
      // and the measurement is a new last row nobody has scrolled to. So the two are one step,
      // tried again; a nav that really covers the last row fails every time.
      await expect(async () => {
        const navTop = (await nav.boundingBox())?.y ?? 0;
        // Scroll the page to its end, as a reader reaching the last row does.
        await page.locator("main").evaluate((main) => (main.scrollTop = main.scrollHeight));
        const last = page.locator("main li").last();
        await last.scrollIntoViewIfNeeded();
        const box = await last.boundingBox();
        expect(box, "a last row").not.toBeNull();
        expect((box?.y ?? 0) + (box?.height ?? 0)).toBeLessThanOrEqual(navTop + 0.5);
      }).toPass({ timeout: 10_000 });
    });
  }

  // R11 Opus N-B1: an absolutely positioned screen-reader span inside a scroll container with no
  // positioned ancestor ran off the bottom of the document, so the frame itself scrolled away
  // (382 px on Now, 2,069 on Jobs, 9,254 on Settings) and left a blank screen. Only the view's own
  // scroll container may move.
  for (const path of ["/", "/jobs", "/settings", "/inbox", "/projects", "/projects/website", "/help", "/home", "/jobs?job=j_18"]) {
    test(`${path}: scrolling past the end never scrolls the app's frame`, async ({ page, browserName }) => {
      await page.goto(path);
      await expect(page.locator("main")).toBeVisible();
      await page.waitForTimeout(800);
      await page.evaluate(() => {
        for (const el of document.querySelectorAll("main, main *")) {
          if (el.scrollHeight > el.clientHeight) el.scrollTop = el.scrollHeight;
        }
        window.scrollTo(0, 100_000);
      });
      if (browserName === "chromium") {
        // A real finger: two swipes up past the end (WebKit has no synthetic touch scroll).
        const cdp = await page.context().newCDPSession(page);
        for (let i = 0; i < 2; i++) {
          await cdp.send("Input.synthesizeScrollGesture", { x: 180, y: 600, yDistance: -1500, speed: 4000, gestureSourceType: "touch" });
        }
      }
      await page.waitForTimeout(200);
      expect(await page.evaluate(() => [window.scrollY, document.documentElement.scrollTop, document.body.scrollTop])).toEqual([0, 0, 0]);
      expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThanOrEqual(await page.evaluate(() => window.innerHeight));
    });
  }

  test("chat: the bottom nav never covers the composer", async ({ page }) => {
    await open(page, "/chat", views.find((view) => view.name === "chat")!.ready);
    const nav = page.getByRole("navigation", { name: "Views" }).last();
    const composer = page.getByRole("textbox", { name: "Message to the orchestrator" });
    for (const where of ["top", "bottom"] as const) {
      await page.locator("main").evaluate((main, end) => (main.scrollTop = end === "top" ? 0 : main.scrollHeight), where);
      const navBox = await nav.boundingBox();
      const box = await composer.boundingBox();
      expect(box && navBox && box.y + box.height <= navBox.y + 0.5, `composer clear of the nav at the ${where}`).toBe(true);
      await expect(composer).toBeInViewport();
    }
  });
});

test("the theme toggle cycles system → light → dark, and a reload never flashes", async ({ page }, testInfo) => {
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto("/jobs");
  const html = page.locator("html");
  const toggle = page.getByRole("button", { name: /theme$/ });
  if (isPhone(testInfo)) {
    // Below sm the header gives the toggle's room to New job and the machine name (R10 F-F3);
    // the mode is in Settings → Appearance and the palette. From sm up the toggle is there.
    await expect(page.getByRole("banner").getByRole("button", { name: "Give a job" })).toBeVisible();
    await expect(toggle).toBeHidden();
    await page.setViewportSize({ width: 700, height: 812 });
  }
  await expect(toggle).toHaveAccessibleName("System theme");
  await expect(html).toHaveClass(/\bdark\b/); // system, and the OS is dark
  await toggle.click();
  await expect(toggle).toHaveAccessibleName("Light theme");
  await expect(html).not.toHaveClass(/\bdark\b/);
  await toggle.click();
  await expect(toggle).toHaveAccessibleName("Dark theme");
  await expect(html).toHaveClass(/\bdark\b/);

  // Record the theme at the first paint of the reload, before React has run: it must already
  // be dark (public/theme-init.js runs blocking in <head>).
  await page.addInitScript(() => {
    const seen: boolean[] = [];
    (window as unknown as { themeSeen: boolean[] }).themeSeen = seen;
    const record = () => seen.push(document.documentElement.classList.contains("dark"));
    requestAnimationFrame(record);
    document.addEventListener("DOMContentLoaded", record);
  });
  await page.emulateMedia({ colorScheme: "light" });
  await page.reload();
  await expect(page.getByRole("region", { name: "Needs you or stuck" })).toBeVisible();
  const seen = await page.evaluate(() => (window as unknown as { themeSeen: boolean[] }).themeSeen);
  expect(seen.length).toBeGreaterThan(0);
  expect(seen.every(Boolean), `dark at every early frame: ${seen}`).toBe(true);

  // Back to system: follows the OS, now light.
  await toggle.click();
  await expect(toggle).toHaveAccessibleName("System theme");
  await expect(html).not.toHaveClass(/\bdark\b/);
  await page.emulateMedia({ colorScheme: "dark" });
  await expect(html).toHaveClass(/\bdark\b/);
});

test("the offline banner shows when the server dies, and goes when it returns", async ({ page, app }) => {
  test.slow();
  await page.goto("/jobs");
  await expect(page.getByRole("status").filter({ hasText: "Live" })).toBeAttached();
  await app.kill();
  const banner = page.getByRole("status").filter({ hasText: /^Connection lost\./ });
  await expect(banner).toBeVisible({ timeout: 15_000 });
  await expect(banner.getByRole("button", { name: "Retry now" })).toBeVisible();
  await expect(page.getByRole("status").filter({ hasText: "Offline" })).toBeAttached();
  await app.start();
  // Retry if the banner is still up; the client may already have reconnected by itself (a quick
  // restart), and a click with no timeout would then wait for the gone button until the test ends.
  await banner.getByRole("button", { name: "Retry now" }).click({ timeout: 5_000 }).catch(() => {});
  await expect(banner).toHaveCount(0, { timeout: 40_000 });
  await expect(page.getByRole("status").filter({ hasText: "Live" })).toBeAttached();
  // And the data is live again: the restarted demo's board loads.
  await expect(page.getByRole("region", { name: "Needs you or stuck" })).toBeVisible();
});

// The way the server is restarted in development (`mise run dev`, again and again): every restart,
// quick or not, under the same page, ends with the page live again, without touching it.
test("the page comes back by itself after every one of several restarts", async ({ page, app }) => {
  test.slow();
  await page.goto("/jobs");
  const live = page.getByRole("status").filter({ hasText: "Live" });
  const banner = page.getByRole("status").filter({ hasText: /^Connection lost\./ });
  await expect(live).toBeAttached();
  for (const pause of [0, 300, 1_500, 0, 3_000]) {
    await app.kill();
    await expect(banner).toBeVisible({ timeout: 15_000 });
    await page.waitForTimeout(pause);
    await app.start();
    await expect(banner).toHaveCount(0, { timeout: 45_000 });
    await expect(live).toBeAttached();
  }
});

test.describe("accessibility", () => {
  for (const theme of ["light", "dark"] as const) {
    for (const view of views) {
      test(`${view.name} (${theme}): no serious or critical axe violations`, async ({ page }, testInfo) => {
        test.skip(theme === "dark" && isPhone(testInfo), "dark is checked once, on desktop: colour contrast does not depend on the width");
        await page.addInitScript((value) => localStorage.setItem("crowsnest-theme", value), theme);
        await open(page, view.path, view.ready);
        await expectAccessible(page, testInfo, `${view.name}-${theme}`);
      });
    }
  }
});

test.describe("the login page", () => {
  test.use({ appOptions: { demo: true, auth: TEST_LOGIN } });
  test("has no sideways scroll, 44 px targets on a phone, and no serious axe violations", async ({ page }, testInfo) => {
    await page.goto("/login");
    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
    await expectNoSidewaysScroll(page);
    if (isPhone(testInfo)) expect(await smallTapTargets(page)).toEqual([]);
    await expectAccessible(page, testInfo, "login");
  });
});

// The frame never slides away (Jeff, v0.2.0: the whole app scrolled up and left a blank band under
// it). Two causes were patched one at a time before (R10 F-B1, R11 N-B1); this proves the class.
// Inside the frame: something far below the fold, scrolled into view and focused, moves the view
// and never the document. Outside it (a portal, a measuring element appended to <body>): the
// document may become scrollable, and with a mouse it is put straight back.
for (const view of [views[0], views[1], views[3], views[7]]) {
  test(`${view.name}: nothing can scroll the app's frame away`, async ({ page }, testInfo) => {
    await open(page, view.path, view.ready);
    await page.evaluate(() => {
      const inside = document.createElement("button");
      inside.textContent = "far below";
      inside.style.cssText = "position:absolute;top:4000px;left:0;height:40px";
      document.getElementById("main")!.appendChild(inside);
      inside.scrollIntoView();
      inside.focus();
    });
    const within = await page.evaluate(() => ({
      scrolled: document.scrollingElement!.scrollTop,
      header: document.querySelector("header")!.getBoundingClientRect().top,
    }));
    expect(within).toEqual({ scrolled: 0, header: 0 });
    if (isPhone(testInfo)) return; // on a phone the document is left to the browser (the keyboard)

    await page.evaluate(() => {
      const outside = document.createElement("button");
      outside.textContent = "outside the frame";
      outside.style.cssText = "position:absolute;top:3000px;left:0;height:40px";
      document.body.appendChild(outside);
      outside.scrollIntoView();
      outside.focus();
    });
    await expect.poll(() => page.evaluate(() => document.scrollingElement!.scrollTop)).toBe(0);
    expect(await page.locator("header").first().evaluate((header) => header.getBoundingClientRect().top)).toBe(0);
  });
}
