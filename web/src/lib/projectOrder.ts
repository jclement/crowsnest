// The human's own order of the projects: the pure moves behind Arrange (ProjectArrange) and the
// order every client-side list of projects keeps.

/** The ids with one moved a step up (-1) or down (+1); unchanged at an end or for an unknown id. */
export function moveId(ids: number[], id: number, step: -1 | 1): number[] {
  const from = ids.indexOf(id);
  const to = from + step;
  if (from < 0 || to < 0 || to >= ids.length) return ids;
  const out = [...ids];
  [out[from], out[to]] = [out[to]!, out[from]!];
  return out;
}

/** The ids with one dragged onto another's place; unchanged for the same or an unknown id. */
export function moveOnto(ids: number[], id: number, target: number): number[] {
  const to = ids.indexOf(target);
  if (id === target || to < 0 || !ids.includes(id)) return ids;
  const out = ids.filter((other) => other !== id);
  out.splice(to, 0, id);
  return out;
}

/**
 * The list in the order of ids, as the server does it: the projects named trade the places they
 * hold among themselves, so one not named (an archived project) stays where it is.
 */
export function applyOrder<T extends { id: number }>(list: T[], ids: number[]): T[] {
  const byId = new Map(list.map((item) => [item.id, item]));
  const next = ids.flatMap((id) => byId.get(id) ?? []);
  const named = new Set(next.map((item) => item.id));
  let at = 0;
  return list.map((item) => (named.has(item.id) ? next[at++]! : item));
}
