// Pure helpers for the forge picker run list. No imports.

export const EMPTY_TEXT = "No forge runs";

// The step names of forge runs, in words for a row.
// A mod cannot import another mod, so this copy must match `forge-runs/main.js` `statusWord` (R104).
// A mod cannot import another mod, so this copy must match statusWord in forge-runs/main.js (R104).
// A mod cannot import another mod, so STEP_WORD and statusWord are a copy.
// They must match statusWord in forge-runs/main.js (R104).
export const STEP_WORD = { explore: "Explore", prove: "Prove", plan: "Plan", execute: "Execute" };

// The status in words for a row: Old for an old run, the step while it runs, Done, Stopped.
export function statusWord(f) {
  if (f.old) return "Old";
  if (f.status === "done") return "Done";
  if (f.status === "stopped") return "Stopped";
  return STEP_WORD[f.step] ?? "Running";
}

// The title of a run (R103). The third part only guards an empty value.
export const runTitle = (f) => f.title || f.ticket || f.id || "";

// The runs from the stdout of `forge runs --json`, in the same order (R102).
export function parseRuns(stdout) {
  const runs = JSON.parse(stdout);
  return Array.isArray(runs) ? runs : [];
}

// The runs whose title has the text, ignoring case. Empty text keeps every run, in order (R105 R106).
export function filterRuns(runs, text) {
  const needle = text.toLowerCase();
  return runs.filter((f) => runTitle(f).toLowerCase().includes(needle));
}
