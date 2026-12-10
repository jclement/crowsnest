// Unsent text survives leaving a conversation (lib/drafts.ts), in the composers that use it.
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { DRAFTS_KEY, flushDrafts, readDraft } from "../../lib/drafts";
import { renderWithClient, stubApi } from "../../test/render";
import { Composer } from "./Composer";

const sent = { data: { pane_id: "w1:p1", status: "working", queued: false, started: true } };
const box = () => screen.getByRole("textbox");

describe("a composer's unsent text", () => {
  it("is there on return, for its own conversation only, and goes once sent", async () => {
    const user = userEvent.setup();
    stubApi((call) => (call.method === "POST" ? { body: sent } : { body: { data: {} } }));
    const lead = renderWithClient(<Composer target="w1:p1" draftKey="lead-web" agentName="the lead" state="idle" />);
    await user.type(box(), "half a message");
    lead.unmount();

    const other = renderWithClient(<Composer target="orchestrator" agentName="the orchestrator" state="idle" />);
    expect(box()).toHaveValue("");
    other.unmount();

    // The lead restarted in another pane: the same conversation.
    renderWithClient(<Composer target="w9:p9" draftKey="lead-web" agentName="the lead" state="idle" />);
    expect(box()).toHaveValue("half a message");
    flushDrafts();
    expect(localStorage.getItem(DRAFTS_KEY)).toContain("half a message");
    await user.click(screen.getByRole("button", { name: "Send" }));
    await waitFor(() => expect(box()).toHaveValue(""));
    expect(localStorage.getItem(DRAFTS_KEY)).toBeNull();
  });

  it("does not come back when the send finishes after the box has gone", async () => {
    const user = userEvent.setup();
    let answer = () => {};
    const gate = new Promise<void>((resolve) => (answer = resolve));
    stubApi(() => ({ body: { data: {} } }));
    const real = globalThis.fetch;
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method !== "POST") return real(input, init);
      await gate;
      return new Response(JSON.stringify(sent), { status: 200, headers: { "Content-Type": "application/json" } });
    }) as typeof fetch;
    const view = renderWithClient(<Composer target="orchestrator" agentName="the orchestrator" state="idle" />);
    await user.type(box(), "go");
    await user.click(screen.getByRole("button", { name: "Send" }));
    view.unmount();
    expect(readDraft("orchestrator")).toBe("go");
    answer();
    await waitFor(() => expect(readDraft("orchestrator")).toBe(""));
    globalThis.fetch = real;
  });
});
