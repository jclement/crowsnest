// SandboxCard: the experimental switch and its settings, saved as the API takes them; one line
// with the fix when sbx is not installed (DESIGN.md 25.2).
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectSandbox } from "../../lib/sandbox";
import { renderWithClient, stubApi } from "../../test/render";
import { SandboxCard } from "./SandboxCard";

afterEach(() => vi.unstubAllGlobals());

const base: ProjectSandbox = {
  enabled: false, hosts: "", cpus: 0, memory: "", prepare: "", available: true, vm: "cn-crowsnest-p-3", default_cpus: 4, default_memory: "8g",
  status: { state: "ready", detail: "Sandboxes: ready (sbx 0.56.0)." },
};

describe("SandboxCard", () => {
  it("turns the sandbox on with hosts and caps, labelled experimental", async () => {
    const calls = stubApi((call) => {
      if (call.path === "/projects/3/sandbox" && call.method === "GET") return { body: { data: base } };
      if (call.path === "/projects/3/sandbox" && call.method === "PUT") return { body: { data: { ...base, ...(call.body as object) } } };
      return undefined;
    });
    renderWithClient(<SandboxCard projectId={3} />);
    expect(await screen.findByText("experimental")).toBeInTheDocument();
    await screen.findByText(/cn-crowsnest-p-3/);
    expect(screen.getByText(/does not keep the project's jobs or checks apart/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("checkbox", { name: "Run workers in a sandbox" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Pre-approved hosts" }), "registry.npmjs.org");
    await userEvent.type(screen.getByRole("textbox", { name: "Sandbox CPUs" }), "2");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(calls.find((call) => call.method === "PUT")?.body).toEqual({ enabled: true, hosts: "registry.npmjs.org", cpus: 2, memory: "", prepare: "" }),
    );
  });

  it("is one line with the fix when sbx is not installed", async () => {
    stubApi((call) => {
      if (call.path === "/projects/3/sandbox") {
        return { body: { data: { ...base, available: false, status: { state: "missing", detail: "Docker Sandboxes (sbx) is not installed.", fix: "brew install --cask sbx" } } } };
      }
      return undefined;
    });
    renderWithClient(<SandboxCard projectId={3} />);
    expect(await screen.findByTestId("sandbox-unavailable")).toHaveTextContent("brew install --cask sbx");
    expect(screen.queryByRole("checkbox", { name: "Run workers in a sandbox" })).not.toBeInTheDocument();
  });

  it("says a sandboxed job will not start while sbx is not ready", async () => {
    stubApi((call) => {
      if (call.path === "/projects/3/sandbox") {
        return { body: { data: { ...base, enabled: true, status: { state: "daemon_down", detail: "The sandbox daemon is not running.", fix: "sbx daemon start" } } } };
      }
      return undefined;
    });
    renderWithClient(<SandboxCard projectId={3} />);
    expect(await screen.findByTestId("sandbox-not-ready")).toHaveTextContent("never falls back");
  });
});
