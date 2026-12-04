// forge-runs: the mark of a run's row. runState is the mark of the run; rowMark swaps it for a spinner while the run's chat works.

// What a run's row shows: its mark and colour. needsUser first: the run waits for you.
export function runState(f, t) {
  if (f.needsUser) return { mark: "circle-alert", color: t.blocked };
  if (f.old) return { mark: "circle", color: t.dim };
  if (f.status === "done") return { mark: "check", color: t.done };
  if (f.status === "stopped") return { mark: "circle", color: t.blocked };
  return { mark: "circle-dot", color: t.working };
}

// True only when the chat status word is "working". The status is a string or an object with `.state`.
export function chatWorking(status) {
  const word = typeof status === "object" ? status?.state ?? null : status;
  return word === "working";
}

// The row mark: a spinner while the chat works, else the run state. The spinner wins over the needs-you mark:
// a stopped run always needs you, and its chat is where you answer it.
export function rowMark(f, working, t) {
  const s = runState(f, t);
  if (!working) return { ...s, spin: false };
  return { mark: "spinner", color: t.working, spin: true };
}
