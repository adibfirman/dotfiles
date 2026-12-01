import { test } from "node:test";
import { existsSync, readFileSync } from "node:fs";
import assert from "node:assert/strict";

const read = (rel) => readFileSync(new URL(rel, import.meta.url), "utf8");
const spaces = read("../../omarchy-spaces/main.js");
const forge = read("../../forge-runs/main.js");
const agents = read("../../omarchy-agents/main.js");

const has = (src, part) => assert.ok(src.includes(part), `source contains ${part}`);
const before = (src, first, second) => {
  const a = src.indexOf(first);
  const b = src.indexOf(second, a);
  assert.ok(a >= 0, `source contains ${first}`);
  assert.ok(b > a, `${first} comes before ${second}`);
};

test("R80 R86 R90 R91 spaces title and icon", () => {
  has(spaces, "`Spaces ${sp.length}`");
  has(spaces, 'layers.svg").size(14)');
});

test("R81 R87 R90 R91 forge title and icon", () => {
  has(forge, "`Forge's ${this.forge.length}`");
  has(forge, 'ico("forge", 14)');
  assert.ok(!forge.includes("`projects ${"), "old projects title is gone");
});

test("R83 R84 R89 agents title and icon", () => {
  has(agents, "`Agents ${headerCount(list, forgeGroups)}`");
  has(agents, 'terminal.svg").size(14)');
});

test("R92 order is chevron, icon, title", () => {
  before(spaces, 'chevron-${folded ? "right" : "down"}.svg`).size(11)', 'layers.svg").size(14)');
  before(spaces, 'layers.svg").size(14)', "`Spaces ${sp.length}`");
  before(forge, 'ico(folded ? "chevron-right" : "chevron-down", 11)', 'ico("forge", 14)');
  before(forge, 'ico("forge", 14)', "`Forge's ${this.forge.length}`");
  before(agents, 'chevron-${folded ? "right" : "down"}.svg`).size(11)', 'terminal.svg").size(14)');
  before(agents, 'terminal.svg").size(14)', "`Agents ${headerCount(list, forgeGroups)}`");
});

test("R94 R95 rail and fold unchanged", () => {
  for (const src of [spaces, forge, agents]) has(src, "sidebar.folded");
  for (const src of [spaces, forge, agents]) has(src, "when(!collapsed");
  before(spaces, "when(!collapsed, el => el.child(h_flex().items_center().gap(6)", 'layers.svg").size(14)');
  before(forge, "when(!collapsed, (el) => el.child(h_flex().items_center().gap(6)", 'ico("forge", 14)');
  before(agents, ".when(!collapsed, (el) =>", 'terminal.svg").size(14)');
});

test("R90 icons exist", () => {
  for (const name of ["layers", "forge", "terminal"]) {
    assert.ok(existsSync(new URL(`../${name}.svg`, import.meta.url)), `${name}.svg exists`);
  }
});
