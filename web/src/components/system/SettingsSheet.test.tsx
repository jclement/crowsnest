import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderWithClient, stubApi } from "../../test/render";
import { settingsPage } from "./fixtures.test-data";
import type { SettingsPage } from "../../lib/system";
import { NetworkSettings, ServerSettings } from "./SettingsSheet";

/** Every server section and the network, as the Settings view draws them across its sections. */
function SettingsBody({ page }: { page: SettingsPage }) {
  const sections = [...new Set(page.settings.map((setting) => setting.section))];
  return (
    <>
      <ServerSettings page={page} sections={sections} />
      <NetworkSettings page={page} />
    </>
  );
}

describe("the server's settings", () => {
  it("draws only the sections asked for", () => {
    stubApi(() => undefined);
    const page = settingsPage();
    const first = page.settings[0]!.section;
    renderWithClient(<ServerSettings page={page} sections={[first]} />);
    expect(screen.getByRole("region", { name: first })).toBeInTheDocument();
    expect(screen.getAllByRole("region")).toHaveLength(1);
  });

  afterEach(() => vi.unstubAllGlobals());

  it("shows each value's source and a locked setting read-only with where to change it", () => {
    stubApi(() => undefined);
    renderWithClient(<SettingsBody page={settingsPage()} />);
    expect(screen.getByLabelText("Poke interval")).toBeDisabled();
    expect(screen.getByText("Set by the environment (CROWSNEST_POKE_INTERVAL): change it there")).toBeInTheDocument();
    expect(screen.getByText("environment")).toBeInTheDocument();
    expect(screen.getByText("crowsnest --bind tailnet")).toBeInTheDocument();
    // Write-only: never shows the value, says it is set.
    expect(screen.getByLabelText("Notify URL")).toHaveValue("");
    expect(screen.getByLabelText("Notify URL")).toHaveAttribute("placeholder", expect.stringContaining("set (write-only)"));
  });

  it("saves a text setting with PUT and says when it applies", async () => {
    const calls = stubApi((call) =>
      call.method === "PUT" ? { body: { data: { ...settingsPage().settings[0], value: "opus", source: "database", where: "database" } } } : undefined,
    );
    const user = userEvent.setup();
    renderWithClient(<SettingsBody page={settingsPage()} />);
    const input = screen.getByLabelText("Orchestrator model");
    await user.clear(input);
    await user.type(input, "opus");
    await user.click(screen.getAllByRole("button", { name: "Save" })[0]!);
    expect(await screen.findByText("Orchestrator model saved")).toBeInTheDocument();
    expect(screen.getByText("Applies when the orchestrator restarts.")).toBeInTheDocument();
    expect(calls).toContainEqual({ method: "PUT", path: "/settings/model", body: { value: "opus" } });
  });

  it("an inverted switch turns Remote Control off by saving no-remote-control=true", async () => {
    const calls = stubApi((call) => (call.method === "PUT" ? { body: { data: { ...settingsPage().settings[2], value: "true" } } } : undefined));
    const user = userEvent.setup();
    renderWithClient(<SettingsBody page={settingsPage()} />);
    const toggle = screen.getByRole("switch", { name: /Remote Control/ });
    expect(toggle).toHaveAttribute("aria-checked", "true");
    await user.click(toggle);
    expect(calls).toContainEqual({ method: "PUT", path: "/settings/no-remote-control", body: { value: "true" } });
  });

  it("shows the server's refusal", async () => {
    stubApi(() => ({ status: 400, body: { error: { code: "VALIDATION_ERROR", message: '--model "x y" is not a model name' } } }));
    const user = userEvent.setup();
    renderWithClient(<SettingsBody page={settingsPage()} />);
    const input = screen.getByLabelText("Orchestrator model");
    await user.clear(input);
    await user.type(input, "x y");
    await user.click(screen.getAllByRole("button", { name: "Save" })[0]!);
    expect(await screen.findByRole("alert")).toHaveTextContent("is not a model name");
  });

  // R9-S2: a value a restore set aside is shown, not applied; "Use it" saves exactly that value.
  it("offers a setting a restore set aside, and Use it saves the backup's value", async () => {
    const page = settingsPage();
    const model = page.settings.find((setting) => setting.name === "model")!;
    model.restored_value = "opus";
    model.restored_why = "a test reason";
    const calls = stubApi((call) => (call.method === "PUT" ? { body: { data: { ...model, value: "opus", restored_value: undefined } } } : undefined));
    const user = userEvent.setup();
    renderWithClient(<SettingsBody page={page} />);
    const note = screen.getByRole("note", { name: "Orchestrator model: set aside by a restore" });
    expect(note).toHaveTextContent("does not apply: opus. Why: a test reason.");
    await user.click(screen.getByRole("button", { name: "Use it" }));
    expect(calls).toContainEqual({ method: "PUT", path: "/settings/model", body: { value: "opus" } });
  });
});

describe("Limits after a save (R11 Fable B2, Opus F-new 12)", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("refetches the live limit the card above states, and says what 0 comes to", async () => {
    const { LimitsBody } = await import("../control/LimitsSheet");
    let limit = 32;
    let saved = "0";
    const setting = { name: "max-running-jobs", label: "Running jobs at once", section: "Throttling and review", kind: "int", apply: "live", help: "0: a quarter of the cores", default: "0", where: "default" };
    const view = () => ({ ...setting, value: saved, source: saved === "0" ? "default" : "database" });
    stubApi((call) => {
      if (call.path === "/throttle") {
        return { body: { data: { settings: { max_running: limit, project_limits: null, load_per_core: 0 }, defaults: { max_running: 32, project_limits: null, load_per_core: 0 }, load: { per_core: 0.5, threshold: 0, holding: false, cores: 128 }, heavy: { slots: 2, running: [], waiting: [] } } } };
      }
      if (call.method === "PUT" && call.path === "/settings/max-running-jobs") {
        saved = (call.body as { value: string }).value;
        limit = Number(saved);
        return { body: { data: view() } };
      }
      return undefined;
    });
    const page = { ...settingsPage(), settings: [view() as unknown as SettingsPage["settings"][number]] };
    const user = userEvent.setup();
    renderWithClient(
      <>
        <LimitsBody />
        <ServerSettings page={page} sections={["Throttling and review"]} />
      </>,
    );
    expect(await screen.findByText(/Limit 32 at once/)).toBeInTheDocument();
    expect(await screen.findByText("= 32 now (automatic)")).toBeInTheDocument();
    const input = screen.getByLabelText("Running jobs at once");
    await user.clear(input);
    await user.type(input, "5");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText(/Limit 5 at once/)).toBeInTheDocument();
  });
});
