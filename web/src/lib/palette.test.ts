import { describe, expect, it } from "vitest";
import { makeFleet } from "./fixtures";
import { makeJob } from "./jobFixtures";
import {
  buildItems,
  completeInput,
  viewKeys,
  doItems,
  flatten,
  hasStrongMatch,
  keepSelection,
  loadRecents,
  matchQuality,
  parseQuery,
  pushRecent,
  rankItems,
  RECENTS_KEY,
  saveRecents,
  scoreItem,
  verbRows,
  withManual,
  type PaletteItem,
  type PaletteSources,
} from "./palette";
import { makeQuestion } from "./questionFixtures";
import { fixtureSnapshot } from "./attentionFixtures";
import { fixtureApprovals } from "./approvalFixtures";
import { makeProject } from "./projectFixtures";
import type { AttentionItem } from "./attention";
import type { Question } from "./questions";
import type { Job } from "./jobs";
import type { Fleet } from "./types";

/** The attention items for some questions, as the server would list them. */
const attentionOf = (questions: Question[]): AttentionItem[] => fixtureSnapshot([], questions).items;

function sources(overrides: Partial<PaletteSources> = {}): PaletteSources {
  return {
    jobs: [
      makeJob({ id: "j_1", title: "Fix the login redirect", state: "running", agent_name: "job-1", dir: "~/src/web", pane_id: "" }),
      makeJob({ id: "j_2", title: "Write release notes", state: "done", settled_at: new Date().toISOString() }),
      makeJob({ id: "j_3", title: "Migrate the database", state: "running", stuck: true, cause: "limit", pane_id: "w2:p1" }),
    ],
    attention: attentionOf([
      makeQuestion({ id: "q_7", title: "Deploy to staging?", kind: "confirm", status: "open", urgency: "blocking", options: [{ key: "y", label: "Yes" }, { key: "n", label: "No" }], recommend: "n" }),
      makeQuestion({ id: "q_8", title: "Which colour?", kind: "choice", multi: true, status: "open", options: [{ key: "r", label: "Red" }] }),
      makeQuestion({ id: "q_9", title: "Saw the notice", kind: "ack", status: "open" }),
    ]),
    fleet: makeFleet(),
    orchestrator: true,
    auth: true,
    theme: "system",
    speak: null,
    voiceSettings: false,
    ...overrides,
  };
}

const ids = (items: { item: PaletteItem }[]) => items.map((row) => row.item.id);

describe("parseQuery", () => {
  it("forces Give job with > or a job prefix", () => {
    expect(parseQuery(">  fix it")).toEqual({ mode: "job", text: "fix it" });
    expect(parseQuery("job fix it")).toEqual({ mode: "job", text: "fix it" });
    expect(parseQuery("JOB   fix it")).toEqual({ mode: "job", text: "fix it" });
  });

  it("leaves other queries alone", () => {
    expect(parseQuery("jobs")).toEqual({ mode: "all", text: "jobs" });
    expect(parseQuery("  inbox ")).toEqual({ mode: "all", text: "inbox" });
  });
});

describe("doItems", () => {
  it("offers nothing for an empty query", () => {
    expect(doItems(parseQuery("   "))).toEqual([]);
  });

  it("offers Give job and Send to orchestrator for free text", () => {
    const items = doItems(parseQuery("tidy the readme"));
    expect(items.map((item) => item.title)).toEqual(["Give job: tidy the readme", "Send to orchestrator: tidy the readme"]);
    expect(items[0]?.command).toEqual({ kind: "giveJob", brief: "tidy the readme", open: false });
    expect(items[0]?.actions?.[0]?.command).toEqual({ kind: "jobForm", brief: "tidy the readme" });
    expect(items[1]?.command).toEqual({ kind: "ask", text: "tidy the readme" });
    // ⌘Enter: the full form for a job, Send and open Chat for a prompt.
    expect(items[0]?.alt?.command).toEqual({ kind: "jobForm", brief: "tidy the readme" });
    expect(items[1]?.alt?.command).toEqual({ kind: "ask", text: "tidy the readme", open: true });
  });

  it("offers only Give job in job mode, with the prefix removed from the brief", () => {
    const items = doItems(parseQuery("> tidy the inbox"));
    expect(items.map((item) => item.id)).toEqual(["do:job"]);
    expect(items[0]?.command).toEqual({ kind: "giveJob", brief: "tidy the inbox", open: false });
  });

  it("shortens a long text in the title but gives the whole brief", () => {
    const long = "rewrite it all ".repeat(20).trim();
    const [item] = doItems(parseQuery(long));
    expect(item?.title.length).toBeLessThan(100);
    expect(item?.command).toEqual({ kind: "giveJob", brief: long, open: false });
  });
});

describe("buildItems", () => {
  it("builds job items with their one chip and the secondary actions", () => {
    const items = buildItems(sources());
    const job = items.find((item) => item.id === "job:j_3");
    expect(job?.chip).toMatchObject({ label: "Retrying", tone: "warning", owner: "crowsnest" });
    expect(job?.command).toEqual({ kind: "navigate", to: "/jobs", search: { job: "j_3" } });
    expect(job?.actions?.map((action) => action.id)).toEqual(["open", "resume", "nudge", "message", "cancel"]);
    // ⌘Enter never does something risky by default: no alt on a job (it opens the actions instead).
    expect(job?.alt).toBeUndefined();
    const cancel = job?.actions?.find((action) => action.id === "cancel");
    expect(cancel?.command).toMatchObject({ kind: "confirm", confirm: { title: "Cancel j_3?", confirmLabel: "Cancel the job", command: { kind: "jobAction", id: "j_3", action: "cancel" } } });
    // A finished job only opens.
    // Finished and ready to land: open it, or merge it from here (R10 O-F10).
    expect(items.find((item) => item.id === "job:j_2")?.actions?.map((action) => action.id)).toEqual(["open", "merge"]);
    // No pane, no message.
    expect(items.find((item) => item.id === "job:j_1")?.actions?.map((action) => action.id)).toEqual(["open", "nudge", "cancel"]);
  });

  it("puts a confirm question's options as answers, and not a multi-select's", () => {
    const items = buildItems(sources());
    const confirm = items.find((item) => item.id === "q:q_7");
    expect(confirm?.group).toBe("needs");
    expect(confirm?.chip?.label).toBe("Blocking");
    expect(confirm?.actions?.map((action) => action.label)).toEqual(["Open in Inbox", "Answer: Yes", "Answer: No (recommended)", "Snooze 10 min"]);
    expect(confirm?.actions?.[1]?.command).toEqual({ kind: "answer", questionId: "q_7", value: "y", label: "Yes" });
    expect(items.find((item) => item.id === "q:q_8")?.actions?.map((action) => action.id)).toEqual(["open", "snooze"]);
    expect(items.find((item) => item.id === "q:q_9")?.actions?.map((action) => action.label)).toEqual(["Open in Inbox", "Acknowledge", "Snooze 10 min"]);
  });

  it("lists exactly the attention queue, in its order, so the group is the badge's number", () => {
    const dialog: AttentionItem = {
      id: "dialog:w3:p1", kind: "dialog", urgency: "blocking", rank: 40, since: "", title: "Dialog: Rebuild the docs", project: { id: 2, slug: "website", name: "Website" },
      job_id: "j_5", job_title: "Rebuild the docs", pane_id: "w3:p1", action: { kind: "dialog", label: "Answer the dialog" },
    };
    const stuck: AttentionItem = {
      id: "job:j_3", kind: "job", urgency: "can_wait", rank: 15, since: "", title: "Migrate the database", project: null, job_id: "j_3", job_title: "Migrate the database",
      action: { kind: "retry", label: "Retry now" },
    };
    const [blocking, normal] = attentionOf([
      makeQuestion({ id: "q_3", title: "Blocking", kind: "confirm", status: "open", urgency: "blocking", options: [{ key: "y", label: "Yes" }] }),
      makeQuestion({ id: "q_2", title: "Normal", kind: "manual", status: "open", urgency: "normal" }),
    ]);
    const items = buildItems(sources({ attention: [blocking!, dialog, normal!, stuck] }));
    const needs = items.filter((item) => item.group === "needs");
    expect(needs.map((item) => item.id)).toEqual(["q:q_3", "dialog:w3:p1", "q:q_2", "need:job:j_3"]);
    expect(needs[1]?.subtitle).toContain("Website · Rebuild the docs");
    // A dialog opens its decision packet (DESIGN.md 23.1).
    expect(needs[1]?.command).toEqual({ kind: "navigate", to: "/decide", search: { item: "dialog:w3:p1" } });
    expect(needs[3]?.command).toEqual({ kind: "navigate", to: "/jobs", search: { job: "j_3" } });
  });

  it("lists agents and plain panes from the fleet (dialogs come from the attention queue)", () => {
    const fleet = makeFleet();
    const items = buildItems(sources({ fleet }));
    expect(items.some((item) => item.group === "needs" && item.id.startsWith("dialog:"))).toBe(false);
    const withTranscript = fleet.agents.find((agent) => agent.has_transcript);
    const agentItem = items.find((item) => item.id === `agent:${withTranscript?.pane_id}`);
    // It opens on its page (its Space's), on its tab, on Chat (DESIGN.md 12.13).
    expect(agentItem?.command).toMatchObject({ kind: "navigate", search: { view: "chat" } });
    expect((agentItem?.command as { to: string }).to).not.toBe("/agents");
    expect(agentItem?.actions?.find((action) => action.id === "terminal")?.command).toMatchObject({ search: { view: "screen" } });
    expect(agentItem?.actions?.map((action) => action.id)).toEqual(["conversation", "terminal"]);
    expect(agentItem?.alt?.id).toBe("terminal");
    expect(items.some((item) => item.id.startsWith("pane:"))).toBe(true);
  });

  it("offers the Schedule and Compact now (DESIGN.md 7.8, 7.9)", () => {
    const items = buildItems(sources());
    expect(items.find((item) => item.id === "sheet:schedule")?.command).toEqual({ kind: "sheet", sheet: "schedule" });
    expect(items.find((item) => item.id === "action:compact")?.command).toEqual({ kind: "compact" });
    const found = rankItems(items, "schedule", []).flatMap((group) => group.items.map((ranked) => ranked.item.id));
    expect(found).toContain("sheet:schedule");
  });

  it("leaves out what does not apply", () => {
    const items = buildItems(sources({ orchestrator: false, auth: false }));
    expect(items.some((item) => item.id === "action:poke")).toBe(false);
    expect(items.some((item) => item.id === "action:restart")).toBe(false);
    expect(items.some((item) => item.id === "action:compact")).toBe(false);
    expect(items.some((item) => item.id === "signout")).toBe(false);
    expect(items.some((item) => item.id === "action:speak")).toBe(false);
    expect(items.some((item) => item.id === "sheet:voice")).toBe(false);
  });

  it("offers Speak replies and Voice settings when the voice build provides them", () => {
    const items = buildItems(sources({ speak: { on: false }, voiceSettings: true }));
    const speak = items.find((item) => item.id === "action:speak");
    expect(speak?.title).toBe("Speak replies: off");
    expect(speak?.command).toEqual({ kind: "speak", on: true });
    expect(items.some((item) => item.id === "sheet:voice")).toBe(true);
    expect(buildItems(sources({ speak: { on: true } })).find((item) => item.id === "action:speak")?.title).toBe("Speak replies: on");
  });

  it("asks before relaunching the orchestrator, in the Chat menu's words", () => {
    const restart = buildItems(sources()).find((item) => item.id === "action:restart");
    expect(restart?.command).toMatchObject({ kind: "confirm", confirm: { title: "Restart the orchestrator?", command: { kind: "relaunch", action: "restart" } } });
  });

  it("marks the current theme", () => {
    const items = buildItems(sources({ theme: "dark" }));
    expect(items.find((item) => item.id === "theme:dark")?.subtitle).toBe("Current");
    expect(items.find((item) => item.id === "theme:light")?.subtitle).toBeUndefined();
  });

  it("offers every named theme, marks the current one, and Next theme", () => {
    const themes = [
      { id: "crowsnest", name: "Crowsnest", description: "house" },
      { id: "phosphor", name: "Phosphor", description: "green" },
    ];
    const items = buildItems(sources({ themes, themeName: "phosphor" }));
    expect(items.find((item) => item.id === "theme-name:phosphor")).toMatchObject({ title: "Theme: Phosphor", subtitle: "Current", command: { kind: "themeName", id: "phosphor" } });
    expect(items.find((item) => item.id === "theme-name:crowsnest")?.subtitle).toBeUndefined();
    expect(items.find((item) => item.id === "theme-name:next")?.command).toEqual({ kind: "themeName", id: "next" });
    expect(items.find((item) => item.id === "sheet:appearance")?.title).toBe("Appearance");
  });
});

describe("scoreItem", () => {
  const item: PaletteItem = { id: "x", group: "jobs", title: "Fix the login redirect", subtitle: "j_1 · running tests", keywords: ["j_1", "Running", "~/src/web"], icon: "job", command: { kind: "poke" }, verb: "Open" };

  it("needs every token somewhere", () => {
    expect(scoreItem(["login", "j1"], item)).not.toBeNull();
    expect(scoreItem(["login", "zzz"], item)).toBeNull();
  });

  it("highlights title hits and subtitle hits, not keyword hits", () => {
    const scored = scoreItem(["login"], item)!;
    expect(scored.titlePositions).toEqual([8, 9, 10, 11, 12]);
    expect(scored.subtitlePositions).toEqual([]);
    expect(scoreItem(["tests"], item)?.subtitlePositions).toEqual([14, 15, 16, 17, 18]);
    expect(scoreItem(["web"], item)?.titlePositions).toEqual([]);
  });

  it("drops letters scattered through a subtitle", () => {
    const noisy: PaletteItem = { ...item, title: "Fix the flaky test", subtitle: "Fixed the race in sse.test.tsx: the fake timer", keywords: [] };
    expect(scoreItem(["cache"], noisy)).toBeNull();
    // An abbreviation of the title still counts.
    expect(scoreItem(["kbd"], { ...item, title: "Keyboard shortcuts", subtitle: undefined, keywords: [] })).not.toBeNull();
  });

  it("counts the title more than other fields", () => {
    const inTitle: PaletteItem = { ...item, title: "Deploy", keywords: [] };
    const inKeyword: PaletteItem = { ...item, title: "Something", subtitle: undefined, keywords: ["Deploy"] };
    expect(scoreItem(["deploy"], inTitle)!.score).toBeGreaterThan(scoreItem(["deploy"], inKeyword)!.score);
  });
});

describe("rankItems", () => {
  const all = () => buildItems(sources());

  it("with no query shows recents first, then what needs you, views, live jobs and actions", () => {
    const groups = rankItems(all(), "", ["nav:/agents", "job:j_2", "gone:item"]);
    expect(groups.map((group) => group.id)).toEqual(["recent", "needs", "navigate", "jobs", "actions"]);
    expect(ids(groups[0]!.items)).toEqual(["nav:/agents", "job:j_2"]);
    // Not repeated below.
    expect(ids(groups[2]!.items)).not.toContain("nav:/agents");
    // Finished jobs are not offered without a query.
    expect(ids(groups[3]!.items)).toEqual(["job:j_3", "job:j_1"]);
  });

  // R10 F-F4 / O-F10: a word or two is a search; the catch-alls come last, Send before Give.
  it("puts a match first and the catch-alls last for a word or two", () => {
    const groups = rankItems(all(), "inbox", []);
    expect(groups[0]?.id).toBe("navigate");
    expect(groups[0]?.items[0]?.item.id).toBe("nav:/inbox");
    expect(groups.at(-1)?.id).toBe("do");
    expect(groups.at(-1)?.items.map((ranked) => ranked.item.id)).toEqual(["do:ask", "do:form"]);
  });

  it("puts Give job first when nothing matches well", () => {
    const groups = rankItems(all(), "rewrite the onboarding flow for new users", []);
    expect(groups[0]?.id).toBe("do");
    expect(flatten(groups)[0]?.item.id).toBe("do:job");
    expect(flatten(groups)[1]?.item.id).toBe("do:ask");
  });

  it("always offers a job for free text, even when nothing else matches", () => {
    expect(ids(flatten(rankItems(all(), "qqqq", [])))).toEqual(["do:form", "do:ask"]);
    expect(ids(flatten(rankItems(all(), "qqqq zzzz xxxx", [])))).toEqual(["do:job", "do:ask"]);
  });

  it("offers only Give job in job mode", () => {
    expect(ids(flatten(rankItems(all(), "> tidy the inbox", [])))).toEqual(["do:job"]);
    expect(rankItems(all(), ">", [])).toEqual([]);
  });

  it("finds jobs by id, state, agent and directory", () => {
    expect(flatten(rankItems(all(), "j_3", [])).find((row) => row.item.group === "jobs")?.item.id).toBe("job:j_3");
    expect(ids(flatten(rankItems(all(), "job-1", [])))).toContain("job:j_1");
    expect(ids(flatten(rankItems(all(), "src/web", [])))).toContain("job:j_1");
    const stuck = flatten(rankItems(all(), "stuck", [])).filter((row) => row.item.group === "jobs");
    expect(stuck[0]?.item.id).toBe("job:j_3");
  });

  it("orders within a group by score and gives recents a nudge", () => {
    const theme = rankItems(all(), "theme", []).find((group) => group.id === "navigate");
    expect(theme?.items.length).toBe(4); // the three modes and Appearance
    const boosted = rankItems(all(), "theme", ["theme:dark"]).find((group) => group.id === "navigate");
    expect(boosted?.items[0]?.item.id).toBe("theme:dark");
  });

  it("caps each group", () => {
    const many = Array.from({ length: 30 }, (_, index) => makeJob({ id: `j_${index + 10}`, title: `Task ${index}`, state: "running" }));
    const groups = rankItems(buildItems(sources({ jobs: many })), "task", []);
    expect(groups.find((group) => group.id === "jobs")?.items.length).toBe(10);
  });
});

describe("matchQuality", () => {
  it("is about 1 for a word-start run and lower for scattered letters", () => {
    const tight = scoreItem(["inbox"], { id: "a", group: "navigate", title: "Inbox", icon: "inbox", command: { kind: "poke" }, verb: "Go" })!;
    const loose = scoreItem(["ibx"], { id: "a", group: "navigate", title: "Inbox", icon: "inbox", command: { kind: "poke" }, verb: "Go" })!;
    expect(matchQuality(tight.score, ["inbox"])).toBeGreaterThan(1);
    expect(matchQuality(loose.score, ["ibx"])).toBeLessThan(matchQuality(tight.score, ["inbox"]));
    expect(matchQuality(10, [])).toBe(0);
  });
});

describe("keepSelection", () => {
  const rows = (...list: string[]) => list.map((id) => ({ item: { id } }));

  it("follows the selected item when rows move", () => {
    expect(keepSelection(rows("a", "b", "c"), "b", 1)).toBe(1);
    expect(keepSelection(rows("new", "a", "b", "c"), "b", 1)).toBe(2);
  });

  it("stays at the same index, clamped, when the item is gone", () => {
    expect(keepSelection(rows("a", "c"), "b", 1)).toBe(1);
    expect(keepSelection(rows("a"), "b", 3)).toBe(0);
    expect(keepSelection([], "b", 0)).toBe(-1);
    expect(keepSelection(rows("a", "b"), null, -1)).toBe(0);
  });
});

describe("recents", () => {
  it("keeps the newest first, without duplicates, and skips one-off items", () => {
    let recents: string[] = [];
    recents = pushRecent(recents, "nav:/chat");
    recents = pushRecent(recents, "job:j_1");
    recents = pushRecent(recents, "nav:/chat");
    recents = pushRecent(recents, "do:job");
    recents = pushRecent(recents, "q:q_7");
    expect(recents).toEqual(["nav:/chat", "job:j_1"]);
    for (let index = 0; index < 20; index++) recents = pushRecent(recents, `nav:${index}`);
    expect(recents.length).toBe(12);
  });

  it("round-trips through storage and survives junk", () => {
    const store = new Map<string, string>();
    const storage = { getItem: (key: string) => store.get(key) ?? null, setItem: (key: string, value: string) => void store.set(key, value) };
    saveRecents(["nav:/chat"], storage);
    expect(loadRecents(storage)).toEqual(["nav:/chat"]);
    store.set(RECENTS_KEY, "{not json");
    expect(loadRecents(storage)).toEqual([]);
    store.set(RECENTS_KEY, JSON.stringify([1, "nav:/", null]));
    expect(loadRecents(storage)).toEqual(["nav:/"]);
  });
});

describe("projects in the palette", () => {
  it("offers each live project: open, a job for its lead, chat with it, start or stop the lead", async () => {
    const { makeProjectList } = await import("./projectFixtures");
    const list = makeProjectList();
    list.projects.push({ ...list.projects[0]!, id: 9, slug: "old", name: "Old", archived: true });
    const items = buildItems(sources({ projects: list.projects }));
    const projects = items.filter((item) => item.id.startsWith("project:"));
    expect(projects.map((item) => item.title)).toEqual(["Crowsnest", "Website", "Infra"]);
    // Each live project's main checkout has its diff view too ("Changes: <project>", DESIGN.md 6.21).
    const changes = items.filter((item) => item.id.startsWith("changes:project:"));
    expect(changes.map((item) => item.title)).toEqual(["Changes: Crowsnest", "Changes: Website", "Changes: Infra"]);
    expect(changes[0]!.command).toEqual({ kind: "navigate", to: "/diff", search: { project: "crowsnest" } });
    const crowsnest = projects[0]!;
    expect(crowsnest.command).toEqual({ kind: "navigate", to: "/projects/crowsnest" });
    expect(crowsnest.chip?.label).toBe("Lead ready");
    expect(crowsnest.actions?.map((action) => action.id)).toEqual(["open", "job", "chat", "stop", "board"]);
    expect(crowsnest.actions?.find((action) => action.id === "chat")?.command).toEqual({ kind: "navigate", to: "/projects/crowsnest", search: { view: "chat" } });
    expect(projects[2]!.actions?.find((action) => action.id === "start")?.command).toEqual({ kind: "leadAction", slug: "infra", name: "Infra", action: "start" });
    // ⌘Enter gives a job: a text level that completes into a job for the lead.
    const give = crowsnest.alt?.command;
    expect(give?.kind).toBe("input");
    if (give?.kind === "input") expect(completeInput(give.input, "Fix the build")).toEqual({ kind: "projectJob", projectId: 1, name: "Crowsnest", text: "Fix the build" });
  });

  it("finds a project by its slug or directory, and Projects is a view with g p", () => {
    const items = buildItems(sources({ projects: [] }));
    expect(items.some((item) => item.id === "nav:/projects")).toBe(true);
    expect(viewKeys.find((view) => view.key === "p")?.to).toBe("/projects");
    expect(items.some((item) => item.id === "sheet:instructions")).toBe(true);
  });

  it("ranks a project for its name", async () => {
    const { makeProjectList } = await import("./projectFixtures");
    const groups = rankItems(buildItems(sources({ projects: makeProjectList().projects })), "website", []);
    expect(flatten(groups).find((row) => row.item.group === "projects")?.item.title).toBe("Website");
  });
});

// ---- R10: routing, a search miss, verbs, Do not disturb ----------------------------------------

describe("R10 palette", () => {
  it("strips a leading give and reads @project as the job's target (R10 O-B9, F-F4)", () => {
    expect(parseQuery("give fix the typo in the README")).toEqual({ mode: "job", text: "fix the typo in the README" });
    expect(parseQuery("Give a job fix it")).toEqual({ mode: "job", text: "fix it" });
    expect(parseQuery("@website fix the login test")).toEqual({ mode: "job", text: "fix the login test", project: "website" });
    expect(parseQuery("@web give fix it")).toEqual({ mode: "job", text: "fix it", project: "web" });
  });

  it("gives an @project job to that project's lead, and offers every project on the plain row", async () => {
    const { makeProject } = await import("./projectFixtures");
    const projects = [makeProject({ id: 2, slug: "website", name: "Website" }), makeProject({ id: 3, slug: "mobile", name: "Mobile" })];
    const [aimed] = doItems(parseQuery("@web fix the login test"), { projects });
    expect(aimed?.title).toBe("Give job to Website: fix the login test");
    expect(aimed?.command).toEqual({ kind: "projectJob", projectId: 2, name: "Website", text: "fix the login test" });
    const [plain] = doItems(parseQuery("fix the login test"), { projects, keys: false });
    expect(plain?.subtitle).not.toContain("⌘");
    expect(plain?.actions?.map((action) => action.label).slice(0, 2)).toEqual(["Give it to Website's lead", "Give it to Mobile's lead"]);
  });

  it("finds a Settings section rather than offering a job named after the search (R10 F-F4)", () => {
    const groups = rankItems(buildItems(sources()), "tailnet", []);
    expect(flatten(groups)[0]?.item.id).toBe("settings:tailnet");
    expect(flatten(groups).at(-1)?.item.id).toBe("do:form");
  });

  it("allows a low call once, and never a dangerous one (R10 O-F10; an elevated one: R12-C2 below)", () => {
    const items = buildItems(sources({ attention: fixtureSnapshot(fixtureApprovals, []).items }));
    for (const approval of fixtureApprovals) {
      const actions = items.find((item) => item.id === `approval:${approval.id}`)?.actions ?? [];
      const allow = actions.find((action) => action.id === "allow");
      if (approval.risk === "low") expect(allow?.command).toEqual({ kind: "decide", approvalId: approval.id, decision: "allow", label: "Allowed" });
      if (approval.risk === "dangerous") expect(allow).toBeUndefined();
      expect(actions.find((action) => action.id === "deny")?.command).toEqual({ kind: "decide", approvalId: approval.id, decision: "deny", label: "Denied" });
    }
  });

  it("switches Do not disturb on for a time, and off (R10 O-F10)", () => {
    const now = new Date(2026, 10, 28, 22, 30);
    const off = buildItems(sources({ dnd: false, now })).filter((item) => item.id.startsWith("dnd:"));
    expect(off.map((item) => item.title)).toEqual(["Do not disturb for an hour", "Do not disturb until 8:00"]);
    expect(off[1]?.command).toMatchObject({ kind: "dnd", until: new Date(2026, 10, 29, 8, 0).toISOString() });
    const on = buildItems(sources({ dnd: true, now })).filter((item) => item.id.startsWith("dnd:"));
    expect(on.map((item) => item.command)).toEqual([{ kind: "dnd", until: "", label: "Do not disturb is off" }]);
  });
});

describe("R11 palette order and verbs (Fable F6, Opus F-new 6)", () => {
  const items = () => buildItems(sources({ dnd: false, now: new Date(2026, 10, 28, 10, 0) }));
  const first = (query: string) => flatten(rankItems(items(), query, []))[0]?.item;
  const fixtureProjects = [makeProject({ id: 2, slug: "website", name: "Website" })];

  it("never leads with Give job or Send for one word, and reads a verb", () => {
    for (const word of ["snooze", "cancel", "nudge", "reply"]) {
      expect(first(word)?.group, word).not.toBe("do");
    }
    expect(first("nudge")?.id).toBe("verb:nudge:job:j_3");
    expect(first("nudge")?.title).toBe("Nudge j_3: Migrate the database");
  });

  it("parses a verb and an id as that job's action", () => {
    const row = first("cancel j_3");
    expect(row?.id).toBe("verb:cancel:job:j_3");
    expect(row?.command).toMatchObject({ kind: "confirm" });
    expect(verbRows(items(), "nudge j_3")?.map((r) => r.item.command)).toEqual([{ kind: "jobAction", id: "j_3", action: "nudge" }]);
    expect(first("snooze deploy")?.command).toMatchObject({ kind: "snooze", title: "Deploy to staging?" });
  });

  it("puts a strong command before live items and the manual, even for a question-like query", () => {
    const groups = rankItems(items(), "do not disturb", []);
    expect(flatten(groups)[0]?.item.id).toBe("dnd:hour");
    expect(hasStrongMatch(groups, "do not disturb")).toBe(true);
    // A real question keeps the manual first even when a job matches its words.
    expect(hasStrongMatch(rankItems(items(), "how do i migrate the database", []), "how do i migrate the database")).toBe(false);
    const hit = { pageId: "x", pageTitle: "Quiet", slug: "dnd", heading: "Do not disturb", snippet: "", score: 9 };
    expect(withManual(groups, [hit as never], false).at(-1)?.id).toBe("manual");
  });

  // R12 Opus M2: each of these, then Enter, started a paid job or could have.
  it("never gives or sends on Enter for a word or two, an action on an id, or give it again", () => {
    const paid = ["giveJob", "projectJob", "ask"];
    const queries = ["resume", "zzzz", "dismiss", "fix lint", "cancel j_999", "resume j_999", "merge j_999 right now", "give it again", "give j_9 again", "> lint", "give lint", "job fix lint", "@website lint", "@nosuch lint"];
    for (const query of queries) {
      const top = flatten(rankItems(items(), query, [], { projects: fixtureProjects }))[0]?.item;
      expect(top, query).toBeDefined();
      expect(paid, `${query} → ${top?.title}`).not.toContain(top?.command.kind);
    }
    expect(first("zzzz")?.command).toEqual({ kind: "jobForm", brief: "zzzz" });
    expect(first("cancel j_999")?.title).toBe("There is no j_999 here");
  });

  it("says an unknown @project is unknown and offers no job, however long the text (R12 Opus M2)", () => {
    const rows = flatten(rankItems(items(), "@nosuch fix the login test", [], { projects: fixtureProjects }));
    expect(rows.map((row) => row.item.title)).toEqual(["No project called @nosuch"]);
    expect(rows[0]?.item.command).toEqual({ kind: "navigate", to: "/projects" });
  });

  it("acts on the id that was typed and no other", () => {
    // j_3 exists; j_30 does not, and neither does j_ alone: letters in common are not a match.
    expect(verbRows(items(), "nudge j_30")).toBeNull();
    expect(verbRows(items(), "cancel j_99")).toBeNull();
    expect(verbRows(items(), "stop lead")).toBeNull();
  });

  // R12-C1: the palette used to read the head after "Yes", so a commit nobody saw could land.
  it("merges nothing itself: Merge opens the Review tab, where Land pins its commit", () => {
    const ready = buildItems(sources({ jobs: [makeJob({ id: "j_40", state: "done", worktree_branch: "job/40-x", accept_state: "accepted" })] }));
    const merge = ready.find((item) => item.id === "job:j_40")?.actions?.find((action) => action.id === "merge");
    expect(merge?.command).toEqual({ kind: "navigate", to: "/jobs", search: { job: "j_40", tab: "review" } });
  });

  // R12-C2: both calls below have the same summary as a harmless one would.
  it("never allows an elevated call from its summary, only from its card", () => {
    const base = { ...fixtureApprovals[0]!, risk: "elevated" as const, risk_reasons: ["an unknown tool"] };
    const head = "x".repeat(200);
    const calls = [
      { ...base, id: "ap_901", tool_name: "mcp__files__sync", summary: "files: sync", tool_input: { target: "/", mode: "delete" } },
      { ...base, id: "ap_902", tool_name: "Bash", summary: `${head.slice(0, 159)}…`, tool_input: { command: `${head}; echo one` } },
      { ...base, id: "ap_903", tool_name: "Bash", summary: `${head.slice(0, 159)}…`, tool_input: { command: `${head}; echo two` } },
    ] as typeof fixtureApprovals;
    const built = buildItems(sources({ attention: fixtureSnapshot(calls, []).items }));
    for (const call of calls) {
      const actions = built.find((item) => item.id === `approval:${call.id}`)?.actions ?? [];
      expect(actions.length, call.id).toBeGreaterThan(0);
      expect(JSON.stringify(actions), call.id).not.toContain('"decision":"allow"');
      expect(actions.find((action) => action.id === "allow")?.command).toEqual({ kind: "navigate", to: "/inbox", search: { q: `approval:${call.id}` } });
    }
  });

  it("leads with Give job for a sentence nothing matches, and after strong matches otherwise", () => {
    expect(first("tidy up the changelog formatting")?.id).toBe("do:job");
    expect(rankItems(items(), "migrate the database", [])[0]?.id).not.toBe("do");
  });
});

describe("chat with a project's lead from the top level", () => {
  const withProjects = async (overrides: Partial<PaletteSources> = {}) => {
    const { makeProjectList } = await import("./projectFixtures");
    const list = makeProjectList();
    list.projects.push({ ...list.projects[0]!, id: 9, slug: "old", name: "Old", archived: true });
    return buildItems(sources({ projects: list.projects, ...overrides }));
  };
  const top = (items: PaletteItem[], query: string, recents: string[] = []) => flatten(rankItems(items, query, recents, { projects: [] }))[0]?.item;

  it("is one row per live project that opens the lead's chat, with the lead's chip", async () => {
    const items = await withProjects();
    const chats = items.filter((item) => item.id.startsWith("chat:lead:"));
    expect(chats.map((item) => item.title)).toEqual(["Chat with Crowsnest's lead", "Chat with Website's lead", "Chat with Infra's lead"]);
    expect(chats[1]!.command).toEqual({ kind: "navigate", to: "/projects/website", search: { view: "chat" } });
    const infra = items.find((item) => item.id === "project:infra")!;
    expect(chats[2]!.chip).toEqual(infra.chip);
    expect(chats[2]!.chip?.label).toBe("Lead off");
    // The project row keeps its own Chat action.
    expect(infra.actions?.find((action) => action.id === "chat")?.command).toEqual(chats[2]!.command);
  });

  it("opens the lead's chat for \"chat <name>\" and \"<name> chat\"", async () => {
    const items = await withProjects();
    for (const query of ["chat website", "website chat", "chat web", "Chat Website"]) {
      expect(top(items, query)?.id, query).toBe("chat:lead:website");
    }
    expect(top(items, "chat infra")?.command).toEqual({ kind: "navigate", to: "/projects/infra", search: { view: "chat" } });
  });

  it("offers the orchestrator's chat first for \"chat\" alone, then the leads", async () => {
    const items = await withProjects();
    const rows = ids(flatten(rankItems(items, "chat", [], { projects: [] })));
    expect(rows[0]).toBe("nav:/home");
    expect(rows).toEqual(expect.arrayContaining(["chat:lead:crowsnest", "chat:lead:website", "chat:lead:infra"]));
    expect(rows.indexOf("chat:lead:crowsnest")).toBeGreaterThan(0);
  });

  it("keeps the project itself first for its name alone", async () => {
    const items = await withProjects();
    for (const [query, id] of [["website", "project:website"], ["web", "project:website"], ["infra", "project:infra"], ["crowsnest", "project:crowsnest"]] as const) {
      const projects = flatten(rankItems(items, query, [])).filter((row) => row.item.group === "projects");
      expect(projects[0]?.item.id, query).toBe(id);
    }
  });

  it("does not crowd an empty or unrelated query", async () => {
    const items = await withProjects();
    const before = rankItems(await withProjects({ projects: [] }), "", []);
    const empty = rankItems(items, "", []);
    expect(ids(flatten(empty)).some((id) => id.startsWith("chat:"))).toBe(false);
    // Everything but the project rows is where it was without any projects.
    const notProjects = (groups: typeof empty) => groups.filter((group) => group.id !== "projects").map((group) => [group.id, ids(group.items)]);
    expect(notProjects(empty)).toEqual(notProjects(before));
    for (const query of ["inbox", "theme", "j_3", "qqqq"]) {
      expect(ids(flatten(rankItems(items, query, []))).some((id) => id.startsWith("chat:")), query).toBe(false);
    }
    expect(top(items, "inbox")?.id).toBe("nav:/inbox");
  });

  it("is remembered: a recent lead chat is under Recent with no query", async () => {
    const items = await withProjects();
    const groups = rankItems(items, "", pushRecent([], "chat:lead:website"));
    expect(groups[0]?.id).toBe("recent");
    expect(ids(groups[0]!.items)).toEqual(["chat:lead:website"]);
  });

  it("never crowds project rows out of the group, with many projects", () => {
    const many = Array.from({ length: 10 }, (_, index) => makeProject({ id: index + 1, slug: `p${index}`, name: `Proj ${index}` }));
    const items = buildItems(sources({ projects: many }));
    const lead = rankItems(items, "lead", []).find((group) => group.id === "projects")!;
    expect(lead.items.length).toBe(8);
    expect(ids(lead.items).filter((id) => id.startsWith("project:")).length).toBeGreaterThan(0);
    // Chat rows only fill places the others leave free.
    const others = items.filter((item) => item.group === "projects" && !item.id.startsWith("chat:") && scoreItem(["lead"], item));
    expect(ids(lead.items).filter((id) => !id.startsWith("chat:")).length).toBe(Math.min(8, others.length));
    // A named lead is still reached among ten.
    expect(flatten(rankItems(items, "chat proj 7", [], { projects: [] }))[0]?.item.id).toBe("chat:lead:p7");
    const chat = rankItems(items, "chat", []).find((group) => group.id === "projects")!;
    expect(chat.items.length).toBeLessThanOrEqual(8);
  });

  it("leaves archived projects out", async () => {
    const items = await withProjects();
    expect(items.some((item) => item.id === "chat:lead:old")).toBe(false);
  });
});

describe("jumping to worktrees and agents (DESIGN.md 12.13)", () => {
  const job = (id: string, title: string, role = "builder") =>
    ({ id, title, role, engine: "claude", model: "claude-opus-5-5", state: "running", created_at: "2026-12-09T00:00:00Z" }) as unknown as Job;
  const pane = (id: string, agent?: string) => ({
    id,
    cwd: "/w",
    title: "",
    focused: false,
    agent_status: "working" as const,
    agent: agent ? { name: agent, target: agent, kind: "claude", status: "working" as const, title: "", has_dialog: false, has_transcript: true, interactive_ready: true } : null,
  });
  const fleet = {
    session: "s",
    herdr_version: "",
    revision: 1,
    updated_at: "",
    counts: {} as Fleet["counts"],
    agents: [{ ...pane("w3:p1", "job-7").agent!, pane_id: "w3:p1", tab_id: "w3:t1", workspace_id: "w3", workspace: "Crowsnest: shell", cwd: "/w", needs_you: false }],
    workspaces: [
      { id: "w3", number: 3, label: "Crowsnest: shell", focused: false, agent_status: "working" as const, kind: "job" as const, job_id: "j_7", tabs: [{ id: "w3:t1", number: 1, label: "builder j_7", focused: false, agent_status: "working" as const, panes: [pane("w3:p1", "job-7")] }] },
    ],
  } as Fleet;
  const items = buildItems(sources({ fleet, jobs: [job("j_7", "Build the new crowsnest shell")] }));

  it("finds a worktree by its job's title, id or branch and opens its page", () => {
    const top = flatten(rankItems(items, "worktree shell", []))[0]?.item;
    expect(top?.id).toBe("worktree:w3");
    expect(top?.command).toEqual({ kind: "navigate", to: "/jobs/j_7" });
  });

  it("finds an agent by the name it was given", () => {
    const named = buildItems(sources({ fleet, jobs: [job("j_7", "Build the new crowsnest shell")], agentNames: { "job-7": "Ann" } }));
    const top = flatten(rankItems(named, "ann", [])).find((row) => row.item.group === "agents")?.item;
    expect(top?.id).toBe("agent:w3:p1");
    expect(top?.title).toBe("Ann · Crowsnest: shell");
  });

  it("names an agent as its tab does and opens it on its tab, never by a bare id", () => {
    const agent = items.find((item) => item.id === "agent:w3:p1")!;
    expect(agent.title).toBe("Build the new crowsnest…");
    expect(agent.subtitle).toContain("builder");
    expect(agent.subtitle).toContain("opus");
    expect(agent.command).toEqual({ kind: "navigate", to: "/jobs/j_7", search: { tab: "w3:t1", view: "chat" } });
    expect(flatten(rankItems(items, "j_7 builder", [])).some((row) => row.item.id === "agent:w3:p1")).toBe(true);
  });
});
