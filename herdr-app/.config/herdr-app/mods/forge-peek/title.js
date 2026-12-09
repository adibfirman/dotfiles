// The header text of a peeked forge terminal (forge-peek/main.js). No herdr import, so test/title.test.mjs can load it.
// A forge terminal has the label forge=<run>/chat or forge=<run>/<round>/<node>. Its run title comes from the list in
// shared "forge.runs" ({ ticket, title }), by the <run> part. The text is "<run title> · <node>".
// A terminal with no forge label, or a run with no title, shows its hc name, as Herdr's own peek does.
export function peekTitle(k, runs) {
  const fallback = k?.name || k?.template || k?.program?.name || k?.address || "";
  const label = k?.labels?.forge;
  if (typeof label !== "string" || label === "") return fallback;
  const parts = label.split("/");
  const title = (Array.isArray(runs) ? runs : []).find((r) => r?.ticket === parts[0])?.title;
  if (!title) return fallback;
  return parts.length > 1 ? `${title} · ${parts.at(-1)}` : title;
}
