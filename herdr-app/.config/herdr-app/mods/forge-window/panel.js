// Pure helpers for the right panel of the run window (the tabs and the graph, pull request, or references view).
// Shared "forge.panelHidden" is a map: run folder → true, for each run whose panel is hidden. It is kept apart from
// "forge.window", so a closed and reopened window keeps the choice. forge-runs reads it when it builds the layout.
export const PANEL_HIDDEN = "forge.panelHidden";

/** True when the panel of the run `dir` is hidden. A missing or wrong map means every panel shows. */
export function panelHidden(map, dir) {
  return Boolean(map && typeof map === "object" && map[dir] === true);
}

/** The map after a click on the hide or show button of the run `dir`. The given map is not changed. */
export function toggledPanel(map, dir) {
  const next = { ...(map && typeof map === "object" ? map : {}) };
  if (next[dir] === true) delete next[dir];
  else next[dir] = true;
  return next;
}
