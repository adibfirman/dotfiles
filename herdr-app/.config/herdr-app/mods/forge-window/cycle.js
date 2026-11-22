// Pure cycle logic for the run window's bar: no herdr imports, so `node --test` can load it.

/**
 * Why a run's current cycle exists, from `forge status`: { source, text }, or null for the first cycle.
 * source is the pill's word (a counterexample or a follow-up), or null when the cycle has only a reason.
 */
export function cycleNote(st) {
  if (!st || !(st.cycle > 1)) return null;
  const o = st.cycleOpen ?? {};
  const src = { qa: "QA follow-up", pr: "PR follow-up", user: "follow-up" };
  if (o.followup) return { source: src[o.followup.source] ?? "follow-up", text: String(o.followup.text ?? "") };
  return { source: null, text: o.reason || `started at ${o.start ?? "?"}` };
}

const STEP_NAME = {
  SETUP: "setting up", GRILLING: "grilling", ANSWERS: "finding answers", RECAP: "writing the recap",
  LAWS: "writing laws", PROOFS: "proving laws", BRIEF: "writing briefs", CODE: "coding",
  CHECK: "checking", COMMIT: "committing", DONE: "done", STOPPED: "stopped", OLD: "old flow",
};

/** The words for a step of `forge status` (step), or "" when there is no known step. */
export function stepName(step) {
  return STEP_NAME[step] ?? "";
}

/** The step the bar shows: "old flow" when the run's newest cycle is from the old flow, else the step's words. */
export function cycleStep(st) {
  return st?.oldFlow === true ? "old flow" : stepName(st?.step);
}
