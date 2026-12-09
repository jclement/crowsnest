// Human names for herdr tabs (DESIGN.md 12.13): a tab is shown by what it does, never by a bare job
// id. A job's tab ("builder j_137" in herdr) is its job's title, short, with its role and model as
// badges and the id in the tooltip; a lead's is "Lead", the orchestrator's "Orchestrator"; any other
// tab keeps herdr's name, with the agent's kind as its badge. A name the human gave the agent
// (lib/queries useAgentNames) comes before all of these. herdr's own name is always in the
// tooltip, so the tab can be found in herdr.
import { shortTitle } from "./shellTree";
import { tabAgent } from "./spaceTree";
import type { Tab } from "./types";

export interface TabName {
  /** What the strip shows. */
  title: string;
  /** The tooltip: the job id and full title, and herdr's name for the tab. */
  hint: string;
  /** builder, reviewer, lead, orchestrator; "" when unknown. */
  role: string;
  /** The model or engine, short ("opus", "codex"); "" when unknown. */
  model: string;
}

type NameJob = { id: string; title: string; role: string; engine: string; model: string; agent_name?: string };

export interface NameContext {
  jobs: NameJob[];
  /** The model of each running lead, by its agent name (lead-<slug>). */
  leadModels?: Record<string, string | undefined>;
  orchestratorModel?: string;
  /** Names the human gave agents, by agent name (orchestrator, lead-<slug>, job-<n>). */
  names?: Record<string, string>;
}

/** A model id said short: "claude-opus-5-5" → "opus", "claude-sonnet-4-5[1m]" → "sonnet", others whole. */
export function modelWord(model: string | undefined, engine?: string): string {
  const clean = (model ?? "").replace(/\[.*\]$/, "").trim();
  const claude = /^claude-([a-z]+)/.exec(clean);
  if (claude) return claude[1]!;
  if (clean) return clean;
  return engine ?? "";
}

/** The job a tab belongs to: from herdr's name ("builder j_12") or its agent's ("job-12"). */
function jobOf(tab: Tab, jobs: NameJob[]): { id: string; role: string; job?: NameJob } | undefined {
  const named = /^(?:(\w+) )?(j_\d+)$/.exec(tab.label);
  const agent = tabAgent(tab)?.agent.name ?? "";
  const byAgent = /^job-(\d+)$/.exec(agent);
  const id = named?.[2] ?? (byAgent ? `j_${byAgent[1]}` : undefined);
  if (!id) return undefined;
  const job = jobs.find((candidate) => candidate.id === id);
  return { id, role: job?.role || named?.[1] || "", job };
}

/** A tab's name: the one the human gave its agent first, else what it does (namedTab). */
export function tabName(tab: Tab, context: NameContext): TabName {
  const named = namedTab(tab, context);
  const agent = tabAgent(tab)?.agent.name ?? "";
  const given = agent ? context.names?.[agent] : undefined;
  return given ? { ...named, title: given, hint: `${named.title}\n${named.hint}` } : named;
}

function namedTab(tab: Tab, context: NameContext): TabName {
  const agent = tabAgent(tab)?.agent;
  const herdr = `herdr tab "${tab.label}"`;
  const job = jobOf(tab, context.jobs);
  if (job) {
    const title = job.job ? shortTitle(job.job.title, 28) : job.role ? `${job.role} job` : "a job";
    return {
      title,
      hint: [job.job ? `${job.id} · ${job.job.title}` : job.id, herdr].join("\n"),
      role: job.role,
      model: job.job ? modelWord(job.job.model, job.job.engine) : (agent?.kind ?? ""),
    };
  }
  if (agent?.name === "orchestrator") return { title: "Orchestrator", hint: herdr, role: "orchestrator", model: modelWord(context.orchestratorModel, agent.kind) };
  if (agent?.name.startsWith("lead-") || (tab.label === "lead" && agent))
    return { title: "Lead", hint: [agent.name, herdr].join("\n"), role: "lead", model: modelWord(context.leadModels?.[agent.name], agent.kind) };
  return { title: tab.label, hint: herdr, role: "", model: agent ? agent.kind : "" };
}
