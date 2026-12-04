import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { makeProjectList } from "../../lib/projectFixtures";
import { ProjectSwitcher } from "./ProjectSwitcher";

describe("ProjectSwitcher", () => {
  it("is a dropdown of All, each project and Unfiled, each named with its counts in the one set of words", async () => {
    const onChange = vi.fn();
    render(<ProjectSwitcher list={makeProjectList()} value={{ kind: "project", slug: "website" }} onChange={onChange} />);
    const select = screen.getByRole("combobox", { name: "Project" });
    // A queued job is never counted as running (R11 Opus N-B3).
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual([
      "All projects — 2 need you · 4 running · 1 queued",
      "Crowsnest — 1 need you · 2 running · 1 queued",
      "Website — 1 running",
      "Infra",
      "Unfiled — 1 need you · 1 running",
    ]);
    expect(select).toHaveValue("website");
    await userEvent.selectOptions(select, "unfiled");
    expect(onChange).toHaveBeenCalledWith({ kind: "unfiled" });
    await userEvent.selectOptions(select, "");
    expect(onChange).toHaveBeenLastCalledWith({ kind: "all" });
  });
});
