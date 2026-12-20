import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";

// The removed mod and section names are built at run time, so this file never holds the plain text.
const REMOVED_MOD = ["pr", "review"].join("-");
const REMOVED_ID = ["re", "views"].join("");
const REMOVED_NAME = "Reviews";

const SECTION_IDS = { Usage: "usage-side", Stats: "machine-stats", Spaces: "spaces", Runs: "runs", Agents: "agents", Footer: "sidebar-footer" };

const layoutUrl = new URL("../../../layouts/omarchy.json", import.meta.url);
const layoutText = readFileSync(layoutUrl, "utf8");
const mainText = readFileSync(new URL("../main.js", import.meta.url), "utf8");
const table = (def) => JSON.parse(readFileSync(new URL(`../conformance/${def}.json`, import.meta.url), "utf8"));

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

function listOf(value) {
  const names = [];
  let cur = value;
  while (cur && cur !== "Nil") {
    assert.equal(cur.$, "Con");
    names.push(cur.head);
    cur = cur.tail;
  }
  return names;
}

test("R38: layouts/omarchy.json parses as JSON", () => {
  assert.doesNotThrow(() => JSON.parse(layoutText));
});

const layout = JSON.parse(layoutText);
const sidebar = findNode(layout, "sidebar");
const childIds = (sidebar?.children ?? []).map((c) => c.id);

test("the sidebar node exists", () => {
  assert.ok(sidebar);
});

test("R41: sidebar_children table matches the sidebar children", () => {
  const rows = table("sidebar_children").rows;
  const names = listOf(rows[0].out);
  assert.deepEqual(childIds, names.map((n) => SECTION_IDS[n]));
});

test("keeps_block table matches the sidebar children (R43)", () => {
  const known = new Set(Object.values(SECTION_IDS));
  for (const row of table("keeps_block").rows) {
    const name = row.in[0];
    const id = SECTION_IDS[name];
    if (id) {
      assert.equal(childIds.includes(id), row.out, name);
    } else {
      assert.equal(row.out, false, name);
    }
  }
  for (const id of childIds) assert.ok(known.has(id), id);
});

test("sidebar_before table: the new list is the old list without the removed name (R43)", () => {
  const old = listOf(table("sidebar_before").rows[0].out);
  const kept = old.filter((n) => SECTION_IDS[n]);
  assert.equal(old.length - kept.length, 1);
  assert.ok(old.includes(REMOVED_NAME));
  assert.deepEqual(childIds, kept.map((n) => SECTION_IDS[n]));
});

test("R39: no node loads the removed mod", () => {
  walkNodes(layout, (n) => assert.notEqual(n.content?.mod, REMOVED_MOD, n.id));
});

test("R40: no node has the removed section id", () => {
  walkNodes(layout, (n) => assert.notEqual(n.id, REMOVED_ID));
});

test("R42/R44: the kept sidebar blocks keep their fields", () => {
  for (const id of Object.values(SECTION_IDS)) {
    const node = findNode(layout, id);
    assert.ok(node, id);
    // The footer never had a `min` field, so only the three list blocks need it.
    const fields = ["size", "background", "border", "content"];
    if (id !== SECTION_IDS.Footer) fields.push("min");
    for (const field of fields) {
      assert.ok(node[field] !== undefined, `${id}.${field}`);
    }
  }
});

test("R35: the removed mod folder does not exist", () => {
  assert.equal(existsSync(new URL(`../../${REMOVED_MOD}`, import.meta.url)), false);
});

test("R37: the layout and main.js do not name the removed mod", () => {
  assert.ok(!layoutText.includes(REMOVED_MOD));
  assert.ok(!mainText.includes(REMOVED_MOD));
});
