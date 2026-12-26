const IGNORED_TITLES = new Set(["", "New chat", "Claude Code", "Antigravity", "Codex", "Chat"]);

export function forgeRunOf(term, runs = [], explicitRun = null) {
  const list = Array.isArray(runs) ? runs : [];
  if (explicitRun) {
    return list.find((r) => r?.dir === explicitRun) ?? { dir: explicitRun, title: "" };
  }
  const label = String(term?.labels?.forge ?? "");
  if (!label.endsWith("/chat")) return null;
  const ticket = label.slice(0, -5);
  return list.find((r) => r?.ticket === ticket || r?.id === ticket) ?? null;
}

export function firstMessageTitle(text) {
  const raw = String(text ?? "").replace(/\s+/g, " ").trim();
  if (!raw || raw.startsWith("/") || raw.startsWith("!")) return "";
  const cleaned = raw.replace(/^(?:#+\s*|[-*]\s+)+/, "").trim();
  if (!cleaned) return "";
  const words = cleaned.split(/\s+/).slice(0, 7);
  let out = words.join(" ");
  if (out.length > 60) {
    out = out.slice(0, 60).replace(/\s+\S*$/, "").trim() || out.slice(0, 60).trim();
  }
  return out;
}

export function shouldAutoRename({ currentTitle, autoEntry, nextTitle, source }) {
  const next = String(nextTitle ?? "").trim();
  const cur = String(currentTitle ?? "").trim();
  if (!next || IGNORED_TITLES.has(next) || next === cur) return false;
  const isPlaceholder = !cur || cur === "New chat";
  if (!isPlaceholder && (!autoEntry || cur !== autoEntry.title)) return false;
  if (source === "message") return isPlaceholder && !autoEntry;
  if (source === "session") {
    return autoEntry?.source === "message" && cur === autoEntry.title;
  }
  return false;
}

const FORGE_BOOTSTRAP_RE = /^Read\s+\S*\/chat-prompt\.md\s+and follow it\.(?:\r?\n\r?\n([\s\S]*))?$/;

export function stripForgeBootstrap(entries) {
  if (!Array.isArray(entries) || entries.length === 0) return entries ?? [];
  const idx = entries.findIndex((e) => e?.kind === "user");
  if (idx < 0) return entries;
  const text = String(entries[idx]?.text ?? "").trim();
  const m = FORGE_BOOTSTRAP_RE.exec(text);
  if (!m) return entries;
  const rest = String(m[1] ?? "").trim();
  if (!rest) {
    return [...entries.slice(0, idx), ...entries.slice(idx + 1)];
  }
  return [
    ...entries.slice(0, idx),
    { ...entries[idx], text: rest },
    ...entries.slice(idx + 1),
  ];
}
