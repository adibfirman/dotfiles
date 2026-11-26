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

test("R80 R86 R90 R91 spaces title and icon", () => {
  has(spaces, "`Spaces ${sp.length}`");
  has(spaces, 'layers.svg").size(14)');
});

test("R81 R87 R90 R91 forge title and icon", () => {
  has(forge, "`Forge's ${this.forge.length}`");
  has(forge, 'ico("forge", 14)');
  assert.ok(!forge.includes("`projects ${"), "old projects title is still there");
});

test("R82 R88 reviews title and icon", () => {
  has(reviews, 'ico("git-pull-request", 14)');
  has(reviews, "headerText(cards.length)");
});

test("R83 R84 R89 agents title and icon", () => {
  has(agents, "`Agents ${headerCount(list, forgeGroups)}`");
  has(agents, 'terminal.svg").size(14)');
});

test("R92 order is chevron, icon, title", () => {
  const spacesHead = spaces.indexOf('id("spaces-head")');
  before(spaces, "chevron-${folded", 'layers.svg").size(14)', spacesHead);
  before(spaces, 'layers.svg").size(14)', "`Spaces ${", spacesHead);

  const forgeHead = forge.indexOf('id("runs-head")');
  before(forge, 'folded ? "chevron-right"', 'ico("forge", 14)', forgeHead);
  before(forge, 'ico("forge", 14)', "`Forge's ${", forgeHead);

  before(reviews, 'ico("git-pull-request", 14)', "headerText(cards.length)");
  const reviewsHead = reviews.indexOf('id("reviews-head")');
  before(reviews, "chevron-${folded", ".child(review)", reviewsHead);

  const agentsHead = agents.indexOf('id("agents-head")');
  before(agents, "chevron-${folded", 'terminal.svg").size(14)', agentsHead);
  before(agents, 'terminal.svg").size(14)', "`Agents ${", agentsHead);
});

test("R94 R95 rail and fold unchanged", () => {
  for (const src of [spaces, forge, reviews, agents]) has(src, 'shared("sidebar.folded")');
  for (const [src, head, icon] of [
    [spaces, 'id("spaces-head")', 'layers.svg").size(14)'],
    [forge, 'id("runs-head")', 'ico("forge", 14)'],
    [agents, 'id("agents-head")', 'terminal.svg").size(14)'],
  ]) {
    const guard = src.lastIndexOf("when(!collapsed", src.indexOf(icon, src.indexOf(head)));
    assert.ok(guard >= 0, `no !collapsed guard before ${icon}`);
    assert.ok(guard > src.indexOf(head) - 400, `guard too far from ${icon}`);
  }
});

test("R90 icons exist", () => {
  for (const f of ["layers.svg", "forge.svg", "git-pull-request.svg", "terminal.svg"]) {
    assert.ok(existsSync(new URL(`../${f}`, import.meta.url)), `missing ${f}`);
  }
});
