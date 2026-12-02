// RepoConfigBanner: a folder's own Codex or agy configuration is listed with why jobs of that
// engine wait, and "Allow it for … jobs" sends the fingerprint the page showed to that engine's route.
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { makeProject } from "../../lib/projectFixtures";
import { renderWithClient, stubApi } from "../../test/render";
import { RepoConfigBanner } from "./RepoConfigBanner";

afterEach(() => vi.unstubAllGlobals());

describe("RepoConfigBanner", () => {
  it("lists the folder's .agents/ files, says why agy jobs wait, and allows exactly what it showed", async () => {
    const project = makeProject({
      slug: "app",
      agy_config: { files: [".agents/hooks.json", ".agents/plugins/p/mcp_config.json"], fingerprint: "fp-agy", seen: false },
    });
    const calls = stubApi((call) => (call.method === "POST" ? { body: { data: { ...project, agy_config: { ...project.agy_config!, seen: true } } } } : undefined));
    renderWithClient(<RepoConfigBanner project={project} engine="agy" />);
    expect(screen.getByText(/carries its own agy configuration/)).toBeInTheDocument();
    expect(screen.getByText(/crowsnest trusts the folder for agy's session/)).toBeInTheDocument();
    expect(screen.getByText(".agents/plugins/p/mcp_config.json")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Allow it for agy jobs" }));
    await waitFor(() => expect(calls.find((call) => call.method === "POST")).toMatchObject({ path: "/projects/app/agy-config", body: { fingerprint: "fp-agy" } }));
  });

  it("keeps Codex's banner on Codex's route", async () => {
    const project = makeProject({ slug: "app", codex_config: { files: [".codex/hooks.json"], fingerprint: "fp-codex", seen: false } });
    const calls = stubApi((call) => (call.method === "POST" ? { body: { data: project } } : undefined));
    renderWithClient(<RepoConfigBanner project={project} engine="codex" />);
    await userEvent.click(screen.getByRole("button", { name: "Allow it for Codex jobs" }));
    await waitFor(() => expect(calls.find((call) => call.method === "POST")).toMatchObject({ path: "/projects/app/codex-config", body: { fingerprint: "fp-codex" } }));
  });

  it("offers no allow for a configuration that cannot be read safely", () => {
    stubApi(() => undefined);
    const project = makeProject({ agy_config: { files: [".agents/linked"], fingerprint: "", seen: false, error: ".agents/linked is not a regular file" } });
    renderWithClient(<RepoConfigBanner project={project} engine="agy" />);
    expect(screen.queryByRole("button", { name: /Allow it/ })).not.toBeInTheDocument();
    expect(screen.getByText(/cannot be read safely/)).toBeInTheDocument();
  });
});
