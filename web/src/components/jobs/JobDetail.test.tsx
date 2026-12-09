import { createMemoryHistory, createRootRoute, createRoute, createRouter, RouterProvider } from "@tanstack/react-router";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { makeFleet } from "../../lib/fixtures";
import { makeDetail } from "../../lib/jobFixtures";
import type { JobDetail as Detail } from "../../lib/jobs";
import { fixtureQuestions } from "../../lib/questionFixtures";
import { renderWithClient, stubApi } from "../../test/render";
import { JobDetail } from "./JobDetail";

function renderDetail(detail: Detail) {
  const root = createRootRoute();
  const home = createRoute({ getParentRoute: () => root, path: "/", component: () => <JobDetail id={detail.id} /> });
  const inbox = createRoute({ getParentRoute: () => root, path: "/inbox", component: () => <p>inbox</p> });
  const router = createRouter({ routeTree: root.addChildren([home, inbox]), history: createMemoryHistory({ initialEntries: ["/"] }) });
  const calls = stubApi((call) => {
    if (call.path === `/jobs/${detail.id}`) return { body: { data: detail } };
    if (/^\/jobs\/j_\d+\/(nudge|resume|cancel|message)$/.test(call.path)) return { body: { data: { ...detail, queued: false, started: true } } };
    if (call.path === "/fleet") return { body: { data: makeFleet() } };
    if (call.path === "/attention") return { body: { data: { items: [{ id: `job:${detail.id}`, kind: "job", label: "can_wait", title: detail.title, action: { kind: "open", label: "Look at it" } }], counts: { total: 1, blocking: 0, approval: 0, can_wait: 1, snoozed: 0, by_project: {} } } } };
    if (call.path === "/attention/dismiss") return { body: { data: { items: [], counts: { total: 0, blocking: 0, approval: 0, can_wait: 0, snoozed: 0, by_project: {} } } } };
    const question = /^\/questions\/(q_\d+)$/.exec(call.path);
    if (question) return { body: { data: fixtureQuestions.find((q) => q.id === question[1]) } };
    return undefined;
  });
  renderWithClient(<RouterProvider router={router} />);
  return calls;
}

describe("JobDetail", () => {
  it("offers a failed job Give it again, with its brief, and Dismiss (R11 Fable F5)", async () => {
    const calls = renderDetail(makeDetail({ state: "failed", fail_reason: "Bubble Tea v2 is not released", brief_md: "Port the TUI to Bubble Tea v2." }));
    expect(await screen.findByText(/Failed: Bubble Tea v2 is not released/)).toBeInTheDocument();
    await userEvent.click(await screen.findByRole("button", { name: "Dismiss" }));
    await waitFor(() => expect(calls.find((call) => call.path === "/attention/dismiss")?.body).toEqual({ id: "job:j_1" }));
    await userEvent.click(screen.getByRole("button", { name: "Give it again" }));
    const form = await screen.findByRole("form", { name: "New job" });
    expect(within(form).getByLabelText("What needs doing?")).toHaveValue("Port the TUI to Bubble Tea v2.");
  });

  it.each(["failed", "cancelled"] as const)("says a %s job's agent and worktree are kept, and leads to Discard", async (state) => {
    renderDetail(makeDetail({ state, fail_reason: "superseded by j_32", worktree_branch: "crowsnest/j_1", pane_id: "w3:p1", torn_down_at: null, land_state: "" }));
    expect(await screen.findByText(/agent, worktree and branch are still here/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Review or discard" }));
    expect(await screen.findByRole("tab", { name: /Changes/, selected: true })).toBeInTheDocument();
  });

  it.each([
    { state: "failed", worktree_branch: "crowsnest/j_1", torn_down_at: "2026-12-01T10:00:00Z", land_state: "discarded" },
    { state: "failed", worktree_branch: "" },
    { state: "running", worktree_branch: "crowsnest/j_1" },
  ] as const)("says nothing is kept for %o", async (job) => {
    renderDetail(makeDetail(job));
    await screen.findByRole("tab", { name: "Details" });
    expect(screen.queryByText(/are still here/)).not.toBeInTheDocument();
  });

  it("is its Space: the herdr tab of its agent in the strip, opening on Chat with a Screen toggle and a pane picker for a split", async () => {
    renderDetail(makeDetail());
    // A job without a worktree Space of its own: its page is its agent's tab alone (DESIGN.md 12.12).
    const strip = await screen.findByRole("tablist", { name: "Tabs in j_1's Space" });
    expect(within(strip).getAllByRole("tab").map((tab) => tab.textContent)).toEqual(["buildclaude, ready"]); // herdr's name, then the agent's kind as its badge
    expect(screen.getByRole("tab", { name: "Details", selected: true })).toBeInTheDocument();
    await userEvent.click(within(strip).getByRole("tab", { name: /build/ }));
    expect(within(strip).getByRole("tab", { name: /build/ })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("tab", { name: "Details" })).toHaveAttribute("aria-selected", "false");
    expect(screen.getByRole("combobox", { name: "Pane in build" })).toHaveValue("w2:p1");
    expect(await screen.findByRole("tab", { name: "Chat" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Screen" })).toBeInTheDocument();
  });

  it("shows the timeline, the brief and a message box for a running job", async () => {
    const calls = renderDetail(makeDetail());
    expect(await screen.findByRole("heading", { name: "Add retry back-off to the webhook sender" })).toBeInTheDocument();
    const timeline = screen.getByRole("list", { name: "Timeline" });
    expect(within(timeline).getByText(/Nudged \(1 of 3\)/)).toBeInTheDocument();
    expect(within(timeline).getAllByRole("listitem")[0]).toHaveTextContent("Nudged"); // newest first
    await userEvent.type(screen.getByLabelText(/Message to j_1/), "use the v2 API");
    await userEvent.click(screen.getByRole("button", { name: "Send" }));
    await waitFor(() => expect(calls.find((call) => call.path === "/jobs/j_1/message")?.body).toEqual({ text: "use the v2 API", force_over_draft: false }));
    // It ends on a line that stays, not a toast that vanishes (R11 Fable polish).
    expect(await screen.findByText(/Sent: the agent has it/)).toBeInTheDocument();
  });

  it("says why a stuck job is stuck and offers the one action that fits", async () => {
    const calls = renderDetail(makeDetail({ stuck: true, cause: "unresponsive", cause_text: "Stopped without saying where it stands", cause_detail: "Ended its turn 4 times" }));
    const banner = await screen.findByRole("alert");
    expect(banner).toHaveTextContent("Stopped without saying where it stands");
    await userEvent.click(within(banner).getByRole("button", { name: "Nudge" }));
    await waitFor(() => expect(calls.some((call) => call.path === "/jobs/j_1/nudge" && call.method === "POST")).toBe(true));
  });

  it("does not say a stuck agent said nothing above what it said (R12 Fable S4, Opus F3)", async () => {
    renderDetail(makeDetail({ stuck: true, cause: "unresponsive", cause_text: "Stopped without saying where it stands", cause_detail: "Ended its turn 4 times", last_message: "I'm not sure how to proceed without changing the event shape." }));
    const banner = await screen.findByRole("alert");
    expect(banner).toHaveTextContent("Stopped without declaring a state; its last message is below: Ended its turn 4 times");
    expect(banner).not.toHaveTextContent("without saying");
  });

  it("offers Retry now with the countdown for a limit", async () => {
    const calls = renderDetail(makeDetail({ stuck: true, cause: "limit", cause_text: "Hit a usage or rate limit", retry_at: new Date(Date.now() + 10 * 60_000).toISOString(), retry_count: 1 }));
    const banner = await screen.findByRole("alert");
    expect(banner).toHaveTextContent("Retry in 10 min (attempt 2)");
    await userEvent.click(within(banner).getByRole("button", { name: "Retry now" }));
    await waitFor(() => expect(calls.some((call) => call.path === "/jobs/j_1/resume")).toBe(true));
  });

  it("shows the result with what was verified and what was not", async () => {
    renderDetail(makeDetail({ state: "done", result_md: "Fixed the **race**.", verified: ["npm test: 50 runs"], not_verified: ["Safari"] }));
    // A finished job waiting to be landed opens on Changes, where its diff and Land are (R11 Fable F2).
    expect(await screen.findByRole("tab", { name: /Changes/, selected: true })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: "Details" }));
    // The agent's own account is labelled as such: crowsnest's evidence is a separate card (6.15).
    const verified = await screen.findByRole("region", { name: "Verified (reported by the agent)" });
    expect(within(verified).getByText("npm test: 50 runs")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Not verified (reported by the agent)" })).getByText("Safari")).toBeInTheDocument();
    expect(screen.queryByLabelText(/Message to/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Cancel job" })).not.toBeInTheDocument();
  });

  it("puts an open question right in the job, answerable there", async () => {
    const open = fixtureQuestions.find((q) => q.status === "open" && q.kind === "confirm")!;
    renderDetail(makeDetail({ state: "needs_you", cause: "questions", cause_text: "Waiting on your answers", questions: [{ id: open.id, title: open.title, kind: open.kind, status: "open", urgency: open.urgency, wait: false, answer_value: null, answer_note: "", created_at: open.created_at, options: open.options }] }));
    expect(await screen.findByRole("article", { name: open.title })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Answer in Inbox" })).toBeInTheDocument();
  });

  it("a finished job sent back with comments says Changes requested in its header, not Done · Accepted (R10 Opus B3)", async () => {
    renderDetail(
      makeDetail({ id: "j_18", state: "done", worktree_branch: "job/91-retry", accept_state: "accepted", changes_state: "requested", fix_job: "j_30", pane_id: "" }),
    );
    const header = await screen.findByRole("heading", { name: "Add retry back-off to the webhook sender" });
    const chips = header.parentElement!;
    expect(within(chips).getByText("Changes requested")).toBeInTheDocument();
    expect(within(chips).queryByText("Accepted")).toBeNull();
    expect(within(chips).queryByText("Done")).toBeNull();
  });

  it("asks before cancelling", async () => {
    const calls = renderDetail(makeDetail());
    await userEvent.click(await screen.findByRole("button", { name: "Cancel job" }));
    expect(calls.some((call) => call.path.endsWith("/cancel"))).toBe(false);
    await userEvent.click(screen.getByRole("button", { name: "Cancel the job" }));
    await waitFor(() => expect(calls.some((call) => call.path === "/jobs/j_1/cancel")).toBe(true));
  });
});
