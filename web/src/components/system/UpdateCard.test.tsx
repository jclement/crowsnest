import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { HIDDEN_UPDATE_KEY, hideUpdate } from "../../lib/update";
import { renderWithClient, stubApi, type Call } from "../../test/render";
import { UpdateCard } from "./UpdateCard";

const BREW = "brew update && brew upgrade --cask crowsnest";
const current = { status: "ok", version: "v1.0.0", update_available: false, update_method: "self", update_command: "crowsnest update" };
const newer = {
  ...current,
  update_available: true,
  latest_version: "v1.1.0",
  release_url: "https://github.com/jclement/crowsnest/releases/tag/v1.1.0",
};

function serve(health: Record<string, unknown>, route: (call: Call) => { status?: number; body: unknown } | undefined = () => undefined) {
  return stubApi((call) => route(call) ?? (call.path === "/health" ? { body: { data: health } } : undefined));
}

const updateButton = { name: /^Update and restart/ };

afterEach(() => {
  vi.unstubAllGlobals();
  hideUpdate(null);
});

describe("UpdateCard", () => {
  it("installs only after the confirmation, then waits for the new version", async () => {
    let installed = false;
    const calls = stubApi((call) => {
      if (call.path === "/admin/update") {
        installed = true;
        return { body: { data: { updated: true, version: "v1.1.0", restarting: true } } };
      }
      return call.path === "/health" ? { body: { data: installed ? { ...current, version: "v1.1.0" } : newer } } : undefined;
    });
    const user = userEvent.setup();
    renderWithClient(<UpdateCard />);
    expect(await screen.findByRole("link", { name: /Release notes/ })).toHaveAttribute("href", newer.release_url);
    await user.click(screen.getByRole("button", updateButton));
    expect(screen.getByText(/Running agents keep running in herdr/)).toBeInTheDocument();
    expect(calls.some((call) => call.path === "/admin/update")).toBe(false);
    await user.click(screen.getByRole("button", { name: "Update and restart" }));
    expect(await screen.findByText(/Now running/)).toHaveTextContent("Now running v1.1.0.");
    expect(screen.getByRole("button", { name: "Reload the page" })).toBeInTheDocument();
  });

  it("shows the server's message when the update fails, and can try again", async () => {
    serve(newer, (call) =>
      call.path === "/admin/update" ? { status: 502, body: { error: { code: "UPDATE_FAILED", message: "The update could not be verified; nothing was changed." } } } : undefined,
    );
    const user = userEvent.setup();
    renderWithClient(<UpdateCard />);
    await user.click(await screen.findByRole("button", updateButton));
    await user.click(screen.getByRole("button", { name: "Update and restart" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Not updated. The update could not be verified; nothing was changed.");
    expect(screen.getByRole("button", updateButton)).toBeEnabled();
  });

  it("waits for the new version when a proxy answers because crowsnest is already restarting", async () => {
    let installed = false;
    stubApi((call) => {
      if (call.path === "/admin/update") {
        installed = true;
        return { status: 502, body: null };
      }
      return call.path === "/health" ? { body: { data: installed ? { ...current, version: "v1.1.0" } : newer } } : undefined;
    });
    const user = userEvent.setup();
    renderWithClient(<UpdateCard />);
    await user.click(await screen.findByRole("button", updateButton));
    await user.click(screen.getByRole("button", { name: "Update and restart" }));
    expect(await screen.findByText(/Now running/)).toBeInTheDocument();
  });

  it("gives a Homebrew install its command and no update button", async () => {
    serve({ ...newer, update_method: "homebrew", update_command: BREW });
    renderWithClient(<UpdateCard />);
    expect(await screen.findByText(BREW)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: `Copy ${BREW}` })).toBeInTheDocument();
    expect(screen.queryByRole("button", updateButton)).toBeNull();
  });

  it.each([
    ["container", "docker compose pull && docker compose up -d", /pull the new image/],
    ["dev", "git pull && mise run build", /development build/],
  ])("says how a %s install is updated, with nothing to check or install", async (method, command, words) => {
    serve({ ...current, update_method: method, update_command: command });
    renderWithClient(<UpdateCard />);
    expect(await screen.findByText(words)).toBeInTheDocument();
    expect(screen.getByText(command)).toBeInTheDocument();
    expect(screen.queryByRole("button", updateButton)).toBeNull();
    expect(screen.queryByRole("button", { name: "Check now" })).toBeNull();
  });

  it("is not there when the server names no method (--demo)", async () => {
    const calls = serve({ status: "ok", version: "v1.0.0", update_available: false });
    const { container } = renderWithClient(<UpdateCard />);
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(container.querySelector("#update")).toBeNull();
  });

  it("Check now shows what it found", async () => {
    serve(current, (call) => (call.path === "/admin/update/check" ? { body: { data: { ...newer, checked_at: "2026-11-30T12:00:00Z" } } } : undefined));
    const user = userEvent.setup();
    renderWithClient(<UpdateCard />);
    expect(await screen.findByText(/No newer release is known/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Check now" }));
    expect(await screen.findByText(/crowsnest v1\.1\.0 is available\./)).toBeInTheDocument();
    expect(screen.getByRole("button", updateButton)).toBeInTheDocument();
  });

  it("hides the header notice for this release, and shows it again", async () => {
    serve(newer);
    const user = userEvent.setup();
    renderWithClient(<UpdateCard />);
    await user.click(await screen.findByRole("button", { name: "Hide the header notice for v1.1.0" }));
    expect(localStorage.getItem(HIDDEN_UPDATE_KEY)).toBe("v1.1.0");
    await user.click(screen.getByRole("button", { name: "Show the header notice again" }));
    expect(localStorage.getItem(HIDDEN_UPDATE_KEY)).toBeNull();
  });
});
