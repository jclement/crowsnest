// A project's actions: the Details card, the right-click on its row, and the lead card, which no
// longer holds Archive and offers Restart lead when the lead is stuck.
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { makeLead, makeProject } from "../../lib/projectFixtures";
import type { ProjectClosePlan, ProjectCloseResult } from "../../lib/projects";
import { renderWithClient, stubApi } from "../../test/render";
import { LeadControls } from "./LeadControls";
import { ProjectActionsCard, ProjectRightClick } from "./ProjectActions";

vi.mock("@tanstack/react-router", () => ({ useNavigate: () => vi.fn() }));
afterEach(() => vi.unstubAllGlobals());

const plan = (over: Partial<ProjectClosePlan> = {}): ProjectClosePlan => ({
  archived: false,
  lead_running: true,
  lead_start: "open",
  jobs: [{ id: "j_7", title: "Fix the tree", state: "running" }],
  checks: [],
  spaces: [{ id: "w2", label: "Crowsnest", kind: "project", panes: [{ id: "p1", tab: "terminal", running: ["vite"], unknown: false }] }],
  unsaved: [{ path: "/w/j_7", branch: "job/7", main: false, job: { id: "j_7", title: "Fix the tree" }, text: "2 changed files" }],
  unread: 0,
  no_remote: false,
  holdings: { jobs: 2, live: 1, schedules: 1, pages: 0, questions: 1, approvals: 0 },
  fingerprint: "f1",
  ...over,
});

const stubClose = (result: ProjectCloseResult = { done: true, archived: true, steps: [] }, shown = plan()) =>
  stubApi((call) => {
    if (call.path !== "/projects/crowsnest/close") return undefined;
    return { body: { data: call.method === "POST" ? result : shown } };
  });
const posts = (calls: { method: string; body?: unknown }[]) => calls.filter((call) => call.method === "POST").map((call) => call.body);

describe("project actions", () => {
  it("archives only after showing what stops and what is not saved", async () => {
    const calls = stubClose();
    renderWithClient(<ProjectActionsCard project={makeProject()} onEdit={vi.fn()} />);
    expect(screen.queryByRole("button", { name: "Delete project" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Archive project" }));
    const sheet = screen.getByRole("dialog", { name: "Archive Crowsnest?" });
    const stops = await within(sheet).findByRole("region", { name: "Stops" });
    expect(stops).toHaveTextContent("Its lead");
    expect(stops).toHaveTextContent("j_7 Fix the tree");
    expect(stops).toHaveTextContent("terminal · running vite");
    expect(stops).toHaveTextContent("1 open question will go unanswered");
    expect(within(sheet).getByRole("region", { name: /Not saved/ })).toHaveTextContent("2 changed files in j_7 Fix the tree");
    expect(posts(calls)).toHaveLength(0);
    await userEvent.click(within(sheet).getByRole("button", { name: "Archive" }));
    await waitFor(() => expect(posts(calls)).toEqual([{ confirm: true, fingerprint: "f1", archive: true }]));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("closes without archiving, and says what may start it again", async () => {
    const calls = stubClose({ done: true, archived: false, steps: [] });
    renderWithClient(<ProjectActionsCard project={makeProject()} onEdit={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Close project" }));
    const sheet = screen.getByRole("dialog", { name: "Close Crowsnest?" });
    expect(await within(sheet).findByText(/Its lead starts again when you open the project. Any schedules it has stay as they are./)).toBeInTheDocument();
    await userEvent.click(within(sheet).getByRole("button", { name: "Close project" }));
    await waitFor(() => expect(posts(calls)).toEqual([{ confirm: true, fingerprint: "f1", archive: false }]));
  });

  it("waits for a running check", async () => {
    stubClose(undefined, plan({ checks: [{ id: "j_5", title: "Add a page" }] }));
    renderWithClient(<ProjectActionsCard project={makeProject()} onEdit={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Close project" }));
    const sheet = screen.getByRole("dialog", { name: "Close Crowsnest?" });
    expect(await within(sheet).findByText(/still checking j_5/)).toBeInTheDocument();
    expect(within(sheet).queryByRole("button", { name: "Close project" })).toBeNull();
    expect(within(sheet).getByRole("button", { name: "Look again" })).toBeEnabled();
  });

  it("keeps the sheet open on what did not stop, and says it was not archived", async () => {
    stubClose({ done: false, archived: false, steps: [{ text: "Closed Crowsnest", ok: false, error: "herdr said no" }] });
    renderWithClient(<ProjectActionsCard project={makeProject()} onEdit={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Archive project" }));
    const sheet = screen.getByRole("dialog", { name: "Archive Crowsnest?" });
    await within(sheet).findByRole("region", { name: "Stops" });
    await userEvent.click(within(sheet).getByRole("button", { name: "Archive" }));
    expect(await within(sheet).findByRole("alert")).toHaveTextContent("Not everything stopped, so it was not archived.");
    expect(within(sheet).getByRole("list", { name: "What happened" })).toHaveTextContent("herdr said no");
    expect(within(sheet).getByRole("button", { name: "Look again" })).toBeInTheDocument();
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

  it("offers Edit, Close and Archive on a right-click of the row, and nothing until then", async () => {
    stubClose();
    renderWithClient(
      <ProjectRightClick project={makeProject()}>
        <a href="#crowsnest">Crowsnest</a>
      </ProjectRightClick>,
    );
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    fireEvent.contextMenu(screen.getByRole("link", { name: "Crowsnest" }));
    const menu = screen.getByRole("menu", { name: "Crowsnest actions" });
    expect(within(menu).getByRole("menuitem", { name: "Edit project" })).toHaveFocus();
    expect(within(menu).getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Edit project", "Close project", "Archive project"]);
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
