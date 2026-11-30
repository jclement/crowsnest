// Updating from the app (DESIGN.md 16.1), against `crowsnest --demo` with a scripted update
// (CROWSNEST_DEMO_UPDATE, cmd/crowsnest/update_demo.go): GitHub is never asked and no file is
// replaced. The restart is the real one. The demo process stops, hands its login over and execs
// its own binary, so the page really loses its server and finds it again, still signed in, in the
// same process.
import type { Page } from "@playwright/test";
import { expect, expectAccessible, expectNoSidewaysScroll, sameOriginHeaders, test, TEST_LOGIN } from "../support/fixtures";

const BREW = "brew update && brew upgrade --cask crowsnest";

const notice = (page: Page) => page.getByRole("link", { name: "Update available: crowsnest v1.1.0" });
const card = (page: Page) => page.getByRole("region", { name: "Updates", exact: true });

for (const size of [
  { name: "390", width: 390, height: 844 },
  { name: "1440", width: 1440, height: 900 },
]) {
  test.describe(`at ${size.name}`, () => {
    test.use({ appOptions: { demo: true, env: { CROWSNEST_DEMO_UPDATE: "self" } } });

    test("the notice opens the card; Update and restart comes back as the new version", async ({ page, app }, testInfo) => {
      await page.setViewportSize({ width: size.width, height: size.height });
      for (const path of ["/", "/jobs", "/chat", "/settings"]) {
        await page.goto(path);
        await expect(notice(page), path).toBeVisible();
        await expectNoSidewaysScroll(page);
        const box = await notice(page).boundingBox();
        expect(box && box.x >= 0 && box.x + box.width <= size.width, `the notice is on screen on ${path}`).toBe(true);
      }
      await notice(page).click();
      await expect(page).toHaveURL(/\/system#update$/);
      await expect(card(page)).toBeInViewport();
      await expect(card(page).getByRole("link", { name: /Release notes/ })).toHaveAttribute("href", /releases\/tag\/v1\.1\.0$/);
      await card(page).getByRole("button", { name: "Update and restart…" }).click();
      await expect(card(page).getByText(/Running agents keep running in herdr/)).toBeVisible();
      await expectNoSidewaysScroll(page);
      await expectAccessible(page, testInfo, `update card ${size.name}`);
      await page.screenshot({ path: testInfo.outputPath(`update-confirm-${size.name}.png`) });

      await card(page).getByRole("button", { name: "Update and restart", exact: true }).click();
      await expect(card(page).getByText(/Downloading and verifying/)).toBeVisible();
      await expect(card(page).getByText(/Now running v1\.1\.0/)).toBeVisible({ timeout: 30_000 });
      await expect(notice(page)).toHaveCount(0);
      const health = (await (await fetch(`${app.baseURL}/api/v1/health`)).json()) as { data: { version: string } };
      expect(health.data.version).toBe("v1.1.0");
      // One process from start to finish: the harness's child never exited, and it started twice.
      expect(app.log()).toContain("starting the new version in place");
      expect(app.log().match(/"msg":"starting crowsnest"/g)).toHaveLength(2);

      await card(page).getByRole("button", { name: "Reload the page" }).click();
      await expect(card(page).getByText(/No newer release is known/)).toBeVisible();
    });
  });
}

test.describe("with a login from the environment", () => {
  test.use({ appOptions: { demo: true, auth: TEST_LOGIN, env: { CROWSNEST_DEMO_UPDATE: "self" } } });

  test("the restart keeps the password, which is in no environment to inherit", async ({ page, app }) => {
    const signIn = () => page.request.post(`${app.baseURL}/api/v1/auth/login`, { headers: sameOriginHeaders(app), data: TEST_LOGIN });
    expect((await signIn()).ok()).toBe(true);
    expect((await page.request.post(`${app.baseURL}/api/v1/admin/update`, { headers: sameOriginHeaders(app), data: {} })).ok()).toBe(true);
    await expect
      .poll(
        () =>
          fetch(`${app.baseURL}/api/v1/health`)
            .then((response) => response.json() as Promise<{ data?: { version?: string; setup_required?: boolean } }>)
            .then((body) => `${body.data?.version} setup=${body.data?.setup_required}`)
            .catch(() => "no answer"),
        { timeout: 30_000 },
      )
      .toBe("v1.1.0 setup=false");
    // The demo's database is new after a restart, so this is the password itself, not a session.
    expect((await signIn()).ok()).toBe(true);
  });
});

test.describe("a failed update", () => {
  test.use({ appOptions: { demo: true, env: { CROWSNEST_DEMO_UPDATE: "fail" } } });

  test("shows the server's message and leaves the server alone", async ({ page, app }) => {
    await page.goto("/system#update");
    await card(page).getByRole("button", { name: "Update and restart…" }).click();
    await card(page).getByRole("button", { name: "Update and restart", exact: true }).click();
    await expect(card(page).getByRole("alert")).toContainText("nothing was changed");
    expect(app.log().match(/"msg":"starting crowsnest"/g)).toHaveLength(1);
  });
});

test.describe("installed with Homebrew", () => {
  test.use({ appOptions: { demo: true, env: { CROWSNEST_DEMO_UPDATE: "homebrew" } } });

  test("the card has the command and no update button; hiding the notice lasts", async ({ page }) => {
    await page.goto("/");
    await notice(page).click();
    await expect(card(page).getByText(BREW, { exact: true })).toBeVisible();
    await expect(card(page).getByRole("button", { name: `Copy ${BREW}` })).toBeVisible();
    await expect(card(page).getByRole("button", { name: /Update and restart/ })).toHaveCount(0);
    await card(page).getByRole("button", { name: "Hide the header notice for v1.1.0" }).click();
    await expect(notice(page)).toHaveCount(0);
    await page.reload();
    await expect(card(page).getByText(BREW, { exact: true })).toBeVisible();
    await expect(notice(page)).toHaveCount(0);
  });
});

test.describe("in a container", () => {
  test.use({ appOptions: { demo: true, env: { CROWSNEST_DEMO_UPDATE: "container" } } });

  test("the card says to pull the image and has no button", async ({ page }) => {
    await page.goto("/system");
    await expect(card(page).getByText(/pull the new image/)).toBeVisible();
    await expect(card(page).getByRole("button", { name: /Update and restart|Check now/ })).toHaveCount(0);
    await expect(notice(page)).toHaveCount(0);
  });
});

test.describe("checking on demand", () => {
  test.use({ appOptions: { demo: true, env: { CROWSNEST_DEMO_UPDATE: "check" } } });

  test("Check for updates in the palette finds a release and shows the notice", async ({ page }) => {
    await page.goto("/jobs");
    await page.getByRole("button", { name: /Search or run/ }).click();
    await page.getByRole("combobox", { name: "Search or run a command" }).fill("check for updates");
    await page.getByRole("option", { name: /Check for updates/ }).click();
    await expect(page).toHaveURL(/\/system#update$/);
    await expect(notice(page)).toBeVisible();
    await expect(card(page).getByRole("button", { name: "Update and restart…" })).toBeVisible();
  });
});

test("plain --demo has no notice and no card", async ({ page }) => {
  await page.goto("/system");
  await expect(page.getByRole("heading", { name: "System", level: 1 })).toBeVisible();
  await expect(page.getByText("Verdict").or(page.getByText(/Checked .* The same list/))).toBeVisible();
  await expect(card(page)).toHaveCount(0);
  await expect(page.getByRole("link", { name: /Update available/ })).toHaveCount(0);
});
