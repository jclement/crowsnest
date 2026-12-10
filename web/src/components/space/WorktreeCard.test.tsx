import { describe, expect, it } from "vitest";
import type { Job } from "../../lib/jobs";
import { jobsInFolder } from "./WorktreeCard";

const job = (id: string, work_dir: string, extra: Partial<Job> = {}) => ({ id, work_dir, dir: "", ...extra }) as Job;

describe("a Space's worktree", () => {
  it("holds the jobs working in that folder, newest first, without reviewers", () => {
    const jobs = [job("j_9", "/wt/a"), job("j_10", "", { dir: "/wt/a" }), job("j_11", "/wt/b"), job("j_12", "/wt/a", { review_of: "j_9" })];
    expect(jobsInFolder(jobs, "/wt/a").map((item) => item.id)).toEqual(["j_10", "j_9"]);
  });
});
