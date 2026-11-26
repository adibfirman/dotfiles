import { test } from "node:test";
import { readFileSync, existsSync } from "node:fs";
import assert from "node:assert/strict";

const read = (rel) => readFileSync(new URL(rel, import.meta.url), "utf8");
const spaces = read("../../omarchy-spaces/main.js");
const forge = read("../../forge-runs/main.js");
const reviews = read("../../pr-review/main.js");
const agents = read("../../omarchy-agents/main.js");

const has = (src, part) => assert.ok(src.includes(part), `missing ${part}`);
const before = (src, a, b, from = 0) => {
  const ia = src.indexOf(a, from);
  const ib = src.indexOf(b, from);
  assert.ok(ia >= 0, `missing ${a}`);
  assert.ok(ib >= 0, `missing ${b}`);
  assert.ok(ia < ib, `${a} must come before ${b}`);
};
const guarded = (src, icon) => {
  const at = src.indexOf(icon);
  const guard = src.lastIndexOf("when(!collapsed", at);
  assert.ok(guard >= 0 && at - guard < 700, `${icon} is not inside a !collapsed guard`);
};

test("R80 R86 R90 R91 spaces", () => {
  has(spaces, "`Spaces ${sp.length}`");
  has(spaces, 'layers.svg").size(14)');
});

test("R81 R87 R90 R91 forge", () => {
  has(forge, "`Forge's ${this.forge.length}`");
  has(forge, 'ico("forge", 14)');
  assert.ok(!forge.includes("`projects ${"), "old projects title is still there");
});

test("R82 R88 reviews", () => {
  has(reviews, 'ico("git-pull-request", 14)');
  has(reviews, "headerText(cards.length)");
});

test("R83 R84 R89 agents", () => {
  has(agents, "`Agents ${headerCount(list, forgeGroups)}`");
  has(agents, 'terminal.svg").size(14)');
});

test("R92 order: chevron, icon, title", () => {
  let from = spaces.indexOf('id("spaces-head")');
  before(spaces, "chevron-${folded", 'layers.svg").size(14)', from);
  before(spaces, 'layers.svg").size(14)', "`Spaces ${sp.length}`", from);

  from = forge.indexOf('id("runs-head")');
  before(forge, 'ico(folded ? "chevron-right"', 'ico("forge", 14)', from);
  before(forge, 'ico("forge", 14)', "`Forge's ${this.forge.length}`", from);

  before(reviews, 'ico("git-pull-request", 14)', "headerText(cards.length)");
  const row = reviews.indexOf('id("reviews-head")');
  before(reviews, "chevron-${folded", ".child(review)", row);

  from = agents.indexOf('id("agents-head")');
  before(agents, "chevron-${folded", 'terminal.svg").size(14)', from);
  before(agents, 'terminal.svg").size(14)', "`Agents ${headerCount(list, forgeGroups)}`", from);
});

test("R94 R95 rail and fold unchanged", () => {
  for (const src of [spaces, forge, reviews, agents]) has(src, "sidebar.folded");
  guarded(spaces, 'layers.svg").size(14)');
  guarded(forge, 'ico("forge", 14)');
  guarded(agents, 'terminal.svg").size(14)');
});

test("R90 icons exist", () => {
  for (const name of ["layers.svg", "forge.svg", "git-pull-request.svg", "terminal.svg"]) {
    assert.ok(existsSync(new URL(`../${name}`, import.meta.url)), `missing ${name}`);
  }
});
