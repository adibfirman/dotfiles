// The key that runs a palette entry in the shown layout.

// What this layout runs in place of Herdr's own command.
const INSTEAD = {
  "tab.close": "omarchy-close.tab", "pane.close": "omarchy-close.pane",
  "tab.rename": "omarchy-dialog.rename-tab", "space.rename": "omarchy-dialog.rename-space",
  "app.settings": "mod.open:omarchy-settings", "app.help": "mod.open:omarchy-keys",
};

// `bound` is keys(). A more specific section wins, so a key it uses for something else doesn't count.
export function keyOf(entry, bound, layout) {
  const value = Object.values(entry.args)[0];
  const name = value === undefined ? entry.name : `${entry.name}:${value}`;
  const order = ["terminal", `layout:${layout}`, "global"];
  const wins = new Map();
  for (const section of order) for (const b of bound) if (b.section === section && !wins.has(b.keys)) wins.set(b.keys, b);
  const works = bound.filter((b) => wins.get(b.keys) === b)
    .sort((a, b) => order.indexOf(a.section) - order.indexOf(b.section));
  for (const want of [INSTEAD[name], name]) {
    // The layout's keys first; a terminal's only when nothing else has it.
    const hits = want ? works.filter((b) => b.action === want) : [];
    const hit = hits.find((b) => b.section !== "terminal") ?? hits[0];
    if (hit) return hit.keys;
  }
  return null;
}
