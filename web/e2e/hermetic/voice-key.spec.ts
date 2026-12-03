// Settings → Voice's ElevenLabs key (DESIGN.md 13.6), end to end against `crowsnest --demo` and
// the fake ElevenLabs, with no key at start: a key the fake refuses is not kept, the fake's key
// turns talk mode on without a restart (the voice settings appear, and the fake was asked with
// that key), the key never comes back from the server or stays in the page, and Remove turns
// talk mode off. A demo instance takes a key only while it talks to a local fake, as here.
import { spawn, type ChildProcess } from "node:child_process";
import { expect, test as base } from "../support/fixtures";
import { freePort } from "../support/instance";

/** The fake's key: not a secret, it only opens the fake. */
const FAKE_KEY = "sk_fake_e2e_key_from_settings";

const test = base.extend<{ fakeURL: string }>({
  fakeURL: async ({}, use) => {
    const port = await freePort();
    const child: ChildProcess = spawn(process.execPath, ["e2e/support/fake-elevenlabs.mjs"], {
      env: { ...process.env, FAKE_ELEVENLABS_PORT: String(port), FAKE_ELEVENLABS_KEY: FAKE_KEY },
      stdio: "ignore",
    });
    const url = `http://127.0.0.1:${port}`;
    for (let i = 0; i < 100; i++) {
      if (await fetch(`${url}/health`).then((r) => r.ok, () => false)) break;
      await new Promise((r) => setTimeout(r, 50));
    }
    await use(url);
    child.kill();
  },
  // No ELEVENLABS_API_KEY: talk mode starts off, and the key comes from Settings.
  appOptions: async ({ fakeURL }, use) => use({ demo: true, env: { CROWSNEST_ELEVENLABS_URL: fakeURL } }),
});

test.skip(({ isMobile, browserName }) => isMobile && browserName === "webkit", "one phone engine is enough for a form");

test("a key pasted in Settings turns talk mode on and off without a restart, and never comes back", async ({ page, fakeURL }) => {
  await page.goto("/settings#voice");
  const voice = page.getByRole("region", { name: "Voice", exact: true });
  const state = voice.getByTestId("voice-key-state");
  await expect(state).toContainText("Talk mode is off");
  const field = voice.getByLabel("API key");

  // A key the fake refuses: an error, nothing kept, the field emptied.
  await field.fill("sk_wrong_key_0123456789abcdef");
  await voice.getByRole("button", { name: "Test and save" }).click();
  await expect(voice.getByRole("alert")).toContainText("ElevenLabs refused that key");
  await expect(state).toContainText("Talk mode is off");
  await expect(field).toHaveValue("");

  // The fake's key: talk mode on at once, the voice settings with the fake's voices below.
  await field.fill(FAKE_KEY);
  await voice.getByRole("button", { name: "Test and save" }).click();
  await expect(state).toContainText("Talk mode is on, with the key set here");
  await expect(voice.getByLabel("Replace the key")).toHaveValue("");
  await expect(voice.getByRole("button", { name: "Remove" })).toBeVisible();
  await expect(voice.getByRole("button", { name: /Preview/ })).toBeVisible();
  // The fake saw the refused key, then the right one: both tests were real calls, and every call
  // since uses the key set here.
  const requests = (await (await page.request.get(`${fakeURL}/__requests`)).json()) as { path: string; keyOk: boolean }[];
  expect(requests[0]).toMatchObject({ keyOk: false });
  expect(requests[0]?.path).toContain("/v2/voices");
  expect(requests.slice(1).length).toBeGreaterThan(0);
  expect(requests.slice(1).every((request) => request.keyOk)).toBe(true);

  // Never returned: not by the status route, the settings or /me, and not left in the page.
  for (const path of ["/api/v1/voice/key", "/api/v1/voice/settings", "/api/v1/auth/me"]) {
    const body = await (await page.request.get(path)).text();
    expect(body, path).not.toContain(FAKE_KEY);
  }
  expect(await page.content()).not.toContain(FAKE_KEY);

  // Remove: off again, the voice settings gone.
  await voice.getByRole("button", { name: "Remove" }).click();
  await expect(state).toContainText("Talk mode is off");
  await expect(voice.getByRole("button", { name: /Preview/ })).toHaveCount(0);
});
