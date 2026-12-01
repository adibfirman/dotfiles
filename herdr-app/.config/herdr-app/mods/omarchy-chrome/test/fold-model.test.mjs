import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { SECTIONS, isFolded, heightOps, FOLDED_PX } from "../fold.js";

const table = (def) =>
  JSON.parse(readFileSync(new URL(`../conformance/${def}.json`, import.meta.url), "utf8"));

const SECTION_IDS = { Spaces: "spaces", Runs: "runs", Agents: "agents" };

function listToArray(list) {
  const items = [];
  let node = list;
  while (node !== "Nil") {
    assert.equal(node.$, "Con");
    items.push(node.head);
    node = node.tail;
  }
  return items;
}

test("sections: the model list matches the code sections, in order", () => {
  const { rows } = table("sections");
  const names = listToArray(rows[0].out);
  assert.equal(names.length, 3);
  assert.deepEqual(names, Object.keys(SECTION_IDS));
  assert.deepEqual(Object.keys(SECTIONS), names.map((name) => SECTION_IDS[name]));
});

test("weight_of: each row matches the code weight", () => {
  for (const { in: [name], out } of table("weight_of").rows) {
    const id = SECTION_IDS[name];
    if (id) {
      assert.equal(SECTIONS[id], out, name);
    } else {
      assert.equal(out, 0, name);
      assert.equal(SECTIONS.x, undefined);
      assert.deepEqual(heightOps({ x: { weight: 1 } }, {}, false).filter((op) => op.id === "x"), []);
    }
  }
});

test("is_folded: each row matches the code", () => {
  for (const { in: [narrow, saved], out } of table("is_folded").rows) {
    assert.equal(isFolded(saved ? { spaces: true } : {}, "spaces", narrow), out);
  }
});

test("op_fold: each row matches the code", () => {
  for (const { in: [isDone, name], out } of table("op_fold").rows) {
    const id = SECTION_IDS[name];
    if (!id) {
      assert.deepEqual(heightOps({}, {}, false).filter((op) => op.id === name), []);
      continue;
    }
    const state = { [id]: true };
    if (isDone) {
      assert.equal(out, "Nil");
      assert.deepEqual(heightOps({ [id]: { px: FOLDED_PX } }, state, false).filter((op) => op.id === id), []);
    } else {
      assert.equal(out.head.$, "OpFold");
      assert.equal(out.tail, "Nil");
      const ops = heightOps({ [id]: { weight: 99 } }, state, false).filter((op) => op.id === id);
      assert.deepEqual(ops, [{ id, px: FOLDED_PX }]);
    }
  }
});

test("section list: three sections, and main.js syncs the same ids", () => {
  assert.equal(Object.keys(SECTIONS).length, 3);
  const text = readFileSync(new URL("../main.js", import.meta.url), "utf8");
  const match = text.match(/for \(const id of (\[[^\]]*\])\)/);
  assert.ok(match);
  assert.deepEqual(JSON.parse(match[1]), ["spaces", "runs", "agents"]);
});

test("size_is_folded: only a px-sized section under a saved fold gives no op", () => {
  for (const id of Object.keys(SECTIONS)) {
    const state = { [id]: true };
    const sizes = { [id]: { px: FOLDED_PX } };
    assert.deepEqual(heightOps(sizes, state, false).filter((op) => op.id === id), []);
    assert.deepEqual(heightOps(sizes, {}, false).filter((op) => op.id === id), [
      { id, weight: SECTIONS[id] },
    ]);
    assert.deepEqual(heightOps(sizes, state, true).filter((op) => op.id === id), [
      { id, weight: SECTIONS[id] },
    ]);
  }
});

test("size_has_weight: a section with its weight gives no op", () => {
  for (const id of Object.keys(SECTIONS)) {
    assert.deepEqual(heightOps({ [id]: { weight: SECTIONS[id] } }, {}, false).filter((op) => op.id === id), []);
  }
});

test("op_weight: a wrong weight gives a weight op", () => {
  for (const id of Object.keys(SECTIONS)) {
    for (const weight of [0, 1, 2, 5]) {
      if (weight === SECTIONS[id]) continue;
      const ops = heightOps({ [id]: { weight } }, {}, false).filter((op) => op.id === id);
      assert.deepEqual(ops, [{ id, weight: SECTIONS[id] }]);
    }
  }
});

test("one_op: each wrong size gives one matching op", () => {
  for (const id of Object.keys(SECTIONS)) {
    const folded = heightOps({ [id]: { weight: 1 } }, { [id]: true }, false).filter((op) => op.id === id);
    assert.deepEqual(folded, [{ id, px: FOLDED_PX }]);
    const wrong = heightOps({ [id]: { px: 7 } }, {}, false).filter((op) => op.id === id);
    assert.deepEqual(wrong, [{ id, weight: SECTIONS[id] }]);
  }
});

test("height_ops: all wrong sizes give one op each, in section order", () => {
  const ids = Object.keys(SECTIONS);
  const sizes = Object.fromEntries(ids.map((id) => [id, { weight: 99 }]));
  assert.deepEqual(
    heightOps(sizes, {}, false),
    ids.map((id) => ({ id, weight: SECTIONS[id] })),
  );
  const state = Object.fromEntries(ids.map((id) => [id, true]));
  assert.deepEqual(
    heightOps(sizes, state, false),
    ids.map((id) => ({ id, px: FOLDED_PX })),
  );
});
