// A project's actions: the Details card, the right-click on its row, and the lead card, which no
// longer holds Archive and offers Restart lead when the lead is stuck.
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { makeLead, makeProject } from "../../lib/projectFixtures";
import { renderWithClient, stubApi } from "../../test/render";
import { LeadControls } from "./LeadControls";
import { ProjectActionsCard, ProjectRightClick } from "./ProjectActions";

vi.mock("@tanstack/react-router", () => ({ useNavigate: () => vi.fn() }));
afterEach(() => vi.unstubAllGlobals());

const stubUpdate = () =>
  stubApi((call) => (call.method === "PUT" && call.path === "/projects/crowsnest" ? { body: { data: makeProject({ archived: true }) } } : undefined));

describe("project actions", () => {
  it("archives from the Details card only after the confirmation", async () => {
    const calls = stubUpdate();
    renderWithClient(<ProjectActionsCard project={makeProject()} onEdit={vi.fn()} />);
    expect(screen.queryByRole("button", { name: "Delete project" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Archive project" }));
    expect(calls.filter((call) => call.method === "PUT")).toHaveLength(0);
    await userEvent.click(within(screen.getByRole("dialog", { name: "Archive Crowsnest?" })).getByRole("button", { name: "Archive" }));
    await waitFor(() => expect(calls.find((call) => call.method === "PUT")?.body).toEqual({ archived: true }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("unarchives from the card of an archived project, which also offers Delete", async () => {
    const calls = stubApi((call) => {
      if (call.method === "PUT") return { body: { data: makeProject() } };
      if (call.path.includes("/delete")) return { body: { data: { allowed: true, why: "", dir: "/src/crowsnest", holdings: { jobs: 0 } } } };
      return undefined;
    });
    renderWithClient(<ProjectActionsCard project={makeProject({ archived: true })} onEdit={vi.fn()} />);
    expect(screen.queryByRole("button", { name: "Archive project" })).not.toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "Delete project" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Unarchive project" }));
    await waitFor(() => expect(calls.find((call) => call.method === "PUT")?.body).toEqual({ archived: false }));
  });

  it("offers Edit and Archive on a right-click of the row, and nothing until then", async () => {
    stubUpdate();
    renderWithClient(
      <ProjectRightClick project={makeProject()}>
        <a href="#crowsnest">Crowsnest</a>
      </ProjectRightClick>,
    );
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    fireEvent.contextMenu(screen.getByRole("link", { name: "Crowsnest" }));
    const menu = screen.getByRole("menu", { name: "Crowsnest actions" });
    expect(within(menu).getByRole("menuitem", { name: "Edit project" })).toHaveFocus();
    expect(within(menu).getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Edit project", "Archive project"]);
    await userEvent.click(within(menu).getByRole("menuitem", { name: "Archive project" }));
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(screen.getByRole("dialog", { name: "Archive Crowsnest?" })).toBeInTheDocument();
  });

  it("leaves Archive out of the lead's More menu", async () => {
    renderWithClient(<LeadControls project={makeProject()} />);
    expect(screen.queryByRole("button", { name: "Restart lead" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "More" }));
    expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Poke now", "Restart", "New conversation", "Stop lead"]);
  });

  it.each(["blocked", "needs_terminal", "failed"] as const)("shows Restart lead for a %s lead, confirmed first", async (state) => {
    renderWithClient(<LeadControls project={makeProject({ lead: makeLead({ state }) })} />);
    await userEvent.click(screen.getByRole("button", { name: "Restart lead" }));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });
});
