import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { makeProjectList } from "../../lib/projectFixtures";
import { ProjectSwitcher } from "./ProjectSwitcher";

describe("ProjectSwitcher", () => {
  it("offers All, each project and Unfiled, each named with its counts in the one set of words", async () => {
    const onChange = vi.fn();
    render(<ProjectSwitcher list={makeProjectList()} value={{ kind: "project", slug: "website" }} onChange={onChange} />);
    const options = screen.getAllByRole("radio");
    // The accessible name says it in words; a queued job is never counted as running (R11 Opus N-B3).
    expect(options.map((option) => option.getAttribute("aria-label"))).toEqual([
      "All: 2 need you · 4 running · 1 queued",
      "Crowsnest: 1 need you · 2 running · 1 queued",
      "Website: 1 running",
      "Infra: nothing live",
      "Unfiled: 1 need you · 1 running",
    ]);
    expect(screen.getByRole("radio", { name: /^Website/ })).toHaveAttribute("aria-checked", "true");
    await userEvent.click(screen.getByRole("radio", { name: /^Unfiled/ }));
    expect(onChange).toHaveBeenCalledWith({ kind: "unfiled" });
    await userEvent.click(screen.getByRole("radio", { name: /^All/ }));
    expect(onChange).toHaveBeenLastCalledWith({ kind: "all" });
  });
});
