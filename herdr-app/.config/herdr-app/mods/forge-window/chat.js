export const CHAT_TTL_MS = 65_000;

export function chatLabel(entry, run, now) {
  if (entry?.run !== run) return { opening: false, error: null };
  if (entry.state === "opening") {
    return { opening: now - (entry.at ?? 0) < CHAT_TTL_MS, error: null };
  }
  if (typeof entry.state === "string" && entry.state.startsWith("error")) {
    return { opening: false, error: entry.state };
  }
  return { opening: false, error: null };
}

/** The words of the parameter box of the chat: the text, cut at spaces. A value with a space in it cannot be typed. */
export function chatWords(text) {
  return String(text ?? "").split(/\s+/).filter(Boolean);
}

/**
 * The arguments of `forge chat` for the "Start a chat" button. No --open: it runs agent.focus, and for a chat with no
 * pane Herdr then opens its own peek on top of the run window, which shows the chat already. A new run passes the
 * words of the box after "--":
 * forge gives them to the agent and keeps them, and an empty box makes the chat forget the parameters that it kept.
 * An old run passes none: its chat.json is not in the run folder, so the box cannot show what its chat keeps.
 */
export function chatArgs(run, text, old, agent = "") {
  const args = ["chat", "--run", run];
  const a = String(agent ?? "").trim();
  if (a) args.push("--agent", a);
  return old ? args : [...args, "--", ...chatWords(text)];
}

/**
 * The text of the parameter box from the chat.json of a run: the agent parameters that the chat keeps, with a
 * space between them. A file that is missing, that is no JSON, or that has no parameters gives "".
 */
export function keptParams(chatJson) {
  try {
    const params = JSON.parse(chatJson)?.params;
    return Array.isArray(params) ? params.filter((p) => typeof p === "string").join(" ") : "";
  } catch {
    return "";
  }
}

export function keptAgent(chatJson) {
  try {
    const agent = JSON.parse(chatJson)?.agent;
    return typeof agent === "string" ? agent.trim() : "";
  } catch {
    return "";
  }
}

/** Deduplicated agent pills: the default agent carries "(default)" with value "" so it never appears twice. */
export function chatAgentOptions(agents, defaultAgent, selected = "") {
  const list = Array.isArray(agents) ? agents.filter((a) => typeof a === "string" && a) : [];
  const def = String(defaultAgent ?? "").trim();
  const sel = String(selected ?? "").trim();
  const out = [{ value: "", label: def ? `${def} (default)` : "default" }];
  for (const a of list) {
    if (a === def) continue;
    out.push({ value: a, label: a });
  }
  if (sel && sel !== def && !list.includes(sel)) {
    out.push({ value: sel, label: sel });
  }
  return out;
}
