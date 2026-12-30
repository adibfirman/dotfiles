// forge-picker: pure helpers for the run list. No imports.

// The step names of forge runs, in words for a row.
// A mod cannot import another mod, so this copy must match `forge-runs/main.js` `statusWord` (R104).
export const STEP_WORD = { explore: "Explore", prove: "Prove", plan: "Plan", execute: "Execute" };

// The status in words for a row: Old for an old run, the step while it runs, Done, Stopped.
export function statusWord(f) {
  if (f.old) return "Old";
  if (f.status === "done") return "Done";
  if (f.status === "stopped") return "Stopped";
  return STEP_WORD[f.step] ?? "Running";
}

// The title of a run row (R103). The projects row shows `f.title || f.ticket`; the third part only guards an empty value.
export function runTitle(f) {
  return f.title || f.ticket || f.id || "";
}

// True when the run is unread: its chat turn ended while its window was not open. `unread` is the shared
// "forge.unread" map { [run folder]: true }; `openRun` is the folder of the run whose window is open.
// A mod cannot import another mod, so this rule must match the row in `forge-runs/main.js`.
export function isUnread(f, unread, openRun) {
  return openRun !== f.dir && !!unread?.[f.dir];
}

// The runs from the stdout of `forge runs --json`, in the same order; `[]` when the text is not an array (R102).
export function parseRuns(stdout) {
  const runs = JSON.parse(stdout);
  return Array.isArray(runs) ? runs : [];
}

// The runs whose title has the text, in any case; an empty text keeps every run, in order (R105 R106).
export function filterRuns(runs, text) {
  const needle = text.toLowerCase();
  return runs.filter((f) => runTitle(f).toLowerCase().includes(needle));
}

// The text of the empty list (R114).
export const EMPTY_TEXT = "No forge runs";
