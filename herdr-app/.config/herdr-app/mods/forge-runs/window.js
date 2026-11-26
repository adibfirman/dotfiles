// Pure helpers of the forge run window. No herdr import: main.js calls them, and window.test.mjs tests them.

// The right side's tab: "graph" (the forge graph), "pr" (the Pull request list and detail), or "refs" (the References list).
export const tabOf = (x) => (x === "pr" ? "pr" : x === "refs" ? "refs" : "graph");

// What a new open uses: the tab and the round. A window of another run gives round null.
export function openState(win0, dir, tab) {
  const mine = win0?.run === dir;
  const tb = tabOf(tab ?? (mine ? win0?.tab : null));
  const round = mine ? win0?.round ?? null : null;
  return { tb, round };
}

// The layout of the run window. Left: the run's live chat terminal, else the chat area (forge-window part agent).
// Top: the bar. Right: one forge-window view that holds the tabs and the nested content (graph, pull requests, or references).
export function runWindowLayout({ f, tb, term, title }) {
  const panel = { background: "background", border: { width: 1, color: "border" }, radius: 8 };
  return { type: "column", background: "chrome", children: [
    { type: "block", size: { px: 40 }, content: { mod: "forge-window", props: { part: "bar", title, run: f.dir } } },
    { type: "row", size: { weight: 1 }, padding: 8, gap: 8, children: [
      { type: "block", size: { weight: 1 }, min: 260, ...panel, content: term ? { terminal: term } : { mod: "forge-window", props: { part: "agent", run: f.dir } } },
      { type: "block", size: { weight: 1 }, min: 420, content: { mod: "forge-window", props: { part: "right", run: f.dir, worktree: f.worktree, tab: tb, ...(f.old ? { old: true } : {}) } } },
    ] },
  ] };
}

// The job that waits while a window opens: a timer job never replaces a waiting job, a user job always does.
export function queueOpen(pending, job) {
  return job.timer === true && pending ? pending : job;
}

// True when a queued open must be dropped: its mark is old (the window was closed since), or it is a timer job
// for a run that is no longer the shown run.
export function dropOpen(job, closedNow, shown) {
  if ((job.mark ?? 0) !== (closedNow ?? 0)) return true;
  return Boolean(job.onlyRun) && shown?.run !== job.onlyRun;
}

// The focus a picker open asks for, read from the shared value forge.open: "chat" or null.
export const openFocus = (o) => (o?.focus === "chat" ? "chat" : null);

// The terminal to focus after a window open: only a picker job (focus "chat", not a follow timer) with a live terminal.
export const focusTarget = (job, term) => (job?.focus === "chat" && job.timer !== true && term ? term : null);
