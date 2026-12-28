import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Tab } from "../../lib/types";
import { renderWithClient, stubApi } from "../../test/render";
import { SpaceTabStrip } from "./SpaceTabs";

function strip(active = "w1:t2", conflict = false) {
  const user = userEvent.setup();
  const calls = stubApi(({path}) => {
    if (path === "/jobs") return { body: { data: [] } };
    if (path === "/projects") return { body: { data: { projects: [] } } };
    if (path === "/agent-names" || path === "/orchestrator") return { body: { data: {} } };
    if (path === "/tabs/w1%3At2/close") return conflict
      ? { status: 409, body: { error: { code: "CONFLICT", message: "This terminal changed." } } }
      : { body: { data: null } };
  });
  const tabs: Tab[] = ["lead", "terminal", "terminal 2"].map((label, i) => ({
    id: `w1:t${i+1}`, number: i+1, label, can_close: i !== 0, focused: false, agent_status: "unknown",
    panes: [{ id: `w1:p${i+1}`, cwd: "/code/be", title: "", focused: false, agent_status: "unknown", agent: null }],
  }));
  const pick = vi.fn();
  const { queryClient } = renderWithClient(<SpaceTabStrip id="project" label="Project" tabs={tabs} value={active} onChange={pick} />);
  return { user, pick, queryClient, posts: () => calls.filter((call) => call.method === "POST") };
}

describe("Closing a Space terminal", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("asks before closing and moves to the next tab only after success", async () => {
    const {user, pick, posts} = strip();
    expect(screen.queryByRole("button", {name: "Close lead tab"})).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", {name: "Close terminal tab"}));
    expect(screen.getByRole("dialog")).toHaveTextContent("Running commands may stop");
    expect(screen.getByRole("dialog")).toHaveTextContent("/code/be");
    await user.click(screen.getByRole("button", {name: "Cancel"}));
    expect(posts()).toHaveLength(0);
    screen.getByRole("tab", {name: "terminal"}).focus();
    await user.keyboard("{Delete}");
    await user.click(screen.getByRole("button", {name: "Close terminal"}));
    await waitFor(() => expect(pick).toHaveBeenCalledWith("w1:t3"));
    expect(posts()).toEqual([{method:"POST",path:"/tabs/w1%3At2/close",body:{pane_id:"w1:p2"}}]);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
  it("dismisses after confirmation even while the fleet refresh is pending", async () => {
    const { user, pick, queryClient } = strip();
    const refresh = vi.spyOn(queryClient, "invalidateQueries").mockReturnValue(new Promise<void>(() => {}));
    await user.click(screen.getByRole("button", { name: "Close terminal tab" }));
    await user.click(screen.getByRole("button", { name: "Close terminal" }));
    await waitFor(() => expect(pick).toHaveBeenCalledWith("w1:t3"));
    expect(refresh).toHaveBeenCalled();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
  it("leaves the selected tab alone when closing another tab", async () => {
    const {user, pick} = strip("w1:t1");
    await user.click(screen.getByRole("button", {name: "Close terminal tab"}));
    await user.click(screen.getByRole("button", {name: "Close terminal"}));
    await screen.findByText("Closed terminal");
    expect(pick).not.toHaveBeenCalled();
  });
  it("shows a refusal without navigating away", async () => {
    const {user, pick} = strip("w1:t2", true);
    await user.click(screen.getByRole("button", {name: "Close terminal tab"}));
    await user.click(screen.getByRole("button", {name: "Close terminal"}));
    expect(await screen.findByRole("alert")).toHaveTextContent("This terminal changed.");
    expect(pick).not.toHaveBeenCalled();
  });
});
