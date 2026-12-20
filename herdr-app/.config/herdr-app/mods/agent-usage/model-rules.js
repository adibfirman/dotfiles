// model-rules.js: the person's say on other models (issue #38): the models that aren't
// Anthropic's through Claude Code or OpenAI's through Codex (Ollama, LM Studio, DeepSeek, GLM, a
// gateway's), counted apart from the agents' limits.
//
// The collector judges each model by the transcripts (collect.mjs, otherModels()): one its agent
// has no price for is other. What it can't tell apart, another vendor's model served under a
// Claude name and a Claude or OpenAI model served under a name of its own, the person sets in
// Agent Usage settings, as shared RULES:
//   { "<model or pattern>": "other" | "agent" }
// "agent" counts the model as its agent's: its cost and its weekly limit. A pattern has `*` for
// any run of characters (qwen*). Names compare in any case. A model's own name wins over a
// pattern; of patterns, the one with the most characters other than `*`, then the first in
// code-point order, so the order they were written in never matters (rulesSig() sorts them).
//
// An other model has no dollars unless the person gives its price, as shared PRICES, matched the
// same way:
//   { "<model or pattern>": { in, out, cached? } }   USD per million tokens

// Shared state: the rules, the prices, and the models the dialog's last collection saw (seen()).
export const RULES = "agent-usage.modelRules";
export const PRICES = "agent-usage.modelPrices";
export const SEEN = "agent-usage.models";
export const KINDS = ["other", "agent"];

const usable = (k) => typeof k === "string" && k.trim() !== "" && !/^\**$/.test(k.trim());
const amount = (x) => typeof x === "number" && Number.isFinite(x) && x >= 0;

// The rules as stored, without anything malformed.
export function cleanRules(v) {
  const out = {};
  if (!v || typeof v !== "object" || Array.isArray(v)) return out;
  for (const [k, as] of Object.entries(v)) if (usable(k) && KINDS.includes(as)) out[k.trim()] = as;
  return out;
}

// The prices as stored, without anything malformed: input and output are needed, cached input is
// left out when it is not a price.
export function cleanPrices(v) {
  const out = {};
  if (!v || typeof v !== "object" || Array.isArray(v)) return out;
  for (const [k, p] of Object.entries(v)) {
    if (!usable(k) || !p || typeof p !== "object" || !amount(p.in) || !amount(p.out)) continue;
    out[k.trim()] = amount(p.cached) ? { in: p.in, out: p.out, cached: p.cached } : { in: p.in, out: p.out };
  }
  return out;
}

const pattern = (key) => key.includes("*");
const regex = (key) => new RegExp(`^${key.split("*").map((s) => s.replace(/[.+?^${}()|[\]\\]/g, "\\$&")).join(".*")}$`, "i");

// The entry a model falls under: [key, value], or null.
function match(map, model) {
  const m = String(model).toLowerCase();
  let best = null, size = -1;
  for (const [key, value] of Object.entries(map)) {
    if (!pattern(key)) { if (key.toLowerCase() === m) return [key, value]; continue; }
    const n = key.replace(/\*/g, "").length;
    if ((n > size || (n === size && key < best[0])) && regex(key).test(model)) { best = [key, value]; size = n; }
  }
  return best;
}

// The rule a model falls under: { key, as }, or null.
export function ruleFor(rules, model) {
  const r = match(rules, model);
  return r ? { key: r[0], as: r[1] } : null;
}

// Whether a model counts as other: the person's rule, else what the collector judged (`auto`).
export function isOther(rules, model, auto) {
  const r = ruleFor(rules, model);
  return r ? r.as === "other" : Boolean(auto);
}

// The price a model falls under: { key, in, out, cached? }, or null.
export function priceFor(prices, model) {
  const p = match(prices, model);
  return p ? { key: p[0], ...p[1] } : null;
}

// What tokens cost at a price, in USD. tok: [input, output, cache write, cache read], as a
// dialog's row has them. A cache write costs as input; a cache read costs the cached price, and
// the input price without one.
export function priceOf(price, tok) {
  const n = (i) => (typeof tok[i] === "number" && Number.isFinite(tok[i]) ? tok[i] : 0);
  return ((n(0) + n(2)) * price.in + n(1) * price.out + n(3) * (price.cached ?? price.in)) / 1e6;
}

// What a collection was reduced under: a snapshot made under other rules or prices is not shown.
// With neither, "[]".
export function rulesSig(rules, prices = {}) {
  const sorted = (o) => Object.entries(o).sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
  return JSON.stringify([...sorted(rules), ...sorted(prices).map(([k, p]) => [k, p.in, p.out, p.cached ?? null])]);
}

// The seen list as stored: [{ agent, model, auto, T }], without anything malformed. `auto`: a
// collector judged the model other.
export function seen(v) {
  return (Array.isArray(v) ? v : []).filter((x) => x && (x.agent === "claude" || x.agent === "codex") && typeof x.model === "string" && x.model)
    .map((x) => ({ agent: x.agent, model: x.model, auto: x.auto === true, T: typeof x.T === "number" ? x.T : 0 }));
}
