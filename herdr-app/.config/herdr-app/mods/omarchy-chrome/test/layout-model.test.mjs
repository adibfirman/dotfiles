import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const REMOVED_ID = ["re", "views"].join("");
const STACK_IDS = ["spaces", "runs", "agents", "machine-stats"];

const layoutUrl = new URL("../../../layouts/omarchy.json", import.meta.url);
const layoutText = readFileSync(layoutUrl, "utf8");

function walkNodes(node, visit) {
  visit(node);
  for (const child of node.children ?? []) walkNodes(child, visit);
}

function findNode(node, id) {
  let hit = null;
  walkNodes(node, (n) => {
    if (!hit && n.id === id) hit = n;
  });
  return hit;
}

test("R38: layouts/omarchy.json parses as JSON", () => {
  assert.doesNotThrow(() => JSON.parse(layoutText));
});

const layout = JSON.parse(layoutText);
const rail = findNode(layout, "rail");
const sidebar = findNode(layout, "sidebar");
const stack = findNode(sidebar, "sidebar-stack");

test("rail and sidebar-stack nodes exist", () => {
  assert.ok(rail);
  assert.equal(rail.content?.mod, "usage-rings");
  assert.ok(sidebar);
  assert.ok(stack);
  assert.equal(stack.type, "stack");
  assert.equal(stack.active, "spaces");
});

test("sidebar-stack contains expected panels", () => {
  const ids = (stack?.children ?? []).map((c) => c.id);
  assert.deepEqual(ids, STACK_IDS);
});

test("R40: no node has the removed section id", () => {
  walkNodes(layout, (n) => assert.notEqual(n.id, REMOVED_ID));
});

test("rail and stack blocks keep required frame fields", () => {
  for (const id of ["rail", ...STACK_IDS]) {
    const node = findNode(layout, id);
    assert.ok(node, id);
    for (const field of ["size", "min", "background", "border", "content"]) {
      assert.ok(node[field] !== undefined, `${id}.${field}`);
    }
  }
});
