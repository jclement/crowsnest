// ProjectSwitcher: the Jobs view's project choice (DESIGN.md 21.1): All, each project, Unfiled.
// A dropdown, not a row of chips: with a dozen projects the chips scrolled sideways and hid most of
// them (Jeff, 2026-12-03). Each option names its live counts in the one set of words
// (lib/counts.ts), and the current choice's "need you" badge and running/queued counts sit beside
// it. The choice is in the URL (?project=<slug>) and remembered per browser (lib/projects.ts),
// through useProjectFilter.
import { ChevronDown } from "lucide-react";
import { countParts, countsText, sumCounts } from "../../lib/counts";
import { filterFromParam, filterToParam, type ProjectCounts, type ProjectFilter, type ProjectList } from "../../lib/projects";

export function ProjectSwitcher({ list, value, onChange }: { list: ProjectList; value: ProjectFilter; onChange: (filter: ProjectFilter) => void }) {
  const all = sumCounts([...list.projects.map((project) => project.counts), list.unfiled]);
  const options: { filter: ProjectFilter; label: string; counts: ProjectCounts }[] = [
    { filter: { kind: "all" }, label: "All projects", counts: all },
    ...list.projects.map((project) => ({ filter: { kind: "project", slug: project.slug } as ProjectFilter, label: project.name, counts: project.counts })),
    { filter: { kind: "unfiled" }, label: "Unfiled", counts: list.unfiled },
  ];
  const current = filterToParam(value);
  const chosen = options.find((option) => filterToParam(option.filter) === current) ?? options[0]!;
  const moving = countParts({ needs_you: 0, running: chosen.counts.running, queued: chosen.counts.queued });
  return (
    <div className="flex items-center gap-2 border-b border-border px-2 py-1.5">
      <div className="relative min-w-0 flex-1">
        <select
          aria-label="Project"
          value={current}
          onChange={(event) => onChange(filterFromParam(event.target.value))}
          className="min-h-11 w-full appearance-none truncate rounded border border-border-strong bg-surface py-0 pl-2 pr-7 text-sm font-medium text-heading focus-visible:outline-2 focus-visible:outline-accent md:min-h-8"
        >
          {options.map((option) => {
            const live = countsText(option.counts, "");
            return (
              <option key={filterToParam(option.filter) || "all"} value={filterToParam(option.filter)}>
                {live ? `${option.label} — ${live}` : option.label}
              </option>
            );
          })}
        </select>
        <ChevronDown aria-hidden className="pointer-events-none absolute right-2 top-1/2 size-4 -translate-y-1/2 text-muted" />
      </div>
      {chosen.counts.needs_you > 0 && (
        <span className="inline-flex h-5 min-w-5 shrink-0 items-center justify-center rounded-full bg-status-blocked px-1.5 text-2xs font-semibold text-status-fg tabular-nums" title={`${chosen.counts.needs_you} need you`}>
          {chosen.counts.needs_you}
        </span>
      )}
      {moving.length > 0 && <span className="hidden shrink-0 text-2xs text-muted tabular-nums md:inline">{moving.map((part) => part.text).join(" · ")}</span>}
    </div>
  );
}
