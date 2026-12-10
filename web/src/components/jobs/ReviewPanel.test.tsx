import { createMemoryHistory, createRootRoute, createRoute, createRouter, RouterProvider } from "@tanstack/react-router";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { makeDetail } from "../../lib/jobFixtures";
import type { ReviewView } from "../../lib/landing";
import { renderWithClient, stubApi } from "../../test/render";
import { ReviewPanel } from "./ReviewPanel";

const view: ReviewView = {
  job_id: "j_1",
  produced: {
    branch: "job/1-retry",
    base: "main",
    diff_base: "abc",
    head: "def",
    ahead: 2,
    behind: 0,
    commits: [{ hash: "deadbeefcafe", subject: "Fetch: retry", author: "agent", at: "2026-11-26T20:00:00Z" }],
    files: [
      { path: "retry.go", status: "modified", added: 10, deleted: 2, binary: false, group: "server", churn: false },
      { path: "logo.png", status: "added", added: 0, deleted: 0, binary: true, group: "churn", churn: true },
    ],
    added: 10,
    deleted: 2,
    clean: true,
    dirty: [],
    pushed: false,
  },
  result_md: "Retries three times.",
  walkthrough_md: "## retry.go\nThe loop.",
  verified: ["go test"],
  not_verified: ["the real service"],
  reviews: [{ job_id: "j_2", round: 1, engine: "codex", state: "done", verdict: "approve", findings: "VERDICT: approve\nGood." }],
  land: {
    state: "",
    detail: "",
    torn_down: false,
    base: "main",
    branch: "job/1-retry",
    merge_mode: "merge",
    base_protected: false,
    allowed: { merge: true, pr: true, discard: true },
    confirm: { merge: "Merge job/1-retry into main with a merge commit.", pr: "Push it.", discard: "Throw it away." },
  },
};

// The live diff (components/changes) the Review tab embeds: two committed files, one viewed.
const diffFile = (path: string, viewed: boolean) => ({
  path, status: "modified", added: 3, deleted: 1, binary: false, old_blob: "a".repeat(40), new_blob: "b".repeat(40), hash: path + "-h",
  group: "server", churn: false, viewed, changed_since_viewed: false, since_available: false,
});
const summary = (scope: string) => ({
  subject: "j_1", kind: "job", label: "j_1: Retry", root: "/w", job_id: "j_1", scope, base: "abc", base_label: "where it left main", base_ref: "",
  head: "def", commits: [], files: [diffFile("retry.go", true), diffFile("store.go", false)], added: 6, deleted: 2, viewed: 1, total: 2,
  truncated: false, computed_at: "2026-11-27T10:00:00Z", revision: "r1",
  scopes: ["all", "committed", "uncommitted", "since_viewed"].map((name) => ({ name, label: name, files: 2, added: 6, deleted: 2 })),
});

function render(review: ReviewView = view, landRefusal?: string, job: Parameters<typeof makeDetail>[0] = {}) {
  const calls = stubApi((call) => {
    const changes = /^\/changes\/jobs\/j_1\?scope=(\w+)/.exec(call.path);
    if (changes) return { body: { data: summary(changes[1] ?? "all") } };
    if (call.path.startsWith("/changes/jobs/j_1/file")) return { body: { data: { path: "store.go", status: "modified", hash: "store.go-h", diff: "@@ -1,1 +1,1 @@\n-old\n+new\n", binary: false, too_large: false, cut: false, old_text: "old\n", new_text: "new\n", since: false, context: 0 } } };
    if (call.path === "/jobs/j_1/review") return { body: { data: review } };
    if (call.path.startsWith("/jobs/j_1/review/diff")) return { body: { data: { path: "retry.go", diff: "@@ -1,1 +1,2 @@\n-old\n+new\n+more\n", binary: false, cut: false } } };
    if (call.path === "/jobs/j_1/land" && landRefusal) return { status: 409, body: { error: { code: "LAND_REFUSED", message: landRefusal } } };
    if (call.path === "/jobs/j_1/land") return { body: { data: { action: "merge", detail: "Merged into main", torn_down: true } } };
    return undefined;
  });
  const root = createRootRoute();
  const home = createRoute({ getParentRoute: () => root, path: "/", component: () => <ReviewPanel job={makeDetail({ worktree_branch: "job/1-retry", state: "done", ...job })} /> });
  const router = createRouter({ routeTree: root.addChildren([home]), history: createMemoryHistory({ initialEntries: ["/"] }) });
  const { queryClient } = renderWithClient(<RouterProvider router={router} />);
  return Object.assign(calls, { queryClient });
}

describe("ReviewPanel", () => {
  it("a branch that is behind offers Update from main, and a moved branch says what the review saw (j_260)", async () => {
    const behind: ReviewView = {
      ...view,
      produced: { ...view.produced!, behind: 3 },
      land: { ...view.land, head: "def" },
      reviewed_commit: "abc1234567",
    };
    const calls = render(behind);
    expect(await screen.findByText(/it looked at/)).toHaveTextContent("abc1234");
    await userEvent.click(screen.getByRole("button", { name: "Update from main" }));
    await waitFor(() => expect(calls.some((call) => call.path === "/jobs/j_1/update-from-base" && call.method === "POST")).toBe(true));
  });

  it("a current branch offers no update", async () => {
    render();
    expect(await screen.findByText("2 commits ahead of main")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Update from main" })).not.toBeInTheDocument();
  });

  it("a job with no code changes says there is nothing to land and offers only to close it (j_114)", async () => {
    const empty: ReviewView = {
      ...view,
      produced: { ...view.produced!, ahead: 0, commits: [], files: [], added: 0, deleted: 0 },
      reviews: [],
      land: { ...view.land, head: "def", allowed: { discard: true }, why: { merge: "nothing to merge", pr: "the job changed no code" } },
    };
    const calls = render(empty, undefined, { accept_state: "no_changes" });
    expect(await screen.findByTestId("land-nothing")).toHaveTextContent("This job changed no code");
    expect(screen.queryByRole("button", { name: "Merge" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Push and open PR" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Close: remove the worktree" }));
    // Pinned to the commit it showed: a commit since is refused by the server, not deleted.
    await waitFor(() => expect(calls.find((call) => call.path === "/jobs/j_1/land")?.body).toEqual({ action: "discard", confirm: true, expected_head: "def" }));
  });

  it("shows what the job produced with the agent's account and the review beside it", async () => {
    render();
    expect(await screen.findByText("2 commits ahead of main")).toBeInTheDocument();
    expect(screen.getByText("Fetch: retry")).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "Review rounds" })).toHaveTextContent("Approved");
    // The walkthrough folds to a chevron and its first line (R11 Opus F-new 8); the body says it too.
    expect(screen.getAllByText("The loop.")).toHaveLength(2);
    expect(screen.getByRole("region", { name: "Not verified (reported by the agent)" })).toHaveTextContent("the real service");
  });

  it("embeds the live diff viewer and says how many committed files are not viewed", async () => {
    render();
    expect(await screen.findByRole("region", { name: "Changes: j_1: Retry" })).toBeInTheDocument();
    expect(await screen.findByText("1 of 2 committed files not viewed")).toBeInTheDocument();
  });

  it("lands only after a confirmation that says what will happen", async () => {
    const calls = render();
    await userEvent.click(await screen.findByRole("button", { name: "Merge" }));
    const dialog = screen.getByRole("alertdialog", { name: "Confirm Merge" });
    // Short lines first (R10 Fable F9); the server's exact sentence under "Exactly what happens".
    expect(dialog).toHaveTextContent("Merges job/1-retry into main.");
    expect(dialog).toHaveTextContent("Merge job/1-retry into main with a merge commit.");
    // The files not viewed are said once, in the facts line above the confirm, not again in it (R11 Fable).
    expect(dialog).not.toHaveTextContent("not marked viewed");
    expect(screen.getAllByText(/1 of 2 committed files not viewed/)).toHaveLength(1);
    expect(calls.some((call) => call.path === "/jobs/j_1/land")).toBe(false);
    await userEvent.click(within(dialog).getByRole("button", { name: "Yes, merge" }));
    await waitFor(() => expect(calls.find((call) => call.path === "/jobs/j_1/land")?.body).toEqual({ action: "merge", confirm: true }));
  });

  it("a refused land says why in the card, with Try again, not only in a toast (R10 Opus B7)", async () => {
    render(view, "the main checkout (/w) has uncommitted changes (README.md); commit or stash them there first. Nothing was merged");
    await userEvent.click(await screen.findByRole("button", { name: "Merge" }));
    await userEvent.click(within(screen.getByRole("alertdialog", { name: "Confirm Merge" })).getByRole("button", { name: "Yes, merge" }));
    const refused = await screen.findByTestId("land-refused");
    expect(refused).toHaveTextContent("Merge refused: the main checkout (/w) has uncommitted changes (README.md)");
    await userEvent.click(within(refused).getByRole("button", { name: "Try again" }));
    expect(screen.getByRole("alertdialog", { name: "Confirm Merge" })).toBeInTheDocument();
  });

  // R12-C1: the commit shown when the confirmation opened is the only one "Yes" may land.
  it("shows the commit it confirms, and closes the confirmation when the branch moves under it", async () => {
    const moving: ReviewView = { ...view, land: { ...view.land, head: "a".repeat(40) } };
    const calls = render(moving);
    await userEvent.click(await screen.findByRole("button", { name: "Merge" }));
    expect(screen.getByRole("alertdialog", { name: "Confirm Merge" })).toHaveTextContent("Commit aaaaaaa");
    moving.land = { ...moving.land, head: "b".repeat(40) };
    await calls.queryClient.invalidateQueries();
    expect(await screen.findByTestId("land-refused")).toHaveTextContent("The branch moved from aaaaaaa to bbbbbbb while you were confirming. Nothing was landed");
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(calls.some((call) => call.path === "/jobs/j_1/land")).toBe(false);
    // Asking again confirms the new commit, and lands that one.
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    const again = screen.getByRole("alertdialog", { name: "Confirm Merge" });
    expect(again).toHaveTextContent("Commit bbbbbbb");
    await userEvent.click(within(again).getByRole("button", { name: "Yes, merge" }));
    await waitFor(() => expect(calls.find((call) => call.path === "/jobs/j_1/land")?.body).toMatchObject({ expected_head: "b".repeat(40) }));
  });

  it("says why an action is closed", async () => {
    render({ ...view, land: { ...view.land, base_protected: true, allowed: { pr: true, discard: true }, why: { merge: "main is a protected branch" } } });
    expect(await screen.findByRole("button", { name: "Merge" })).toBeDisabled();
    expect(screen.getByText(/Merge: main is a protected branch/)).toBeInTheDocument();
  });
});
