// Unarchiving from the New project sheet: the fold of archived projects, and the offer when the
// folder chosen is an archived project's.
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { makeProject } from "../../lib/projectFixtures";
import { renderWithClient, stubApi, type Call } from "../../test/render";
import { ToastProvider } from "../ui/Toast";
import { NewProjectSheet } from "./ProjectSheets";

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => vi.fn(),
  Link: ({ children }: { children: React.ReactNode }) => <a href="#project">{children}</a>,
}));
afterEach(() => vi.unstubAllGlobals());

const old = makeProject({ id: 7, slug: "handbook", name: "Handbook", archived: true });
const facts = (path: string, archived: boolean) => ({
  path, resolved: path, label: path, name: "handbook", git: true, worktree: false, agents_md: false, claude_md: false, is_home: false, is_filesystem_root: false,
  project: null, contains: [], archived: archived ? { id: 7, slug: "handbook", name: "Handbook", dir: "/src/handbook", exact: true } : null,
});

function stub({ list = [old], refuse = false } = {}) {
  return stubApi((call: Call) => {
    if (call.method === "PUT") {
      return refuse ? { status: 400, body: { error: { code: "VALIDATION", message: "it overlaps project Docs" } } } : { body: { data: makeProject({ slug: "handbook" }) } };
    }
    if (call.path === "/projects?archived=1") return { body: { data: { projects: [makeProject(), ...list], unfiled: {} } } };
    if (call.path === "/projects") return { body: { data: { projects: [makeProject()], unfiled: {} } } };
    if (call.path.startsWith("/browse/facts")) {
      const path = new URL(call.path, "http://x").searchParams.get("path") ?? "";
      // A link to the archived folder: only the server's resolved comparison can know it.
      return { body: { data: facts(path, path === "/link/handbook") } };
    }
    return undefined;
  });
}

function renderSheet() {
  const onClose = vi.fn();
  const onUnarchived = vi.fn();
  renderWithClient(
    <ToastProvider>
      <NewProjectSheet open onClose={onClose} onUnarchived={onUnarchived} />
    </ToastProvider>,
  );
  return { onClose, onUnarchived };
}

describe("unarchiving from New project", () => {
  it("folds the archived projects away until opened, then unarchives one and closes", async () => {
    const calls = stub();
    const { onClose, onUnarchived } = renderSheet();
    const toggle = await screen.findByRole("button", { name: "Archived projects (1)" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: "Unarchive Handbook" })).not.toBeInTheDocument();
    await userEvent.click(toggle);
    const section = screen.getByRole("region", { name: "Archived projects" });
    expect(within(section).getByText("/src/handbook")).toBeInTheDocument();
    await userEvent.click(within(section).getByRole("button", { name: "Unarchive Handbook" }));
    await waitFor(() => expect(onUnarchived).toHaveBeenCalledWith("handbook"));
    expect(onClose).toHaveBeenCalled();
    expect(calls.find((call) => call.method === "PUT")).toMatchObject({ path: "/projects/handbook", body: { archived: false } });
    expect(screen.getByText("Handbook unarchived")).toBeInTheDocument();
  });

  it("has no section when nothing is archived", async () => {
    const calls = stub({ list: [] });
    renderSheet();
    await waitFor(() => expect(calls.some((call) => call.path === "/projects?archived=1")).toBe(true));
    expect(screen.queryByRole("region", { name: "Archived projects" })).not.toBeInTheDocument();
  });

  it("stays open and says why when the server refuses", async () => {
    stub({ refuse: true });
    const { onClose, onUnarchived } = renderSheet();
    await userEvent.click(await screen.findByRole("button", { name: "Archived projects (1)" }));
    await userEvent.click(screen.getByRole("button", { name: "Unarchive Handbook" }));
    expect(await screen.findByText("it overlaps project Docs")).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
    expect(onUnarchived).not.toHaveBeenCalled();
  });

  it.each([
    ["as written, with a trailing slash", "/src/handbook/"],
    ["through a link, which the folder's facts resolve", "/link/handbook"],
  ])("offers to unarchive an archived project's folder (%s) instead of making a second one", async (_, typed) => {
    const calls = stub();
    const { onUnarchived } = renderSheet();
    await userEvent.type(screen.getByLabelText(/^Directory/), typed);
    const offer = await screen.findByRole("alert");
    expect(offer).toHaveTextContent("This folder is the archived project Handbook. Unarchive it?");
    expect(screen.getByRole("button", { name: "Create project" })).toBeDisabled();
    await userEvent.click(within(offer).getByRole("button", { name: "Unarchive Handbook" }));
    await waitFor(() => expect(onUnarchived).toHaveBeenCalledWith("handbook"));
    expect(calls.some((call) => call.method === "POST")).toBe(false);
  });
});
