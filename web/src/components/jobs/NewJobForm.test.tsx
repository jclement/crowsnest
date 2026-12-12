import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { makeJob } from "../../lib/jobFixtures";
import { renderWithClient, stubApi } from "../../test/render";
import { offerJobDraft } from "../../lib/jobDraft";
import { NewJobForm } from "./NewJobForm";

function stubForm(sandbox?: { enabled: boolean; available: boolean }) {
  return stubApi((call) => {
    if (call.path.includes("/placement")) return { body: { data: { sandbox: !!sandbox?.enabled } } };
    if (call.path.endsWith("/sandbox")) return { body: { data: { hosts: "", cpus: 0, memory: "", prepare: "", default_cpus: 4, default_memory: "8g", enabled: false, available: true, ...sandbox } } };
    if (call.path === "/jobs" && call.method === "POST") {
      const body = call.body as { brief: string };
      if (!body.brief.trim()) return { status: 400, body: { error: { code: "VALIDATION_ERROR", message: "brief is required" } } };
      return { status: 201, body: { data: makeJob({ id: "j_9", title: body.brief }) } };
    }
    if (call.path === "/roles") return { body: { data: [{ name: "builder", summary: "Builds", custom: false }, { name: "reviewer", summary: "Reviews", custom: false }] } };
    if (call.path === "/dirs") return { body: { data: [{ path: "/src/app", label: "app", source: "remembered" }] } };
    return undefined;
  });
}

describe("NewJobForm", () => {
  it("gives a job to the orchestrator from the text box alone", async () => {
    const calls = stubForm();
    const onCreated = vi.fn();
    renderWithClient(<NewJobForm onCreated={onCreated} />);
    const button = screen.getByRole("button", { name: "Give job" });
    expect(button).toBeDisabled();
    expect(screen.getByRole("button", { name: /To the orchestrator/ })).toHaveAttribute("aria-expanded", "false");
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Write the changelog");
    await userEvent.click(button);
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith(expect.objectContaining({ id: "j_9" })));
    const post = calls.find((call) => call.method === "POST");
    expect(post?.body).toEqual({ brief: "Write the changelog", engine: "claude" });
    expect(screen.getByLabelText("What needs doing?")).toHaveValue("");
  });

  it("sends where, role, done-when and engine from behind the disclosure", async () => {
    const calls = stubForm();
    renderWithClient(<NewJobForm />);
    await userEvent.click(screen.getByRole("button", { name: /To the orchestrator/ }));
    await userEvent.type(screen.getByLabelText(/Where/), "/src/app");
    await waitFor(() => expect(screen.getByRole("option", { name: "reviewer" })).toBeInTheDocument());
    await userEvent.selectOptions(screen.getByLabelText("Role"), "reviewer");
    await userEvent.type(screen.getByLabelText("Done when"), "tests pass");
    await userEvent.selectOptions(screen.getByLabelText("Engine"), "codex");
    expect(screen.getByRole("button", { name: /To app · reviewer · codex/ })).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Review the parser{Meta>}{Enter}{/Meta}");
    await waitFor(() => expect(calls.some((call) => call.method === "POST")).toBe(true));
    expect(calls.find((call) => call.method === "POST")?.body).toEqual({
      brief: "Review the parser", dir: "/src/app", role: "reviewer", done_when: "tests pass", engine: "codex",
    });
  });

  it("keeps the brief and says why when the server refuses", async () => {
    stubApi((call) => (call.path === "/jobs" ? { status: 400, body: { error: { code: "VALIDATION_ERROR", message: "dir /nope does not exist" } } } : undefined));
    renderWithClient(<NewJobForm />);
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Do it");
    await userEvent.click(screen.getByRole("button", { name: "Give job" }));
    expect(await screen.findByText(/Not given: dir \/nope does not exist/)).toBeInTheDocument();
    expect(screen.getByLabelText("What needs doing?")).toHaveValue("Do it");
  });

  it("takes a draft from the command palette: fills the box and opens the options", async () => {
    stubForm();
    offerJobDraft({ brief: "Tidy the README" });
    renderWithClient(<NewJobForm />);
    expect(screen.getByLabelText("What needs doing?")).toHaveValue("Tidy the README");
    expect(screen.getByRole("button", { name: /To the orchestrator/ })).toHaveAttribute("aria-expanded", "true");
    // A draft offered while the form is on screen lands too, once.
    act(() => offerJobDraft({ brief: "Second thought" }));
    expect(screen.getByLabelText("What needs doing?")).toHaveValue("Second thought");
  });
});

// R12 Opus M4: "your text is kept" was false as soon as the sheet closed.
describe("NewJobForm's kept draft (R12)", () => {
  const box = () => screen.getByLabelText("What needs doing?");

  it("keeps the text when the form goes, adds a palette draft after it, and leaves Give it again alone", async () => {
    stubForm();
    const first = renderWithClient(<NewJobForm />);
    await userEvent.type(box(), "Half a brief");
    first.unmount();
    const second = renderWithClient(<NewJobForm />);
    expect(box()).toHaveValue("Half a brief");
    act(() => offerJobDraft({ brief: "fix lint" }));
    expect(box()).toHaveValue("Half a brief\n\nfix lint");
    second.unmount();
    renderWithClient(<NewJobForm ownDraft />);
    expect(box()).toHaveValue("");
  });

  it("empties every form that shows the draft once it is given, even when the one that gave it has gone", async () => {
    let answer: (() => void) | undefined;
    const held = new Promise<void>((resolve) => (answer = resolve));
    stubApi(async (call) => {
      if (call.path === "/jobs" && call.method === "POST") {
        await held;
        return { body: { data: makeJob({ id: "j_50" }) } };
      }
      return { body: { data: [] } };
    });
    const sheet = renderWithClient(<NewJobForm />);
    await userEvent.type(box(), "Write the changelog");
    await userEvent.click(screen.getByRole("button", { name: "Give job" }));
    sheet.unmount();
    renderWithClient(<NewJobForm />);
    expect(box()).toHaveValue("Write the changelog");
    act(() => answer?.());
    await waitFor(() => expect(box()).toHaveValue(""));
  });
});

describe("NewJobForm sending (R11)", () => {
  it("retries with the same Idempotency-Key, keeps the text, and ends on a line that stays", async () => {
    let fail = true;
    const calls = stubApi((call) => {
      if (call.path === "/jobs" && call.method === "POST") {
        if (fail) return { status: 503, body: { error: { code: "UNAVAILABLE", message: "busy" } } };
        return { status: 201, body: { data: makeJob({ id: "j_9", title: "Write the changelog" }) } };
      }
      return undefined;
    });
    renderWithClient(<NewJobForm />);
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Write the changelog");
    await userEvent.click(screen.getByRole("button", { name: "Give job" }));
    expect(await screen.findByText(/Not given: busy/)).toBeInTheDocument();
    expect(screen.getByLabelText("What needs doing?")).toHaveValue("Write the changelog");
    fail = false;
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Given to an agent in crowsnest: Write the changelog"));
    expect(screen.getByRole("button", { name: "Open j_9" })).toBeInTheDocument();
    const posts = calls.filter((call) => call.method === "POST");
    expect(posts).toHaveLength(2);
    expect(posts[0]?.headers?.["Idempotency-Key"]).toBeTruthy();
    expect(posts[1]?.headers?.["Idempotency-Key"]).toBe(posts[0]?.headers?.["Idempotency-Key"]);
  });

  it("sends nothing offline and says so", async () => {
    const calls = stubForm();
    vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    renderWithClient(<NewJobForm />);
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Do it");
    await userEvent.click(screen.getByRole("button", { name: "Give job" }));
    expect(await screen.findByText(/This browser is offline/)).toBeInTheDocument();
    expect(calls.some((call) => call.method === "POST")).toBe(false);
    vi.restoreAllMocks();
  });

  it("chooses the project up front and remembers it", async () => {
    const { makeProjectList } = await import("../../lib/projectFixtures");
    localStorage.removeItem("crowsnest-last-project");
    const list = makeProjectList();
    const calls = stubApi((call) => {
      if (call.path.startsWith("/projects")) return { body: { data: list } };
      if (call.path === "/jobs" && call.method === "POST") return { status: 201, body: { data: makeJob({ id: "j_9" }) } };
      return undefined;
    });
    renderWithClient(<NewJobForm chooseProject />);
    const target = list.projects.find((project) => !project.archived)!;
    await waitFor(() => expect(screen.getByRole("option", { name: target.name })).toBeInTheDocument());
    await userEvent.selectOptions(screen.getByLabelText("For"), target.slug);
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Plan it");
    await userEvent.click(screen.getByRole("button", { name: "Give job" }));
    await waitFor(() => expect(calls.some((call) => call.method === "POST")).toBe(true));
    expect(calls.find((call) => call.method === "POST")?.body).toMatchObject({ project_id: target.id, to: "lead" });
    await waitFor(() => expect(localStorage.getItem("crowsnest-last-project")).toBe(target.slug));
  });
});

describe("NewJobForm in a project", () => {
  it("gives a job to the project's lead by default, with no directory", async () => {
    const { makeProject } = await import("../../lib/projectFixtures");
    const calls = stubForm();
    renderWithClient(<NewJobForm project={makeProject()} />);
    expect(screen.getByRole("radio", { name: "To the lead" })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByRole("button", { name: /To Crowsnest's lead/ })).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Plan the release");
    await userEvent.click(screen.getByRole("button", { name: "Give job" }));
    await waitFor(() => expect(calls.some((call) => call.method === "POST")).toBe(true));
    expect(calls.find((call) => call.method === "POST")?.body).toEqual({ brief: "Plan the release", project_id: 1, to: "lead" });
  });

  it("as a job, prefills the project's directory and default role", async () => {
    const { makeProject } = await import("../../lib/projectFixtures");
    const calls = stubForm();
    renderWithClient(<NewJobForm project={makeProject()} />);
    await userEvent.click(screen.getByRole("radio", { name: "As a job" }));
    await userEvent.click(screen.getByRole("button", { name: /To crowsnest · builder/ }));
    expect(screen.getByLabelText(/Where/)).toHaveValue("/src/crowsnest");
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Fix the flaky test");
    await userEvent.click(screen.getByRole("button", { name: "Give job" }));
    await waitFor(() => expect(calls.some((call) => call.method === "POST")).toBe(true));
    expect(calls.find((call) => call.method === "POST")?.body).toEqual({
      brief: "Fix the flaky test", expected_sandbox: false, project_id: 1, to: "job", dir: "/src/crowsnest", role: "builder", engine: "claude",
    });
  });

  it("keeps the job draft until the server confirms placement", async () => {
    const { makeProject } = await import("../../lib/projectFixtures");
    const calls = stubApi((call) => {
      if (call.path.endsWith("/sandbox")) return { body: { data: { enabled: true, available: true } } };
      if (call.path.includes("/placement")) return { status: 503, body: { error: { code: "UNAVAILABLE", message: "Placement offline" } } };
    });
    renderWithClient(<NewJobForm project={makeProject()} />);
    await userEvent.click(screen.getByRole("radio", { name: "As a job" }));
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Keep me");
    expect(await screen.findByText("Location unavailable")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Give job" })).toBeDisabled();
    expect(calls.some((call) => call.method === "POST")).toBe(false);
  });

  it("as a job, can run this one job outside the project's sandbox", async () => {
    const { makeProject } = await import("../../lib/projectFixtures");
    const calls = stubForm({ enabled: true, available: true });
    renderWithClient(<NewJobForm project={makeProject()} />);
    await userEvent.click(screen.getByRole("radio", { name: "As a job" }));
    await userEvent.click(screen.getByRole("button", { name: /To crowsnest · builder/ }));
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Sandbox" }), "off");
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Fix the flaky test");
    await userEvent.click(screen.getByRole("button", { name: "Give job" }));
    await waitFor(() => expect(calls.some((call) => call.method === "POST")).toBe(true));
    expect(calls.find((call) => call.method === "POST")?.body).toMatchObject({ to: "job", sandbox: "off" });
    await waitFor(() => expect(screen.getByLabelText("What needs doing?")).toHaveValue(""));
    await userEvent.type(screen.getByLabelText("What needs doing?"), "Next job");
    await userEvent.click(screen.getByRole("button", { name: "Give job" }));
    await waitFor(() => expect(calls.filter((call) => call.method === "POST")).toHaveLength(2));
    expect(calls.filter((call) => call.method === "POST")[1]?.body).toMatchObject({expected_sandbox: true});
    expect(calls.filter((call) => call.method === "POST")[1]?.body).not.toHaveProperty("sandbox");
  });

  it("shows no sandbox choice for a project that is not sandboxed", async () => {
    const { makeProject } = await import("../../lib/projectFixtures");
    stubForm({ enabled: false, available: true });
    renderWithClient(<NewJobForm project={makeProject()} />);
    await userEvent.click(screen.getByRole("radio", { name: "As a job" }));
    await userEvent.click(screen.getByRole("button", { name: /To crowsnest · builder/ }));
    expect(screen.queryByRole("combobox", { name: "Sandbox" })).not.toBeInTheDocument();
  });

  it("says when the lead is off and will not start by itself", async () => {
    const { makeProjectList } = await import("../../lib/projectFixtures");
    stubForm();
    renderWithClient(<NewJobForm project={makeProjectList().projects[2]} />);
    expect(screen.getByText(/The lead is off; it holds the job once you start it/)).toBeInTheDocument();
  });
});
