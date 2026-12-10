import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { applyOrder, moveId, moveOnto } from "../../lib/projectOrder";
import { makeProjectList } from "../../lib/projectFixtures";
import { useProjects } from "../../lib/queries";
import { renderWithClient, stubApi } from "../../test/render";
import { ProjectArrange } from "./ProjectArrange";

afterEach(() => vi.unstubAllGlobals());

describe("project order", () => {
  it("moves one step, and not past an end", () => {
    expect(moveId([1, 2, 3], 2, -1)).toEqual([2, 1, 3]);
    expect(moveId([1, 2, 3], 2, 1)).toEqual([1, 3, 2]);
    const ids = [1, 2, 3];
    expect(moveId(ids, 1, -1)).toBe(ids);
    expect(moveId(ids, 3, 1)).toBe(ids);
    expect(moveId(ids, 9, 1)).toBe(ids);
  });

  it("moves one onto another's place, either way", () => {
    expect(moveOnto([1, 2, 3], 1, 3)).toEqual([2, 3, 1]);
    expect(moveOnto([1, 2, 3], 3, 1)).toEqual([3, 1, 2]);
    const ids = [1, 2, 3];
    expect(moveOnto(ids, 2, 2)).toBe(ids);
    expect(moveOnto(ids, 9, 1)).toBe(ids);
    expect(moveOnto(ids, 1, 9)).toBe(ids);
  });

  it("applies an order, leaving a project it does not name in its place", () => {
    const list = [{ id: 1 }, { id: 2 }, { id: 3 }, { id: 4 }];
    expect(applyOrder(list, [4, 1, 2]).map((item) => item.id)).toEqual([4, 1, 3, 2]);
  });
});

function Harness() {
  const projects = useProjects();
  return <ProjectArrange projects={projects.data?.projects ?? []} />;
}

const names = () => screen.getAllByRole("listitem").map((item) => item.textContent);

/** A server that holds the order; `post` answers each save. */
function server(post: () => Promise<{ status?: number; body: unknown }>) {
  const list = makeProjectList();
  const calls = stubApi(async (call) => {
    if (call.method === "GET") return { body: { data: list } };
    if (call.path !== "/projects/order") return undefined;
    const answer = await post();
    if (!answer.status) list.projects = applyOrder(list.projects, (call.body as { ids: number[] }).ids);
    return answer;
  });
  return { list, calls };
}

describe("ProjectArrange", () => {
  it("shows a move at once, sends every id in order, and keeps focus for the next press", async () => {
    let release = () => {};
    const held = new Promise<void>((resolve) => (release = resolve));
    const { list, calls } = server(async () => {
      await held;
      return { body: { data: {} } };
    });
    const [first, second, third] = list.projects.map((project) => project);
    renderWithClient(<Harness />);
    await screen.findByRole("button", { name: `Move ${first!.name} up` });
    expect(screen.getByRole("button", { name: `Move ${first!.name} up` })).toBeDisabled();
    expect(screen.getByRole("button", { name: `Move ${third!.name} down` })).toBeDisabled();

    // By keyboard: the first project goes to the end, one press at a time.
    screen.getByRole("button", { name: `Move ${first!.name} down` }).focus();
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(names()).toEqual([second!.name, first!.name, third!.name]));
    expect(screen.getByRole("button", { name: `Move ${first!.name} down` })).toHaveFocus();
    expect(screen.getByRole("status")).toHaveTextContent(`${first!.name} moved to 2 of 3`);
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(names()).toEqual([second!.name, third!.name, first!.name]));
    // At the end its Down is disabled: focus goes to its Up.
    expect(screen.getByRole("button", { name: `Move ${first!.name} up` })).toHaveFocus();

    // The saves go one at a time, so the last one wins on the server.
    expect(calls.filter((call) => call.method === "POST")).toHaveLength(1);
    release();
    await waitFor(() => expect(calls.filter((call) => call.method === "POST")).toHaveLength(2));
    expect(calls.filter((call) => call.method === "POST").map((call) => call.body)).toEqual([
      { ids: [second!.id, first!.id, third!.id] },
      { ids: [second!.id, third!.id, first!.id] },
    ]);
    await waitFor(() => expect(names()).toEqual([second!.name, third!.name, first!.name]));
  });

  it("goes back to the server's order when queued saves fail, even with the server gone", async () => {
    let fail = () => {};
    const held = new Promise<void>((resolve) => (fail = resolve));
    let gone = false;
    const list = makeProjectList();
    const before = list.projects.map((project) => project.name);
    const calls = stubApi(async (call) => {
      if (call.method === "GET" && !gone) return { body: { data: list } };
      await held;
      gone = true;
      return { status: 503, body: { error: { code: "UNAVAILABLE", message: "Unreachable." } } };
    });
    renderWithClient(<Harness />);
    const down = await screen.findByRole("button", { name: `Move ${before[0]} down` });
    await userEvent.click(down);
    await waitFor(() => expect(names()).toEqual([before[1], before[0], before[2]]));
    await userEvent.click(screen.getByRole("button", { name: `Move ${before[0]} down` }));
    await waitFor(() => expect(names()).toEqual([before[1], before[2], before[0]]));
    fail();
    await waitFor(() => expect(calls.filter((call) => call.method === "POST")).toHaveLength(2));
    await waitFor(() => expect(names()).toEqual(before));
    expect(await screen.findAllByText("The new order was not saved")).toHaveLength(1);
  });

  it("keeps the first save's order when only the second fails", async () => {
    let release = () => {};
    const held = new Promise<void>((resolve) => (release = resolve));
    let saves = 0;
    const { list } = server(async () => {
      await held;
      return ++saves === 1 ? { body: { data: {} } } : { status: 500, body: { error: { code: "INTERNAL_ERROR", message: "No." } } };
    });
    const before = list.projects.map((project) => project.name);
    renderWithClient(<Harness />);
    await userEvent.click(await screen.findByRole("button", { name: `Move ${before[0]} down` }));
    await waitFor(() => expect(names()).toEqual([before[1], before[0], before[2]]));
    await userEvent.click(screen.getByRole("button", { name: `Move ${before[0]} down` }));
    release();
    expect(await screen.findByText("The new order was not saved")).toBeInTheDocument();
    await waitFor(() => expect(names()).toEqual([before[1], before[0], before[2]]));
  });

  it("does not pull focus back to an arrow once the user has moved on", async () => {
    const { list } = server(async () => ({ body: { data: {} } }));
    const before = list.projects.map((project) => project.name);
    const { queryClient } = renderWithClient(
      <>
        <button type="button">Elsewhere</button>
        <Harness />
      </>,
    );
    await userEvent.click(await screen.findByRole("button", { name: `Move ${before[0]} down` }));
    await waitFor(() => expect(names()).toEqual([before[1], before[0], before[2]]));
    const elsewhere = screen.getByRole("button", { name: "Elsewhere" });
    elsewhere.focus();
    list.projects = [...list.projects].reverse(); // another device
    await queryClient.invalidateQueries();
    await waitFor(() => expect(names()).toEqual([before[2], before[0], before[1]]));
    expect(elsewhere).toHaveFocus();
  });

  it("takes a row dragged with a mouse, and offers no drag without one", async () => {
    const { list, calls } = server(async () => ({ body: { data: {} } }));
    const before = list.projects.map((project) => project.name);
    const rows = () => screen.getAllByRole("listitem");
    const touch = renderWithClient(<Harness />);
    await screen.findByRole("button", { name: `Move ${before[0]} up` });
    expect(rows()[0]).toHaveAttribute("draggable", "false");
    touch.unmount();

    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query === "(pointer: fine)", addEventListener() {}, removeEventListener() {} }));
    renderWithClient(<Harness />);
    await screen.findByRole("button", { name: `Move ${before[0]} up` });
    expect(rows()[0]).toHaveAttribute("draggable", "true");
    const dataTransfer = { setData() {}, effectAllowed: "" };
    fireEvent.dragStart(rows()[2]!, { dataTransfer });
    fireEvent.dragOver(rows()[0]!, { dataTransfer });
    fireEvent.drop(rows()[0]!, { dataTransfer });
    await waitFor(() => expect(names()).toEqual([before[2], before[0], before[1]]));
    await waitFor(() => expect(calls.filter((call) => call.method === "POST")).toHaveLength(1));
  });

  it("puts the order back and says so when the save fails", async () => {
    let fail = () => {};
    const held = new Promise<void>((resolve) => (fail = resolve));
    const { list } = server(async () => {
      await held;
      return { status: 500, body: { error: { code: "INTERNAL_ERROR", message: "The projects could not be saved." } } };
    });
    const before = list.projects.map((project) => project.name);
    renderWithClient(<Harness />);
    await userEvent.click(await screen.findByRole("button", { name: `Move ${before[1]} up` }));
    await waitFor(() => expect(names()).toEqual([before[1], before[0], before[2]]));
    fail();
    await waitFor(() => expect(names()).toEqual(before));
    expect(await screen.findByText("The new order was not saved")).toBeInTheDocument();
  });
});
