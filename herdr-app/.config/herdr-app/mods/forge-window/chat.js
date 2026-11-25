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
