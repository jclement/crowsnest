// Unsent text is kept per conversation (lib/drafts.ts), against `crowsnest --demo` in a real
// browser: it is there after a change of view and after a reload straight after typing, and sending
// clears it.
import { expect, test } from "../support/fixtures";

test("half a message survives leaving Chat and reloading, and goes once sent", async ({ page }) => {
  const composer = page.getByRole("textbox", { name: "Message to the orchestrator" });
  await page.goto("/chat");
  await composer.fill("half a message");
  await page.goto("/jobs");
  await expect(composer).toHaveCount(0);
  await page.goto("/chat");
  await expect(composer).toHaveValue("half a message");

  await composer.fill("half a message, and more");
  await page.reload(); // before the save's pause has passed
  await expect(composer).toHaveValue("half a message, and more");

  await expect(page.getByTestId("chat-state")).toHaveText("Idle", { timeout: 15_000 });
  await page.getByRole("button", { name: "Send" }).click();
  await expect(composer).toHaveValue("");
  await page.reload();
  await expect(composer).toBeEnabled();
  await expect(composer).toHaveValue("");
});
