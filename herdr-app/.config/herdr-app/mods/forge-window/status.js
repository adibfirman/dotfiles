// Pure helpers for the status of the shown run (R10, R11, R12, R14).

// Return the kept status only when it belongs to this run and this round.
// Return null otherwise, so the bar and graph show "Loading…".
export function keptStatus(kept, run, round) {
  if (kept?.run !== run) return null;
  if ((kept.round ?? null) !== (round ?? null)) return null;
  if (!kept.st || typeof kept.st !== "object") return null;
  return kept.st;
}

// Build the slot that keptStatus reads.
export function statusSlot(run, round, st) {
  return { run, round: round ?? null, st };
}
