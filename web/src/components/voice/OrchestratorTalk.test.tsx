// The orchestrator's chord when it cannot record: it says why, and the microphone stays shut. The
// whole journey (record, review, send, the toast) runs in a browser: e2e/hermetic/talk.spec.ts.
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { queryKeys } from "../../lib/api";
import { renderWithClient, stubApi } from "../../test/render";
import { OrchestratorTalkStrip } from "./OrchestratorTalk";

const getUserMedia = vi.fn(() => new Promise<MediaStream>(() => {})); // the permission prompt, left open

beforeEach(() => {
  getUserMedia.mockClear();
  vi.stubGlobal("MediaRecorder", class {});
  Object.defineProperty(navigator, "mediaDevices", { value: { getUserMedia }, configurable: true });
  Object.defineProperty(window, "isSecureContext", { value: true, configurable: true });
  Object.defineProperty(navigator, "platform", { value: "Linux x86_64", configurable: true });
});

afterEach(() => vi.unstubAllGlobals());

async function renderStrip(state: string, enabled = true) {
  stubApi((call) => (call.path === "/orchestrator" ? { body: { data: { state, pane_id: "w1:p1", restarts: 0 } } } : undefined));
  const { queryClient } = renderWithClient(<OrchestratorTalkStrip enabled={enabled} openChat={vi.fn()} />);
  await waitFor(() => expect(queryClient.getQueryData(queryKeys.orchestrator)).toBeDefined());
  await act(async () => {});
}

const pressChord = () => fireEvent.keyDown(document.body, { code: "Space", key: " ", ctrlKey: true });

describe("OrchestratorTalkStrip", () => {
  it("shows nothing until the chord is held, then that the microphone is starting", async () => {
    await renderStrip("idle");
    expect(screen.queryByTestId("orchestrator-talk")).not.toBeInTheDocument();
    pressChord();
    expect(await screen.findByTestId("orchestrator-talk")).toHaveTextContent(/To the orchestrator.*Starting the microphone/);
    expect(getUserMedia).toHaveBeenCalledTimes(1);
  });

  it.each(["disabled", "blocked", "needs_terminal", "failed"])("does not record while the orchestrator is %s, and says so", async (state) => {
    await renderStrip(state);
    pressChord();
    expect(await screen.findByText("The orchestrator can't take a message now")).toBeInTheDocument();
    expect(getUserMedia).not.toHaveBeenCalled();
  });

  it("explains a page without a microphone", async () => {
    Object.defineProperty(window, "isSecureContext", { value: false, configurable: true });
    await renderStrip("idle");
    pressChord();
    expect(await screen.findByText(/tailscale serve/)).toBeInTheDocument();
    expect(getUserMedia).not.toHaveBeenCalled();
  });

  it("leaves the chord alone when off (on Chat)", async () => {
    await renderStrip("idle", false);
    expect(pressChord()).toBe(true); // not prevented
    expect(getUserMedia).not.toHaveBeenCalled();
  });
});
