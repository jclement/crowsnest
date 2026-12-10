// Unsent text survives leaving a conversation (lib/drafts.ts), in the composers that use it.
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { DRAFTS_KEY, flushDrafts, readDraft } from "../../lib/drafts";
import { renderWithClient, stubApi } from "../../test/render";
import { Composer } from "./Composer";

const sent = { data: { pane_id: "w1:p1", status: "working", queued: false, started: true } };
const box = () => screen.getByRole("textbox");

/** A server that takes a prompt only when told, as one whose agent is slow to start does. */
function slowSend() {
  let answer = () => {};
  const gate = new Promise<void>((resolve) => (answer = resolve));
  let posts = 0;
  stubApi(() => ({ body: { data: {} } }));
  const rest = globalThis.fetch;
  vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
    if (init?.method !== "POST") return rest(input, init);
    posts += 1;
    await gate;
    return new Response(JSON.stringify(sent), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  return { answer: () => answer(), posts: () => posts };
}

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

  it("cannot be sent twice from a box reopened during the send, and does not come back", async () => {
    const user = userEvent.setup();
    const server = slowSend();
    const view = renderWithClient(<Composer target="orchestrator" agentName="the orchestrator" state="idle" />);
    await user.type(box(), "go");
    await user.click(screen.getByRole("button", { name: "Send" }));
    view.unmount();

    renderWithClient(<Composer target="orchestrator" agentName="the orchestrator" state="idle" />);
    expect(box()).toHaveValue("go");
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
    expect(screen.getByText("Sending…")).toBeInTheDocument();
    await user.type(box(), "{Enter}", { skipClick: false });
    expect(server.posts()).toBe(1);

    server.answer();
    await waitFor(() => expect(box()).toHaveValue(""));
    expect(readDraft("orchestrator")).toBe("");
  });

  it("says so after a reload in the middle of a send", () => {
    stubApi(() => ({ body: { data: {} } }));
    localStorage.setItem(DRAFTS_KEY, JSON.stringify({ orchestrator: { text: "go", at: Date.now(), sending: true } }));
    renderWithClient(<Composer target="orchestrator" agentName="the orchestrator" state="idle" />);
    expect(screen.getByText(/page closed while this was being sent/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Send" })).toBeEnabled();
  });
});
