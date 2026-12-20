// The model list, rules and prices are independent of the dashboard's lifetime.
import { div } from "gpui-kit";
import { h_flex, v_flex, InputState } from "gpui-base";
import { shared, setShared } from "herdr";
import { RULES, PRICES, SEEN, cleanRules, cleanPrices, ruleFor, priceFor, seen as seenList } from "./model-rules.js";
import { button, caption, input, row, section, segmented } from "./settings-ui.js";

// A price as text: USD per million tokens.
const usd = n => `$${Math.round(n * 1e4) / 1e4}`;
const priceText = p => `${usd(p.in)} input, ${p.cached === undefined ? "" : `${usd(p.cached)} cached, `}${usd(p.out)} output`;
const sameKey = (a, b) => a.toLowerCase() === b.toLowerCase();

export default class ModelSettings {
  init() {
    this.drafts = new Map();
    this.pattern = InputState.new({ value: "", placeholder: "qwen* or a model's name" });
    this.pattern.on("submit", (_e, cx) => this.addPattern("other", cx));
    // The price fields of the one row being priced (`pricing`: { row, key }, the row's id and the
    // name or pattern its price is saved under). A name two agents ran is two rows, so the row is
    // the agent and the name.
    this.price = { in: InputState.new({ value: "", placeholder: "Input" }), cached: InputState.new({ value: "", placeholder: "Cached" }), out: InputState.new({ value: "", placeholder: "Output" }) };
    for (const s of Object.values(this.price)) s.on("submit", (_e, cx) => this.savePrice(cx));
  }

  // A model's or a pattern's rule: "other", "agent" (counted as its agent's), or null for none
  // (Agent Usage judges it). A key written in another case is replaced.
  setRule(key, as) {
    const rules = cleanRules(shared(RULES));
    for (const k of Object.keys(rules)) if (sameKey(k, key)) delete rules[k];
    if (as) rules[key] = as;
    setShared(RULES, Object.keys(rules).length ? rules : null);
  }

  // A model's or a pattern's price, { in, out, cached? } in USD per million tokens, or null for
  // none. A key written in another case is replaced.
  setPrice(key, price) {
    const prices = cleanPrices(shared(PRICES));
    for (const k of Object.keys(prices)) if (sameKey(k, key)) delete prices[k];
    if (price) prices[key] = price;
    setShared(PRICES, Object.keys(prices).length ? prices : null);
  }

  // What the pattern field holds, or null with what is wrong with it said in red.
  typed() {
    const key = this.pattern.value().trim();
    if (key && !/^\**$/.test(key)) { this.usageError = ""; return key; }
    this.usageError = "Enter a model's name or a pattern with * (qwen*).";
    return null;
  }

  addPattern(as, cx) {
    const key = this.typed();
    if (key) { this.setRule(key, as); this.pattern.set_value(""); }
    cx.notify();
  }

  // Price… beside the pattern field: what it holds becomes a row of Patterns with its price
  // fields open.
  pricePattern(prices, cx) {
    const key = this.typed();
    if (!key) { cx.notify(); return; }
    this.pattern.set_value("");
    const match = seenList(shared(SEEN)).find(m => sameKey(m.model, key));
    if (match) this.openModel(match.agent, match.model, cx);
    else this.startPrice(`pattern-${key.toLowerCase()}`, key, prices, cx);
  }

  openModel(agent, key, cx) {
    this.startPrice(`model-${agent}-${key}`, key, cleanPrices(shared(PRICES)), cx);
    this.pricing.target = { agent, model: key, auto: true };
  }

  // The price fields saved for the row being priced, or what is wrong with them, in red.
  savePrice(cx) {
    if (!this.pricing) return;
    const key = this.pricing.key;
    const read = s => { const v = s.value().trim().replace(/^\$/, "").replace(",", "."); return v === "" ? null : Number(v); };
    const ok = x => x !== null && Number.isFinite(x) && x >= 0;
    const price = { in: read(this.price.in), out: read(this.price.out) }, cached = read(this.price.cached);
    if (!ok(price.in) || !ok(price.out)) this.usageError = "Enter the input and the output price, in USD per million tokens.";
    else if (cached !== null && !ok(cached)) this.usageError = "Leave the cached price empty, or enter it in USD per million tokens.";
    else { this.setPrice(key, cached === null ? price : { ...price, cached }); this.pricing = null; this.usageError = ""; }
    cx.notify();
  }

  // Keep unsaved text, including partial numbers, only for this dialog.
  // Prices are keyed by name across agents, case-insensitively.
  priceValues() {
    return Object.fromEntries(Object.entries(this.price).map(([field, input]) => [field, input.value()]));
  }

  // A row turns into its price fields, filled from a draft or the saved price.
  startPrice(row, key, prices, cx) {
    if (this.pricing) {
      const values = this.priceValues();
      if (Object.keys(values).some(k => values[k] !== this.pricing.initial[k])) {
        this.drafts.set(this.pricing.key.toLowerCase(), { ...this.pricing, values });
      }
    }
    const own = Object.entries(prices).find(([k]) => sameKey(k, key))?.[1];
    const draft = this.drafts.get(key.toLowerCase());
    this.drafts.delete(key.toLowerCase());
    const initial = draft?.initial ?? { in: String(own?.in ?? ""), cached: String(own?.cached ?? ""), out: String(own?.out ?? "") };
    this.pricing = { row, key, initial, target: draft?.row === row ? draft.target : undefined };
    for (const [field, input] of Object.entries(this.price)) input.set_value((draft?.values ?? initial)[field]);
    this.usageError = "";
    this.price.in.focus();
    cx.notify();
  }

  render(t) {
    const rules = cleanRules(shared(RULES));
    const prices = cleanPrices(shared(PRICES));
    const models = seenList(shared(SEEN));
    // Keep an editor launched from a saved range available while collection catches up.
    const target = this.pricing?.target;
    for (const { target } of [...this.drafts.values(), this.pricing ?? {}]) {
      if (target && !models.some(m => m.agent === target.agent && m.model === target.model)) models.unshift(target);
    }
    const hasDraft = key => this.drafts.has(key.toLowerCase());
    const priceLabel = key => hasDraft(key) ? "Resume draft…" : "Price…";
    const ownPrice = key => Object.entries(prices).find(([k]) => sameKey(k, key))?.[1];
    const pricing = row => this.pricing?.row === row;
    const stop = cx => { this.pricing = null; this.usageError = ""; cx.notify(); };
    // A row's control while it is being priced: the three fields, Save, Remove price when it has
    // one of its own, Cancel.
    const editor = (id, key) => v_flex().gap(4)
      .child(caption(t, "USD per million tokens. Blank cached input uses the input rate."))
      .child(h_flex().gap(6).items_center().flex_wrap()
        .children([["Input", this.price.in], ["Cached input", this.price.cached], ["Output", this.price.out]]
          .map(([label, state]) => v_flex().w(label === "Cached input" ? 92 : 72).gap(3)
            .child(caption(t, label)).child(input(t, state)))))
      .child(h_flex().gap(6).items_center().flex_wrap()
        .child(button(t, `${id}-price-save`, "Save", cx => this.savePrice(cx), null, true))
        .when(Boolean(ownPrice(key)), el => el.child(button(t, `${id}-price-remove`, "Remove price", cx => { this.setPrice(key, null); stop(cx); })))
        .child(button(t, `${id}-price-cancel`, "Cancel", stop)))
      .when(Boolean(this.usageError), el => el.child(caption(t, this.usageError, t.blocked)));
    // A model the last collection saw: what Agent Usage judged it, the person's say, and its
    // price when it counts as other.
    const judged = models.map(m => {
      const own = Object.keys(rules).find(k => !k.includes("*") && sameKey(k, m.model));
      const rule = ruleFor(rules, m.model);
      return { ...m, own, rule, other: rule ? rule.as === "other" : m.auto, mine: m.agent === "codex" ? "Codex" : "Claude" };
    });
    const modelRow = m => {
      const classification = m.other ? "Other" : m.mine;
      const how = m.own ? `Counted as ${classification}` : m.rule ? `${classification} by ${m.rule.key}` : `Auto · ${classification}`;
      const price = priceFor(prices, m.model), own = ownPrice(m.model);
      const cost = m.other ? (price ? priceText(price) : "no price") : own ? `${priceText(own)}, not used while counted as ${m.mine}` : "";
      const detail = `${m.agent === "codex" ? "Codex" : "Claude Code"} · ${how}${cost ? ` · ${cost}` : ""}`;
      const id = `model-${m.agent}-${m.model}`;
      if (pricing(id)) return row(t, m.model, detail, editor(id, m.model));
      return row(t, m.model, detail, h_flex().gap(6).items_center().flex_wrap()
        .when(m.other || Boolean(own) || hasDraft(m.model), el => el.child(button(t, `${id}-price`, priceLabel(m.model), cx => this.startPrice(id, m.model, prices, cx))))
        .child(segmented(t, id, [["auto", "Auto"], ["other", "Other"], ["agent", m.mine]], m.own ? rules[m.own] : "auto",
          (v, cx) => { this.setRule(m.model, v === "auto" ? null : v); cx.notify(); })));
    };
    // Shown: the models where something is in play (judged other, under a rule, with a price of
    // their own). The rest, an agent's own models, wait behind one row.
    const shown = this.allModels ? judged : judged.filter(m => m.auto || m.rule || ownPrice(m.model) || hasDraft(m.model) || pricing(`model-${m.agent}-${m.model}`));
    const rest = judged.length - shown.length;
    // A direct link from a dashboard row opens at the top even with a long list.
    const first = target && shown.findIndex(m => pricing(`model-${m.agent}-${m.model}`));
    if (first > 0) shown.unshift(...shown.splice(first, 1));
    const modelRows = shown.map(modelRow);
    if (!judged.length) modelRows.push(row(t, "No models yet", "Refresh the Agent Usage dashboard to list models here.", div()));
    else if (rest || this.allModels) modelRows.push(row(t,
      this.allModels ? "All models are shown" : shown.length ? `${rest} more ${rest === 1 ? "model" : "models"}` : "No other models found",
      this.allModels ? "" : `${shown.length ? "Counted" : `${rest} ${rest === 1 ? "model" : "models"}, counted`} as Claude's or Codex's.`,
      button(t, "models-all", this.allModels ? "Show fewer" : "Show all", cx => { this.allModels = !this.allModels; cx.notify(); })));
    // Patterns: every rule and price no seen model has by its own name (a pattern, or a name not
    // seen yet), one row a key in any case, and what the field's Price… opened before it has a price.
    const listed = new Set(models.map(m => m.model.toLowerCase()));
    const entries = new Map();
    const entry = k => { const id = k.toLowerCase(); if (!entries.has(id)) entries.set(id, { key: k }); return entries.get(id); };
    const mine = k => k.includes("*") || !listed.has(k.toLowerCase());
    for (const [k, as] of Object.entries(rules)) if (mine(k)) entry(k).as = as;
    for (const [k, p] of Object.entries(prices)) if (mine(k)) entry(k).price = p;
    for (const { key } of this.drafts.values()) if (mine(key)) entry(key);
    if (this.pricing?.row.startsWith("pattern-")) entry(this.pricing.key);
    const patternRow = e => {
      const id = `pattern-${e.key.toLowerCase()}`;
      const detail = `${e.as === "other" ? "Other" : e.as === "agent" ? "Counted as Claude or Codex" : "Auto"} · ${!e.price ? "no price" : `${priceText(e.price)}${e.as === "agent" ? ", not used" : ""}`}`;
      if (pricing(id)) return row(t, e.key, detail, editor(id, e.key));
      return row(t, e.key, detail, h_flex().gap(6).items_center().flex_wrap()
        .child(button(t, `${id}-price`, priceLabel(e.key), cx => this.startPrice(id, e.key, prices, cx)))
        .child(segmented(t, id, [["auto", "Auto"], ["other", "Other"], ["agent", "Claude or Codex"]], e.as ?? "auto",
          (v, cx) => { this.setRule(e.key, v === "auto" ? null : v); cx.notify(); }))
        .child(button(t, `${id}-remove`, `Remove ${e.key}`, cx => { this.drafts.delete(e.key.toLowerCase()); this.setRule(e.key, null); this.setPrice(e.key, null); cx.notify(); }, "x")));
    };
    return v_flex().w_full().gap(22)
      .child(section(t, "Other models", "Auto uses the session data. Choose Other for third-party models used through Claude Code or Codex. Only models counted as Other use custom prices, in USD per million tokens.")
        .when(this.drafts.size > 0, el => el.child(caption(t, "Resume draft restores unsaved prices until you close Settings.")))
        .children(modelRows))
      .child(section(t, "Patterns", "A model’s own choice and price take priority. Among matching patterns, the longest match wins.")
        .children([
          ...[...entries.values()].map(patternRow),
          row(t, "Add a pattern", "A model's name, or a pattern with * for any characters. Give it a choice, a price or both.",
            h_flex().gap(6).items_center().flex_wrap().child(div().w(170).child(input(t, this.pattern)))
              .child(button(t, "pattern-other", "Other", cx => this.addPattern("other", cx)))
              .child(button(t, "pattern-agent", "Claude or Codex", cx => this.addPattern("agent", cx)))
              .child(button(t, "pattern-price", "Price…", cx => this.pricePattern(prices, cx)))),
        ]))
      .when(!this.pricing && Boolean(this.usageError), el => el.child(caption(t, this.usageError, t.blocked)));
  }
}
