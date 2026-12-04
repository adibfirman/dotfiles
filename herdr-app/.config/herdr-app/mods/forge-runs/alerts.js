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

/** The run title: the title, else the ticket, else the id, else "". */
export function runTitle(f) {
  return f.title || f.ticket || f.id || "";
}

/** The repo names of a run (`f.repos[].name`), non-empty ones joined with ", ". */
export function repoNames(f) {
  if (!f || !Array.isArray(f.repos)) return "";
  return f.repos
    .map((r) => (r && typeof r.name === "string" ? r.name : ""))
    .filter(Boolean)
    .join(", ");
}

/** The notification body: `<repos> / <run title>`, then `: <extra>` when there is extra text. */
export function alertBody(f, extra) {
  const head = [repoNames(f), runTitle(f)].filter(Boolean).join(" / ");
  return extra ? head + ": " + extra : head;
}

/** The toast for a list of node ends: { title, extra, level, sound }. */
export function nodeToast(ends, titleOf) {
  const name = (e) => titleOf(e.id) || e.id;
  const failed = ends.filter((e) => e.status === "failed").map(name);
  const done = ends.filter((e) => e.status === "done").map(name);
  if (failed.length > 0) {
    let extra = failed.join(", ");
    if (done.length > 0) extra += "; done: " + done.join(", ");
    return { title: "Forge failed", extra, level: "error", sound: "blocked" };
  }
  return { title: "Forge done", extra: done.join(", "), level: "success", sound: "done" };
}

/** "done" or "blocked" when a chat terminal changes into that status, else null. */
export function chatEvent(prev, status) {
  if (prev === null || prev === undefined) return null;
  if (status === "done" && prev !== "done") return "done";
  if (status === "blocked" && prev !== "blocked") return "blocked";
  return null;
}

/** The toast for a chat event: { title, extra, level, sound }. */
export function chatToast(kind) {
  if (kind === "done") return { title: "Forge chat finished", extra: "", level: "success", sound: "done" };
  if (kind === "blocked") return { title: "Forge chat needs you", extra: "", level: "error", sound: "blocked" };
  return null;
}

/**
 * The unread map after one look at a run: { [run folder]: true }. A chat turn that ends (`kind` is set) marks the
 * run, but not while its window is open. An open window clears the run. No change gives the same object back.
 */
export function unreadAfter(unread, dir, kind, openRun) {
  const map = unread && typeof unread === "object" ? unread : {};
  if (openRun === dir) {
    if (!map[dir]) return map;
    return Object.fromEntries(Object.entries(map).filter(([d]) => d !== dir));
  }
  if (!kind || map[dir]) return map;
  return { ...map, [dir]: true };
}

/** The toast for a run event of `announce` and `notices`. Any other kind gives null. */
export function runToast(kind, text) {
  if (kind === "needs") return { title: "Forge needs you", extra: "", level: "error", sound: "blocked" };
  if (kind === "done") return { title: "Forge run done", extra: "", level: "success", sound: "done" };
  if (kind === "stopped") return { title: "Forge run stopped", extra: "", level: "error", sound: "blocked" };
  if (kind === "notice") return { title: "Forge notice", extra: text, level: "warning", sound: null };
  return null;
}

/**
 * The `notify` argument: `title` is the event title (never the run title), `body` is
 * `<repos> / <run title>[: <extra>]`. It keeps the `agent-notify` system path;
 * `action` is left out without a space.
 */
export function toastArgs(f, ev, level, space) {
  const args = { title: ev.title, body: alertBody(f, ev.extra), level };
  if (space) args.action = { name: "space.select", args: { id: space } };
  return args;
}
