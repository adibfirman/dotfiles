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

// Maps any value to a tab name: "pr", "refs", else "graph".
export function tabName(x) {
  if (x === "pr") return "pr";
  if (x === "refs") return "refs";
  return "graph";
}

// cur: the tab the right view shows. patch: the result of tabClick.
// Returns { tab, reset } to apply to the right view, or null for no change.
export function rightChange(cur, patch) {
  if (!patch) return null;
  if (patch.tab === cur && patch.prReset !== true) return null;
  return { tab: patch.tab, reset: patch.prReset === true };
}

// Returns the preview request when it belongs to `run` and has a key, else null.
export function previewActive(preview, run) {
  return preview?.run === run && Boolean(preview?.key) ? preview : null;
}
