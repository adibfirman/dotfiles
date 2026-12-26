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

// The right side is shown unless shared "forge.right" is false (the bar button "Hide panel", or ctrl-s ]).
// One choice for every run; an unset value shows it.
export const rightShown = (v) => v !== false;

// True when the open run window (shared "forge.window") was opened with the other right side choice than `want`
// (shared "forge.right"): forge-runs then opens it again, the same way a chat change does. No window gives false.
export const rightDiffers = (win, want) => Boolean(win?.run) && rightShown(win.right) !== rightShown(want);

// The left chat mode: "chat" (the embedded chat mod, default) or "tui" (the live terminal).
export const chatViewOf = (v) => (v === "tui" ? "tui" : "chat");

// True when the open run window has a live terminal and was opened with the other chatView than `want`.
export const chatViewDiffers = (win, want) => Boolean(win?.run && win?.terminal) && chatViewOf(win.chatView) !== chatViewOf(want);

// The layout of the run window. Left: a column with the chat-head bar and either the embedded chat mod or the live
// terminal when `term` is set, else the chat area (forge-window part agent).
// Top: the bar. Right: one forge-window view that holds the tabs and the nested content (graph, pull requests, or references).
// right false hides the right block, so the chat takes the full width. The block stays in the tree, so the shape is the same.
export function runWindowLayout({ f, tb, term, title, right = true, chatView = "chat" }) {
  const panel = { background: "background", border: { width: 1, color: "border" }, radius: 8 };
  const view = chatViewOf(chatView);
  const left = term
    ? {
        type: "column",
        size: { weight: 1 },
        min: 260,
        ...panel,
        children: [
          { type: "block", size: { px: 30 }, content: { mod: "forge-window", props: { part: "chat-head", run: f.dir, terminal: term, mode: view } } },
          view === "tui"
            ? { type: "block", size: { weight: 1 }, content: { terminal: term } }
            : { type: "block", size: { weight: 1 }, content: { mod: "chat", props: { embedded: true, terminal: term, run: f.dir } } },
        ],
      }
    : { type: "block", size: { weight: 1 }, min: 260, ...panel, content: { mod: "forge-window", props: { part: "agent", run: f.dir, ...(f.old ? { old: true } : {}) } } };
  return { type: "column", background: "chrome", children: [
    { type: "block", size: { px: 40 }, content: { mod: "forge-window", props: { part: "bar", title, run: f.dir } } },
    { type: "row", size: { weight: 1 }, padding: 8, gap: 8, children: [
      left,
      { type: "block", size: { weight: 1 }, min: 420, ...(right ? {} : { hidden: true }), content: { mod: "forge-window", props: { part: "right", run: f.dir, worktree: f.worktree, tab: tb, ...(f.old ? { old: true } : {}) } } },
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

// How long an open may stay busy before a new open takes over its slot, in milliseconds.
export const OPEN_LIMIT_MS = 10_000;

// Claim the open slot. A free slot, or a slot busy for longer than OPEN_LIMIT_MS, is claimed with a new generation.
export function claimOpen(slot, now) {
  if (!slot.busy || (slot.at != null && now - slot.at > OPEN_LIMIT_MS)) return { slot: { busy: true, gen: slot.gen + 1, at: now }, go: true };
  return { slot, go: false };
}

// True when the open with this generation still owns the slot.
export const isCurrentOpen = (slot, gen) => slot.gen === gen;

// Free the slot at the end of an open. A late finish of an older generation frees nothing.
export function releaseOpen(slot, gen) {
  if (gen !== slot.gen) return slot;
  return { busy: false, gen: slot.gen, at: null };
}

