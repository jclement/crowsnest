// Talk mode end to end against `crowsnest --demo` and a fake ElevenLabs, with the browser's fake
// microphone:
//
// - The mic in the Chat composer (no switch first): hold → transcribed → sent under the voice
//   header; the demo orchestrator's reply carries a SAY line (it always does now), shown as the
//   caption; with speak mode on (the header switch, on every view) the browser fetches its
//   speech and plays it; with it off nothing is synthesised; a reply's play button speaks it on
//   demand.
// - Hold Space, driven with real key events (Playwright keyboard.down/up): holds of 3 s and 30 s
//   from the page, from a focused button and with auto-repeat; a quick tap that must not lock the
//   mic on or send; in the composer a tap types, a hold talks and takes its space back, and
//   Option/Ctrl+Space talks at once; blur mid-hold.
//   These are the cases that were broken (see the voice-fix report); they run in Chromium and
//   in WebKit.
// - The orchestrator's chord (Option+Space, Ctrl+Space off a Mac) from views that are not Chat: the
//   message arrives in its conversation; nothing is typed in a text field or a terminal; a change
//   of view keeps it; Chat on a lead keeps its own target; 390 px; nothing without voice.
// - The Voice sheet: the account's voices, a preview, and a saved voice and speed used for the
//   next reply.
// - Two pages of one browser: a SAY line is spoken by exactly one, with Web Locks and without.
// - Chat at 375 and 1440 px with the mic recording, photographed.
//
// Each test starts its own fake ElevenLabs on a free port and a demo instance pointed at it, so
// no real ElevenLabs call is ever made. `mise run e2e:voice` runs this file alone.
import { spawn, type ChildProcess } from "node:child_process";
import type { Page } from "@playwright/test";
import { expect, expectNoSidewaysScroll, sameOriginHeaders, test as base, waitForOrchestratorSettled } from "../support/fixtures";
import { freePort, type Instance } from "../support/instance";
import { shotPath } from "../support/shots";

/** The fake's key: not a secret, it only opens the fake. */
const FAKE_KEY = "sk_fake_e2e_key";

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
  appOptions: async ({ fakeURL }, use) => use({ demo: true, env: { ELEVENLABS_API_KEY: FAKE_KEY, CROWSNEST_ELEVENLABS_URL: fakeURL } }),
});

test.use({
  permissions: ["microphone"],
  // Chromium switches. WebKit on macOS ignores unknown arguments, but on Linux (CI) it refuses to
  // start with "Unknown option", which failed every WebKit test in this file there.
  launchOptions: async ({ browserName }, use) =>
    use(browserName === "chromium" ? { args: ["--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream", "--autoplay-policy=user-gesture-required"] } : {}),
});
// The fake microphone is a Chromium switch; WebKit (Playwright's build) has a mock capture device
// of its own. Mobile Chromium adds nothing here, so only desktop Chromium and WebKit run.
test.skip(({ browserName, isMobile }) => browserName === "chromium" && isMobile, "desktop Chromium covers Chromium");
const chromiumOnly = (browserName: string) => test.skip(browserName !== "chromium", "this flow uses Chromium's fake microphone and audio checks");

interface FakeRequest {
  method: string;
  path: string;
  keyOk: boolean;
  keyPresent: boolean;
  fileType?: string;
  fileBytes?: number;
  model?: string;
  json?: { text?: string; model_id?: string; voice_settings?: { speed?: number } } | null;
}

async function fakeRequests(page: Page, fakeURL: string): Promise<FakeRequest[]> {
  const response = await page.request.get(`${fakeURL}/__requests`);
  return (await response.json()) as FakeRequest[];
}

async function openChat(page: Page) {
  await page.goto("/chat");
  await expect(page.getByRole("list", { name: "Conversation" })).toBeVisible();
  await expect(page.getByTestId("chat-state")).toHaveText("Idle", { timeout: 15_000 });
  await waitForOrchestratorSettled(page);
}

/** Holds the push-to-talk button for ms with the mouse, as a person would. */
/** Holds the mic button for ms with the mouse, as a person would. */
async function holdToTalk(page: Page, ms: number) {
  const button = page.getByTestId("mic-button");
  const box = await button.boundingBox();
  if (!box) throw new Error("no mic button");
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  await expect(button).toHaveAttribute("data-phase", "recording");
  await expect(page.getByTestId("recording-elapsed")).toBeVisible();
  await page.waitForTimeout(ms);
  await page.mouse.up();
}

/** Counts this page's speech-to-text uploads. */
function countUploads(page: Page): () => number {
  let uploads = 0;
  page.on("request", (request) => {
    if (new URL(request.url()).pathname.endsWith("/api/v1/voice/stt")) uploads++;
  });
  return () => uploads;
}

/** Holds Space for ms with real key events, sending auto-repeat keydowns every 100 ms if asked. */
async function holdSpace(page: Page, ms: number, repeat: boolean) {
  await page.keyboard.down("Space");
  await expect(page.getByTestId("mic-button")).toHaveAttribute("data-phase", "recording");
  const end = Date.now() + ms;
  while (Date.now() < end) {
    await page.waitForTimeout(100);
    if (repeat) await page.keyboard.down("Space"); // Playwright marks a second down as a repeat
  }
  await page.keyboard.up("Space");
}

// Where the page is scrolled to, and how many messages the conversation holds. The conversation
// follows new messages down by itself and the demo's agents keep talking, so its scrollTop may
// only be compared when no message arrived meanwhile: comparing it always failed about one run in
// three on a loaded machine without Space having scrolled anything.
const pageScroll = (page: Page) =>
  page.evaluate(() => {
    const list = document.querySelector("[data-scroll-container]");
    return { window: window.scrollY, main: document.querySelector("main")?.scrollTop ?? 0, conversation: list?.scrollTop ?? 0, messages: list?.querySelectorAll("article").length ?? 0 };
  });
type Scroll = Awaited<ReturnType<typeof pageScroll>>;
/** Space must not have scrolled anything: the window, main, or (when nothing new arrived) the conversation. */
function expectNotScrolled(before: Scroll, after: Scroll) {
  expect({ window: after.window, main: after.main }).toEqual({ window: before.window, main: before.main });
  if (after.messages === before.messages) expect(after.conversation).toBe(before.conversation);
}

// ---- The flow ----------------------------------------------------------------------------

test("mic → transcribed → sent; with speak mode on the SAY reply is fetched and played", async ({ page, fakeURL, browserName }) => {
  chromiumOnly(browserName);
  await page.setViewportSize({ width: 1440, height: 900 });
  await openChat(page);
  const me = await (await page.request.get("/api/v1/auth/me")).json();
  expect(me.data.features.voice).toBe(true);

  // Speak mode is the header's switch, on every view; it is the gesture that unlocks audio.
  const toggle = page.getByTestId("speak-toggle");
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-pressed", "true");
  // Speaking is per agent, off by default: the orchestrator's own switch in its Chat header.
  const own = page.getByTestId("agent-speak-toggle");
  await expect(own).toHaveAttribute("aria-pressed", "false");
  await own.click();
  await expect(own).toHaveAttribute("aria-pressed", "true");

  // The mic is in the composer without any switch, with the Space hint beside it.
  await expect(page.getByTestId("space-hint")).toContainText("Hold Space to talk");
  const upload = page.waitForResponse((response) => new URL(response.url()).pathname.endsWith("/api/v1/voice/stt"));
  await holdToTalk(page, 1200);
  const stt = await upload;
  expect(stt.status()).toBe(200);
  expect(stt.request().headers()["content-type"]).toMatch(/^audio\/webm/);

  // The transcript is shown with Cancel for 1.5 s, then sent with the voice flag.
  await expect(page.getByTestId("voice-transcript")).toHaveText("what is the status");
  const prompt = await page.waitForRequest((request) => request.url().endsWith("/api/v1/agents/orchestrator/prompt"), { timeout: 5_000 });
  expect(prompt.postDataJSON()).toEqual({ text: "what is the status", voice: true });
  const conversation = page.getByRole("list", { name: "Conversation" });
  await expect(conversation.getByText("what is the status", { exact: true })).toBeVisible();

  // The demo orchestrator's reply has a SAY line; the server makes it a `say` event and this
  // browser, with speak mode on, fetches its speech.
  const tts = await page.waitForResponse((response) => response.url().includes("/api/v1/voice/tts?text_id=t_"), { timeout: 20_000 });
  expect(tts.status()).toBe(200);
  expect(tts.headers()["content-type"]).toBe("audio/wav");
  const textId = new URL(tts.url()).searchParams.get("text_id");
  const caption = page.getByTestId("spoken-caption").last();
  await expect(caption).toBeVisible();
  await expect(page.getByRole("article", { name: "Reply" }).last()).not.toContainText("SAY:");
  const audio = page.locator('audio[data-testid="speech-audio"]');
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.currentSrc)).toContain(`text_id=${textId}`);
  await expect
    .poll(() => audio.evaluate((element: HTMLAudioElement) => ({ played: element.played.length > 0, error: element.error?.code ?? 0 })), { timeout: 10_000 })
    .toEqual({ played: true, error: 0 });

  // Upstream: the key was sent on every call, the recording went as webm with scribe_v3, the TTS
  // text is the SAY sentence, on the fast model.
  const upstream = await fakeRequests(page, fakeURL);
  expect(upstream.every((request) => request.keyOk)).toBe(true);
  const sttCall = upstream.find((request) => request.path === "/v1/speech-to-text");
  expect(sttCall?.fileType).toMatch(/^audio\/webm/);
  expect(sttCall?.model).toBe("scribe_v3");
  expect(sttCall?.fileBytes).toBeGreaterThan(1000);
  const ttsCall = upstream.find((request) => request.path?.startsWith("/v1/text-to-speech/"));
  expect(ttsCall?.json?.text).toBe((await caption.textContent())?.trim());
  expect(ttsCall?.json?.model_id).toBe("eleven_flash_v2_5");
  expect(ttsCall?.path).toContain("output_format=mp3_44100_64");
  expect(JSON.stringify(me)).not.toContain(FAKE_KEY);
});

test("speak mode off: replies are captioned and nothing is synthesised; the play button speaks one on demand", async ({ page, fakeURL, browserName }) => {
  chromiumOnly(browserName);
  await page.setViewportSize({ width: 1440, height: 900 });
  await openChat(page);
  await holdToTalk(page, 900);
  await page.getByRole("button", { name: "Send now" }).click();
  // Every reply carries a SAY caption, the new one too (the demo's reply echoes the prompt). How
  // many replies there are depends on what else the demo orchestrator was given at start-up.
  const replies = page.getByRole("article", { name: "Reply" });
  const answer = replies.filter({ hasText: "what is the status" }).last();
  await expect(answer.getByTestId("spoken-caption")).toBeVisible({ timeout: 20_000 });
  await expect(page.getByTestId("spoken-caption")).toHaveCount(await replies.count());
  await page.waitForTimeout(1_000);
  let upstream = await fakeRequests(page, fakeURL);
  expect(upstream.filter((request) => request.path?.startsWith("/v1/text-to-speech/"))).toHaveLength(0);

  // Play one reply on demand, speak mode still off.
  const tts = page.waitForResponse((response) => response.url().includes("/api/v1/voice/tts?text_id=t_"));
  await page.getByRole("button", { name: "Play this reply aloud" }).first().click();
  expect((await tts).status()).toBe(200);
  await expect(page.getByTestId("player-bar")).toBeVisible();
  // A replay names who is speaking, as a live line does.
  await expect(page.getByTestId("speaker")).toHaveText(/orchestrator/i);
  upstream = await fakeRequests(page, fakeURL);
  expect(upstream.filter((request) => request.path?.startsWith("/v1/text-to-speech/"))).toHaveLength(1);
  await expect(page.getByTestId("speak-toggle")).toHaveAttribute("aria-pressed", "false");
});

test("speak mode is remembered and works from another view", async ({ page, browserName }) => {
  chromiumOnly(browserName);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/");
  await page.getByTestId("speak-toggle").click();
  await page.reload();
  await expect(page.getByTestId("speak-toggle")).toHaveAttribute("aria-pressed", "true");
  // The switch is in the header of every view, not only Chat.
  for (const path of ["/inbox", "/agents", "/chat"]) {
    await page.goto(path);
    await expect(page.getByTestId("speak-toggle")).toHaveAttribute("aria-pressed", "true");
  }
});

test("the browser cannot make crowsnest speak arbitrary text", async ({ page }) => {
  await page.goto("/chat");
  expect((await page.request.get("/api/v1/voice/tts?text_id=t_000000000000000000000000")).status()).toBe(404);
  expect((await page.request.get("/api/v1/voice/tts?text=hello")).status()).toBe(400);
});

test("Cancel during the review sends nothing", async ({ page, browserName }) => {
  chromiumOnly(browserName);
  await page.setViewportSize({ width: 1440, height: 900 });
  await openChat(page);
  let prompts = 0;
  page.on("request", (request) => {
    if (request.url().endsWith("/prompt")) prompts++;
  });
  await holdToTalk(page, 800);
  await expect(page.getByTestId("voice-transcript")).toBeVisible();
  await page.getByRole("button", { name: "Cancel" }).click();
  await page.waitForTimeout(2_000);
  expect(prompts).toBe(0);
});

// ---- One browser, several pages ------------------------------------------------------------------

test.describe("two pages of one browser", () => {
  /** The text ids this page fetched speech for, in order. */
  function speechFetches(page: Page): string[] {
    const fetched: string[] = [];
    page.on("request", (request) => {
      const url = new URL(request.url());
      if (url.pathname === "/api/v1/voice/tts") fetched.push(url.searchParams.get("text_id") ?? "");
    });
    return fetched;
  }

  /** Gives the orchestrator one prompt and waits until every page shows the reply to it. */
  async function promptOnce(pages: Page[], app: Instance, text: string) {
    const replies = (page: Page) => page.getByRole("article", { name: "Reply" });
    const before = await Promise.all(pages.map((page) => replies(page).count()));
    const sent = await pages[0]!.request.post("/api/v1/agents/orchestrator/prompt", { headers: sameOriginHeaders(app), data: { text } });
    expect(sent.ok()).toBe(true);
    for (const [index, page] of pages.entries()) await expect(replies(page)).toHaveCount((before[index] ?? 0) + 1, { timeout: 20_000 });
  }

  /** Two pages in one context (so one localStorage), both hearing the orchestrator. */
  async function openTwo(page: Page): Promise<[Page, Page]> {
    await page.context().addInitScript(() => {
      localStorage.setItem("crowsnest-speak-mode", "on");
      localStorage.setItem("crowsnest-speak-agents", JSON.stringify({ orchestrator: true }));
    });
    const second = await page.context().newPage();
    for (const each of [page, second]) await each.setViewportSize({ width: 1440, height: 900 });
    await openChat(page);
    await openChat(second);
    return [page, second];
  }

  /** Long enough for every page to have spoken a line, had it been going to. */
  const everyoneHadTheirTurn = (page: Page) => page.waitForTimeout(2_000);

  for (const [name, withLocks] of [
    ["with Web Locks", true],
    ["over a BroadcastChannel, without Web Locks (plain http)", false],
  ] as const) {
    test(`a SAY line is spoken by exactly one of them, ${name}`, async ({ page, app }) => {
      if (!withLocks) await page.context().addInitScript(() => Object.defineProperty(Navigator.prototype, "locks", { get: () => undefined }));
      const pages = await openTwo(page);
      expect(await Promise.all(pages.map((each) => each.evaluate(() => !!navigator.locks)))).toEqual([withLocks, withLocks]);
      const fetched = pages.map(speechFetches);
      await promptOnce(pages, app, "what is the status");
      await expect.poll(() => fetched.flat().length).toBeGreaterThan(0);
      await everyoneHadTheirTurn(page);
      // Distinct lines per page, not requests: a media element may ask for the same URL more than
      // once (WebKit on Linux did, on CI: one page made two requests and the other none).
      expect(fetched.map((each) => new Set(each).size).sort()).toEqual([0, 1]);
    });
  }

  test("the visible page speaks rather than the hidden one, and a sentence said again is spoken again", async ({ page, app, browserName }) => {
    chromiumOnly(browserName); // stopping each line relies on Chromium's autoplay switch holding it at Play
    const [hidden, visible] = await openTwo(page);
    // Playwright's pages all report visible, so one is told it is not. Both are untouched, so
    // only this tells them apart.
    await hidden.evaluate(() => Object.defineProperty(document, "visibilityState", { get: () => "hidden" }));
    const fromHidden = speechFetches(hidden);
    const fromVisible = speechFetches(visible);
    // The demo has three replies, so the fourth says the first one's sentence again, under the
    // same text id.
    for (let i = 0; i < 4; i++) {
      await promptOnce([hidden, visible], app, `what is the status, take ${i + 1}`);
      await expect.poll(() => fromVisible.length + fromHidden.length, `reply ${i + 1} is spoken`).toBe(i + 1);
      // Untouched pages may not start audio: stop the line, so the next is not queued behind it.
      // The line can also end by itself first (on CI the bar was gone before the click, which then
      // waited out the test for a Stop that would never come back): either way the bar is empty
      // before the next prompt.
      const bar = visible.getByTestId("player-bar");
      await bar
        .getByRole("button", { name: "Stop" })
        .click({ timeout: 5_000 })
        .catch(async (error: unknown) => {
          if (await bar.isVisible()) throw error;
        });
      await expect(bar).toBeHidden();
    }
    await everyoneHadTheirTurn(visible);
    expect(fromHidden).toEqual([]);
    expect(fromVisible).toHaveLength(4);
    expect(fromVisible[3]).toBe(fromVisible[0]);
  });
});

// ---- Hold Space, with real key events ----------------------------------------------------------

test.describe("hold Space", () => {
  // These record from a microphone. Chromium has its fake device everywhere; Playwright's WebKit has
  // a mock capture device on macOS but none on Linux, where the recorder never leaves "idle" (seen in
  // CI). So on Linux the WebKit half is skipped: CI covers Chromium, a Mac run covers both.
  test.skip(({ browserName }) => browserName === "webkit" && process.platform === "linux", "Playwright's WebKit has no mock microphone on Linux");
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await openChat(page);
  });

  for (const [name, ms] of [
    ["3 s", 3_000],
    ["30 s", 30_000],
  ] as const) {
    test(`held ${name} on the page with auto-repeat: records the whole time, sends once, never scrolls`, async ({ page }) => {
      test.setTimeout(90_000);
      await page.locator("main").click({ position: { x: 5, y: 5 } });
      const uploads = countUploads(page);
      const before = await pageScroll(page);
      await holdSpace(page, ms, true);
      await expect(page.getByTestId("voice-transcript")).toHaveText("what is the status");
      expect(uploads()).toBe(1);
      expectNotScrolled(before, await pageScroll(page));
    });
  }

  test("with a button focused, Space talks and does not press the button", async ({ page }) => {
    const menu = page.getByRole("button", { name: "Conversation menu" });
    await menu.focus();
    await holdSpace(page, 3_000, true);
    await expect(page.getByTestId("voice-transcript")).toBeVisible();
    await expect(menu).toHaveAttribute("aria-expanded", "false");
  });

  test("with the speak toggle focused, Space talks and leaves speak mode alone", async ({ page }) => {
    const toggle = page.getByTestId("speak-toggle");
    await toggle.click(); // on, and focused
    await holdSpace(page, 1_500, false);
    await expect(page.getByTestId("voice-transcript")).toBeVisible();
    await expect(toggle).toHaveAttribute("aria-pressed", "true");
  });

  test("a quick tap does not lock the mic on and sends nothing", async ({ page }) => {
    await page.locator("main").click({ position: { x: 5, y: 5 } });
    const uploads = countUploads(page);
    await page.keyboard.down("Space");
    await page.waitForTimeout(100);
    await page.keyboard.up("Space");
    // Which hint depends on when the browser delivers the keyup relative to the mic starting
    // (under load WebKit has delivered a 100 ms tap's keyup 450 ms late): before it, "hold the
    // key down"; after it, with under half a second recorded, "too short to send". Neither locks
    // the mic on or uploads, which is the point.
    await expect(page.getByRole("alert")).toContainText(/Hold the key down|too short to send/);
    await page.waitForTimeout(1_500);
    await expect(page.getByTestId("mic-button")).not.toHaveAttribute("data-phase", "recording");
    expect(uploads()).toBe(0);
  });

  test("in the composer a tapped Space types a space, a held one talks and takes its space back", async ({ page, browserName }) => {
    const box = page.getByRole("textbox", { name: /Message to/ });
    await box.click();
    await page.keyboard.type("check the");
    const uploads = countUploads(page);
    await page.keyboard.down("Space");
    await page.waitForTimeout(100);
    await page.keyboard.up("Space");
    await expect(box).toHaveValue("check the ");
    expect(uploads()).toBe(0);
    // Held past FIELD_HOLD_MS: the space it typed goes, and the recording runs until Space is up.
    await page.keyboard.down("Space");
    await expect(page.getByTestId("mic-button")).toHaveAttribute("data-phase", "recording");
    await expect(box).toHaveValue("check the ");
    await page.waitForTimeout(1_500);
    await page.keyboard.up("Space");
    await expect(page.getByTestId("voice-transcript")).toBeVisible();
    expect(uploads()).toBe(1);
    await expect(box).toHaveValue("check the ");
    // The edit was an ordinary one: undo puts the space back. Chromium only: WebKit groups the
    // typing and the edit into one undo step, so there undo empties the box, which is its own way.
    if (browserName !== "chromium") return;
    await box.focus();
    await page.keyboard.press(process.platform === "darwin" ? "Meta+z" : "Control+z");
    await expect(box).toHaveValue("check the  ");
  });

  test("in the composer the chord talks at once", async ({ page }) => {
    const box = page.getByRole("textbox", { name: /Message to/ });
    await box.click();
    await page.keyboard.down("Space");
    await page.waitForTimeout(100);
    await page.keyboard.up("Space");
    await expect(box).toHaveValue(" ");
    const uploads = countUploads(page);
    await page.keyboard.down("Alt");
    await page.keyboard.down("Space");
    await expect(page.getByTestId("mic-button")).toHaveAttribute("data-phase", "recording");
    await page.waitForTimeout(1_500);
    await page.keyboard.up("Alt"); // the modifier first: the recording carries on until Space is up
    await page.waitForTimeout(300);
    await expect(page.getByTestId("mic-button")).toHaveAttribute("data-phase", "recording");
    await page.keyboard.up("Space");
    await expect(page.getByTestId("voice-transcript")).toBeVisible();
    await expect(box).toHaveValue(" "); // no non-breaking space typed by Option+Space
    expect(uploads()).toBe(1);
  });

  test("losing focus mid-hold ends the recording as a release", async ({ page }) => {
    await page.locator("main").click({ position: { x: 5, y: 5 } });
    await page.keyboard.down("Space");
    await expect(page.getByTestId("mic-button")).toHaveAttribute("data-phase", "recording");
    await page.waitForTimeout(1_500);
    await page.evaluate(() => window.dispatchEvent(new Event("blur")));
    await expect(page.getByTestId("voice-transcript")).toBeVisible();
    await page.keyboard.up("Space");
  });
});

// ---- The orchestrator's chord, from any view ----------------------------------------------------

test.describe("the orchestrator's chord", () => {
  test.skip(({ browserName }) => browserName === "webkit" && process.platform === "linux", "Playwright's WebKit has no mock microphone on Linux");
  const strip = (page: Page) => page.getByTestId("orchestrator-talk");

  /** Pins what lib/hotkeys.ts sees as the platform, which decides the chord. */
  const pinPlatform = (page: Page, mac: boolean) =>
    page.addInitScript((value) => {
      Object.defineProperty(Navigator.prototype, "platform", { get: () => (value ? "MacIntel" : "Linux x86_64") });
      Object.defineProperty(Navigator.prototype, "userAgentData", { get: () => undefined });
    }, mac);

  /** The prompts this page sends, as "<target>: <text>". */
  function recordPrompts(page: Page): string[] {
    const prompts: string[] = [];
    page.on("request", (request) => {
      const target = /\/api\/v1\/agents\/([^/]+)\/prompt$/.exec(request.url())?.[1];
      if (target) prompts.push(`${decodeURIComponent(target)}: ${(request.postDataJSON() as { text: string }).text}`);
    });
    return prompts;
  }

  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
  });

  test("held on Jobs: records, shows the text, and the message arrives in the orchestrator's conversation", async ({ page }) => {
    await pinPlatform(page, true);
    const prompts = recordPrompts(page);
    await page.goto("/jobs");
    await expect(page.getByRole("region", { name: "Needs you or stuck" })).toBeVisible();
    await page.keyboard.down("Alt");
    await page.keyboard.down("Space");
    await expect(strip(page)).toHaveAttribute("data-phase", "recording");
    await expect(strip(page)).toContainText("To the orchestrator");
    await page.waitForTimeout(1_500);
    await page.keyboard.up("Space");
    await page.keyboard.up("Alt");
    await expect(strip(page).getByTestId("voice-transcript")).toHaveText("what is the status");
    await expect(strip(page).getByRole("button", { name: "Cancel" })).toBeVisible();
    // Sent, or Queued when the demo orchestrator is in a turn of its own.
    await expect(page.getByText(/^(Sent to|Queued for) the orchestrator$/)).toBeVisible({ timeout: 15_000 });
    await expect(strip(page)).toBeHidden();
    expect(prompts).toEqual(["orchestrator: what is the status"]);
    await page.getByRole("button", { name: "Open Chat" }).click();
    await expect(page.getByRole("list", { name: "Conversation" }).getByText("what is the status", { exact: true })).toBeVisible({ timeout: 15_000 });
  });

  test("in a text field it types nothing, even when the modifier is let go first", async ({ page }) => {
    await pinPlatform(page, false);
    await page.goto("/jobs?new=1");
    const box = page.getByLabel("What needs doing?");
    await box.fill("draft");
    await page.keyboard.down("Control");
    await page.keyboard.down("Space");
    await expect(strip(page)).toHaveAttribute("data-phase", "recording");
    await page.keyboard.up("Control");
    for (let i = 0; i < 10; i++) {
      await page.waitForTimeout(100);
      await page.keyboard.down("Space"); // auto-repeat, now without the modifier
    }
    await page.keyboard.up("Space");
    await expect(strip(page).getByTestId("voice-transcript")).toBeVisible();
    await expect(box).toHaveValue("draft");
  });

  for (const mac of [true, false]) {
    test(`in a terminal (${mac ? "mac" : "other"}) neither the chord nor the Escape that cancels it reaches the pane`, async ({ page, browserName }) => {
      chromiumOnly(browserName);
      await pinPlatform(page, mac);
      const sent: string[] = [];
      page.on("websocket", (ws) =>
        ws.on("framesent", ({ payload }) => {
          if (typeof payload !== "string") sent.push(payload.toString("utf8"));
          else if (!payload.startsWith("{")) sent.push(payload);
        }),
      );
      await page.goto("/agents?session=true");
      await expect(page.getByRole("status").filter({ hasText: "Connected" })).toBeVisible();
      await page.locator("[data-terminal]").click();
      await expect(page.getByRole("textbox", { name: "Terminal input" })).toBeFocused();
      await page.waitForTimeout(500);
      sent.length = 0;
      const modifier = mac ? "Alt" : "Control";
      await page.keyboard.down(modifier);
      await page.keyboard.down("Space");
      await expect(strip(page)).toHaveAttribute("data-phase", "recording");
      await page.keyboard.up(modifier);
      await page.keyboard.down("Space");
      await page.keyboard.press("Escape");
      await expect(strip(page)).toBeHidden();
      await page.keyboard.down("Space");
      await page.keyboard.up("Space");
      await page.waitForTimeout(500);
      expect(sent).toEqual([]);
      // The terminal kept focus, and ordinary keys (Space too) still reach it.
      await page.keyboard.type("a b", { delay: 10 });
      await expect.poll(() => sent.join("")).toBe("a b");
    });
  }

  test("moving to another view while the text is shown does not drop it", async ({ page, browserName }) => {
    chromiumOnly(browserName);
    await pinPlatform(page, true);
    // Holds the transcription until the view has changed, so the order is certain.
    let answer: () => void = () => {};
    const held = new Promise<void>((resolve) => (answer = resolve));
    await page.route("**/api/v1/voice/stt*", async (route) => {
      await held;
      await route.continue();
    });
    const prompts = recordPrompts(page);
    await page.goto("/diff?project=crowsnest");
    await expect(page.getByRole("main")).toBeVisible();
    await page.keyboard.down("Alt");
    await page.keyboard.down("Space");
    await expect(strip(page)).toHaveAttribute("data-phase", "recording");
    await page.waitForTimeout(1_200);
    await page.keyboard.up("Space");
    await page.keyboard.up("Alt");
    await expect(strip(page)).toHaveAttribute("data-phase", "uploading");
    // A move inside the app (not a reload): the full-screen diff's frame gives way to the usual one.
    await page.keyboard.press("g");
    await page.keyboard.press("j");
    await expect(page).toHaveURL(/\/jobs/);
    await expect(strip(page)).toHaveAttribute("data-phase", "uploading");
    answer();
    await expect.poll(() => prompts, { timeout: 15_000 }).toEqual(["orchestrator: what is the status"]);
  });

  test("on a lead's Chat (its tab on its project's page) the chord still talks to that lead", async ({ page, browserName }) => {
    chromiumOnly(browserName);
    await pinPlatform(page, true);
    const prompts = recordPrompts(page);
    await page.goto("/chat?target=lead-crowsnest");
    await expect(page).toHaveURL(/\/projects\/crowsnest\?view=chat$/);
    await expect(page.getByTestId("mic-button")).toBeVisible({ timeout: 15_000 });
    await page.keyboard.down("Alt");
    await page.keyboard.down("Space");
    await expect(page.getByTestId("mic-button")).toHaveAttribute("data-phase", "recording");
    await expect(strip(page)).toBeHidden();
    await page.waitForTimeout(1_200);
    await page.keyboard.up("Space");
    await page.keyboard.up("Alt");
    await expect.poll(() => prompts.length, { timeout: 15_000 }).toBe(1);
    expect(prompts[0]).toMatch(/: what is the status$/);
    expect(prompts[0]).not.toMatch(/^orchestrator:/);
  });

  test("the strip fits 390 px, and its Cancel sends nothing", async ({ page, browserName }) => {
    chromiumOnly(browserName);
    await page.setViewportSize({ width: 390, height: 844 });
    await pinPlatform(page, true);
    const prompts = recordPrompts(page);
    await page.goto("/settings");
    await expect(page.getByRole("region", { name: "Voice", exact: true })).toBeVisible();
    await page.keyboard.down("Alt");
    await page.keyboard.down("Space");
    await expect(strip(page)).toHaveAttribute("data-phase", "recording");
    const box = await strip(page).boundingBox();
    expect(box?.x).toBeGreaterThanOrEqual(0);
    expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(390);
    await expectNoSidewaysScroll(page);
    await page.waitForTimeout(1_200);
    await page.screenshot({ path: shotPath("screenshots/orchestrator-talk-390x844.png"), animations: "disabled", caret: "hide" });
    await page.keyboard.up("Space");
    await page.keyboard.up("Alt");
    await expect(strip(page).getByTestId("voice-transcript")).toBeVisible();
    await strip(page).getByRole("button", { name: "Cancel" }).click();
    await expect(strip(page)).toBeHidden();
    await page.waitForTimeout(2_000);
    expect(prompts).toEqual([]);
  });

  test.describe("without voice", () => {
    test.use({ appOptions: async ({}, use) => use({ demo: true }) });
    test("the chord does nothing", async ({ page, browserName }) => {
      chromiumOnly(browserName);
      await pinPlatform(page, true);
      await page.goto("/jobs");
      await expect(page.getByRole("region", { name: "Needs you or stuck" })).toBeVisible();
      const me = await (await page.request.get("/api/v1/auth/me")).json();
      expect(me.data.features.voice).toBe(false);
      await page.keyboard.down("Alt");
      await page.keyboard.down("Space");
      await page.waitForTimeout(1_000);
      await expect(strip(page)).toBeHidden();
      await page.keyboard.up("Space");
      await page.keyboard.up("Alt");
    });
  });
});

// ---- Settings → Voice ---------------------------------------------------------------------------

test("Voice sheet: the account's voices, a preview, and a saved voice and speed used for the next reply", async ({ page, fakeURL, browserName }) => {
  chromiumOnly(browserName);
  await page.setViewportSize({ width: 1440, height: 900 });
  // Settings → Voice (R8: one Settings view).
  await page.goto("/settings#voice");
  const sheet = page.getByRole("region", { name: "Voice", exact: true });
  await expect(sheet.getByTestId("voice-source")).toContainText("stock voice");
  const select = sheet.getByRole("combobox", { name: "Instance voice", exact: true });
  await expect(select.locator("option")).toHaveCount(3); // default + two voices
  await select.selectOption({ label: "Brian (american, male, middle aged)" });
  await sheet.getByRole("slider", { name: "Speed" }).fill("1.5");
  const preview = page.waitForResponse((response) => response.url().includes("/api/v1/voice/tts?text_id="));
  await sheet.getByRole("button", { name: "Preview" }).click();
  expect((await preview).status()).toBe(200);
  const audio = page.locator('audio[data-testid="speech-audio"]');
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.playbackRate)).toBe(1.25);
  let upstream = await fakeRequests(page, fakeURL);
  const previewCall = upstream.find((request) => request.path?.startsWith("/v1/text-to-speech/nPczCjzI2devNBz1zQrb/"));
  expect(previewCall?.json).toMatchObject({ voice_settings: { speed: 1.2 } });

  const stored = page.waitForResponse((response) => response.url().includes("/api/v1/voice/settings") && response.request().method() === "PUT");
  await sheet.getByRole("button", { name: "Save" }).click();
  expect((await stored).status()).toBe(200);
  const saved = await (await page.request.get("/api/v1/voice/settings")).json();
  expect(saved.data).toMatchObject({ voice_id: "nPczCjzI2devNBz1zQrb", voice_source: "settings", speed: 1.5, playback_rate: 1.25 });
  await openChat(page);

  // The next reply is spoken in the new voice (the orchestrator's own switch also unmutes).
  await page.getByTestId("agent-speak-toggle").click();
  await expect(page.getByTestId("speak-toggle")).toHaveAttribute("aria-pressed", "true");
  await holdToTalk(page, 900);
  await page.getByRole("button", { name: "Send now" }).click();
  await page.waitForResponse((response) => response.url().includes("/api/v1/voice/tts?text_id=t_"), { timeout: 20_000 });
  upstream = await fakeRequests(page, fakeURL);
  const replyCall = upstream.filter((request) => request.path?.startsWith("/v1/text-to-speech/")).at(-1);
  expect(replyCall?.path).toContain("/nPczCjzI2devNBz1zQrb/");
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.playbackRate)).toBe(1.25);
});

// ---- Per-agent voices ----------------------------------------------------------------------------

test("the Voice sheet lists each standing agent with its own speak switch and voice", async ({ page, browserName }) => {
  chromiumOnly(browserName);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/settings#voice");
  const agents = page.getByRole("region", { name: "Voice", exact: true }).getByRole("region", { name: "Agents" });
  const leadSwitch = agents.getByRole("switch", { name: /Crowsnest.*replies/ });
  await expect(leadSwitch).toHaveAttribute("aria-checked", "false");
  await leadSwitch.click();
  await expect(leadSwitch).toHaveAttribute("aria-checked", "true");
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem("crowsnest-speak-agents") ?? "{}"))).toEqual({ "lead-crowsnest": true });
  await expect(page.getByTestId("speak-toggle")).toHaveAttribute("aria-pressed", "true");
  const select = agents.getByRole("combobox", { name: /Crowsnest.* voice/ });
  await expect(select.locator("option")).not.toHaveCount(1);
  const voiceId = await select.locator("option").nth(1).getAttribute("value");
  const saved = page.waitForResponse((response) => response.url().includes("/api/v1/voice/agents/lead-crowsnest") && response.request().method() === "PUT");
  await select.selectOption(voiceId ?? "");
  expect((await saved).status()).toBe(200);
  const listed = await (await page.request.get("/api/v1/voice/agents")).json();
  expect(listed.data.agents.find((entry: { agent: string }) => entry.agent === "lead-crowsnest")?.voice_id).toBe(voiceId);
});

// ---- The command palette ----------------------------------------------------------------------

test("the palette turns speak mode on and off and opens the Voice sheet", async ({ page, browserName }) => {
  chromiumOnly(browserName);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/");
  const toggle = page.getByTestId("speak-toggle");
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  const palette = async (query: string) => {
    await page.getByRole("button", { name: "Search or run…" }).click();
    await page.keyboard.type(query);
    await page.keyboard.press("Enter");
  };
  await palette("speak replies");
  await expect(toggle).toHaveAttribute("aria-pressed", "true");
  await palette("speak replies");
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await palette("voice settings");
  await expect(page).toHaveURL(/\/settings#voice$/);
  await expect(page.getByRole("region", { name: "Voice", exact: true }).getByRole("combobox", { name: "Instance voice", exact: true })).toBeVisible();
});

// ---- Screenshots -------------------------------------------------------------------------------

for (const size of [
  { name: "375x812", width: 375, height: 812 },
  { name: "1440x900", width: 1440, height: 900 },
]) {
  test(`chat with the mic recording at ${size.name}`, async ({ page, browserName }) => {
    chromiumOnly(browserName);
    await page.addInitScript(() => localStorage.setItem("crowsnest-theme", "light"));
    await page.setViewportSize({ width: size.width, height: size.height });
    await openChat(page);
    await page.evaluate(() => document.fonts.ready);
    const mic = page.getByTestId("mic-button");
    const box = await mic.boundingBox();
    expect(box?.width).toBeGreaterThanOrEqual(size.width < 768 ? 44 : 36);
    expect(box?.height).toBeGreaterThanOrEqual(size.width < 768 ? 44 : 36);
    // Tap to lock, so the recording state can be photographed.
    await mic.click();
    await expect(mic).toHaveAttribute("data-phase", "recording");
    await page.waitForTimeout(1_200);
    if (size.width < 768) {
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(overflow).toBeLessThanOrEqual(0);
    }
    await page.screenshot({ path: shotPath(`screenshots/chat-talk-${size.name}.png`), animations: "disabled", caret: "hide" });
    await mic.click();
    await expect(page.getByTestId("voice-transcript")).toBeVisible();
  });
}
