import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { makeJob } from "../../lib/jobFixtures";
import { renderWithClient } from "../../test/render";
import { JobCard } from "./JobCard";
import { queuedFor } from "../../lib/jobs";

function renderCard(job = makeJob(), onSelect = vi.fn()) {
  render(
    <ul>
      <JobCard job={job} onSelect={onSelect} />
    </ul>,
  );
  return onSelect;
}

describe("JobCard", () => {
  it("leaves Close space off a finished job whose Space the server would not close", () => {
    for (const overrides of [{ worktree_branch: "" }, { torn_down_at: new Date().toISOString() }, { fix_job: "j_2" }]) {
      const { unmount } = renderWithClient(
        <ul>
          <JobCard job={makeJob({ state: "done", ...overrides })} onSelect={vi.fn()} />
        </ul>,
      );
      fireEvent.contextMenu(screen.getByRole("button"));
      expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Open job", "Archive job"]);
      unmount();
    }
  });

  it("opens no menu in Select mode, nor for a touch screen's long press", () => {
    const { rerender } = renderWithClient(
      <ul>
        <JobCard job={makeJob()} onSelect={vi.fn()} chosen={false} />
      </ul>,
    );
    fireEvent.contextMenu(screen.getByRole("button"));
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query === "(pointer: coarse)" }));
    rerender(
      <ul>
        <JobCard job={makeJob()} onSelect={vi.fn()} />
      </ul>,
    );
    // true: the event was not cancelled, so the browser keeps its own long-press behaviour.
    expect(fireEvent.contextMenu(screen.getByRole("button"))).toBe(true);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    vi.unstubAllGlobals();
  });

  it("offers a finished job's actions on a right-click, and only Open for a live one", async () => {
    for (const [state, labels] of [["done", ["Open job", "Close space", "Archive job"]], ["running", ["Open job"]]] as const) {
      const onSelect = vi.fn();
      const { unmount } = renderWithClient(
        <ul>
          <JobCard job={makeJob({ state })} onSelect={onSelect} />
        </ul>,
      );
      fireEvent.contextMenu(screen.getByRole("button"));
      const menu = screen.getByRole("menu", { name: "j_1 actions" });
      expect(within(menu).getAllByRole("menuitem").map((item) => item.textContent)).toEqual(labels);
      await userEvent.click(within(menu).getByRole("menuitem", { name: "Open job" }));
      expect(onSelect).toHaveBeenCalledWith("j_1");
      expect(screen.queryByRole("menu")).not.toBeInTheDocument();
      unmount();
    }
  });

  it("gives a finished job the age of its end, not of its last activity (R12 Opus F7)", () => {
    const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
    renderCard(makeJob({ state: "failed", fail_reason: "No release", settled_at: ago(5 * 60), last_activity_at: ago(1) }));
    expect(screen.getByText("finished 5 h ago")).toBeInTheDocument();
    expect(screen.queryByText(/^active/)).not.toBeInTheDocument();
  });

  it("shows title, state, what it is doing, activity and one id, the job's", async () => {
    const onSelect = renderCard(makeJob({ last_activity_at: new Date(Date.now() - 2 * 60_000).toISOString() }));
    expect(screen.getByText("Add retry back-off to the webhook sender")).toBeInTheDocument();
    expect(screen.getByText("Running")).toBeInTheDocument();
    expect(screen.getByText("Writing table tests")).toBeInTheDocument();
    expect(screen.getByText("active 2 min ago")).toBeInTheDocument();
    // One id per card: the job's, never its pane's name (R11 Opus F-new 2).
    expect(screen.getByText("j_1")).toBeInTheDocument();
    expect(screen.queryByText("job-1")).not.toBeInTheDocument();
    expect(screen.queryByText(/nudge/)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button"));
    expect(onSelect).toHaveBeenCalledWith("j_1");
  });

  it("keeps the progress line one fixed-height line whether it is long, short or empty", () => {
    // jsdom lays nothing out, so this pins the classes that do: a fixed height and an ellipsis.
    const long = "ToolSearch: ".padEnd(400, "x");
    for (const doing_now of [long, "Short", ""]) {
      const { container, unmount } = render(
        <ul>
          <JobCard job={makeJob({ doing_now })} onSelect={vi.fn()} />
        </ul>,
      );
      const line = container.querySelector("[data-card-line]");
      expect(line).not.toBeNull();
      expect(line!.className).toMatch(/\bh-4\b/);
      expect(line!.className).toMatch(/\btruncate\b/);
      expect(line!.className).not.toMatch(/line-clamp/);
      expect(line!.textContent).toBe(doing_now);
      unmount();
    }
  });

  it("shows nudges, open questions and a retry countdown when there are any", () => {
    renderCard(makeJob({ nudges: 2, open_questions: 1, stuck: true, cause: "limit", cause_text: "Hit a usage or rate limit", retry_at: new Date(Date.now() + 4 * 60_000 + 5000).toISOString() }));
    // One chip, what happens next: crowsnest retries the limit by itself.
    expect(screen.getByText("Retrying")).toBeInTheDocument();
    expect(screen.getByText("2 nudges")).toBeInTheDocument();
    expect(screen.getByText("1 question")).toBeInTheDocument();
    expect(screen.getByText("Retry in 4 min")).toBeInTheDocument();
    expect(screen.getByText("Hit a usage or rate limit")).toBeInTheDocument();
  });

  it("shows how a finished job ended", () => {
    renderCard(makeJob({ state: "failed", fail_reason: "Not released yet." }));
    expect(screen.getByText("Failed")).toBeInTheDocument();
    expect(screen.getByText("Not released yet.")).toBeInTheDocument();
  });
});

describe("JobCard: acceptance, budgets and waits (DESIGN.md 6.15 to 6.18)", () => {
  it("shows one chip saying what happens next, not the state and the check apart (R8)", () => {
    const { unmount } = render(
      <ul>
        <JobCard job={makeJob({ state: "done", accept_state: "accepted", result_md: "Added it" })} onSelect={vi.fn()} />
        <JobCard job={makeJob({ id: "j_2", state: "done", accept_state: "unverified", result_md: "Added it" })} onSelect={vi.fn()} />
        <JobCard job={makeJob({ id: "j_3", state: "running", accept_state: "failed", check_rounds: 1 })} onSelect={vi.fn()} />
      </ul>,
    );
    // A job with no check says so on the chip itself (R10 Opus F15).
    expect(screen.getAllByText(/^Ready to land/)).toHaveLength(2);
    expect(screen.getByText("Ready to land (not checked)")).toBeInTheDocument();
    expect(screen.getAllByText("Ready to land")[0]).toHaveAttribute("title", "Next: Ready to land. Waiting on you.");
    expect(screen.getByText("Fixing check")).toBeInTheDocument();
    // The facts (Accepted, Unverified, the round) are the detail's, not the card's.
    expect(screen.queryByText("Accepted")).toBeNull();
    expect(screen.queryByText("Not checked")).toBeNull();
    expect(screen.queryByText("Done")).toBeNull();
    unmount();
  });

  it("shows what a stuck or waiting agent last said, who owns the wait, and its budget", () => {
    renderCard(
      makeJob({
        state: "blocked",
        blocked_reason: "staging is down",
        wake: "rechecks at 14:10",
        wait_owner: "job-1",
        last_message: "Staging returns 503; I will look again at 14:10.",
        budget: {
          limits: { usd: 2, tokens: 0, minutes: 0, turns: 0, source: {}, fleet: false },
          used: { usd: 1.8, tokens: 1, minutes: 1, turns: 1, measured: true, children: 0 },
          share: 0.9,
          over: "usd",
          state: "warned",
          detail: "",
        },
      }),
    );
    // Its own agent is "its agent", never "job-1" on job j_1 (R11 Opus F-new 2).
    expect(screen.getByText(/Waits on its agent: rechecks at 14:10/)).toBeInTheDocument();
    expect(screen.getByRole("note", { name: "What the agent last said" })).toHaveTextContent("Staging returns 503");
    expect(screen.getByText("Budget 90%")).toBeInTheDocument();
  });

  it("shows a job held by the fleet's usage limit as held, not stuck", () => {
    renderCard(makeJob({ stuck: true, cause: "limit", cause_text: "Hit a usage or rate limit", cause_detail: "claude's usage limit resets at 15:00" }));
    expect(screen.getByText("Held: usage limit")).toBeInTheDocument();
    expect(screen.queryByText("Stuck")).not.toBeInTheDocument();
  });
});

describe("a queued card (R11 Opus F-new 5)", () => {
  it("says whom it waits for, by the project name when it has one", () => {
    const job = makeJob({ state: "queued", cause: "", dir: "", wait_owner: "the project's lead", wake: "it takes the job when it is free" });
    expect(queuedFor(job, "Mobile")).toBe("Waits for Mobile's lead: it takes the job when it is free");
    expect(queuedFor({ ...job, wait_owner: "the orchestrator" })).toBe("Waits for the orchestrator: it takes the job when it is free");
  });
});
