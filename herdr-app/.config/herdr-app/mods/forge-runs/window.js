// Pure helpers of the forge run window. No herdr import: main.js calls them, and window.test.mjs tests them.

// The right side's tab: "graph" (the forge graph), "pr" (the Pull request list and detail), or "refs" (the References list).
export const tabOf = (x) => (x === "pr" ? "pr" : x === "refs" ? "refs" : "graph");

// True when the open window must reopen: its tab differs from the tab it shows, or a Pull request reset is set.
export function needsReopen(w) {
  return Boolean(w?.run) && (tabOf(w.tab) !== w.shownTab || w.prReset === true);
}

// What a new open uses: the tab, the round, and the Pull request reset. A window of another run gives round null.
export function openState(win0, dir, tab) {
  const mine = win0?.run === dir;
  const tb = tabOf(tab ?? (mine ? win0?.tab : null));
  const round = mine ? win0?.round ?? null : null;
  const prReset = mine && win0?.prReset === true && tb === "pr";
  return { tb, round, prReset };
}

// The layout of the run window. Left: the run's live chat terminal, else the chat area (forge-window part agent).
// Top: the bar. Right: the tabs, and below them the graph, the pull requests, or the references at full width.
export function runWindowLayout({ f, tb, term, prReset, title }) {
  const panel = { background: "background", border: { width: 1, color: "border" }, radius: 8 };
  // The References tab: forge-refs with the run's folder and worktree, and old: true for an old run (read-only).
  const right = tb === "pr" ? { mod: "prs", props: { run: f.dir, ...(prReset ? { reset: true } : {}) } }
    : tb === "refs" ? { mod: "forge-refs", props: { run: f.dir, worktree: f.worktree, ...(f.old ? { old: true } : {}) } }
    : { mod: "forge-window", props: { part: "graph", run: f.dir } };
  return { type: "column", background: "chrome", children: [
    { type: "block", size: { px: 40 }, content: { mod: "forge-window", props: { part: "bar", title, run: f.dir } } },
    { type: "row", size: { weight: 1 }, padding: 8, gap: 8, children: [
      { type: "block", size: { weight: 1 }, min: 260, ...panel, content: term ? { terminal: term } : { mod: "forge-window", props: { part: "agent", run: f.dir } } },
      { type: "column", size: { weight: 1 }, min: 420, gap: 6, children: [
        { type: "block", size: { px: 32 }, content: { mod: "forge-window", props: { part: "tabs", run: f.dir } } },
        { type: "block", size: { weight: 1 }, ...panel, content: right },
      ] },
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
