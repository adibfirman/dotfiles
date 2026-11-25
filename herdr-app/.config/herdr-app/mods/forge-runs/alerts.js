/**
 * Alerts for the forge window: a toast and a sound when a node ends or a chat turn ends.
 *
 * Every function here is pure: it returns new values and never changes its input.
 */

/** True unless the settings text says `sounds.enabled === false`. */
export function soundsEnabled(text) {
  try {
    const cfg = JSON.parse(text);
    return !(cfg && cfg.sounds && cfg.sounds.enabled === false);
  } catch {
    return true;
  }
}

/** One status per node: { [node.id]: node.status }. */
export function nodeSnapshot(st) {
  const out = {};
  const nodes = st && Array.isArray(st.nodes) ? st.nodes : [];
  for (const n of nodes) out[n.id] = n.status;
  return out;
}

function isEnd(status) {
  return status === "done" || status === "failed";
}

/** The nodes that went from not ended to done or failed. The first poll (no prev) gives none. */
export function nodeEnds(prev, now) {
  if (!prev || !now) return [];
  const ends = [];
  for (const id of Object.keys(now)) {
    if (!Object.prototype.hasOwnProperty.call(prev, id)) continue;
    if (!isEnd(prev[id]) && isEnd(now[id])) ends.push({ id, status: now[id] });
  }
  return ends;
}

/** The toast for a list of node ends. */
export function nodeToast(ends, titleOf) {
  const name = (e) => titleOf(e.id) || e.id;
  const failed = ends.filter((e) => e.status === "failed").map(name);
  const done = ends.filter((e) => e.status === "done").map(name);
  if (failed.length > 0) {
    let text = "failed: " + failed.join(", ");
    if (done.length > 0) text += "; done: " + done.join(", ");
    return { text, level: "error", sound: "blocked" };
  }
  return { text: "done: " + done.join(", "), level: "success", sound: "done" };
}

/** "done" or "blocked" when a chat terminal changes into that status, else null. */
export function chatEvent(prev, status) {
  if (prev === null || prev === undefined) return null;
  if (status === "done" && prev !== "done") return "done";
  if (status === "blocked" && prev !== "blocked") return "blocked";
  return null;
}

/** The toast for a chat event. */
export function chatToast(kind) {
  if (kind === "done") return { text: "chat finished", level: "success", sound: "done" };
  if (kind === "blocked") return { text: "chat needs you", level: "error", sound: "blocked" };
  return null;
}

/** The `notify` argument. It keeps the `agent-notify` system path; `action` is left out without a space. */
export function toastArgs(f, text, level, space) {
  const args = { title: `${f.title || f.ticket}: ${text}`, level };
  if (space) args.action = { name: "space.select", args: { id: space } };
  return args;
}
