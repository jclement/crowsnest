import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Job } from "../../lib/jobs";
import type { Workspace } from "../../lib/types";
import { renderWithClient, stubApi } from "../../test/render";
import { jobsInFolder, WorktreeCard } from "./WorktreeCard";

const job = (id: string, work_dir: string, extra: Partial<Job> = {}) => ({ id, work_dir, dir: "", ...extra }) as Job;

const space = (linked: boolean) => ({ id: "w1", worktree: { checkout_path: "/wt/a", is_linked_worktree: linked } }) as Workspace;

describe("a Space's worktree", () => {
  it("has a card only when the checkout is a linked worktree", async () => {
    // No router here: the card without a linked worktree must render nothing at all.
    const calls = stubApi(() => ({ body: { data: [job("j_1", "/wt/a")] } }));
    const { container } = renderWithClient(<WorktreeCard workspace={space(false)} />);
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(calls.length).toBeGreaterThan(0);
    expect(screen.queryByRole("region", { name: "This worktree" })).toBeNull();
    expect(container.querySelector("section")).toBeNull();
  });

  it("holds the jobs working in that folder, newest first, without reviewers", () => {
    const jobs = [job("j_9", "/wt/a"), job("j_10", "", { dir: "/wt/a" }), job("j_11", "/wt/b"), job("j_12", "/wt/a", { review_of: "j_9" })];
    expect(jobsInFolder(jobs, "/wt/a").map((item) => item.id)).toEqual(["j_10", "j_9"]);
  });
});
