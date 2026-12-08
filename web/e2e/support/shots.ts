// Where an e2e spec writes a photograph. The tracked pictures under web/screenshots are re-taken
// only when asked: with CROWSNEST_SCREENSHOTS=1, which the `mise run screenshots*` tasks set
// (`CROWSNEST_SCREENSHOTS=1 mise run e2e` re-takes the hermetic suite's too). Any other run writes
// them under test-results/screenshots (ignored by git), so an ordinary `mise run e2e` leaves
// `git status` clean.

/** Whether this run re-takes the tracked screenshots. */
export const RETAKE_SCREENSHOTS = process.env.CROWSNEST_SCREENSHOTS === "1";

/** The path to write a photograph named `screenshots/<name>` to. */
export function shotPath(path: string): string {
  if (RETAKE_SCREENSHOTS || !path.startsWith("screenshots/")) return path;
  return `test-results/${path}`;
}
