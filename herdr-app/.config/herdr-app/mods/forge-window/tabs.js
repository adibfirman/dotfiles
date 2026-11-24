// Pure helper for a tab click in the forge window.
// tab: the shown tab. v: the clicked tab. locked: the busy label or null.
// prOpen: true when "prs.cache" of this run has an open PR.
// Returns the change to apply ({ tab, prReset? }) or null for no change.
export function tabClick({ tab, v, locked, prOpen }) {
  if (locked) return null;
  if (v !== tab) return { tab: v, ...(v === "pr" ? { prReset: true } : {}) };
  if (v === "pr" && prOpen) return { tab: "pr", prReset: true };
  return null;
}
